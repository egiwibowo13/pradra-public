package retraining

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

func newRouter(svc *Service) http.Handler {
	r := chi.NewRouter()
	r.Route("/api/v1", func(r chi.Router) {
		MountRoutes(r, svc)
	})
	return r
}

func do(t *testing.T, h http.Handler, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var rdr *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		rdr = bytes.NewReader(raw)
	} else {
		rdr = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, target, rdr)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// asUser injects an authenticated principal, the way the Auth middleware would.
func asUser(t *testing.T, h http.Handler, method, target string, body any, userID uuid.UUID) *httptest.ResponseRecorder {
	t.Helper()
	var rdr *bytes.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rdr = bytes.NewReader(raw)
	} else {
		rdr = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, target, rdr)
	req = req.WithContext(httpserver.WithPrincipal(req.Context(), httpserver.Principal{UserID: userID.String()}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHTTP_TriggerReturns202AndTheRun(t *testing.T) {
	h := newHarness(t)
	h.policy(t, func(in *UpsertPolicyInput) { in.MinIntervalSeconds = 60 })
	router := newRouter(h.svc)

	rec := do(t, router, http.MethodPost, "/api/v1/capabilities/"+h.capID.String()+"/retraining-runs", nil)
	// 202: the pipeline outlives the request (docs/22 long-running operations).
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202; body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Data *Run `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Data.Trigger != TriggerManual {
		t.Errorf("trigger = %q, want manual", body.Data.Trigger)
	}
	if body.Data.CapabilityID != h.capID {
		t.Errorf("capability_id = %s, want %s", body.Data.CapabilityID, h.capID)
	}
}

// The cooldown surfaces as 409, not 500: it is an expected refusal.
func TestHTTP_CooldownIsAConflict(t *testing.T) {
	h := newHarness(t)
	h.policy(t, func(in *UpsertPolicyInput) { in.MinIntervalSeconds = 3600 })
	router := newRouter(h.svc)

	first := do(t, router, http.MethodPost, "/api/v1/capabilities/"+h.capID.String()+"/retraining-runs", nil)
	if first.Code != http.StatusAccepted {
		t.Fatalf("first status = %d", first.Code)
	}
	// Park the run so the cooldown, not the in-flight check, is what refuses.
	runs := h.repo.recorded()
	runs[0].Status = StatusRejected
	if _, err := h.repo.UpdateRun(context.Background(), runs[0]); err != nil {
		t.Fatal(err)
	}

	second := do(t, router, http.MethodPost, "/api/v1/capabilities/"+h.capID.String()+"/retraining-runs", nil)
	if second.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409; body=%s", second.Code, second.Body.String())
	}
}

func TestHTTP_PolicyUpsertAndGet(t *testing.T) {
	h := newHarness(t)
	router := newRouter(h.svc)
	path := "/api/v1/capabilities/" + h.capID.String() + "/retraining-policy"

	secs := int64(86400)
	rec := do(t, router, http.MethodPut, path, policyRequest{
		WorkspaceID:             h.models.ref.WorkspaceID,
		Enabled:                 true,
		ScheduleEnabled:         true,
		ScheduleIntervalSeconds: &secs,
		MinIntervalSeconds:      3600,
		ApprovalMode:            string(ApprovalAutomatic),
		DriftThreshold:          0.3,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT status = %d; body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Data *Policy `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Data.ApprovalMode != ApprovalAutomatic {
		t.Errorf("approval_mode = %q, want automatic", body.Data.ApprovalMode)
	}
	// Durations are seconds on the wire, never Go nanoseconds.
	if body.Data.MinIntervalSeconds != 3600 {
		t.Errorf("min_interval_seconds = %d, want 3600", body.Data.MinIntervalSeconds)
	}
	if !bytes.Contains(rec.Body.Bytes(), []byte(`"min_interval_seconds":3600`)) {
		t.Errorf("body does not render the interval as seconds: %s", rec.Body.String())
	}

	get := do(t, router, http.MethodGet, path, nil)
	if get.Code != http.StatusOK {
		t.Fatalf("GET status = %d", get.Code)
	}
}

// max_auto_promotions:0 means "never auto-promote". It must not be read as
// "unset, use the default of 2".
func TestHTTP_ZeroAutoPromotionsDisarmsAutomation(t *testing.T) {
	h := newHarness(t)
	router := newRouter(h.svc)
	zero := 0

	rec := do(t, router, http.MethodPut, "/api/v1/capabilities/"+h.capID.String()+"/retraining-policy",
		policyRequest{
			WorkspaceID:        h.models.ref.WorkspaceID,
			Enabled:            true,
			MinIntervalSeconds: 3600,
			ApprovalMode:       string(ApprovalAutomatic),
			MaxAutoPromotions:  &zero,
			DriftThreshold:     0.3,
		})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Data *Policy `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	// An explicit 0 must survive Normalize, which reads a plain 0 as "unset".
	if body.Data.MaxAutoPromotions != 0 {
		t.Errorf("max_auto_promotions = %d, want 0: an explicit zero was rebuilt into the default",
			body.Data.MaxAutoPromotions)
	}
	// approval_mode stays as the caller set it; the zero budget is what stops
	// the promotion, and it needs no special case to do so.
	if body.Data.ApprovalMode != ApprovalAutomatic {
		t.Errorf("approval_mode = %q, want automatic", body.Data.ApprovalMode)
	}
}

// A zero budget means "never auto-promote": the candidate is parked for an
// owner even though the policy says automatic.
func TestExecute_ZeroBudgetNeverAutoPromotes(t *testing.T) {
	h := newHarness(t)
	h.policy(t, func(in *UpsertPolicyInput) {
		in.ApprovalMode = ApprovalAutomatic
		zero := 0
		in.MaxAutoPromotions = &zero
	})

	run := h.execute(t, TriggerSchedule)

	if run.Status != StatusAwaitingApproval {
		t.Fatalf("status = %q, want awaiting_approval", run.Status)
	}
	if len(h.reg.promotions()) != 0 {
		t.Fatal("a zero promotion budget still auto-promoted")
	}
}

func TestHTTP_PolicyValidation(t *testing.T) {
	h := newHarness(t)
	router := newRouter(h.svc)
	path := "/api/v1/capabilities/" + h.capID.String() + "/retraining-policy"

	// A zero cooldown is refused: it turns a flapping trigger into a loop.
	rec := do(t, router, http.MethodPut, path, map[string]any{
		"workspace_id":         h.models.ref.WorkspaceID,
		"min_interval_seconds": 1,
		"drift_threshold":      0.3,
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422; body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Details []struct {
				Field string `json:"field"`
			} `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Error.Code != "VALIDATION_FAILED" {
		t.Errorf("code = %q, want VALIDATION_FAILED", body.Error.Code)
	}
	if len(body.Error.Details) == 0 || body.Error.Details[0].Field != "min_interval_seconds" {
		t.Errorf("details = %+v, want a min_interval_seconds detail", body.Error.Details)
	}

	// schedule_enabled without an interval is incoherent.
	rec = do(t, router, http.MethodPut, path, map[string]any{
		"workspace_id":     h.models.ref.WorkspaceID,
		"schedule_enabled": true,
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422 for an armed schedule with no interval", rec.Code)
	}
}

func TestHTTP_ApproveRecordsThePrincipal(t *testing.T) {
	h := newHarness(t)
	h.policy(t, nil)
	parked := h.execute(t, TriggerManual)
	router := newRouter(h.svc)
	user := uuid.New()

	rec := asUser(t, router, http.MethodPost, "/api/v1/retraining-runs/"+parked.ID.String()+"/approve", nil, user)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Data *Run `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Data.Status != StatusPromoted {
		t.Fatalf("status = %q, want promoted", body.Data.Status)
	}
	if body.Data.ApprovedBy == nil || *body.Data.ApprovedBy != user {
		t.Error("the approving principal was not recorded on the run")
	}
}

func TestHTTP_InvalidUUID(t *testing.T) {
	h := newHarness(t)
	router := newRouter(h.svc)

	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/capabilities/not-a-uuid/retraining-runs"},
		{http.MethodGet, "/api/v1/capabilities/not-a-uuid/retraining-runs"},
		{http.MethodGet, "/api/v1/retraining-runs/not-a-uuid"},
		{http.MethodPost, "/api/v1/retraining-runs/not-a-uuid/approve"},
	} {
		rec := do(t, router, tc.method, tc.path, nil)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s %s: status = %d, want 400", tc.method, tc.path, rec.Code)
		}
	}
}

func TestHTTP_UnavailableWhenNotWired(t *testing.T) {
	svc := NewService(newFakeRepo())
	router := newRouter(svc)

	rec := do(t, router, http.MethodPost, "/api/v1/capabilities/"+uuid.New().String()+"/retraining-runs", nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503; body=%s", rec.Code, rec.Body.String())
	}
}
