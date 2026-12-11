package prediction

import (
	"encoding/json"
	stderrors "errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// MountBatchRoutes registers the batch prediction routes (P-081).
//
// Routes are registered directly rather than through a shared r.Route("/predict")
// block: the real-time handler already owns that prefix, and chi panics when two
// modules Route() the same prefix (see CLAUDE.md §6.3).
func MountBatchRoutes(r chi.Router, svc *BatchService) {
	h := &batchHandlers{svc: svc}
	r.Post("/predict/{capability}/batch", h.submit)
	r.Get("/batch-predictions", h.list)
	r.Get("/batch-predictions/{id}", h.get)
	r.Post("/batch-predictions/{id}/cancel", h.cancel)
	r.Get("/batch-predictions/{id}/download", h.download)
}

type batchHandlers struct {
	svc *BatchService
}

type batchSubmitRequest struct {
	WorkspaceID string           `json:"workspace_id"`
	Inputs      []map[string]any `json:"inputs"`
	// InputKey is accepted only so it can be rejected with a useful message.
	// Object keys are generated server-side from an upload; a caller-chosen key
	// would reach across tenants in the shared bucket.
	InputKey string `json:"input_key"`
}

// batchAcceptedResponse is the 202 envelope for long-running operations
// (docs/22): the caller polls status_url rather than holding a connection.
type batchAcceptedResponse struct {
	JobID     uuid.UUID   `json:"job_id"`
	Status    BatchStatus `json:"status"`
	StatusURL string      `json:"status_url"`
}

type batchJobResponse struct {
	Data *BatchJob `json:"data"`
}

type batchListResponse struct {
	Data []*BatchJob `json:"data"`
	Page Page        `json:"page"`
}

type batchDownloadResponse struct {
	Data *DownloadLink `json:"data"`
}

// submit accepts either a JSON body carrying inline `inputs`, or a multipart
// upload of a .csv/.jsonl file.
//
// There is deliberately no way for a caller to name an arbitrary object key: an
// uploaded file is streamed into the workspace's own upload prefix and the key
// is generated server-side. The bucket is shared across tenants, so a
// caller-chosen key would let one workspace's job read another's data — the
// result file echoes each row's source columns straight back to the caller.
func (h *batchHandlers) submit(w http.ResponseWriter, r *http.Request) {
	principal := httpserver.PrincipalFromContext(r.Context())
	if principal.UserID == "" {
		httpserver.WriteError(w, r, http.StatusUnauthorized, httpserver.CodeUnauthorized,
			"authentication required")
		return
	}
	capID, err := uuid.Parse(chi.URLParam(r, "capability"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid capability: must be a UUID")
		return
	}
	var userID *uuid.UUID
	if uid, perr := uuid.Parse(principal.UserID); perr == nil {
		userID = &uid
	}

	in, ok := h.readSubmitInput(w, r)
	if !ok {
		return
	}
	in.CapabilityID = capID
	in.CreatedBy = userID

	job, err := h.svc.Submit(r.Context(), in)
	if err != nil {
		// A publish failure returns a job alongside the error: the job is
		// persisted and will run, so report the accepted job rather than a 500.
		if job == nil {
			writeBatchError(w, r, err)
			return
		}
	}
	writeJSON(w, http.StatusAccepted, batchAcceptedResponse{
		JobID:     job.ID,
		Status:    job.Status,
		StatusURL: "/api/v1/batch-predictions/" + job.ID.String(),
	})
}

// readSubmitInput parses the submit body in whichever of the two accepted forms
// it arrived, staging an uploaded file into storage.
func (h *batchHandlers) readSubmitInput(w http.ResponseWriter, r *http.Request) (SubmitBatchInput, bool) {
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		return h.readMultipartInput(w, r)
	}

	var req batchSubmitRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return SubmitBatchInput{}, false
	}
	if strings.TrimSpace(req.InputKey) != "" {
		// Rejected rather than ignored: a caller who thinks they selected an
		// object must not silently get a job over a different input.
		httpserver.WriteError(w, r, http.StatusUnprocessableEntity, httpserver.CodeValidation,
			"input_key is not accepted; upload the file as multipart/form-data instead",
			httpserver.ErrorDetail{Field: "input_key", Issue: "not accepted"})
		return SubmitBatchInput{}, false
	}
	wsID, ok := parseWorkspaceID(w, r, req.WorkspaceID)
	if !ok {
		return SubmitBatchInput{}, false
	}
	return SubmitBatchInput{WorkspaceID: wsID, Inputs: req.Inputs}, true
}

