package organization

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/db"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// testDSN returns the integration-test DSN from the environment, or "" to skip.
func testDSN() string {
	if v := os.Getenv("AIFORGE_DB_DSN"); v != "" {
		return v
	}
	return os.Getenv("TEST_DB_DSN")
}

func skipIfNoDB(t *testing.T) (*db.Pool, context.Context) {
	t.Helper()
	d := testDSN()
	if d == "" {
		t.Skip("AIFORGE_DB_DSN not set; skipping organization integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	pool, err := db.New(ctx, d)
	if err != nil {
		t.Fatalf("db.New: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool, ctx
}

// uniqueSlug returns a slug unique per test invocation to avoid collisions with
// leftover data from previous runs.
func uniqueSlug(prefix string) string {
	return prefix + "-" + uuid.NewString()[:8]
}

// cleanupOrg hard-deletes the row with the given id so tests are idempotent.
func cleanupOrg(ctx context.Context, pool *db.Pool, id uuid.UUID) {
	if id == (uuid.UUID{}) {
		return
	}
	_, _ = pool.Exec(ctx, "DELETE FROM organizations WHERE id = $1", id)
}

func TestRepoCreateGet(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	slug := uniqueSlug("acme")

	o, err := r.Create(ctx, CreateInput{
		Name:   "Acme",
		Slug:   slug,
		Config: map[string]any{"region": "us-east"},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { cleanupOrg(ctx, pool, o.ID) })

	if o.ID == (uuid.UUID{}) {
		t.Fatal("empty id")
	}
	if o.Status != StatusProvisioned {
		t.Errorf("status = %q, want provisioned", o.Status)
	}
	if o.Config["region"] != "us-east" {
		t.Errorf("config.region = %v, want us-east", o.Config["region"])
	}

	got, err := r.GetByID(ctx, o.ID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got.Slug != slug {
		t.Errorf("slug = %q, want %q", got.Slug, slug)
	}
}

func TestRepoCreateSlugConflict(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	slug := uniqueSlug("dup")

	o, err := r.Create(ctx, CreateInput{Name: "Dup", Slug: slug})
	if err != nil {
		t.Fatalf("first Create: %v", err)
	}
	t.Cleanup(func() { cleanupOrg(ctx, pool, o.ID) })

	_, err = r.Create(ctx, CreateInput{Name: "Dup Two", Slug: slug})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("expected conflict, got %v", err)
	}
}

func TestRepoGetNotFound(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)

	_, err := r.GetByID(ctx, uuid.New())
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found, got %v", err)
	}
}

func TestRepoListAndPagination(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)

	prefix := uniqueSlug("pg")
	var ids []uuid.UUID
	for i := 0; i < 3; i++ {
		o, err := r.Create(ctx, CreateInput{Name: prefix, Slug: prefix + "-" + string(rune('a'+i))})
		if err != nil {
			t.Fatalf("Create %d: %v", i, err)
		}
		ids = append(ids, o.ID)
	}
	t.Cleanup(func() {
		for _, id := range ids {
			cleanupOrg(ctx, pool, id)
		}
	})

	orgs, total, err := r.List(ctx, ListParams{Page: 1, PageSize: 2})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total < 3 {
		t.Errorf("total = %d, want >= 3", total)
	}
	if len(orgs) != 2 {
		t.Errorf("page size = %d, want 2", len(orgs))
	}

	// Status filter narrows to provisioned (the state newly-created orgs are in).
	orgs, total, err = r.List(ctx, ListParams{Page: 1, PageSize: 100, Status: StatusProvisioned})
	if err != nil {
		t.Fatalf("List by status: %v", err)
	}
	if total < 3 {
		t.Errorf("provisioned total = %d, want >= 3", total)
	}
	for _, o := range orgs {
		if o.Status != StatusProvisioned {
			t.Errorf("status = %q, want provisioned", o.Status)
		}
	}
}

func TestRepoUpdate(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	slug := uniqueSlug("upd")

	o, err := r.Create(ctx, CreateInput{Name: "Upd", Slug: slug})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { cleanupOrg(ctx, pool, o.ID) })

	newName := "Upd Co"
	newCfg := map[string]any{"k": "v"}
	got, err := r.Update(ctx, o.ID, UpdateInput{Name: &newName, Config: &newCfg})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if got.Name != "Upd Co" {
		t.Errorf("name = %q, want Upd Co", got.Name)
	}
	if got.Config["k"] != "v" {
		t.Errorf("config.k = %v, want v", got.Config["k"])
	}
}

func TestRepoLifecycleAndDelete(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	slug := uniqueSlug("lc")

	o, err := r.Create(ctx, CreateInput{Name: "LC", Slug: slug})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { cleanupOrg(ctx, pool, o.ID) })

	o, err = r.UpdateStatus(ctx, o.ID, StatusActive)
	if err != nil || o.Status != StatusActive {
		t.Fatalf("activate: %v status=%q", err, o.Status)
	}

	if err := r.Delete(ctx, o.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	// Soft-deleted orgs are not retrievable via GetByID.
	_, err = r.GetByID(ctx, o.ID)
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found after delete, got %v", err)
	}
}
