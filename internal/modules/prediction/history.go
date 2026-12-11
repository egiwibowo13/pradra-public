package prediction

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// HistoryStatus is the outcome recorded for a served prediction.
type HistoryStatus string

const (
	HistorySucceeded HistoryStatus = "succeeded"
	HistoryFailed    HistoryStatus = "failed"
)

// HistoryEvent is one served prediction, recorded off the request path.
type HistoryEvent struct {
	ID           uuid.UUID      `json:"id"`
	DeploymentID uuid.UUID      `json:"deployment_id"`
	CapabilityID uuid.UUID      `json:"capability_id"`
	UserID       *uuid.UUID     `json:"user_id,omitempty"`
	Inputs       map[string]any `json:"inputs"`
	Outputs      map[string]any `json:"outputs"`
	Status       HistoryStatus  `json:"status"`
	Error        string         `json:"error,omitempty"`
	LatencyMs    int            `json:"latency_ms"`
	// InputTokens/OutputTokens/CostUSD are the metered spend of a generative
	// prediction (P-145), recorded alongside latency. Zero for classic ML.
	InputTokens  int     `json:"input_tokens"`
	OutputTokens int     `json:"output_tokens"`
	CostUSD      float64 `json:"cost_usd"`
	// RetrievedChunks is the RAG chunk lineage of a generative answer (P-143):
	// which source-version chunks the model saw. Empty for non-RAG predictions.
	RetrievedChunks []RetrievedChunk `json:"retrieved_chunks,omitempty"`
	CreatedAt       time.Time        `json:"created_at"`
}

// HistoryQuery filters the history of a deployment by time range with
// pagination.
type HistoryQuery struct {
	DeploymentID uuid.UUID
	From         *time.Time
	To           *time.Time
	Page         int
	PageSize     int
}

// Normalize applies defaults and clamps bounds.
func (q *HistoryQuery) Normalize() {
	if q.Page < 1 {
		q.Page = 1
	}
	if q.PageSize < 1 {
		q.PageSize = 20
	}
	if q.PageSize > 100 {
		q.PageSize = 100
	}
}

// Offset returns the SQL offset for the normalized page.
func (q HistoryQuery) Offset() int { return (q.Page - 1) * q.PageSize }

// HistoryRepository is the persistence boundary for prediction history.
type HistoryRepository interface {
	Insert(ctx context.Context, e *HistoryEvent) error
	ListByDeployment(ctx context.Context, q HistoryQuery) ([]*HistoryEvent, int, error)
	ListSucceededInWindow(ctx context.Context, deploymentID uuid.UUID, from, to time.Time, limit int) ([]*HistoryEvent, error)
	DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error)
}

// HistoryRecorder enqueues a served-prediction event without blocking the
// request path. Implemented by *HistoryService.
type HistoryRecorder interface {
	Record(e HistoryEvent)
}

const defaultHistoryBuffer = 1024

// HistoryService records prediction history asynchronously, serves the query
// endpoint, and runs a retention sweep. Writes drain on a background context so
// a cancelled request never aborts a pending history write (mirrors the audit
// service).
type HistoryService struct {
	repo      HistoryRepository
	ch        chan HistoryEvent
	done      chan struct{}
	log       *slog.Logger
	retention time.Duration
}

// NewHistoryService builds a Service with an async writer goroutine. buf is the
// channel capacity (default when <= 0); retention <= 0 disables the sweep. Call
// Close at shutdown to flush pending events.
func NewHistoryService(repo HistoryRepository, buf int, retention time.Duration) *HistoryService {
	if buf <= 0 {
		buf = defaultHistoryBuffer
	}
	s := &HistoryService{
		repo:      repo,
		ch:        make(chan HistoryEvent, buf),
		done:      make(chan struct{}),
		log:       slog.Default(),
		retention: retention,
	}
	go s.drain()
	return s
}

// SetLogger overrides the default logger (used for drop/failure warnings).
func (s *HistoryService) SetLogger(l *slog.Logger) {
	if l != nil {
		s.log = l
	}
}

// Record enqueues an event without blocking. If the buffer is full the event is
// dropped and a warning is logged — the prediction path must not stall on
// history (docs/15: logging is async).
func (s *HistoryService) Record(e HistoryEvent) {
	select {
	case s.ch <- e:
	default:
		s.log.Warn("prediction history event dropped: buffer full",
			"deployment_id", e.DeploymentID)
	}
}

// List returns a page of history for a deployment within the time range.
func (s *HistoryService) List(ctx context.Context, q HistoryQuery) ([]*HistoryEvent, int, error) {
	if q.DeploymentID == (uuid.UUID{}) {
		return nil, 0, domerr.New(domerr.CodeInvalidInput, "deployment_id is required")
	}
	return s.repo.ListByDeployment(ctx, q)
}

// ListSucceededInWindow returns the succeeded predictions a deployment served
// in [from, to), newest first, capped at limit. It is the sample drift
// detection (P-082) compares against the training baseline.
func (s *HistoryService) ListSucceededInWindow(ctx context.Context, deploymentID uuid.UUID, from, to time.Time, limit int) ([]*HistoryEvent, error) {
	if deploymentID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "deployment_id is required")
	}
	return s.repo.ListSucceededInWindow(ctx, deploymentID, from, to, limit)
}

// StartRetention launches a ticker that prunes history older than the retention
// window. It returns a stop function; a zero retention or interval disables it.
func (s *HistoryService) StartRetention(interval time.Duration) func() {
	if s.retention <= 0 || interval <= 0 {
		return func() {}
	}
	stop := make(chan struct{})
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				s.sweep()
			case <-stop:
				return
			}
		}
	}()
	return func() { close(stop) }
}

// sweep deletes history older than the retention window.
func (s *HistoryService) sweep() {
	cutoff := time.Now().Add(-s.retention)
	n, err := s.repo.DeleteOlderThan(context.Background(), cutoff)
	if err != nil {
		s.log.Warn("prediction history retention sweep failed", "err", err)
		return
	}
	if n > 0 {
		s.log.Info("prediction history retention sweep", "deleted", n, "cutoff", cutoff)
	}
}

// Close stops accepting events and blocks until the drain goroutine has flushed
// pending ones. Safe to call once at process shutdown.
func (s *HistoryService) Close() {
	close(s.ch)
	<-s.done
}

func (s *HistoryService) drain() {
	defer close(s.done)
	bg := context.Background()
	for e := range s.ch {
		event := e
		if err := s.repo.Insert(bg, &event); err != nil {
			s.log.Warn("prediction history insert failed", "deployment_id", e.DeploymentID, "err", err)
		}
	}
}
