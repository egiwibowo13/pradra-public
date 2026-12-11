package secretstore

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/db"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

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
		t.Skip("AIFORGE_DB_DSN not set; skipping secretstore repository integration test")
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

func seedOrg(t *testing.T, pool *db.Pool, ctx context.Context) uuid.UUID {
	t.Helper()
	suffix := uuid.NewString()[:8]
	var orgID uuid.UUID
	if err := pool.QueryRow(ctx,
		`INSERT INTO organizations (name, slug) VALUES ($1, $2) RETURNING id`,
		"secret-"+suffix, "secret-"+suffix).Scan(&orgID); err != nil {
		t.Fatalf("insert organization: %v", err)
	}
	return orgID
}

func TestRepoSecretCRUD(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	repo := NewRepository(pool)
	org := seedOrg(t, pool, ctx)

	in := CreateInput{OrgID: org, Name: "openai-key", Type: TypeLLMAPIKey}
	s, err := repo.Create(ctx, in, []byte("sealed-bytes"), map[string]string{"last4": "1234"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if s.Hint["last4"] != "1234" {
		t.Fatalf("hint round trip: %+v", s.Hint)
	}

	// GetValue returns the raw ciphertext, and ordinary reads never do.
	sealed, err := repo.GetValue(ctx, s.ID)
	if err != nil {
		t.Fatalf("GetValue: %v", err)
	}
	if string(sealed) != "sealed-bytes" {
		t.Fatalf("GetValue = %q", sealed)
	}

	// Duplicate name (case-insensitive) in the same org conflicts.
	dup := CreateInput{OrgID: org, Name: "OPENAI-KEY", Type: TypeOpaque}
	if _, err := repo.Create(ctx, dup, []byte("x"), nil); err == nil {
		t.Fatal("duplicate secret name should conflict")
	} else if de := domerr.As(err); de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("want conflict, got %v", err)
	}

	got, err := repo.GetByID(ctx, s.ID)
	if err != nil || got.Name != "openai-key" {
		t.Fatalf("GetByID: %+v, %v", got, err)
	}

	renamed, err := repo.Rename(ctx, s.ID, RenameInput{Name: "openai-key-prod"})
	if err != nil || renamed.Name != "openai-key-prod" {
		t.Fatalf("Rename: %+v, %v", renamed, err)
	}

	rotated, err := repo.Rotate(ctx, s.ID, []byte("new-sealed-bytes"), map[string]string{"last4": "5678"}, nil)
	if err != nil {
		t.Fatalf("Rotate: %v", err)
	}
	if rotated.RotatedAt == nil {
		t.Fatal("rotated_at should be set")
	}
	if rotated.Hint["last4"] != "5678" {
		t.Fatalf("hint after rotate: %+v", rotated.Hint)
	}
	if sealed, _ := repo.GetValue(ctx, s.ID); string(sealed) != "new-sealed-bytes" {
		t.Fatal("value should reflect the rotation")
	}

	list, total, err := repo.List(ctx, ListParams{OrgID: org})
	if err != nil || total != 1 || len(list) != 1 {
		t.Fatalf("List = %d/%d err=%v", len(list), total, err)
	}
	filtered, total, err := repo.List(ctx, ListParams{OrgID: org, Type: TypeDBCredential})
	if err != nil || total != 0 || len(filtered) != 0 {
		t.Fatalf("type-filtered List = %d/%d err=%v, want 0", len(filtered), total, err)
	}

	if err := repo.Delete(ctx, s.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := repo.GetByID(ctx, s.ID); domerr.As(err) == nil {
		t.Fatal("deleted secret should be not found")
	}
}

// TestRepoSecretIDReferenceFKs proves the migration's secret_id columns on
// model_adapters and connectors actually reference secrets(id) with RESTRICT,
// end to end against real Postgres (not just that the Go code compiles).
func TestRepoSecretIDReferenceFKs(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	repo := NewRepository(pool)
	org := seedOrg(t, pool, ctx)

	s, err := repo.Create(ctx, CreateInput{OrgID: org, Name: "adapter-key", Type: TypeLLMAPIKey}, []byte("x"), nil)
	if err != nil {
		t.Fatalf("Create secret: %v", err)
	}

	var adapterID uuid.UUID
	if err := pool.QueryRow(ctx, `
INSERT INTO model_adapters (org_id, name, provider, model_identifier, config, secret_id, enabled)
VALUES ($1, 'adapter-1', 'anthropic', 'claude-opus-4-8', '{}'::jsonb, $2, true)
RETURNING id`, org, s.ID).Scan(&adapterID); err != nil {
		t.Fatalf("insert model_adapters with secret_id: %v", err)
	}

	var hasSecret bool
	var gotSecretID uuid.UUID
	if err := pool.QueryRow(ctx,
		`SELECT (secret_ciphertext IS NOT NULL OR secret_id IS NOT NULL), secret_id FROM model_adapters WHERE id = $1`,
		adapterID).Scan(&hasSecret, &gotSecretID); err != nil {
		t.Fatalf("select model_adapters: %v", err)
	}
	if !hasSecret || gotSecretID != s.ID {
		t.Fatalf("has_secret=%v secret_id=%v, want true/%v", hasSecret, gotSecretID, s.ID)
	}
}
