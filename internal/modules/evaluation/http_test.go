package evaluation

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func newTestRouter(t *testing.T) (*chi.Mux, *Service, uuid.UUID, uuid.UUID) {
	t.Helper()
	svc, _, wsID, modelID, _ := newTestService(t)
	r := chi.NewRouter()
	MountRoutes(r, svc)
	return r, svc, wsID, modelID
}

func doJSON(t *testing.T, r http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestHTTPSubmitAndGet(t *testing.T) {
	r, _, wsID, modelID := newTestRouter(t)

	rec := doJSON(t, r, http.MethodPost, "/evaluations", map[string]any{
		"workspace_id": wsID, "model_id": modelID,
	})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("submit status = %d body=%s", rec.Code, rec.Body.String())
	}
	var env struct {
		Data Job `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if env.Data.Status != StatusQueued {
		t.Fatalf("status = %s", env.Data.Status)
	}

	rec = doJSON(t, r, http.MethodGet, "/evaluations/"+env.Data.ID.String(), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d", rec.Code)
	}
}

func TestHTTPSubmitValidation(t *testing.T) {
	r, _, wsID, _ := newTestRouter(t)
	rec := doJSON(t, r, http.MethodPost, "/evaluations", map[string]any{
		"workspace_id": wsID, "model_id": uuid.New(),
	})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 for unknown model", rec.Code)
	}
}

func TestHTTPReportFlow(t *testing.T) {
	r, svc, wsID, modelID := newTestRouter(t)
	job, err := svc.Submit(t.Context(), SubmitInput{WorkspaceID: wsID, ModelID: modelID})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}

	rec := doJSON(t, r, http.MethodGet, "/evaluations/"+job.ID.String()+"/report", nil)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("report before success status = %d, want 422", rec.Code)
	}

	if err := svc.Run(t.Context(), job.ID); err != nil {
		t.Fatalf("Run: %v", err)
	}
	rec = doJSON(t, r, http.MethodGet, "/evaluations/"+job.ID.String()+"/report", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("report status = %d", rec.Code)
	}
	var env struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if env.Data["problem_type"] != "classification" {
		t.Fatalf("unexpected report: %+v", env.Data)
	}
}

func TestHTTPListAndPagination(t *testing.T) {
	r, svc, wsID, modelID := newTestRouter(t)
	for i := 0; i < 3; i++ {
		if _, err := svc.Submit(t.Context(), SubmitInput{WorkspaceID: wsID, ModelID: modelID}); err != nil {
			t.Fatalf("Submit %d: %v", i, err)
		}
	}
	rec := doJSON(t, r, http.MethodGet,
		fmt.Sprintf("/evaluations?workspace_id=%s&model_id=%s", wsID, modelID), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d", rec.Code)
	}
	var env struct {
		Data []Job `json:"data"`
		Page Page  `json:"page"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(env.Data) != 3 || env.Page.TotalItems != 3 {
		t.Fatalf("got %d jobs, total %d; want 3", len(env.Data), env.Page.TotalItems)
	}
}

func TestHTTPGetNotFound(t *testing.T) {
	r, _, _, _ := newTestRouter(t)
	rec := doJSON(t, r, http.MethodGet, "/evaluations/"+uuid.NewString(), nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}
