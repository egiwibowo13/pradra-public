package user

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/organization"
	"github.com/aiforge/aiforge/internal/modules/workspace"
	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// MountPublicRoutes registers the unauthenticated auth routes (register, login,
// refresh, logout, forgot-password, reset-password). The router is expected
// to be the /api/v1 group.
func MountPublicRoutes(r chi.Router, svc *Service) {
	h := &handlers{svc: svc}
	r.Route("/auth", func(r chi.Router) {
		r.Post("/register", h.register)
		r.Post("/login", h.login)
		r.Post("/refresh", h.refresh)
		r.Post("/logout", h.logout)
		// forgot-password gets its own, stricter per-IP limit on top of the
		// server-wide one (server.go): it triggers an email send per hit, so a
		// tighter budget curbs email-bombing/enumeration probing without
		// touching every other auth route.
		r.With(httpserver.RateLimit(0.2, 5)).Post("/forgot-password", h.forgotPassword)
		r.Post("/reset-password", h.resetPassword)

		// Email verification (P-019). verify-email consumes the emailed token.
		// resend-verification triggers an email send per hit, so it gets the
		// same stricter per-IP budget as forgot-password (curbs email-bombing
		// and enumeration probing).
		r.Post("/verify-email", h.verifyEmail)
		r.With(httpserver.RateLimit(0.2, 5)).Post("/resend-verification", h.resendVerification)

		// Social login (P-016). providers is a cheap discovery endpoint the FE
		// polls to decide whether to render the Google button. start/callback
		// are rate-limited per IP: callback drives a Google token exchange, so a
		// tighter budget curbs abuse (pattern: forgot-password above).
		r.Get("/providers", h.authProviders)
		r.With(httpserver.RateLimit(1, 10)).Post("/google/start", h.googleStart)
		r.With(httpserver.RateLimit(1, 10)).Post("/google/callback", h.googleCallback)
	})
}

// MountProtectedRoutes registers the authenticated user routes. The router is
// expected to be the protected /api/v1 subgroup (auth middleware already run).
func MountProtectedRoutes(r chi.Router, svc *Service) {
	h := &handlers{svc: svc}
	r.Get("/me", h.me)
	r.Get("/me/onboarding", h.getOnboarding)
	r.Put("/me/onboarding", h.updateOnboarding)
	r.Post("/me/onboarding/template", h.chooseTemplate)
	// Linked social identities (P-016).
	r.Get("/auth/identities", h.listIdentities)
	r.Delete("/auth/identities/{provider}", h.unlinkIdentity)
}

// MountAdminRoutes registers the platform super-admin user-management routes
// (P-193). Listing is gated on read:user and lifecycle on manage:user, both at
// PLATFORM scope (nil resolver) — an org_admin whose read:user is org-scoped
// must not reach the cross-org listing. authz may be nil in tests.
func MountAdminRoutes(r chi.Router, svc *Service, authz httpserver.Authorizer) {
	h := &handlers{svc: svc}
	r.With(httpserver.RequirePermission(authz, "read", "user", nil)).Get("/users", h.list)
	r.With(httpserver.RequirePermission(authz, "manage", "user", nil)).Post("/users/{userID}/suspend", h.suspend)
	r.With(httpserver.RequirePermission(authz, "manage", "user", nil)).Post("/users/{userID}/deactivate", h.deactivate)
	r.With(httpserver.RequirePermission(authz, "manage", "user", nil)).Post("/users/{userID}/reactivate", h.reactivate)
}

type handlers struct {
	svc *Service
}

type registerRequest struct {
	Email            string `json:"email"`
	Password         string `json:"password"`
	DisplayName      string `json:"display_name"`
	OrganizationName string `json:"organization_name"`
	OrganizationSlug string `json:"organization_slug"`
}

func (h *handlers) register(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if err := decodeJSON(r, &req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, err.Error())
		return
	}
	res, err := h.svc.Register(r.Context(), RegisterInput{
		Email:            req.Email,
		Password:         req.Password,
		DisplayName:      req.DisplayName,
		OrganizationName: req.OrganizationName,
		OrganizationSlug: req.OrganizationSlug,
	})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, registerResponse{
		Data: res.User, Organization: res.Organization, Workspace: res.Workspace,
	})
}

