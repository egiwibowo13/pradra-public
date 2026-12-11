package user

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// providerFlags is the discovery payload the FE uses to decide whether to show
// the social-login buttons (D6).
type providerFlags struct {
	Google providerFlag `json:"google"`
}

type providerFlag struct {
	Enabled bool `json:"enabled"`
}

type authProvidersResponse struct {
	Data providerFlags `json:"data"`
}

func (h *handlers) authProviders(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, authProvidersResponse{
		Data: providerFlags{Google: providerFlag{Enabled: h.svc.GoogleEnabled()}},
	})
}

func (h *handlers) googleStart(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.StartGoogle(r.Context())
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

type googleCallbackRequest struct {
	Code  string `json:"code"`
	State string `json:"state"`
}

func (h *handlers) googleCallback(w http.ResponseWriter, r *http.Request) {
	var req googleCallbackRequest
	if err := decodeJSON(r, &req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, err.Error())
		return
	}
	pair, err := h.svc.CompleteGoogle(r.Context(), req.Code, req.State)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pair)
}

type linkedIdentitiesResponse struct {
	Data []*Identity `json:"data"`
}

func (h *handlers) listIdentities(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.principalUserID(w, r)
	if !ok {
		return
	}
	items, err := h.svc.ListIdentities(r.Context(), uid)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, linkedIdentitiesResponse{Data: items})
}

func (h *handlers) unlinkIdentity(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.principalUserID(w, r)
	if !ok {
		return
	}
	provider := IdentityProvider(chi.URLParam(r, "provider"))
	if provider != ProviderGoogle {
		httpserver.WriteError(w, r, http.StatusNotFound, httpserver.CodeNotFound, "unknown provider")
		return
	}
	if err := h.svc.UnlinkIdentity(r.Context(), uid, provider); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
