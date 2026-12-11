package capability_binding

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// MountRoutes registers the capability binding HTTP routes on the given chi
// router. The router is expected to be the /api/v1 group. Routes are registered
// directly (not via r.Route) so they coexist with ai_capability's /capabilities/{id}.
func MountRoutes(r chi.Router, svc *Service) {
	h := &handlers{svc: svc}
	r.Post("/capabilities/{id}/bindings", h.setActive)
	r.Get("/capabilities/{id}/bindings", h.history)
	r.Get("/capabilities/{id}/bindings/active", h.getActive)
}

type handlers struct {
	svc *Service
}

type singleResponse struct {
	Data *Binding `json:"data"`
}

type listResponse struct {
	Data []*Binding `json:"data"`
}

type setActiveRequest struct {
	ModelVersionID string `json:"model_version_id"`
	Note           string `json:"note,omitempty"`
}

func (h *handlers) setActive(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r)
	if !ok {
		return
	}
	var req setActiveRequest
	if err := decodeJSON(r, &req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, err.Error())
		return
	}
	mvID, err := uuid.Parse(req.ModelVersionID)
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid model_version_id: must be a UUID")
		return
	}
	b, err := h.svc.SetActive(r.Context(), SetActiveInput{
		CapabilityID:   capID,
		ModelVersionID: mvID,
		Note:           req.Note,
	})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, singleResponse{Data: b})
}

func (h *handlers) getActive(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r)
	if !ok {
		return
	}
	b, err := h.svc.GetActive(r.Context(), capID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, singleResponse{Data: b})
}

func (h *handlers) history(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r)
	if !ok {
		return
	}
	bs, err := h.svc.ListHistory(r.Context(), capID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listResponse{Data: bs})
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