// registerResponse extends the plain user envelope with the organization and
// default workspace created for the user (P-109), so the frontend can select
// context without an extra round trip.
type registerResponse struct {
	Data         *User                      `json:"data"`
	Organization *organization.Organization `json:"organization"`
	Workspace    *workspace.Workspace       `json:"workspace"`
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (h *handlers) login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := decodeJSON(r, &req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, err.Error())
		return
	}
	pair, err := h.svc.Login(r.Context(), LoginInput{Email: req.Email, Password: req.Password})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pair)
}

type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

func (h *handlers) refresh(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if err := decodeJSON(r, &req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, err.Error())
		return
	}
	pair, err := h.svc.Refresh(r.Context(), req.RefreshToken)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pair)
}

func (h *handlers) logout(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if err := decodeJSON(r, &req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, err.Error())
		return
	}
	if err := h.svc.Logout(r.Context(), req.RefreshToken); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type forgotPasswordRequest struct {
	Email string `json:"email"`
}

// forgotPasswordResponse is intentionally the same shape and status for every
// outcome (unknown email, inactive account, or a real send) — no user
// enumeration (docs/25).
type forgotPasswordResponse struct {
	Message string `json:"message"`
}

func (h *handlers) forgotPassword(w http.ResponseWriter, r *http.Request) {
	var req forgotPasswordRequest
	if err := decodeJSON(r, &req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, err.Error())
		return
	}
	if err := h.svc.ForgotPassword(r.Context(), req.Email); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, forgotPasswordResponse{
		Message: "If an account exists for that email, a reset link has been sent.",
	})
}

type resetPasswordRequest struct {
	Token       string `json:"token"`
	NewPassword string `json:"new_password"`
}

func (h *handlers) resetPassword(w http.ResponseWriter, r *http.Request) {
	var req resetPasswordRequest
	if err := decodeJSON(r, &req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, err.Error())
		return
	}
	if err := h.svc.ResetPassword(r.Context(), req.Token, req.NewPassword); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type verifyEmailRequest struct {
	Token string `json:"token"`
}

func (h *handlers) verifyEmail(w http.ResponseWriter, r *http.Request) {
	var req verifyEmailRequest
	if err := decodeJSON(r, &req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, err.Error())
		return
	}
	if err := h.svc.VerifyEmail(r.Context(), req.Token); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type resendVerificationRequest struct {
	Email string `json:"email"`
}

// resendVerificationResponse is intentionally the same shape and status for
// every outcome (unknown email, already verified, or a real send) — no user
// enumeration (docs/25), mirroring forgot-password.
type resendVerificationResponse struct {
	Message string `json:"message"`
}

func (h *handlers) resendVerification(w http.ResponseWriter, r *http.Request) {
	var req resendVerificationRequest
	if err := decodeJSON(r, &req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, err.Error())
		return
	}
	if err := h.svc.ResendVerification(r.Context(), req.Email); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, resendVerificationResponse{
		Message: "If an unverified account exists for that email, a verification link has been sent.",
	})
}

func (h *handlers) me(w http.ResponseWriter, r *http.Request) {
	p := httpserver.PrincipalFromContext(r.Context())
	if p.UserID == "" {
		httpserver.WriteError(w, r, http.StatusUnauthorized, httpserver.CodeUnauthorized, "not authenticated")
		return
	}
	uid, err := uuid.Parse(p.UserID)
	if err != nil {
		httpserver.WriteError(w, r, http.StatusUnauthorized, httpserver.CodeUnauthorized, "invalid principal")
		return
	}
	u, err := h.svc.Me(r.Context(), uid)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, singleResponse{Data: u})
}

