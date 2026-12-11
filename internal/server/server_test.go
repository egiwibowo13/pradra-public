package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aiforge/aiforge/internal/server"
)

func TestHealthz(t *testing.T) {
	rec := req(t, http.MethodGet, "/healthz", nil)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	assertField(t, rec, "status", "ok")
}

func TestReadyzNoChecker(t *testing.T) {
	rec := req(t, http.MethodGet, "/readyz", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	assertField(t, rec, "status", "ready")
}

func TestReadyzFailingChecker(t *testing.T) {
	h := server.New(func(context.Context) error { return errors.New("db down") })
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	var body struct {
		Error struct {
			Code      string `json:"code"`
			Message   string `json:"message"`
			RequestID string `json:"request_id"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if body.Error.Code != "INTERNAL" {
		t.Errorf("code = %q, want INTERNAL", body.Error.Code)
	}
}

func TestRequestIDHeaderIsSet(t *testing.T) {
	rec := req(t, http.MethodGet, "/healthz", nil)
	if id := rec.Header().Get("X-Request-Id"); id == "" || !strings.HasPrefix(id, "req_") {
		t.Errorf("X-Request-Id = %q, want req_ prefixed non-empty", id)
	}
}

func TestRequestIDIsHonoured(t *testing.T) {
	h := server.New(nil)
	rec := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	r.Header.Set("X-Request-Id", "req-callersupplied")
	h.ServeHTTP(rec, r)
	if got := rec.Header().Get("X-Request-Id"); got != "req-callersupplied" {
		t.Errorf("X-Request-Id = %q, want req-callersupplied", got)
	}
}

func TestNotFoundErrorEnvelope(t *testing.T) {
	rec := req(t, http.MethodGet, "/api/v1/does-not-exist", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	var body struct {
		Error struct {
			Code      string `json:"code"`
			Message   string `json:"message"`
			RequestID string `json:"request_id"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v\nraw: %s", err, rec.Body.String())
	}
	if body.Error.Code != "NOT_FOUND" {
		t.Errorf("code = %q, want NOT_FOUND", body.Error.Code)
	}
	if body.Error.RequestID == "" {
		t.Errorf("request_id empty in error body")
	}
	if got := rec.Header().Get("X-Request-Id"); got != body.Error.RequestID {
		t.Errorf("request_id mismatch: header %q body %q", got, body.Error.RequestID)
	}
}

func TestAPIRoot(t *testing.T) {
	rec := req(t, http.MethodGet, "/api/v1/", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	assertField(t, rec, "name", "aiforge")
}

func TestCORSPreflight(t *testing.T) {
	h := server.New(nil)
	rec := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodOptions, "/api/v1/", nil)
	h.ServeHTTP(rec, r)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("OPTIONS status = %d, want 204", rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Errorf("CORS origin = %q, want *", got)
	}
}

// --- helpers -----------------------------------------------------------------

func req(t *testing.T, method, target string, _ any) *httptest.ResponseRecorder {
	t.Helper()
	h := server.New(nil)
	rec := httptest.NewRecorder()
	r := httptest.NewRequest(method, target, nil)
	h.ServeHTTP(rec, r)
	return rec
}

func assertField(t *testing.T, rec *httptest.ResponseRecorder, key, want string) {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v\nraw: %s", err, rec.Body.String())
	}
	if body[key] != want {
		t.Errorf("%s = %v, want %q", key, body[key], want)
	}
}
