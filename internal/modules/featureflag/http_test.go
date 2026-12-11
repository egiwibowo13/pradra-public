package featureflag

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func testRouter() (*chi.Mux, *Service) {
	svc := NewService(newFakeRepo())
	r := chi.NewRouter()
	MountRoutes(r, svc, nil) // nil authz: RBAC bypassed for the handler tests
	return r, svc
}

func doJSON(t *testing.T, r http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestHTTPDefineAndListForOrg(t *testing.T) {
	r, _ := testRouter()
	org := uuid.New()

	rec := doJSON(t, r, http.MethodPost, "/feature-flags",
		DefineInput{Key: "workflow_engine", Type: TypeBoolean, Description: "P-121 gate"})
	if rec.Code != http.StatusOK {
		t.Fatalf("define = %d, body=%s", rec.Code, rec.Body.String())
	}

	rec = doJSON(t, r, http.MethodGet, "/organizations/"+org.String()+"/feature-flags", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d", rec.Code)
	}
	var lst resolutionListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &lst); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(lst.Data) != 1 || lst.Data[0].Enabled {
		t.Fatalf("expected one flag, off by default; got %+v", lst.Data)
	}
}

func TestHTTPSetAndUnsetOverride(t *testing.T) {
	r, _ := testRouter()
	org := uuid.New()
	doJSON(t, r, http.MethodPost, "/feature-flags", DefineInput{Key: "workflow_engine", Type: TypeBoolean})

	path := "/organizations/" + org.String() + "/feature-flags/workflow_engine"
	rec := doJSON(t, r, http.MethodPut, path, overrideRequest{Value: json.RawMessage("true")})
	if rec.Code != http.StatusOK {
		t.Fatalf("set = %d, body=%s", rec.Code, rec.Body.String())
	}
	var res resolutionResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	if !res.Data.Enabled || !res.Data.Overridden {
		t.Fatalf("override should be enabled+overridden: %+v", res.Data)
	}

	rec = doJSON(t, r, http.MethodDelete, path, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("unset = %d", rec.Code)
	}
	// Second unset is a 404 (nothing to remove).
	rec = doJSON(t, r, http.MethodDelete, path, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("second unset = %d, want 404", rec.Code)
	}
}

func TestHTTPSetOverrideRejectsBadValue(t *testing.T) {
	r, _ := testRouter()
	org := uuid.New()
	doJSON(t, r, http.MethodPost, "/feature-flags", DefineInput{Key: "workflow_engine", Type: TypeBoolean})

	path := "/organizations/" + org.String() + "/feature-flags/workflow_engine"
	rec := doJSON(t, r, http.MethodPut, path, overrideRequest{Value: json.RawMessage(`"nope"`)})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad value = %d, want 422; body=%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPSetOverrideUnknownFlag404(t *testing.T) {
	r, _ := testRouter()
	org := uuid.New()
	path := "/organizations/" + org.String() + "/feature-flags/ghost"
	rec := doJSON(t, r, http.MethodPut, path, overrideRequest{Value: json.RawMessage("true")})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown flag = %d, want 404", rec.Code)
	}
}