// principalUserID extracts and parses the authenticated user id, writing a 401
// and returning ok=false when the request is not properly authenticated.
func (h *handlers) principalUserID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	p := httpserver.PrincipalFromContext(r.Context())
	if p.UserID == "" {
		httpserver.WriteError(w, r, http.StatusUnauthorized, httpserver.CodeUnauthorized, "not authenticated")
		return uuid.UUID{}, false
	}
	uid, err := uuid.Parse(p.UserID)
	if err != nil {
		httpserver.WriteError(w, r, http.StatusUnauthorized, httpserver.CodeUnauthorized, "invalid principal")
		return uuid.UUID{}, false
	}
	return uid, true
}

type onboardingResponse struct {
	Data map[string]any `json:"data"`
}

func (h *handlers) getOnboarding(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.principalUserID(w, r)
	if !ok {
		return
	}
	state, err := h.svc.GetOnboarding(r.Context(), uid)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, onboardingResponse{Data: state})
}

func (h *handlers) updateOnboarding(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.principalUserID(w, r)
	if !ok {
		return
	}
	var patch map[string]any
	if err := decodeJSON(r, &patch); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, err.Error())
		return
	}
	state, err := h.svc.UpdateOnboarding(r.Context(), uid, patch)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, onboardingResponse{Data: state})
}

type chooseTemplateRequest struct {
	WorkspaceID string `json:"workspace_id"`
	Template    string `json:"template"`
}

// chooseTemplate seeds the sample template the user picked into the given
// workspace and returns the merged onboarding state (P-018 rework). Runs
// synchronously behind the picker's progress dialog.
func (h *handlers) chooseTemplate(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.principalUserID(w, r)
	if !ok {
		return
	}
	var req chooseTemplateRequest
	if err := decodeJSON(r, &req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, err.Error())
		return
	}
	wsID, err := uuid.Parse(req.WorkspaceID)
	if err != nil {
		httpserver.WriteError(w, r, http.StatusUnprocessableEntity, httpserver.CodeValidation, "invalid or missing workspace_id")
		return
	}
	state, err := h.svc.ChooseTemplate(r.Context(), uid, wsID, req.Template)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, onboardingResponse{Data: state})
}

type singleResponse struct {
	Data *User `json:"data"`
}

// Page is the pagination envelope returned by list endpoints (docs/22).
type Page struct {
	Number     int `json:"number"`
	Size       int `json:"size"`
	TotalPages int `json:"total_pages"`
	TotalItems int `json:"total_items"`
}

type listUsersResponse struct {
	Data []*User `json:"data"`
	Page Page    `json:"page"`
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	p := ListParams{
		Page:     atoiOrDefault(q.Get("page"), 1),
		PageSize: atoiOrDefault(q.Get("page_size"), 20),
		Status:   Status(q.Get("status")),
		Type:     Type(q.Get("type")),
		Query:    q.Get("q"),
	}
	if raw := q.Get("org_id"); raw != "" {
		oid, err := uuid.Parse(raw)
		if err != nil {
			httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
				"invalid org_id: must be a UUID")
			return
		}
		p.OrgID = &oid
	}
	users, total, err := h.svc.List(r.Context(), p)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	p.Normalize()
	pages := 0
	if total > 0 {
		pages = (total + p.PageSize - 1) / p.PageSize
	}
	writeJSON(w, http.StatusOK, listUsersResponse{
		Data: users,
		Page: Page{Number: p.Page, Size: p.PageSize, TotalPages: pages, TotalItems: total},
	})
}

func (h *handlers) suspend(w http.ResponseWriter, r *http.Request) {
	h.lifecycle(w, r, h.svc.Suspend)
}

func (h *handlers) deactivate(w http.ResponseWriter, r *http.Request) {
	h.lifecycle(w, r, h.svc.Deactivate)
}

func (h *handlers) reactivate(w http.ResponseWriter, r *http.Request) {
	h.lifecycle(w, r, h.svc.Reactivate)
}

func (h *handlers) lifecycle(w http.ResponseWriter, r *http.Request, fn func(context.Context, uuid.UUID) (*User, error)) {
	id, err := uuid.Parse(chi.URLParam(r, "userID"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid user id: must be a UUID")
		return
	}
	u, err := fn(r.Context(), id)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, singleResponse{Data: u})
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
