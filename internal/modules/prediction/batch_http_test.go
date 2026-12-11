package prediction

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

func newBatchTestRouter(svc *BatchService, p httpserver.Principal) http.Handler {
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			next.ServeHTTP(w, req.WithContext(httpserver.WithPrincipal(req.Context(), p)))
		})
	})
	r.Route("/api/v1", func(r chi.Router) {
		MountBatchRoutes(r, svc)
	})
	return r
}

func authedBatchRouter(svc *BatchService) http.Handler {
	return newBatchTestRouter(svc, httpserver.Principal{UserID: uuid.New().String()})
}

func TestHTTPBatchSubmit_Accepted202(t *testing.T) {
	svc, _, _, capID := newBatchSvc(t, &stubBatchPredictor{})
	h := authedBatchRouter(svc)

	rec := do(t, h, http.MethodPost, "/api/v1/predict/"+capID.String()+"/batch", map[string]any{
		"workspace_id": uuid.New().String(),
		"inputs":       []map[string]any{{"age": 30}, {"age": 40}},
	})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202; body=%s", rec.Code, rec.Body.String())
	}
	var body batchAcceptedResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Status != BatchQueued {
		t.Fatalf("status = %q, want queued", body.Status)
	}
	if body.StatusURL != "/api/v1/batch-predictions/"+body.JobID.String() {
		t.Fatalf("status_url = %q", body.StatusURL)
	}
}

