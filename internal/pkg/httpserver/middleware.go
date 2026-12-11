package httpserver

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// newRequestID returns a prefixed random id like "req_<16 hex chars>".
func newRequestID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "req_" + hex.EncodeToString(b[:])
}

// RequestID assigns a request id, stores it in the request context, echoes it
// in the X-Request-Id response header, and honours an inbound X-Request-Id.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-Id")
		if id == "" {
			id = newRequestID()
		}
		w.Header().Set("X-Request-Id", id)
		ctx := WithRequestID(r.Context(), id)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// Recover catches panics, logs them, and returns an INTERNAL error envelope so
// a single handler panic never crashes the process or leaks a stack trace.
func Recover(log *slog.Logger) func(http.Handler) http.Handler {
	if log == nil {
		log = slog.Default()
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					log.Error("panic recovered",
						"request_id", RequestIDFromContext(r.Context()),
						"panic", fmt.Sprint(rec))
					WriteError(w, r, http.StatusInternalServerError, CodeInternal, "internal server error")
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// statusWriter wraps http.ResponseWriter to capture the status code for logging.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// Logger logs each request as a structured JSON record.
func Logger(log *slog.Logger) func(http.Handler) http.Handler {
	if log == nil {
		log = slog.Default()
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(sw, r)
			log.Info("http request",
				"request_id", RequestIDFromContext(r.Context()),
				"method", r.Method,
				"path", r.URL.Path,
				"status", sw.status,
				"duration_ms", time.Since(start).Milliseconds(),
				"remote_addr", r.RemoteAddr,
			)
		})
	}
}

// CORS adds permissive development CORS headers. Tighten origins before production.
func CORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Access-Control-Allow-Origin", "*")
		h.Set("Access-Control-Allow-Methods", "GET,POST,PUT,PATCH,DELETE,OPTIONS")
		h.Set("Access-Control-Allow-Headers", "Authorization,Content-Type,X-Request-Id,Idempotency-Key")
		h.Set("Access-Control-Expose-Headers", "X-Request-Id")
		h.Set("Access-Control-Max-Age", "600")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RateLimit is a basic per-IP token bucket limiter. It is intentionally simple
// and in-process; a shared limiter will replace it when the platform scales out.
func RateLimit(rps float64, burst int) func(http.Handler) http.Handler {
	var mu sync.Mutex
	limiters := map[string]*rate.Limiter{}
	get := func(ip string) *rate.Limiter {
		mu.Lock()
		defer mu.Unlock()
		if l, ok := limiters[ip]; ok {
			return l
		}
		l := rate.NewLimiter(rate.Limit(rps), burst)
		limiters[ip] = l
		return l
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip := r.RemoteAddr
			if host, _, err := splitHostPort(ip); err == nil {
				ip = host
			}
			if !get(ip).Allow() {
				w.Header().Set("Retry-After", "1")
				WriteError(w, r, http.StatusTooManyRequests, CodeRateLimited, "rate limit exceeded")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func splitHostPort(addr string) (string, string, error) {
	// net.SplitHostPort but avoid importing net just for one call site
	for i := len(addr) - 1; i >= 0; i-- {
		if addr[i] == ':' {
			return addr[:i], addr[i+1:], nil
		}
	}
	return addr, "", fmt.Errorf("no colon")
}

// --- Placeholder context for tenant & auth (filled by P-010 / P-012) ---------

type tenantKey struct{}

// TenantPlaceholder records an empty tenant context so downstream handlers have
// a stable place to read it from once P-010 implements real resolution.
func TenantPlaceholder(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), tenantKey{}, "")
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// TenantFromContext returns the resolved tenant id (empty until P-010).
func TenantFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(tenantKey{}).(string); ok {
		return v
	}
	return ""
}

type principalKey struct{}

// Principal is the authenticated caller. Fields are populated by P-012 (JWT)
// and P-013 (API token).
type Principal struct {
	UserID string
	OrgID  string
	Token  string
	// Scopes carried by an API token (P-013). Empty for JWT sessions.
	Scopes []string
}

// AuthPlaceholder sets a dummy principal so route wiring can assume a principal
// is always present. It never rejects — real enforcement arrives in P-012.
func AuthPlaceholder(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), principalKey{}, Principal{})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// TokenVerifier validates a bearer token and returns the principal it
// represents. Implementations live in the auth/user layers.
type TokenVerifier func(ctx context.Context, token string) (Principal, error)

