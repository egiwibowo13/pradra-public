package monitoring

import (
	stderrors "errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// MountDriftRoutes registers the drift detection routes. Registered directly
// rather than under a shared r.Route("/deployments") block: chi panics when two
// modules mount the same prefix, and deployment/prediction/monitoring all
// hang routes off /deployments (§6.3).
func MountDriftRoutes(r chi.Router, svc *DriftService) {
	h := &driftHandlers{svc: svc}
	r.Post("/deployments/{id}/drift-runs", h.run)
	r.Get("/deployments/{id}/drift-runs", h.listRuns)
	r.Get("/deployments/{id}/drift", h.latestRun)
}

type driftHandlers struct {
	svc *DriftService
}

type driftRunResponse struct {
	Data *DriftRun `json:"data"`
}

type driftRunListResponse struct {
	Data []*DriftRun `json:"data"`
	Page pageMeta    `json:"page"`
}

// pageMeta mirrors the deployment module's Page envelope so drift run lists
// paginate like every other list in the API (docs/22).
type pageMeta struct {
	Number     int `json:"number"`
	Size       int `json:"size"`
	TotalPages int `json:"total_pages"`
	TotalItems int `json:"total_items"`
}

// run triggers a drift evaluation synchronously. It is bounded work — one
// baseline read (cached after the first) plus one history window — so it
// answers with the run rather than a 202 + job id.
func (h *driftHandlers) run(w http.ResponseWriter, r *http.Request) {
	id, ok := parseDeploymentUUID(w, r)
	if !ok {
		return
	}
	run, err := h.svc.Run(r.Context(), id)
	if err != nil {
		writeDriftError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, driftRunResponse{Data: run})
}

func (h *driftHandlers) listRuns(w http.ResponseWriter, r *http.Request) {
	id, ok := parseDeploymentUUID(w, r)
	if !ok {
		return
	}
	p := DriftRunListParams{DeploymentID: id}
	p.Page, _ = strconv.Atoi(r.URL.Query().Get("page"))
	p.PageSize, _ = strconv.Atoi(r.URL.Query().Get("page_size"))
	p.Normalize()

	runs, total, err := h.svc.ListRuns(r.Context(), p)
	if err != nil {
		writeDriftError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, driftRunListResponse{
		Data: runs,
		Page: pageMeta{
			Number: p.Page, Size: p.PageSize, TotalItems: total,
			TotalPages: totalPages(total, p.PageSize),
		},
	})
}

func (h *driftHandlers) latestRun(w http.ResponseWriter, r *http.Request) {
	id, ok := parseDeploymentUUID(w, r)
	if !ok {
		return
	}
	run, err := h.svc.LatestRun(r.Context(), id)
	if err != nil {
		writeDriftError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, driftRunResponse{Data: run})
}

func parseDeploymentUUID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid id: must be a UUID")
		return uuid.UUID{}, false
	}
	return id, true
}

func writeDriftError(w http.ResponseWriter, r *http.Request, err error) {
	if stderrors.Is(err, ErrDriftUnavailable) {
		httpserver.WriteError(w, r, http.StatusServiceUnavailable, httpserver.CodeMonitoringUnavailable,
			"drift detection is not configured")
		return
	}
	httpserver.WriteDomainError(w, r, err)
}

func totalPages(total, pageSize int) int {
	if pageSize <= 0 || total <= 0 {
		return 0
	}
	return (total + pageSize - 1) / pageSize
}
