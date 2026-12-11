package audit

import (
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// Middleware records an audit event for every mutating request (POST/PUT/PATCH/
// DELETE) after the handler runs. It reads the authenticated principal from the
// context (set by the Auth middleware) and derives the action and resource from
// the request method and path. Recording is async and non-blocking.
//
// A nil emitter disables recording (used by tests).
func Middleware(emitter Emitter) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if emitter == nil || skipMethod(r.Method) {
				next.ServeHTTP(w, r)
				return
			}
			sw := &statusCapture{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(sw, r)
			emitter.Record(r.Context(), buildEvent(r, sw.status))
		})
	}
}

func skipMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodOptions || m == http.MethodHead
}

// buildEvent derives an audit Event from the request and response status.
func buildEvent(r *http.Request, status int) Event {
	p := httpserver.PrincipalFromContext(r.Context())
	e := Event{
		Details:   map[string]any{"method": r.Method, "path": r.URL.Path, "status": status},
		IP:        clientIP(r),
		RequestID: httpserver.RequestIDFromContext(r.Context()),
	}
	if p.UserID != "" {
		if uid, err := uuid.Parse(p.UserID); err == nil {
			e.ActorID = &uid
		}
		e.ActorType = ActorUser
	} else {
		e.ActorType = ActorAnonymous
	}
	e.Action, e.ResourceType = deriveActionResource(r)
	if id := resourceIDFromPath(r); id != nil {
		e.ResourceID = id
	}
	return e
}

// deriveActionResource maps the request to an action:resource pair.
//   - /api/v1/auth/{op}        → action=auth.{op},          resource=auth
//   - /api/v1/me/tokens        → action=token.issue/revoke, resource=token
//   - /api/v1/users/{id}/roles → action=user.assign_role,   resource=user_role
//   - other /api/v1/{resource} → action=method verb,        resource={segment}
func deriveActionResource(r *http.Request) (action, resource string) {
	path := strings.Trim(r.URL.Path, "/")
	segments := strings.Split(path, "/") // e.g. ["api","v1","organizations","{id}"]
	// Find the segment after "v1".
	idx := -1
	for i, s := range segments {
		if s == "v1" {
			idx = i
			break
		}
	}
	if idx < 0 || idx+1 >= len(segments) {
		return methodVerb(r.Method), "unknown"
	}
	top := segments[idx+1]
	switch top {
	case "auth":
		op := "request"
		if idx+2 < len(segments) {
			op = segments[idx+2]
		}
		return "auth." + op, "auth"
	case "me":
		if idx+2 < len(segments) && segments[idx+2] == "tokens" {
			if r.Method == http.MethodDelete {
				return "token.revoke", "token"
			}
			return "token.issue", "token"
		}
		return methodVerb(r.Method), "user"
	case "users":
		if idx+3 < len(segments) {
			switch segments[idx+3] {
			case "roles":
				return "user.assign_role", "user_role"
			case "suspend", "deactivate", "reactivate":
				return "user." + segments[idx+3], "user"
			}
		}
		return methodVerb(r.Method), "user"
	default:
		return methodVerb(r.Method), top
	}
}

func methodVerb(m string) string {
	switch m {
	case http.MethodPost:
		return "create"
	case http.MethodPatch, http.MethodPut:
		return "update"
	case http.MethodDelete:
		return "delete"
	default:
		return strings.ToLower(m)
	}
}

// resourceIDFromPath extracts the {id} UUID from the path if present.
func resourceIDFromPath(r *http.Request) *uuid.UUID {
	path := strings.Trim(r.URL.Path, "/")
	segments := strings.Split(path, "/")
	for _, seg := range segments {
		if id, err := uuid.Parse(seg); err == nil {
			return &id
		}
	}
	return nil
}

func clientIP(r *http.Request) string {
	if h := r.Header.Get("X-Forwarded-For"); h != "" {
		if i := strings.IndexByte(h, ','); i > 0 {
			return strings.TrimSpace(h[:i])
		}
		return strings.TrimSpace(h)
	}
	return r.RemoteAddr
}

// statusCapture wraps ResponseWriter to capture the status code.
type statusCapture struct {
	http.ResponseWriter
	status int
}

func (s *statusCapture) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}
