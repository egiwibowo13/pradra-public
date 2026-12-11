package audit

import (
	"context"
	"log/slog"
)

// defaultBufferSize is the async emitter's channel capacity. When full, events
// are dropped (fail open for the request path) and a warning is logged.
const defaultBufferSize = 1024

// Emitter records audit events without blocking the request path.
type Emitter interface {
	Record(ctx context.Context, e Event)
}

// Service records audit events asynchronously and lists them for the query
// endpoint. The drain goroutine inserts events on a background context so a
// cancelled request never aborts a pending audit write.
type Service struct {
	repo Repository
	ch   chan Event
	done chan struct{}
	log  *slog.Logger
}

// NewService builds a Service with an async writer goroutine. Call Close at
// shutdown to flush pending events.
func NewService(repo Repository, buf int) *Service {
	if buf <= 0 {
		buf = defaultBufferSize
	}
	s := &Service{
		repo: repo,
		ch:   make(chan Event, buf),
		done: make(chan struct{}),
		log:  slog.Default(),
	}
	go s.drain()
	return s
}

// SetLogger overrides the default logger (used for drop warnings).
func (s *Service) SetLogger(l *slog.Logger) {
	if l != nil {
		s.log = l
	}
}

// Record enqueues an event without blocking. If the buffer is full the event is
// dropped and a warning is logged (the request path must not stall on audit).
func (s *Service) Record(_ context.Context, e Event) {
	select {
	case s.ch <- e:
	default:
		s.log.Warn("audit event dropped: buffer full",
			"action", e.Action, "resource_type", e.ResourceType)
	}
}

// List returns a filtered, paginated page of audit logs.
func (s *Service) List(ctx context.Context, p ListParams) ([]*AuditLog, int, error) {
	return s.repo.List(ctx, p)
}

// Close stops accepting events and blocks until the drain goroutine has flushed
// pending ones. Safe to call once at process shutdown.
func (s *Service) Close() {
	close(s.ch)
	<-s.done
}

func (s *Service) drain() {
	defer close(s.done)
	bg := context.Background()
	for e := range s.ch {
		if err := s.repo.Insert(bg, e); err != nil {
			s.log.Warn("audit insert failed", "action", e.Action, "err", err)
		}
	}
}
