// Package httpserver wraps net/http with graceful shutdown semantics used by
// the AIForge control plane. Modules register handlers on the provided mux;
// cmd/aiforge owns the lifecycle.
package httpserver

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"
)

// Server is a thin wrapper around http.Server with graceful shutdown.
type Server struct {
	httpServer *http.Server
	timeout    time.Duration
	log        *slog.Logger
}

// Options configures a new Server.
type Options struct {
	Addr            string
	Handler         http.Handler
	ShutdownTimeout time.Duration
	Logger          *slog.Logger
}

// New constructs a Server. It panics if Handler is nil to fail fast on
// misconfiguration during startup.
func New(opts Options) *Server {
	if opts.Handler == nil {
		panic("httpserver: nil handler")
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.ShutdownTimeout <= 0 {
		opts.ShutdownTimeout = 15 * time.Second
	}
	return &Server{
		httpServer: &http.Server{
			Addr:              opts.Addr,
			Handler:           opts.Handler,
			ReadHeaderTimeout: 5 * time.Second,
		},
		timeout: opts.ShutdownTimeout,
		log:     opts.Logger,
	}
}

// Start blocks until the server stops. It returns http.ErrServerClosed when
// shutdown was triggered via Stop, or any other listen error.
func (s *Server) Start() error {
	s.log.Info("http server starting", "addr", s.httpServer.Addr)
	if err := s.httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// Stop gracefully shuts the server down within the configured timeout.
func (s *Server) Stop(ctx context.Context) error {
	shutdownCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	s.log.Info("http server stopping", "timeout", s.timeout)
	return s.httpServer.Shutdown(shutdownCtx)
}
