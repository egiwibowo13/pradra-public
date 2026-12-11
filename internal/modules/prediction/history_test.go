package prediction

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// fakeHistoryRepo is an in-memory HistoryRepository for unit tests.
type fakeHistoryRepo struct {
	mu     sync.Mutex
	events []*HistoryEvent
}

func (r *fakeHistoryRepo) Insert(ctx context.Context, e *HistoryEvent) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *e
	if cp.CreatedAt.IsZero() {
		cp.CreatedAt = time.Now()
	}
	r.events = append(r.events, &cp)
	return nil
}

func (r *fakeHistoryRepo) ListByDeployment(ctx context.Context, q HistoryQuery) ([]*HistoryEvent, int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*HistoryEvent
	for _, e := range r.events {
		if e.DeploymentID == q.DeploymentID {
			out = append(out, e)
		}
	}
	return out, len(out), nil
}

func (r *fakeHistoryRepo) ListSucceededInWindow(ctx context.Context, deploymentID uuid.UUID, from, to time.Time, limit int) ([]*HistoryEvent, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []*HistoryEvent{}
	for _, e := range r.events {
		if e.DeploymentID != deploymentID || e.Status != HistorySucceeded {
			continue
		}
		if e.CreatedAt.Before(from) || !e.CreatedAt.Before(to) {
			continue
		}
		if limit > 0 && len(out) >= limit {
			break
		}
		out = append(out, e)
	}
	return out, nil
}

func (r *fakeHistoryRepo) DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var kept []*HistoryEvent
	var deleted int64
	for _, e := range r.events {
		if e.CreatedAt.Before(cutoff) {
			deleted++
			continue
		}
		kept = append(kept, e)
	}
	r.events = kept
	return deleted, nil
}

func (r *fakeHistoryRepo) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.events)
}

func TestHistoryService_AsyncRecordAndList(t *testing.T) {
	repo := &fakeHistoryRepo{}
	svc := NewHistoryService(repo, 8, time.Hour)
	depID := uuid.New()

	svc.Record(HistoryEvent{DeploymentID: depID, CapabilityID: uuid.New(), Status: HistorySucceeded})
	svc.Record(HistoryEvent{DeploymentID: depID, CapabilityID: uuid.New(), Status: HistoryFailed})
	svc.Close() // flushes pending writes

	items, total, err := svc.List(context.Background(), HistoryQuery{DeploymentID: depID})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total != 2 || len(items) != 2 {
		t.Fatalf("got %d items (total %d), want 2", len(items), total)
	}
}

func TestHistoryService_RetentionSweep(t *testing.T) {
	repo := &fakeHistoryRepo{}
	// Two rows: one old (beyond retention), one fresh.
	_ = repo.Insert(context.Background(), &HistoryEvent{DeploymentID: uuid.New(), CreatedAt: time.Now().Add(-48 * time.Hour)})
	_ = repo.Insert(context.Background(), &HistoryEvent{DeploymentID: uuid.New(), CreatedAt: time.Now()})

	svc := NewHistoryService(repo, 8, 24*time.Hour)
	defer svc.Close()
	svc.sweep()

	if got := repo.count(); got != 1 {
		t.Fatalf("after sweep count = %d, want 1 (old row pruned)", got)
	}
}

func TestHistoryService_ListRequiresDeployment(t *testing.T) {
	svc := NewHistoryService(&fakeHistoryRepo{}, 8, 0)
	defer svc.Close()
	if _, _, err := svc.List(context.Background(), HistoryQuery{}); err == nil {
		t.Fatal("expected error for missing deployment_id")
	}
}

// fakeRecorder captures events recorded by the prediction service.
type fakeRecorder struct {
	mu     sync.Mutex
	events []HistoryEvent
}

func (r *fakeRecorder) Record(e HistoryEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, e)
}

func TestPredict_RecordsHistoryOnSuccess(t *testing.T) {
	rec := &fakeRecorder{}
	svc, capID := newSvc(t, &echoPredictor{})
	svc.SetHistoryRecorder(rec)
	uid := uuid.New()

	if _, err := svc.Predict(context.Background(), capID, map[string]any{"age": 1.0}, &uid); err != nil {
		t.Fatalf("Predict: %v", err)
	}
	if len(rec.events) != 1 {
		t.Fatalf("recorded %d events, want 1", len(rec.events))
	}
	e := rec.events[0]
	if e.Status != HistorySucceeded || e.CapabilityID != capID || e.UserID == nil || *e.UserID != uid {
		t.Fatalf("event = %+v, want succeeded with user + capability", e)
	}
}

func TestPredict_RecordsHistoryOnFailure(t *testing.T) {
	rec := &fakeRecorder{}
	svc, capID := newSvc(t, failPredictor{})
	svc.SetHistoryRecorder(rec)

	if _, err := svc.Predict(context.Background(), capID, map[string]any{"age": 1.0}, nil); err == nil {
		t.Fatal("expected predictor error")
	}
	if len(rec.events) != 1 || rec.events[0].Status != HistoryFailed || rec.events[0].Error == "" {
		t.Fatalf("events = %+v, want one failed with error", rec.events)
	}
}

type failPredictor struct{}

func (failPredictor) Predict(ctx context.Context, req PredictRequest) (*PredictResponse, error) {
	return nil, errors.New("inference boom")
}
