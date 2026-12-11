package training

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// MountRoutes registers the training job HTTP routes on the given chi router.
func MountRoutes(r chi.Router, svc *Service) {
	h := &handlers{svc: svc}
	r.Post("/jobs", h.submit)
	r.Get("/jobs", h.list)
	r.Get("/jobs/{id}", h.get)
	r.Post("/jobs/{id}/cancel", h.cancel)
	r.Post("/jobs/{id}/retry", h.retry)
}

// StartWorker subscribes the service's worker to the queue. The returned
// function stops the worker; it is a no-op when no queue is configured.
func (s *Service) StartWorker() (func() error, error) {
	return s.startWorker()
}

type handlers struct {
	svc *Service
}

type Page struct {
	Number     int `json:"number"`
	Size       int `json:"size"`
	TotalPages int `json:"total_pages"`
	TotalItems int `json:"total_items"`
}

type listResponse struct {
	Data []*Job `json:"data"`
	Page Page   `json:"page"`
}

type singleResponse struct {
	Data *Job `json:"data"`
}

type submitRequest struct {
	WorkspaceID         string         `json:"workspace_id"`
	FeatureSetVersionID string         `json:"feature_set_version_id"`
	Algorithm           string         `json:"algorithm"`
	Hyperparams         map[string]any `json:"hyperparams,omitempty"`
	MaxAttempts         int            `json:"max_attempts,omitempty"`
}

func (h *handlers) submit(w http.ResponseWriter, r *http.Request) {
	var req submitRequest
	if err := decodeJSON(r, &req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, err.Error())
		return
	}
	wsID, err := uuid.Parse(req.WorkspaceID)
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid workspace_id")
		return
	}
	fsvID, err := uuid.Parse(req.FeatureSetVersionID)
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid feature_set_version_id")
		return
	}
	j, err := h.svc.Submit(r.Context(), SubmitInput{
		WorkspaceID:         wsID,
		FeatureSetVersionID: fsvID,
		Algorithm:           req.Algorithm,
		Hyperparams:         req.Hyperparams,
		MaxAttempts:         req.MaxAttempts,
	})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, singleResponse{Data: j})
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	wsID, err := uuid.Parse(q.Get("workspace_id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid or missing workspace_id query parameter")
		return
	}
	p := ListParams{
		WorkspaceID: wsID,
		Page:        atoiOrDefault(q.Get("page"), 1),
		PageSize:    atoiOrDefault(q.Get("page_size"), 20),
		Status:      Status(q.Get("status")),
	}
	jobs, total, err := h.svc.List(r.Context(), p)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	p.Normalize()
	pages := 0
	if total > 0 {
		pages = (total + p.PageSize - 1) / p.PageSize
	}
	writeJSON(w, http.StatusOK, listResponse{
		Data: jobs,
		Page: Page{Number: p.Page, Size: p.PageSize, TotalPages: pages, TotalItems: total},
	})
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	j, err := h.svc.Get(r.Context(), id)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, singleResponse{Data: j})
}

func (h *handlers) cancel(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	j, err := h.svc.Cancel(r.Context(), id)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, singleResponse{Data: j})
}

func (h *handlers) retry(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	j, err := h.svc.Retry(r.Context(), id)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, singleResponse{Data: j})
}

func parseID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid id: must be a UUID")
		return uuid.Nil, false
	}
	return id, true
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func atoiOrDefault(s string, def int) int {
	if s == "" {
		return def
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		return def
	}
	return n
}
