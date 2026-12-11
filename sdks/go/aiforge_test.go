// Offline SDK tests: an httptest server stands in for the API. Satisfies the
// P-087 acceptance line "basic call SDK succeeds" without a live backend.
package aiforge

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

type recorded struct {
	auth string
	body map[string]any
}

func newServer(t *testing.T, rec map[string]recorded) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		rec[r.URL.Path] = recorded{auth: r.Header.Get("Authorization"), body: body}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/auth/login":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "acc-123", "refresh_token": "ref-456",
				"token_type": "Bearer", "expires_in": 900,
				"user": map[string]any{"id": "u1", "email": body["email"]},
			})
		case "/api/v1/predict/cap-key":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{"capability_id": "cap-uuid",
					"outputs": map[string]any{"prediction": "yes"}},
			})
		case "/api/v1/predict/bad":
			w.WriteHeader(422)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{
				"code": "VALIDATION_FAILED", "message": "field 'age' is required",
				"request_id": "req_abc",
				"details":    []map[string]string{{"field": "age", "issue": "required"}},
			}})
		default:
			w.WriteHeader(404)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "NOT_FOUND"}})
		}
	}))
}

func TestLoginStoresToken(t *testing.T) {
	rec := map[string]recorded{}
	srv := newServer(t, rec)
	defer srv.Close()

	c := New(srv.URL)
	pair, err := c.Login(context.Background(), "you@example.com", "pw")
	if err != nil {
		t.Fatal(err)
	}
	if pair.AccessToken != "acc-123" || c.token != "acc-123" {
		t.Fatalf("token not stored: %+v", pair)
	}
	if pair.User.Email != "you@example.com" {
		t.Fatalf("user email = %q", pair.User.Email)
	}
}

func TestPredictSendsBearerAndParsesOutputs(t *testing.T) {
	rec := map[string]recorded{}
	srv := newServer(t, rec)
	defer srv.Close()

	c := New(srv.URL, WithToken("my-token"))
	res, err := c.Predict(context.Background(), "cap-key", map[string]any{"age": 30})
	if err != nil {
		t.Fatal(err)
	}
	if res.CapabilityID != "cap-uuid" || res.Outputs["prediction"] != "yes" {
		t.Fatalf("bad result: %+v", res)
	}
	got := rec["/api/v1/predict/cap-key"]
	if got.auth != "Bearer my-token" {
		t.Fatalf("auth = %q", got.auth)
	}
	inputs, ok := got.body["inputs"].(map[string]any)
	if !ok || inputs["age"] != float64(30) {
		t.Fatalf("inputs = %+v", got.body)
	}
}

func TestErrorEnvelopeReturnsAPIError(t *testing.T) {
	rec := map[string]recorded{}
	srv := newServer(t, rec)
	defer srv.Close()

	c := New(srv.URL, WithToken("t"))
	_, err := c.Predict(context.Background(), "bad", map[string]any{})
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("want *APIError, got %T: %v", err, err)
	}
	if apiErr.Status != 422 || apiErr.Code != "VALIDATION_FAILED" || apiErr.RequestID != "req_abc" {
		t.Fatalf("bad APIError: %+v", apiErr)
	}
	if len(apiErr.Details) != 1 || apiErr.Details[0].Field != "age" {
		t.Fatalf("bad details: %+v", apiErr.Details)
	}
}
