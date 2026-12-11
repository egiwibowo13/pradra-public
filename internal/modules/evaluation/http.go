package evaluation

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// MountRoutes registers the evaluation HTTP routes on the given chi router.
func MountRoutes(r chi.Router, svc *Service) {
	h := &handlers{svc: svc}
	r.Post("/evaluations", h.submit)
	r.Get("/evaluations", h.list)
	r.Get("/evaluations/{id}", h.get)
	r.Get("/evaluations/{id}/report", h.report)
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

type reportResponse struct {
	Data map[string]any `json:"data"`
}

type submitRequest struct {
	WorkspaceID uuid.UUID `json:"workspace_id"`
	ModelID     uuid.UUID `json:"model_id"`
	Split       *Split    `json:"split,omitempty"`
}

func (h *handlers) submit(w http.ResponseWriter, r *http.Request) {
	var req submitRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	job, err := h.svc.Submit(r.Context(), SubmitInput{
		WorkspaceID: req.WorkspaceID,
		ModelID:     req.ModelID,
		Split:       req.Split,
	})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, singleResponse{Data: job})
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
	if mid := q.Get("model_id"); mid != "" {
		if id, err := uuid.Parse(mid); err == nil {
			p.ModelID = id
		}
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
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid id: must be a UUID")
		return
	}
	job, err := h.svc.Get(r.Context(), id)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, singleResponse{Data: job})
}

func (h *handlers) report(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid id: must be a UUID")
		return
	}
	report, err := h.svc.Report(r.Context(), id)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, reportResponse{Data: report})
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
