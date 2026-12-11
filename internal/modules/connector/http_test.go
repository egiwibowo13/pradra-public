package connector

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func testRouter(t *testing.T, repo Repository) (*chi.Mux, *Service) {
	t.Helper()
	svc := newTestService(t, repo, &fakeSink{}, &fakeAdapter{csv: "a,b\n1,2\n"})
	svc.SetAdapter(TypeS3, &fakeAdapter{csv: "a\n1\n"})
	r := chi.NewRouter()
	MountRoutes(r, svc)
	return r, svc
}

func doJSON(t *testing.T, r http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestHTTPCreateAndGet(t *testing.T) {
	repo := newFakeRepo()
	r, _ := testRouter(t, repo)
	ws := uuid.New()

	rec := doJSON(t, r, http.MethodPost, "/connectors", connectorRequest{
		WorkspaceID: ws, Name: "pg", Type: TypePostgres,
		Config: SourceConfig{Host: "h", Database: "d", Table: "t"},
		Secret: &Credential{Username: "u", Password: "p"},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", rec.Code, rec.Body.String())
	}
	// The response must never carry the secret back.
	if bytes.Contains(rec.Body.Bytes(), []byte("password")) || bytes.Contains(rec.Body.Bytes(), []byte(`"p"`)) {
		t.Fatalf("create response leaked secret: %s", rec.Body.String())
	}
	var created connectorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !created.Data.HasSecret {
		t.Fatal("has_secret should be true")
	}

	rec = doJSON(t, r, http.MethodGet, "/connectors/"+created.Data.ID.String(), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d", rec.Code)
	}
}

func TestHTTPListRequiresWorkspace(t *testing.T) {
	repo := newFakeRepo()
	r, _ := testRouter(t, repo)
	rec := doJSON(t, r, http.MethodGet, "/connectors", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("list without workspace_id = %d, want 400", rec.Code)
	}
}

func TestHTTPSyncAccepted(t *testing.T) {
	repo := newFakeRepo()
	r, svc := testRouter(t, repo)
	c, _ := svc.Create(context.Background(), UpsertInput{
		WorkspaceID: uuid.New(), Name: "pg", Type: TypePostgres,
		Config: SourceConfig{Host: "h", Database: "d", Table: "t"},
	})
	rec := doJSON(t, r, http.MethodPost, "/connectors/"+c.ID.String()+"/sync", nil)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("sync status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var sr syncResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &sr); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if sr.Data.Status != SyncPending && sr.Data.Status != SyncRunning {
		t.Fatalf("unexpected initial sync status %q", sr.Data.Status)
	}
}

func TestHTTPGetMissingConnector(t *testing.T) {
	repo := newFakeRepo()
	r, _ := testRouter(t, repo)
	rec := doJSON(t, r, http.MethodGet, "/connectors/"+uuid.New().String(), nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing connector = %d, want 404", rec.Code)
	}
}
