package httpserver

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The /public/* exemption must cover exactly the anonymous marketing reads and
// nothing else — a regression here silently un-authenticates real API routes.
func TestAuthPublicPathExemption(t *testing.T) {
	verify := func(context.Context, string) (Principal, error) {
		return Principal{}, errors.New("no token")
	}
	h := Auth(verify)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	cases := []struct {
		path string
		want int
	}{
		{"/api/v1/public/subscription-plans", http.StatusOK},
		{"/api/v1/auth/login", http.StatusOK},
		{"/api/v1/subscription-plans", http.StatusUnauthorized},
		{"/api/v1/organizations", http.StatusUnauthorized},
		// Not the exempt prefix: "public" must be a path segment, not a substring.
		{"/api/v1/publications", http.StatusUnauthorized},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, c.path, nil))
		if rec.Code != c.want {
			t.Errorf("%s: want %d, got %d", c.path, c.want, rec.Code)
		}
	}
}
