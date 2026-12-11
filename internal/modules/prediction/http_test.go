package prediction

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

// newTestRouter wraps the routes with a middleware that injects an
// authenticated principal, mimicking the /api/v1 auth middleware.
func newTestRouter(svc *Service) http.Handler {
	return newTestRouterWithPrincipal(svc, httpserver.Principal{UserID: uuid.New().String()})
}

func newTestRouterWithPrincipal(svc *Service, p httpserver.Principal) http.Handler {
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			next.ServeHTTP(w, req.WithContext(httpserver.WithPrincipal(req.Context(), p)))
		})
	})
	r.Route("/api/v1", func(r chi.Router) {
		MountRoutes(r, svc)
	})
	return r
}

func do(t *testing.T, h http.Handler, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var r *http.Request
	if body != nil {
		b, _ := json.Marshal(body)
		r = httptest.NewRequest(method, target, bytes.NewReader(b))
		r.Header.Set("Content-Type", "application/json")
	} else {
		r = httptest.NewRequest(method, target, nil)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func httpSvc(t *testing.T, pred Predictor) (*Service, uuid.UUID) {
	t.Helper()
	svc := NewService()
	svc.SetCapabilitySource(&fakeCaps{cap: contractCap()})
	if pred != nil {
		svc.SetPredictor(pred)
	}
	capID := uuid.New()
	if err := svc.Register(context.Background(), capID, uuid.New(), "/api/v1/predict/"+capID.String(), "models/x/y.bin"); err != nil {
		t.Fatalf("Register: %v", err)
	}
	return svc, capID
}

func TestHTTPPredict_Valid(t *testing.T) {
	svc, capID := httpSvc(t, &echoPredictor{})
	h := newTestRouter(svc)

	rec := do(t, h, http.MethodPost, "/api/v1/predict/"+capID.String(),
		map[string]any{"inputs": map[string]any{"age": 30, "label": "y"}})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Data PredictResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Data.Outputs["label"] != "y" {
		t.Fatalf("outputs = %+v", body.Data.Outputs)
	}
}

func TestHTTPPredict_Invalid422WithDetails(t *testing.T) {
	svc, capID := httpSvc(t, &echoPredictor{})
	h := newTestRouter(svc)

	rec := do(t, h, http.MethodPost, "/api/v1/predict/"+capID.String(),
		map[string]any{"inputs": map[string]any{"age": "bad"}})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422; body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Details []struct {
				Field string `json:"field"`
				Issue string `json:"issue"`
			} `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Error.Code != "VALIDATION_FAILED" || len(body.Error.Details) == 0 {
		t.Fatalf("error = %+v, want VALIDATION_FAILED with details", body.Error)
	}
	if body.Error.Details[0].Field != "inputs.age" {
		t.Fatalf("field = %q, want inputs.age", body.Error.Details[0].Field)
	}
}

func TestHTTPPredict_NotDeployed404(t *testing.T) {
	svc, _ := httpSvc(t, &echoPredictor{})
	h := newTestRouter(svc)

	rec := do(t, h, http.MethodPost, "/api/v1/predict/"+uuid.New().String(),
		map[string]any{"inputs": map[string]any{"age": 1}})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestHTTPPredict_NoRuntime503(t *testing.T) {
	svc, capID := httpSvc(t, nil) // no predictor
	h := newTestRouter(svc)

	rec := do(t, h, http.MethodPost, "/api/v1/predict/"+capID.String(),
		map[string]any{"inputs": map[string]any{"age": 1}})
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503; body=%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPPredict_Unauthenticated401(t *testing.T) {
	svc, capID := httpSvc(t, &echoPredictor{})
	h := newTestRouterWithPrincipal(svc, httpserver.Principal{}) // no user

	rec := do(t, h, http.MethodPost, "/api/v1/predict/"+capID.String(),
		map[string]any{"inputs": map[string]any{"age": 1}})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestHTTPListRoutes(t *testing.T) {
	svc, _ := httpSvc(t, &echoPredictor{})
	h := newTestRouter(svc)

	rec := do(t, h, http.MethodGet, "/api/v1/predict", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var body struct {
		Data []Route `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Data) != 1 {
		t.Fatalf("routes = %d, want 1", len(body.Data))
	}
}
