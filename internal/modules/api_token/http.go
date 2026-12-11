package api_token

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// MountRoutes registers the authenticated API-token management routes under
// /me/tokens. The router is expected to be the protected /api/v1 subgroup.
func MountRoutes(r chi.Router, svc *Service) {
	h := &handlers{svc: svc}
	r.Route("/me/tokens", func(r chi.Router) {
		r.Post("/", h.create)
		r.Get("/", h.list)
		r.Delete("/{id}", h.revoke)
	})
}

type handlers struct {
	svc *Service
}

type createRequest struct {
	Name      string   `json:"name"`
	Scopes    []string `json:"scopes,omitempty"`
	ExpiresIn *int64   `json:"expires_in,omitempty"` // seconds from now
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	p := httpserver.PrincipalFromContext(r.Context())
	uid, ok := requireUser(w, r, p)
	if !ok {
		return
	}
	var req createRequest
	if err := decodeJSON(r, &req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, err.Error())
		return
	}
	in := CreateInput{UserID: uid, Name: req.Name, Scopes: toScopeValues(req.Scopes)}
	if req.ExpiresIn != nil && *req.ExpiresIn > 0 {
		t := time.Now().Add(time.Duration(*req.ExpiresIn) * time.Second)
		in.ExpiresAt = &t
	}
	res, err := h.svc.Issue(r.Context(), in)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	p := httpserver.PrincipalFromContext(r.Context())
	uid, ok := requireUser(w, r, p)
	if !ok {
		return
	}
	tokens, err := h.svc.List(r.Context(), uid)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listResponse{Data: tokens})
}

func (h *handlers) revoke(w http.ResponseWriter, r *http.Request) {
	p := httpserver.PrincipalFromContext(r.Context())
	uid, ok := requireUser(w, r, p)
	if !ok {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid token id: must be a UUID")
		return
	}
	if err := h.svc.Revoke(r.Context(), id, uid); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type listResponse struct {
	Data []*APIToken `json:"data"`
}

func requireUser(w http.ResponseWriter, r *http.Request, p httpserver.Principal) (uuid.UUID, bool) {
	if p.UserID == "" {
		httpserver.WriteError(w, r, http.StatusUnauthorized, httpserver.CodeUnauthorized, "not authenticated")
		return uuid.Nil, false
	}
	uid, err := uuid.Parse(p.UserID)
	if err != nil {
		httpserver.WriteError(w, r, http.StatusUnauthorized, httpserver.CodeUnauthorized, "invalid principal")
		return uuid.Nil, false
	}
	return uid, true
}

func toScopeValues(ss []string) []Scope {
	out := make([]Scope, 0, len(ss))
	for _, s := range ss {
		out = append(out, Scope(strings.TrimSpace(s)))
	}
	return out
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
