package api_token

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// fakeRepo is an in-memory Repository for unit-testing without a DB.
type fakeRepo struct {
	tokens     map[uuid.UUID]*APIToken // by id
	byHash     map[string]*APIToken
	userTokens map[uuid.UUID][]*APIToken
	createErr  error
	lastUsedID uuid.UUID
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{
		tokens:     map[uuid.UUID]*APIToken{},
		byHash:     map[string]*APIToken{},
		userTokens: map[uuid.UUID][]*APIToken{},
	}
}

func (f *fakeRepo) Create(ctx context.Context, in createInput) (*APIToken, error) {
	if f.createErr != nil {
		return nil, f.createErr
	}
	if _, dup := f.byHash[in.Hash]; dup {
		return nil, domerr.New(domerr.CodeConflict, "token already exists")
	}
	t := &APIToken{
		ID: uuid.New(), UserID: in.UserID, Name: in.Name, Prefix: in.Prefix,
		Scopes: in.Scopes, Status: StatusActive, ExpiresAt: in.ExpiresAt,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	f.tokens[t.ID] = t
	f.byHash[in.Hash] = t
	f.userTokens[in.UserID] = append(f.userTokens[in.UserID], t)
	return t, nil
}

func (f *fakeRepo) ListByUser(ctx context.Context, userID uuid.UUID) ([]*APIToken, error) {
	out := make([]*APIToken, 0, len(f.userTokens[userID]))
	for _, t := range f.userTokens[userID] {
		cp := *t
		out = append(out, &cp)
	}
	return out, nil
}

func (f *fakeRepo) GetByHash(ctx context.Context, hash string) (*APIToken, error) {
	t, ok := f.byHash[hash]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "token not found")
	}
	cp := *t
	return &cp, nil
}

func (f *fakeRepo) UpdateLastUsed(ctx context.Context, id uuid.UUID, at time.Time) error {
	f.lastUsedID = id
	return nil
}

func (f *fakeRepo) Revoke(ctx context.Context, id, userID uuid.UUID) error {
	t, ok := f.tokens[id]
	if !ok || t.UserID != userID || t.Status != StatusActive {
		return domerr.New(domerr.CodeNotFound, "token not found")
	}
	t.Status = StatusRevoked
	now := time.Now()
	t.RevokedAt = &now
	return nil
}

func TestIssueValidation(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	cases := []struct {
		name string
		in   CreateInput
	}{
		{"empty name", CreateInput{UserID: uuid.New(), Scopes: []Scope{ScopeRead}}},
		{"missing user", CreateInput{Name: "n", Scopes: []Scope{ScopeRead}}},
		{"bad scope", CreateInput{UserID: uuid.New(), Name: "n", Scopes: []Scope{"admin"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := svc.Issue(ctx, c.in); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestIssueReturnsPlaintextOnceAndAuthenticates(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	uid := uuid.New()
	res, err := svc.Issue(ctx, CreateInput{UserID: uid, Name: "ci", Scopes: []Scope{ScopeRead, ScopeWrite}})
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	if !strings.HasPrefix(res.Plaintext, TokenBrand) {
		t.Errorf("plaintext not branded: %q", res.Plaintext)
	}
	if !strings.Contains(res.Plaintext, ".") {
		t.Errorf("plaintext missing secret separator: %q", res.Plaintext)
	}
	// The persisted token must NOT contain the secret, only the prefix.
	if res.Token.Prefix == res.Plaintext {
		t.Error("prefix should not equal plaintext")
	}

	// Authenticate with the plaintext works.
	gotUID, gotScopes, err := svc.Authenticate(ctx, res.Plaintext)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if gotUID != uid {
		t.Errorf("uid = %v, want %v", gotUID, uid)
	}
	if len(gotScopes) != 2 {
		t.Errorf("scopes = %v, want 2", gotScopes)
	}

	// A wrong/garbage token is rejected.
	if _, _, err := svc.Authenticate(ctx, "aif_garbage.nope"); err == nil {
		t.Fatal("expected error for unknown token")
	}
	if _, _, err := svc.Authenticate(ctx, "not-aif"); err == nil {
		t.Fatal("expected error for non-branded token")
	}
}

func TestIssueDistinctTokens(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	uid := uuid.New()
	a, _ := svc.Issue(ctx, CreateInput{UserID: uid, Name: "a", Scopes: []Scope{ScopeRead}})
	b, _ := svc.Issue(ctx, CreateInput{UserID: uid, Name: "b", Scopes: []Scope{ScopeRead}})
	if a.Plaintext == b.Plaintext {
		t.Fatal("tokens must be distinct")
	}
}

func TestRevokeBlocksAuthentication(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	uid := uuid.New()
	res, _ := svc.Issue(ctx, CreateInput{UserID: uid, Name: "r", Scopes: []Scope{ScopeRead}})
	if err := svc.Revoke(ctx, res.Token.ID, uid); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if _, _, err := svc.Authenticate(ctx, res.Plaintext); err == nil {
		t.Fatal("revoked token should not authenticate")
	}
}

func TestRevokeNotFound(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	if err := svc.Revoke(ctx, uuid.New(), uuid.New()); err == nil {
		t.Fatal("expected not-found for unknown token")
	}
}

func TestListReturnsUserTokens(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	uid := uuid.New()
	other := uuid.New()
	svc.Issue(ctx, CreateInput{UserID: uid, Name: "a", Scopes: []Scope{ScopeRead}})
	svc.Issue(ctx, CreateInput{UserID: uid, Name: "b", Scopes: []Scope{ScopeRead}})
	svc.Issue(ctx, CreateInput{UserID: other, Name: "x", Scopes: []Scope{ScopeRead}})

	list, err := svc.List(ctx, uid)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 2 {
		t.Errorf("len = %d, want 2", len(list))
	}
	for _, tk := range list {
		if tk.UserID != uid {
			t.Errorf("isolation leak: token belongs to %v", tk.UserID)
		}
	}
}
