package featureflag

import (
	"context"
	"encoding/json"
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
		t.Skip("AIFORGE_DB_DSN not set; skipping featureflag repository integration test")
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
		"ff-"+suffix, "ff-"+suffix).Scan(&orgID); err != nil {
		t.Fatalf("insert organization: %v", err)
	}
	return orgID
}

func TestRepoFlagAndOverride(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	repo := NewRepository(pool)
	org := seedOrg(t, pool, ctx)
	key := "test_flag_" + uuid.NewString()[:8]

	// Define, then re-define keeps the same id (upsert on key).
	f1, err := repo.DefineFlag(ctx, DefineInput{Key: key, Type: TypeBoolean, DefaultValue: json.RawMessage("false")})
	if err != nil {
		t.Fatalf("define: %v", err)
	}
	f2, err := repo.DefineFlag(ctx, DefineInput{Key: key, Type: TypeBoolean, DefaultValue: json.RawMessage("false"), Description: "updated"})
	if err != nil {
		t.Fatalf("re-define: %v", err)
	}
	if f1.ID != f2.ID {
		t.Fatalf("re-define changed id: %s -> %s", f1.ID, f2.ID)
	}
	t.Cleanup(func() { _ = repo.DeleteFlag(ctx, key) })

	// No override yet.
	if ov, err := repo.GetOverride(ctx, org, key); err != nil || ov != nil {
		t.Fatalf("expected no override, got %s,%v", ov, err)
	}

	// Set, read back, then upsert to a new value.
	if err := repo.SetOverride(ctx, org, key, json.RawMessage("true"), nil); err != nil {
		t.Fatalf("set override: %v", err)
	}
	ov, err := repo.GetOverride(ctx, org, key)
	if err != nil || string(ov) != "true" {
		t.Fatalf("get override = %s,%v", ov, err)
	}
	if err := repo.SetOverride(ctx, org, key, json.RawMessage("false"), nil); err != nil {
		t.Fatalf("upsert override: %v", err)
	}
	ov, _ = repo.GetOverride(ctx, org, key)
	if string(ov) != "false" {
		t.Fatalf("upserted override = %s, want false", ov)
	}

	// Delete override; a second delete is NotFound.
	if err := repo.DeleteOverride(ctx, org, key); err != nil {
		t.Fatalf("delete override: %v", err)
	}
	if err := repo.DeleteOverride(ctx, org, key); domerr.As(err) == nil || domerr.As(err).Code != domerr.CodeNotFound {
		t.Fatalf("second delete = %v, want not_found", err)
	}
}

func TestRepoGetFlagNotFound(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	repo := NewRepository(pool)
	_, err := repo.GetFlag(ctx, "definitely_missing_"+uuid.NewString()[:8])
	if domerr.As(err) == nil || domerr.As(err).Code != domerr.CodeNotFound {
		t.Fatalf("get missing flag = %v, want not_found", err)
	}
}
