package api_token

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/db"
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
		t.Skip("AIFORGE_DB_DSN not set; skipping api_token integration test")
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

func seedUser(t *testing.T, ctx context.Context, pool *db.Pool) uuid.UUID {
	t.Helper()
	id := uuid.New()
	email := "tok-it-" + id.String()[:8] + "@example.com"
	if _, err := pool.Exec(ctx,
		`INSERT INTO users (id, email, display_name, type) VALUES ($1, $2, 'Tok', 'standard')`,
		id, email); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM users WHERE id = $1", id) })
	return id
}

func TestRepoIssueListRevoke(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	uid := seedUser(t, ctx, pool)
	svc := NewService(r)

	res, err := svc.Issue(ctx, CreateInput{UserID: uid, Name: "ci", Scopes: []Scope{ScopeRead, ScopeWrite}})
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	if res.Token.ID == (uuid.UUID{}) {
		t.Fatal("empty token id")
	}
	if len(res.Token.Scopes) != 2 {
		t.Errorf("scopes = %v, want 2", res.Token.Scopes)
	}

	// Authenticate via DB lookup.
	gotUID, gotScopes, err := svc.Authenticate(ctx, res.Plaintext)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if gotUID != uid || len(gotScopes) != 2 {
		t.Errorf("authenticate returned uid=%v scopes=%v", gotUID, gotScopes)
	}

	// List returns the user's token (masked).
	list, err := svc.List(ctx, uid)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 1 {
		t.Errorf("len = %d, want 1", len(list))
	}

	// Revoke blocks further authentication.
	if err := svc.Revoke(ctx, res.Token.ID, uid); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if _, _, err := svc.Authenticate(ctx, res.Plaintext); err == nil {
		t.Fatal("revoked token should not authenticate")
	}
}

func TestRepoAuthenticateUnknownToken(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	svc := NewService(NewRepository(pool))
	if _, _, err := svc.Authenticate(ctx, "aif_deadbeef.nope"); err == nil {
		t.Fatal("expected error for unknown token")
	}
}

func TestRepoCreateUserNotFound(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	svc := NewService(NewRepository(pool))
	_, err := svc.Issue(ctx, CreateInput{UserID: uuid.New(), Name: "x", Scopes: []Scope{ScopeRead}})
	if err == nil {
		t.Fatal("expected error when user does not exist (FK violation)")
	}
}