func (h *batchHandlers) readMultipartInput(w http.ResponseWriter, r *http.Request) (SubmitBatchInput, bool) {
	// Bound the upload before any of it is read into memory or streamed on.
	r.Body = http.MaxBytesReader(w, r.Body, h.svc.MaxInputBytes())
	if err := r.ParseMultipartForm(32 << 10); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid multipart upload: "+err.Error())
		return SubmitBatchInput{}, false
	}
	wsID, ok := parseWorkspaceID(w, r, r.FormValue("workspace_id"))
	if !ok {
		return SubmitBatchInput{}, false
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			`multipart upload requires a "file" part`)
		return SubmitBatchInput{}, false
	}
	defer file.Close()

	// The filename is used only to pick the format; the object key is generated.
	key, _, err := h.svc.StageInput(r.Context(), wsID, header.Filename, file)
	if err != nil {
		writeBatchError(w, r, err)
		return SubmitBatchInput{}, false
	}
	return SubmitBatchInput{WorkspaceID: wsID, InputKey: key}, true
}

func parseWorkspaceID(w http.ResponseWriter, r *http.Request, raw string) (uuid.UUID, bool) {
	wsID, err := uuid.Parse(raw)
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid workspace_id: must be a UUID")
		return uuid.UUID{}, false
	}
	return wsID, true
}

func (h *batchHandlers) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	wsID, err := uuid.Parse(q.Get("workspace_id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid workspace_id: must be a UUID")
		return
	}
	p := BatchListParams{
		WorkspaceID: wsID,
		Status:      BatchStatus(q.Get("status")),
		Page:        atoiOrDefault(q.Get("page"), 1),
		PageSize:    atoiOrDefault(q.Get("page_size"), 20),
	}
	if v := q.Get("capability_id"); v != "" {
		capID, err := uuid.Parse(v)
		if err != nil {
			httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
				"invalid capability_id: must be a UUID")
			return
		}
		p.CapabilityID = capID
	}
	items, total, err := h.svc.List(r.Context(), p)
	if err != nil {
		writeBatchError(w, r, err)
		return
	}
	p.Normalize()
	pages := 0
	if total > 0 {
		pages = (total + p.PageSize - 1) / p.PageSize
	}
	if items == nil {
		items = []*BatchJob{}
	}
	writeJSON(w, http.StatusOK, batchListResponse{
		Data: items,
		Page: Page{Number: p.Page, Size: p.PageSize, TotalPages: pages, TotalItems: total},
	})
}

func (h *batchHandlers) get(w http.ResponseWriter, r *http.Request) {
	id, ok := batchJobID(w, r)
	if !ok {
		return
	}
	job, err := h.svc.Get(r.Context(), id)
	if err != nil {
		writeBatchError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, batchJobResponse{Data: job})
}

func (h *batchHandlers) cancel(w http.ResponseWriter, r *http.Request) {
	id, ok := batchJobID(w, r)
	if !ok {
		return
	}
	job, err := h.svc.Cancel(r.Context(), id)
	if err != nil {
		writeBatchError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, batchJobResponse{Data: job})
}

func (h *batchHandlers) download(w http.ResponseWriter, r *http.Request) {
	id, ok := batchJobID(w, r)
	if !ok {
		return
	}
	link, err := h.svc.DownloadURL(r.Context(), id)
	if err != nil {
		writeBatchError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, batchDownloadResponse{Data: link})
}

func batchJobID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid id: must be a UUID")
		return uuid.UUID{}, false
	}
	return id, true
}

// writeBatchError maps a missing inference runtime to 503 MODEL_UNAVAILABLE, as
// the real-time path does, and defers everything else to the shared mapper.
func writeBatchError(w http.ResponseWriter, r *http.Request, err error) {
	if stderrors.Is(err, ErrPredictorUnavailable) {
		httpserver.WriteError(w, r, http.StatusServiceUnavailable, httpserver.CodeModelUnavailable,
			"prediction runtime not available for this capability")
		return
	}
	httpserver.WriteDomainError(w, r, err)
}
