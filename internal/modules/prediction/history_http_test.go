package prediction

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func newHistoryRouter(svc *HistoryService) http.Handler {
	r := chi.NewRouter()
	r.Route("/api/v1", func(r chi.Router) {
		MountHistoryRoutes(r, svc)
	})
	return r
}

func TestHTTPHistory_ListByDeployment(t *testing.T) {
	repo := &fakeHistoryRepo{}
	depID := uuid.New()
	// Seed synchronously so the query is deterministic (no async flush timing).
	_ = repo.Insert(nil, &HistoryEvent{DeploymentID: depID, CapabilityID: uuid.New(), Status: HistorySucceeded})

	svc := NewHistoryService(repo, 8, 0)
	defer svc.Close()
	h := newHistoryRouter(svc)

	rec := do(t, h, http.MethodGet, "/api/v1/deployments/"+depID.String()+"/history", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Data []*HistoryEvent `json:"data"`
		Page Page            `json:"page"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Data) != 1 || body.Page.TotalItems != 1 {
		t.Fatalf("data=%d total=%d, want 1", len(body.Data), body.Page.TotalItems)
	}
}

func TestHTTPHistory_BadTimeParam(t *testing.T) {
	svc := NewHistoryService(&fakeHistoryRepo{}, 8, 0)
	defer svc.Close()
	h := newHistoryRouter(svc)

	rec := do(t, h, http.MethodGet,
		"/api/v1/deployments/"+uuid.New().String()+"/history?from=not-a-time", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestHTTPHistory_AcceptsRFC3339Range(t *testing.T) {
	svc := NewHistoryService(&fakeHistoryRepo{}, 8, 0)
	defer svc.Close()
	h := newHistoryRouter(svc)

	// UTC so the RFC3339 offset is "Z", not "+07:00" (a bare + in a query
	// string decodes to a space and would fail parsing).
	from := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	to := time.Now().UTC().Format(time.RFC3339)
	rec := do(t, h, http.MethodGet,
		"/api/v1/deployments/"+uuid.New().String()+"/history?from="+from+"&to="+to, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
}
