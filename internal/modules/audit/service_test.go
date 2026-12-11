package audit

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
	"github.com/google/uuid"
)

// fakeRepo records inserted events in memory for unit tests.
type fakeRepo struct {
	mu     sync.Mutex
	events []Event
}

func (f *fakeRepo) Insert(ctx context.Context, e Event) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, e)
	return nil
}

func (f *fakeRepo) List(ctx context.Context, p ListParams) ([]*AuditLog, int, error) {
	return nil, 0, nil
}

func (f *fakeRepo) snapshot() []Event {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := make([]Event, len(f.events))
	copy(cp, f.events)
	return cp
}

func TestServiceRecordAsync(t *testing.T) {
	repo := &fakeRepo{}
	svc := NewService(repo, 8)
	defer svc.Close()

	for i := 0; i < 5; i++ {
		svc.Record(context.Background(), Event{Action: "create", ResourceType: "organization"})
	}
	// Async: wait for the drain goroutine to flush.
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if len(repo.snapshot()) == 5 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got := len(repo.snapshot()); got != 5 {
		t.Fatalf("expected 5 recorded events, got %d", got)
	}
}

func TestServiceRecordDoesNotBlock(t *testing.T) {
	repo := &fakeRepo{}
	svc := NewService(repo, 1) // tiny buffer
	defer svc.Close()
	// Fill beyond buffer; Record must not block (drops overflow).
	for i := 0; i < 100; i++ {
		start := time.Now()
		svc.Record(context.Background(), Event{Action: "x"})
		if time.Since(start) > 50*time.Millisecond {
			t.Fatalf("Record blocked on iteration %d", i)
		}
	}
}

func TestMiddlewareRecordsMutationsOnly(t *testing.T) {
	repo := &fakeRepo{}
	svc := NewService(repo, 8)
	defer svc.Close()

	h := Middleware(svc)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
	}))

	// POST → recorded.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/organizations", nil)
	h.ServeHTTP(rec, req)
	// GET → not recorded.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/organizations", nil)
	h.ServeHTTP(rec, req)

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if len(repo.snapshot()) >= 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	evs := repo.snapshot()
	if len(evs) != 1 {
		t.Fatalf("expected 1 recorded event (POST only), got %d", len(evs))
	}
	if evs[0].Action != "create" || evs[0].ResourceType != "organizations" {
		t.Errorf("event = %s:%s, want create:organizations", evs[0].Action, evs[0].ResourceType)
	}
}

func TestMiddlewareDerivesAuthAction(t *testing.T) {
	repo := &fakeRepo{}
	svc := NewService(repo, 8)
	defer svc.Close()
	h := Middleware(svc)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	h.ServeHTTP(rec, req)

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if len(repo.snapshot()) >= 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	evs := repo.snapshot()
	if len(evs) != 1 || evs[0].Action != "auth.login" || evs[0].ResourceType != "auth" {
		t.Fatalf("expected auth.login:auth, got %+v", evs)
	}
}

func TestMiddlewareRecordsActorFromPrincipal(t *testing.T) {
	repo := &fakeRepo{}
	svc := NewService(repo, 8)
	defer svc.Close()
	h := Middleware(svc)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))

	uid := uuid.New()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/workspaces", nil)
	ctx := httpserver.WithPrincipal(req.Context(), httpserver.Principal{UserID: uid.String()})
	req = req.WithContext(ctx)
	h.ServeHTTP(rec, req)

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if len(repo.snapshot()) >= 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	evs := repo.snapshot()
	if len(evs) != 1 || evs[0].ActorType != ActorUser || evs[0].ActorID == nil || *evs[0].ActorID != uid {
		t.Fatalf("expected actor user %s, got %+v", uid, evs)
	}
}