// Auth is the real authentication middleware (P-012). It skips public /api/v1
// routes (the API root and /api/v1/auth/*), requires a valid Bearer token on
// everything else, and stores the resolved Principal in the request context.
// A nil verifier is treated as AuthPlaceholder by the caller.
func Auth(verify TokenVerifier) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isPublicV1Path(r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}
			tok := bearerToken(r)
			if tok == "" {
				WriteError(w, r, http.StatusUnauthorized, CodeUnauthorized,
					"missing or invalid authorization header")
				return
			}
			p, err := verify(r.Context(), tok)
			if err != nil {
				WriteError(w, r, http.StatusUnauthorized, CodeUnauthorized,
					"invalid or expired token")
				return
			}
			ctx := context.WithValue(r.Context(), principalKey{}, p)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// isPublicV1Path reports whether a path is exempt from authentication: the API
// root, the /auth/* routes (register, login, refresh, logout), and /public/*.
//
// /public/* is reserved for anonymous, read-only, non-tenant-scoped reads that
// the marketing site needs (currently the subscription plan catalog). Never
// mount a mutating route or anything reading org/workspace data under it —
// there is no principal in the context there, so a handler cannot scope by
// tenant even if it tries.
func isPublicV1Path(p string) bool {
	if p == "/api/v1" || p == "/api/v1/" {
		return true
	}
	return hasPrefix(p, "/api/v1/auth/") || hasPrefix(p, "/api/v1/public/")
}

func hasPrefix(s, prefix string) bool {
	if len(s) < len(prefix) {
		return false
	}
	return s[:len(prefix)] == prefix
}

// bearerToken extracts the token from an "Authorization: Bearer <token>" header.
func bearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if len(h) <= len(prefix) {
		return ""
	}
	if h[:len(prefix)] != prefix {
		return ""
	}
	return h[len(prefix):]
}

// PrincipalFromContext returns the principal (zero value until P-012).
func PrincipalFromContext(ctx context.Context) Principal {
	if v, ok := ctx.Value(principalKey{}).(Principal); ok {
		return v
	}
	return Principal{}
}

// WithPrincipal stores p in the context. It is primarily used by tests to
// inject a principal without running the Auth middleware.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// LimitJSONBody enforces a max request body size and requires
// application/json for mutating methods. It does not validate schema; full
// request validation arrives with OpenAPI codegen types. Multipart uploads
// (content type multipart/form-data) are exempt from both the JSON check and
// the shared body limit so that file-upload handlers can enforce their own,
// larger limit.
func LimitJSONBody(maxBytes int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Body != nil && !isMultipart(r.Header.Get("Content-Type")) {
				r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
			}
			if r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch {
				ct := r.Header.Get("Content-Type")
				if ct != "" && !containsJSON(ct) && !isMultipart(ct) {
					WriteError(w, r, http.StatusUnsupportedMediaType, CodeValidation,
						"unsupported media type; expected application/json or multipart/form-data")
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

func isMultipart(ct string) bool {
	for i := 0; i+len("multipart/form-data") <= len(ct); i++ {
		if ct[i:i+len("multipart/form-data")] == "multipart/form-data" {
			return true
		}
	}
	return false
}

func containsJSON(ct string) bool {
	for i := 0; i+len("application/json") <= len(ct); i++ {
		if ct[i:i+len("application/json")] == "application/json" {
			return true
		}
	}
	return false
}