func TestHTTPBatchSubmit_Unauthenticated401(t *testing.T) {
	svc, _, _, capID := newBatchSvc(t, &stubBatchPredictor{})
	h := newBatchTestRouter(svc, httpserver.Principal{})

	rec := do(t, h, http.MethodPost, "/api/v1/predict/"+capID.String()+"/batch", map[string]any{
		"workspace_id": uuid.New().String(),
		"inputs":       []map[string]any{{"age": 30}},
	})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestHTTPBatchSubmit_MissingWorkspace400(t *testing.T) {
	svc, _, _, capID := newBatchSvc(t, &stubBatchPredictor{})
	h := authedBatchRouter(svc)

	rec := do(t, h, http.MethodPost, "/api/v1/predict/"+capID.String()+"/batch", map[string]any{
		"inputs": []map[string]any{{"age": 30}},
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
}

// A caller-supplied object key is refused outright, not silently ignored: the
// bucket is shared across tenants and the result file echoes the input rows
// back, so honouring a chosen key would read out another workspace's data.
func TestHTTPBatchSubmit_RejectsCallerSuppliedInputKey(t *testing.T) {
	svc, repo, _, capID := newBatchSvc(t, &stubBatchPredictor{})
	h := authedBatchRouter(svc)
	ws := uuid.New()

	rec := do(t, h, http.MethodPost, "/api/v1/predict/"+capID.String()+"/batch", map[string]any{
		"workspace_id": ws.String(),
		"input_key":    "versions/other-workspace/v1/data.csv",
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422; body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Error struct {
			Details []struct {
				Field string `json:"field"`
			} `json:"details"`
		} `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if len(body.Error.Details) != 1 || body.Error.Details[0].Field != "input_key" {
		t.Fatalf("details = %+v, want it to name input_key", body.Error.Details)
	}
	// Nothing was queued.
	jobs, _, _ := repo.List(context.Background(), BatchListParams{WorkspaceID: ws})
	if len(jobs) != 0 {
		t.Fatalf("a job was created from a rejected input_key")
	}
}

// The same rejection applies when inline inputs are also present, so a caller
// cannot smuggle a key past the check by pairing it with a valid body.
func TestHTTPBatchSubmit_RejectsInputKeyEvenWithInlineInputs(t *testing.T) {
	svc, _, _, capID := newBatchSvc(t, &stubBatchPredictor{})
	h := authedBatchRouter(svc)

	rec := do(t, h, http.MethodPost, "/api/v1/predict/"+capID.String()+"/batch", map[string]any{
		"workspace_id": uuid.New().String(),
		"inputs":       []map[string]any{{"age": 30}},
		"input_key":    "versions/other-workspace/v1/data.csv",
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422; body=%s", rec.Code, rec.Body.String())
	}
}

// multipartBody builds a submit upload with the given filename and content.
func multipartBody(t *testing.T, ws, filename, content string) (io.Reader, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if err := w.WriteField("workspace_id", ws); err != nil {
		t.Fatalf("write field: %v", err)
	}
	part, err := w.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := io.WriteString(part, content); err != nil {
		t.Fatalf("write file: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}
	return &buf, w.FormDataContentType()
}

func doMultipart(t *testing.T, h http.Handler, target string, body io.Reader, contentType string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, target, body)
	req.Header.Set("Content-Type", contentType)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHTTPBatchSubmit_MultipartUploadAccepted(t *testing.T) {
	pred := &stubBatchPredictor{}
	svc, repo, store, capID := newBatchSvc(t, pred)
	h := authedBatchRouter(svc)
	ws := uuid.New()

	body, ct := multipartBody(t, ws.String(), "scores.csv", "age,label\n30,a\n40,b\n")
	rec := doMultipart(t, h, "/api/v1/predict/"+capID.String()+"/batch", body, ct)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202; body=%s", rec.Code, rec.Body.String())
	}
	var accepted batchAcceptedResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &accepted); err != nil {
		t.Fatalf("decode: %v", err)
	}

	job, err := repo.GetByID(context.Background(), accepted.JobID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if !strings.HasPrefix(job.InputKey, uploadPrefix(ws)) {
		t.Fatalf("staged key %q is outside the workspace upload prefix", job.InputKey)
	}
	if job.InputFormat != FormatCSV {
		t.Fatalf("input_format = %q, want csv", job.InputFormat)
	}
	if len(store.object(job.InputKey)) == 0 {
		t.Fatalf("upload was not written to storage at %q", job.InputKey)
	}

	// And the staged job actually runs end to end.
	if err := svc.Process(context.Background(), job.ID); err != nil {
		t.Fatalf("Process: %v", err)
	}
	done, _ := repo.GetByID(context.Background(), job.ID)
	if done.Status != BatchSucceeded || done.ProcessedRows != 2 {
		t.Fatalf("job = %s, processed = %d", done.Status, done.ProcessedRows)
	}
}

func TestHTTPBatchSubmit_MultipartRejectsUnsupportedExtension(t *testing.T) {
	svc, _, _, capID := newBatchSvc(t, &stubBatchPredictor{})
	h := authedBatchRouter(svc)

	body, ct := multipartBody(t, uuid.New().String(), "scores.parquet", "x")
	rec := doMultipart(t, h, "/api/v1/predict/"+capID.String()+"/batch", body, ct)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422; body=%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPBatchSubmit_MultipartMissingFilePart400(t *testing.T) {
	svc, _, _, capID := newBatchSvc(t, &stubBatchPredictor{})
	h := authedBatchRouter(svc)

	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("workspace_id", uuid.New().String())
	_ = w.Close()

	rec := doMultipart(t, h, "/api/v1/predict/"+capID.String()+"/batch", &buf, w.FormDataContentType())
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPBatchSubmit_MultipartOverSizeLimitRejected(t *testing.T) {
	svc, _, _, capID := newBatchSvc(t, &stubBatchPredictor{})
	svc.SetMaxInputBytes(64) // smaller than the body below
	h := authedBatchRouter(svc)

	body, ct := multipartBody(t, uuid.New().String(), "scores.csv",
		"age\n"+strings.Repeat("30\n", 200))
	rec := doMultipart(t, h, "/api/v1/predict/"+capID.String()+"/batch", body, ct)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 for an oversized upload; body=%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPBatchSubmit_NotDeployed404(t *testing.T) {
	svc, _, _, _ := newBatchSvc(t, &stubBatchPredictor{})
	h := authedBatchRouter(svc)

	rec := do(t, h, http.MethodPost, "/api/v1/predict/"+uuid.New().String()+"/batch", map[string]any{
		"workspace_id": uuid.New().String(),
		"inputs":       []map[string]any{{"age": 30}},
	})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body=%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPBatchSubmit_NoRuntime503(t *testing.T) {
	svc, _, _, capID := newBatchSvc(t, nil) // no batch predictor wired
	h := authedBatchRouter(svc)

	rec := do(t, h, http.MethodPost, "/api/v1/predict/"+capID.String()+"/batch", map[string]any{
		"workspace_id": uuid.New().String(),
		"inputs":       []map[string]any{{"age": 30}},
	})
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503; body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body.Error.Code != "MODEL_UNAVAILABLE" {
		t.Fatalf("code = %q, want MODEL_UNAVAILABLE", body.Error.Code)
	}
}

func TestHTTPBatchGetAndList(t *testing.T) {
	svc, _, _, capID := newBatchSvc(t, &stubBatchPredictor{})
	h := authedBatchRouter(svc)
	ws := uuid.New()

	job, err := svc.Submit(context.Background(), SubmitBatchInput{
		WorkspaceID: ws, CapabilityID: capID, Inputs: []map[string]any{{"age": 30.0}},
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}

	rec := do(t, h, http.MethodGet, "/api/v1/batch-predictions/"+job.ID.String(), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var got batchJobResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Data.ID != job.ID {
		t.Fatalf("id = %s, want %s", got.Data.ID, job.ID)
	}

	rec = do(t, h, http.MethodGet, "/api/v1/batch-predictions?workspace_id="+ws.String(), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d, want 200", rec.Code)
	}
	var list batchListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(list.Data) != 1 || list.Page.TotalItems != 1 {
		t.Fatalf("list = %d items, page = %+v", len(list.Data), list.Page)
	}
}

// The job representation must not leak object-storage keys or the artifact
// path to API consumers, the same way Route hides ArtifactRef.
func TestHTTPBatchGet_HidesStorageKeys(t *testing.T) {
	svc, _, _, capID := newBatchSvc(t, &stubBatchPredictor{})
	h := authedBatchRouter(svc)
	job, err := svc.Submit(context.Background(), SubmitBatchInput{
		WorkspaceID: uuid.New(), CapabilityID: capID, Inputs: []map[string]any{{"age": 30.0}},
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}

	rec := do(t, h, http.MethodGet, "/api/v1/batch-predictions/"+job.ID.String(), nil)
	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode: %v", err)
	}
	data := raw["data"].(map[string]any)
	for _, leaked := range []string{"input_key", "output_key", "artifact_ref", "input_schema", "output_schema"} {
		if _, ok := data[leaked]; ok {
			t.Fatalf("batch job response leaked %q", leaked)
		}
	}
}

func TestHTTPBatchCancelAndDownload(t *testing.T) {
	svc, _, _, capID := newBatchSvc(t, &stubBatchPredictor{})
	h := authedBatchRouter(svc)

	job, err := svc.Submit(context.Background(), SubmitBatchInput{
		WorkspaceID: uuid.New(), CapabilityID: capID, Inputs: []map[string]any{{"age": 30.0}},
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}

	// A queued job has no result file yet.
	rec := do(t, h, http.MethodGet, "/api/v1/batch-predictions/"+job.ID.String()+"/download", nil)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("download status = %d, want 422; body=%s", rec.Code, rec.Body.String())
	}

	rec = do(t, h, http.MethodPost, "/api/v1/batch-predictions/"+job.ID.String()+"/cancel", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var cancelled batchJobResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &cancelled); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if cancelled.Data.Status != BatchCancelled {
		t.Fatalf("status = %q, want cancelled", cancelled.Data.Status)
	}
}

func TestHTTPBatchDownload_ReturnsPresignedURL(t *testing.T) {
	svc, _, _, capID := newBatchSvc(t, &stubBatchPredictor{})
	h := authedBatchRouter(svc)

	job, err := svc.Submit(context.Background(), SubmitBatchInput{
		WorkspaceID: uuid.New(), CapabilityID: capID, Inputs: []map[string]any{{"age": 30.0}},
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if err := svc.Process(context.Background(), job.ID); err != nil {
		t.Fatalf("Process: %v", err)
	}

	rec := do(t, h, http.MethodGet, "/api/v1/batch-predictions/"+job.ID.String()+"/download", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var body batchDownloadResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Data.URL == "" || body.Data.ExpiresAt.IsZero() {
		t.Fatalf("download link = %+v", body.Data)
	}
}

func TestHTTPBatch_InvalidJobID400(t *testing.T) {
	svc, _, _, _ := newBatchSvc(t, &stubBatchPredictor{})
	h := authedBatchRouter(svc)

	rec := do(t, h, http.MethodGet, "/api/v1/batch-predictions/not-a-uuid", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}
