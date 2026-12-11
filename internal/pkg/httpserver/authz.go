package httpserver

import (
	"context"
	"net/http"

	"github.com/google/uuid"
)

// Authorizer is the authorization interface used by RequirePermission. It is
// implemented by the rbac service (P-014) and kept here so domain modules can
// enforce permissions without importing rbac directly.
type Authorizer interface {
	// Check reports whether userID may perform action on resource within the
	// given scope ids (the implicit platform scope is always considered).
	Check(ctx context.Context, userID uuid.UUID, action, resource string, scopeIDs []uuid.UUID) (bool, error)
}

// ScopeResolver returns the resource scope ids applicable to a request (e.g.
// the organization id and/or workspace id the request targets). Returning an
// empty slice means only the platform scope is considered. Resolvers that need
// to load a resource should treat lookup errors as "no scope" (fail secure) so
// the handler can still produce a 404 for genuinely missing resources.
type ScopeResolver func(r *http.Request) []uuid.UUID

// RequirePermission returns a middleware that denies (403) requests whose
// principal lacks the given permission. The principal must already be set in
// the context by the Auth middleware. A nil authorizer disables enforcement
// (used by tests that bypass RBAC).
func RequirePermission(authz Authorizer, action, resource string, resolve ScopeResolver) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if authz == nil {
				next.ServeHTTP(w, r)
				return
			}
			p := PrincipalFromContext(r.Context())
			if p.UserID == "" {
				WriteError(w, r, http.StatusUnauthorized, CodeUnauthorized, "not authenticated")
				return
			}
			userID, err := uuid.Parse(p.UserID)
			if err != nil {
				WriteError(w, r, http.StatusUnauthorized, CodeUnauthorized, "invalid principal")
				return
			}
			var scopeIDs []uuid.UUID
			if resolve != nil {
				scopeIDs = resolve(r)
			}
			ok, err := authz.Check(r.Context(), userID, action, resource, scopeIDs)
			if err != nil {
				WriteError(w, r, http.StatusInternalServerError, CodeInternal, "authorization check failed")
				return
			}
			if !ok {
				WriteError(w, r, http.StatusForbidden, CodeForbidden,
					"permission denied: "+action+":"+resource)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
