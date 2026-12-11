package generative

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// MountRoutes registers the prompt-versioning routes under a capability.
// Registered directly (not under a shared r.Route block) per §6.3 so the
// /capabilities prefix coexists with ai_capability and capability_binding.
func MountRoutes(r chi.Router, svc *Service) {
	h := &handlers{svc: svc}
	r.Post("/capabilities/{id}/prompts", h.addVersion)
	r.Get("/capabilities/{id}/prompts", h.list)
	r.Get("/capabilities/{id}/prompts/{version}", h.get)
	r.Post("/capabilities/{id}/prompts/{version}/activate", h.activate)
	r.Post("/capabilities/{id}/prompts/deactivate", h.deactivate)
	r.Get("/capabilities/{id}/prompt-diff", h.diff)
	r.Post("/capabilities/{id}/prompts/{version}/preview", h.preview)
}

type handlers struct {
	svc *Service
}

type pageMeta struct {
	Number     int `json:"number"`
	Size       int `json:"size"`
	TotalPages int `json:"total_pages"`
	TotalItems int `json:"total_items"`
}

type promptResponse struct {
	Data *PromptVersion `json:"data"`
}

type promptListResponse struct {
	Data []*PromptVersion `json:"data"`
	Page pageMeta         `json:"page"`
}

type diffResponse struct {
	Data *PromptDiff `json:"data"`
}

// addVersionRequest is the create-version body.
type addVersionRequest struct {
	Template         string           `json:"template"`
	SystemPrompt     string           `json:"system_prompt,omitempty"`
	GenerationConfig GenerationConfig `json:"generation_config"`
	Activate         bool             `json:"activate,omitempty"`
}

func (h *handlers) addVersion(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r)
	if !ok {
		return
	}
	var req addVersionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	pv, err := h.svc.AddVersion(r.Context(), CreateInput{
		CapabilityID:     capID,
		Template:         req.Template,
		SystemPrompt:     req.SystemPrompt,
		GenerationConfig: req.GenerationConfig,
		Activate:         req.Activate,
		CreatedBy:        principalID(r),
	})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, promptResponse{Data: pv})
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r)
	if !ok {
		return
	}
	p := ListParams{CapabilityID: capID}
	p.Page, _ = strconv.Atoi(r.URL.Query().Get("page"))
	p.PageSize, _ = strconv.Atoi(r.URL.Query().Get("page_size"))
	vs, total, err := h.svc.ListVersions(r.Context(), p)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	p.Normalize()
	writeJSON(w, http.StatusOK, promptListResponse{
		Data: vs,
		Page: pageMeta{Number: p.Page, Size: p.PageSize, TotalItems: total, TotalPages: totalPages(total, p.PageSize)},
	})
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r)
	if !ok {
		return
	}
	version, ok := parseVersion(w, r)
	if !ok {
		return
	}
	pv, err := h.svc.GetVersion(r.Context(), capID, version)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, promptResponse{Data: pv})
}

func (h *handlers) activate(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r)
	if !ok {
		return
	}
	version, ok := parseVersion(w, r)
	if !ok {
		return
	}
	pv, err := h.svc.Activate(r.Context(), capID, version)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, promptResponse{Data: pv})
}

func (h *handlers) deactivate(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r)
	if !ok {
		return
	}
	if err := h.svc.Deactivate(r.Context(), capID); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handlers) diff(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r)
	if !ok {
		return
	}
	from, err1 := strconv.Atoi(r.URL.Query().Get("from"))
	to, err2 := strconv.Atoi(r.URL.Query().Get("to"))
	if err1 != nil || err2 != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"from and to query parameters (version numbers) are required")
		return
	}
	d, err := h.svc.Diff(r.Context(), capID, from, to)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, diffResponse{Data: d})
}

type previewRequest struct {
	Inputs map[string]any `json:"inputs"`
}

type previewResponse struct {
	Data *PreviewResult `json:"data"`
}

// preview tests a prompt version against sample inputs (P-146 playground). It is
// a draft call: the pinned model is invoked but nothing is logged to prediction
// history and no serving budget is charged.
func (h *handlers) preview(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r)
	if !ok {
		return
	}
	version, ok := parseVersion(w, r)
	if !ok {
		return
	}
	var req previewRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	res, err := h.svc.Preview(r.Context(), capID, version, req.Inputs)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, previewResponse{Data: res})
}

func parseID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid capability id: must be a UUID")
		return uuid.UUID{}, false
	}
	return id, true
}

func parseVersion(w http.ResponseWriter, r *http.Request) (int, bool) {
	v, err := strconv.Atoi(chi.URLParam(r, "version"))
	if err != nil || v < 1 {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid version: must be a positive integer")
		return 0, false
	}
	return v, true
}

func principalID(r *http.Request) *uuid.UUID {
	p := httpserver.PrincipalFromContext(r.Context())
	id, err := uuid.Parse(p.UserID)
	if err != nil {
		return nil
	}
	return &id
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func totalPages(total, pageSize int) int {
	if pageSize <= 0 || total <= 0 {
		return 0
	}
	return (total + pageSize - 1) / pageSize
}
