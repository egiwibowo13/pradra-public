package db_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/aiforge/aiforge/internal/pkg/db"
	"github.com/jackc/pgx/v5"
)

// dsn returns the test DSN from the environment, or "" to skip integration
// tests when no database is available.
func dsn() string {
	if v := os.Getenv("AIFORGE_DB_DSN"); v != "" {
		return v
	}
	// Fallback for local `go test` against the compose stack.
	if v := os.Getenv("TEST_DB_DSN"); v != "" {
		return v
	}
	return ""
}

func skipIfNoDB(t *testing.T) string {
	t.Helper()
	d := dsn()
	if d == "" {
		t.Skip("AIFORGE_DB_DSN not set; skipping db integration test")
	}
	return d
}

func TestNewEmptyDSN(t *testing.T) {
	if _, err := db.New(context.Background(), ""); err == nil {
		t.Fatal("expected error for empty DSN, got nil")
	}
}

func TestNewBadDSN(t *testing.T) {
	// Parseable but unreachable: pgxpool parses host but Ping should fail.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := db.New(ctx, "postgres://nobody:nopass@127.0.0.1:1/aiforge?sslmode=disable&connect_timeout=2")
	if err == nil {
		t.Fatal("expected error for unreachable DSN, got nil")
	}
}

func TestPoolHealthAndQuery(t *testing.T) {
	d := skipIfNoDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pool, err := db.New(ctx, d)
	if err != nil {
		t.Fatalf("db.New: %v", err)
	}
	defer pool.Close()

	if err := pool.Health(ctx); err != nil {
		t.Fatalf("Health: %v", err)
	}

	var dbName string
	if err := pool.QueryRow(ctx, "SELECT current_database()").Scan(&dbName); err != nil {
		t.Fatalf("current_database: %v", err)
	}
	if dbName == "" {
		t.Fatal("empty current_database()")
	}
}

// TestCoreTablesPresent verifies migration 0001 has been applied (run
// `make migrate-up` first) and the ten core tables exist.
func TestCoreTablesPresent(t *testing.T) {
	d := skipIfNoDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pool, err := db.New(ctx, d)
	if err != nil {
		t.Fatalf("db.New: %v", err)
	}
	defer pool.Close()

	want := []string{
		"users", "organizations", "roles", "permissions", "role_permissions",
		"workspaces", "workspace_members", "user_roles", "api_tokens", "audit_logs",
	}
	rows, err := pool.Query(ctx, `
        SELECT table_name
        FROM information_schema.tables
        WHERE table_schema = 'public'
          AND table_type = 'BASE TABLE'`)
	if err != nil {
		t.Fatalf("query tables: %v", err)
	}
	defer rows.Close()

	got := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan: %v", err)
		}
		got[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows.Err: %v", err)
	}

	for _, w := range want {
		if !got[w] {
			t.Errorf("core table %q missing — run `make migrate-up` first", w)
		}
	}
}

// TestInTxCommitAndRollback exercises the transaction helper: a returning
// fn commits and the row persists; a failing fn rolls back and leaves no row.
func TestInTxCommitAndRollback(t *testing.T) {
	d := skipIfNoDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	pool, err := db.New(ctx, d)
	if err != nil {
		t.Fatalf("db.New: %v", err)
	}
	defer pool.Close()

	email := "tx-test+aiforge@example.com"
	cleanup := func() {
		_, _ = pool.Exec(ctx, "DELETE FROM users WHERE email = $1", email)
	}
	cleanup()
	defer cleanup()

	insert := func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
            INSERT INTO users (email, display_name)
            VALUES ($1, 'tx test')`, email)
		return err
	}

	// Commit path.
	if err := pool.InTx(ctx, insert); err != nil {
		t.Fatalf("InTx commit: %v", err)
	}
	var n int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM users WHERE email = $1", email).Scan(&n); err != nil {
		t.Fatalf("count after commit: %v", err)
	}
	if n != 1 {
		t.Fatalf("expected 1 row after commit, got %d", n)
	}

	// Rollback path: force an error after the insert so the tx rolls back.
	rb := func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
            INSERT INTO users (email, display_name)
            VALUES ($1, 'tx test rb')`, email); err != nil {
			return err
		}
		return errors.New("forced failure")
	}
	if err := pool.InTx(ctx, rb); err == nil {
		t.Fatal("expected InTx to return the forced error")
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM users WHERE email = $1", email).Scan(&n); err != nil {
		t.Fatalf("count after rollback: %v", err)
	}
	if n != 1 {
		t.Fatalf("expected 1 row (committed earlier) after rollback, got %d", n)
	}
}
