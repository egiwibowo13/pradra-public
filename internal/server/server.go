// Package server wires the HTTP router for the AIForge control plane.
//
// In P-004 it installs the full middleware stack (request-id, recover, logger,
// CORS, rate limit, tenant + auth placeholders) and the public endpoints
// /healthz, /readyz, and the /api/v1 base. Domain modules mount their routes
// under /api/v1 in later plans.
package server

import (
	"context"
	"encoding/json"
	"net/http"
	"runtime"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
	"github.com/aiforge/aiforge/internal/pkg/observability"
)

// Options configures the router. A nil ReadyChecker means /readyz reports ready
// unconditionally (useful until the DB pool is wired in). A nil Metrics means
// no /metrics endpoint and no metrics middleware. A nil MountV1 means the
// /api/v1 group exposes only the API root (used by tests and before any domain
// module is wired).
type Options struct {
	ReadyChecker   func(ctx context.Context) error
	Metrics        *observability.Metrics
	RateLimitRPS   float64
	RateLimitBurst int
	MaxBodyBytes   int64
	// MountV1 is invoked inside the /api/v1 route group to register domain
	// module routes. It receives the group's chi.Router.
	MountV1 func(chi.Router)
	// MountPublic is invoked at the router root, OUTSIDE the /api/v1 auth stack.
	// Used for endpoints whose auth is not a user token — e.g. a signed
	// webhook, authenticated by a signature the handler verifies.
	MountPublic func(chi.Router)
	// Auth is the real authentication middleware (P-012). When nil, the
	// AuthPlaceholder is used instead (no enforcement — for tests).
	Auth func(http.Handler) http.Handler
	// Audit records mutating requests to the audit log (P-015). Applied after
	// auth so the principal is available. nil disables auditing.
	Audit func(http.Handler) http.Handler
}

// New returns the root http.Handler with the middleware stack and base routes.
// Pass a non-nil readyChecker to make /readyz reflect DB (or other dependency)
// health.
func New(readyChecker func(ctx context.Context) error) http.Handler {
	return NewWithOpts(Options{ReadyChecker: readyChecker})
}

// NewWithOpts builds the router from full Options.
func NewWithOpts(opts Options) http.Handler {
	rps := opts.RateLimitRPS
	if rps <= 0 {
		rps = 20
	}
	burst := opts.RateLimitBurst
	if burst <= 0 {
		burst = 40
	}
	maxBody := opts.MaxBodyBytes
	if maxBody <= 0 {
		maxBody = 1 << 20 // 1 MiB
	}

	r := chi.NewRouter()

	// Stack applied to every route (including health/ready).
	r.Use(httpserver.RequestID)
	r.Use(httpserver.Recover(nil))
	r.Use(httpserver.Logger(nil))
	r.Use(httpserver.CORS)
	if opts.Metrics != nil {
		r.Use(opts.Metrics.Middleware())
	}

	r.NotFound(httpserver.NotFoundHandler)
	r.MethodNotAllowed(httpserver.MethodNotAllowedHandler)

	// Optional metrics endpoint.
	if opts.Metrics != nil {
		r.Get("/metrics", opts.Metrics.Handler().ServeHTTP)
	}

	// Public liveness/readiness — no auth, no rate limit.
	r.Get("/healthz", healthzHandler())
	r.Get("/readyz", readyzHandler(opts.ReadyChecker))

	// Unauthenticated public routes (e.g. signed webhooks). Rate-limited to
	// blunt abuse, but no user-auth middleware — the handler verifies its own
	// signature.
	if opts.MountPublic != nil {
		r.Group(func(r chi.Router) {
			r.Use(httpserver.RateLimit(rps, burst))
			opts.MountPublic(r)
		})
	}

	// Versioned API surface (docs/22: base path /api/v1).
	r.Route("/api/v1", func(r chi.Router) {
		r.Use(httpserver.RateLimit(rps, burst))
		r.Use(httpserver.TenantPlaceholder)
		if opts.Auth != nil {
			r.Use(opts.Auth)
		} else {
			r.Use(httpserver.AuthPlaceholder)
		}
		if opts.Audit != nil {
			r.Use(opts.Audit)
		}
		r.Use(httpserver.LimitJSONBody(maxBody))

		r.Get("/", apiRoot)
		if opts.MountV1 != nil {
			opts.MountV1(r)
		}
	})

	return r
}

func healthzHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		body := map[string]any{
			"status": "ok",
			"now":    time.Now().UTC().Format(time.RFC3339),
		}
		writeJSON(w, http.StatusOK, body)
	}
}

func readyzHandler(check func(context.Context) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if check != nil {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			if err := check(ctx); err != nil {
				httpserver.WriteError(w, r, http.StatusServiceUnavailable, httpserver.CodeInternal,
					"dependency not ready")
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"status": "ready",
			"now":    time.Now().UTC().Format(time.RFC3339),
		})
	}
}

func apiRoot(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"name":    "aiforge",
		"version": "v1",
		"endpoints": []string{
			"/api/v1/organizations",
			"/api/v1/workspaces",
			"/api/v1/ai-solutions",
			"/api/v1/datasets",
			"/api/v1/models",
			"/api/v1/deployments",
		},
		"runtime": runtime.Version(),
	})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
