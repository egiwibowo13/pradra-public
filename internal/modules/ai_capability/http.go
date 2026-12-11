package ai_capability

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// MountRoutes registers the AI capability HTTP routes on the given chi router.
// The router is expected to be the /api/v1 group. Routes are registered directly
// (not via r.Route) so capability_binding can safely add /capabilities/{id}/bindings.
func MountRoutes(r chi.Router, svc *Service) {
	h := &handlers{svc: svc}
	r.Post("/ai-solutions/{solution_id}/capabilities", h.create)
	r.Get("/ai-solutions/{solution_id}/capabilities", h.list)
	r.Get("/capabilities/{id}", h.get)
	r.Patch("/capabilities/{id}", h.update)
	r.Post("/capabilities/{id}/transition", h.transition)
	r.Delete("/capabilities/{id}", h.delete)
	// AI Studio (P-147): flat, workspace-scoped generative-capability surface.
	r.Post("/workspaces/{workspace_id}/generative-capabilities", h.createGenerative)
	r.Get("/workspaces/{workspace_id}/generative-capabilities", h.listGenerative)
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
	Data []*Capability `json:"data"`
	Page Page          `json:"page"`
}

type singleResponse struct {
	Data *Capability `json:"data"`
}

type createRequest struct {
	Name         string         `json:"name"`
	Description  string         `json:"description,omitempty"`
	Type         string         `json:"type"`
	InputSchema  map[string]any `json:"input_schema,omitempty"`
	OutputSchema map[string]any `json:"output_schema,omitempty"`
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	solutionID, ok := parseParam(w, r, "solution_id")
	if !ok {
		return
	}
	var req createRequest
	if err := decodeJSON(r, &req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, err.Error())
		return
	}
	c, err := h.svc.Create(r.Context(), CreateInput{
		SolutionID:   solutionID,
		Name:         req.Name,
		Description:  req.Description,
		Type:         Type(req.Type),
		InputSchema:  req.InputSchema,
		OutputSchema: req.OutputSchema,
	})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, singleResponse{Data: c})
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	solutionID, ok := parseParam(w, r, "solution_id")
	if !ok {
		return
	}
	q := r.URL.Query()
	p := ListParams{
		SolutionID: solutionID,
		Page:       atoiOrDefault(q.Get("page"), 1),
		PageSize:   atoiOrDefault(q.Get("page_size"), 50),
	}
	caps, total, err := h.svc.List(r.Context(), p)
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
		Data: caps,
		Page: Page{Number: p.Page, Size: p.PageSize, TotalPages: pages, TotalItems: total},
	})
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	id, ok := parseParam(w, r, "id")
	if !ok {
		return
	}
	// The detail endpoint shows the DERIVED lifecycle stage (P-198), not the
	// stored field.
	c, err := h.svc.GetWithStage(r.Context(), id)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, singleResponse{Data: c})
}

type updateRequest struct {
	Name               *string             `json:"name,omitempty"`
	Description        *string             `json:"description,omitempty"`
	InputSchema        *map[string]any     `json:"input_schema,omitempty"`
	OutputSchema       *map[string]any     `json:"output_schema,omitempty"`
	AcceptanceCriteria *AcceptanceCriteria `json:"acceptance_criteria,omitempty"`
}

func (h *handlers) update(w http.ResponseWriter, r *http.Request) {
	id, ok := parseParam(w, r, "id")
	if !ok {
		return
	}
	var req updateRequest
	if err := decodeJSON(r, &req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, err.Error())
		return
	}
	c, err := h.svc.Update(r.Context(), id, UpdateInput{
		Name:               req.Name,
		Description:        req.Description,
		InputSchema:        req.InputSchema,
		OutputSchema:       req.OutputSchema,
		AcceptanceCriteria: req.AcceptanceCriteria,
	})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, singleResponse{Data: c})
}

type transitionRequest struct {
	Status string `json:"status"`
}

// transition advances the capability lifecycle one step, or retires it (P-198).
func (h *handlers) transition(w http.ResponseWriter, r *http.Request) {
	id, ok := parseParam(w, r, "id")
	if !ok {
		return
	}
	var req transitionRequest
	if err := decodeJSON(r, &req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, err.Error())
		return
	}
	c, err := h.svc.Transition(r.Context(), id, Status(req.Status))
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, singleResponse{Data: c})
}

func (h *handlers) delete(w http.ResponseWriter, r *http.Request) {
	id, ok := parseParam(w, r, "id")
	if !ok {
		return
	}
	if err := h.svc.Delete(r.Context(), id); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type createGenerativeRequest struct {
	Name         string   `json:"name"`
	Type         string   `json:"type"`
	Description  string   `json:"description,omitempty"`
	InputFields  []string `json:"input_fields,omitempty"`
	OutputFields []string `json:"output_fields,omitempty"`
	// SolutionID is the optional advanced override (attach to a specific
	// solution instead of the AI Studio system solution).
	SolutionID string `json:"solution_id,omitempty"`
}

func (h *handlers) createGenerative(w http.ResponseWriter, r *http.Request) {
	workspaceID, ok := parseParam(w, r, "workspace_id")
	if !ok {
		return
	}
	var req createGenerativeRequest
	if err := decodeJSON(r, &req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, err.Error())
		return
	}
	in := CreateGenerativeInput{
		WorkspaceID:  workspaceID,
		Name:         req.Name,
		Type:         Type(req.Type),
		Description:  req.Description,
		InputFields:  req.InputFields,
		OutputFields: req.OutputFields,
	}
	if req.SolutionID != "" {
		sid, err := uuid.Parse(req.SolutionID)
		if err != nil {
			httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid solution_id: must be a UUID")
			return
		}
		in.SolutionID = &sid
	}
	c, err := h.svc.CreateGenerative(r.Context(), in)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, singleResponse{Data: c})
}

func (h *handlers) listGenerative(w http.ResponseWriter, r *http.Request) {
	workspaceID, ok := parseParam(w, r, "workspace_id")
	if !ok {
		return
	}
	q := r.URL.Query()
	page := atoiOrDefault(q.Get("page"), 1)
	pageSize := atoiOrDefault(q.Get("page_size"), 50)
	caps, total, err := h.svc.ListGenerativeByWorkspace(r.Context(), workspaceID, page, pageSize)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 50
	}
	pages := 0
	if total > 0 {
		pages = (total + pageSize - 1) / pageSize
	}
	writeJSON(w, http.StatusOK, listResponse{
		Data: caps,
		Page: Page{Number: page, Size: pageSize, TotalPages: pages, TotalItems: total},
	})
}

func parseParam(w http.ResponseWriter, r *http.Request, param string) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, param))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid "+param+": must be a UUID")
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
