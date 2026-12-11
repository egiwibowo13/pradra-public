package secretstore

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// fakeCipher is a reversible transform for tests — it proves the seal/open
// round trip is wired, not that AES is correct (secret.Box has its own
// tests).
type fakeCipher struct{}

func (fakeCipher) Seal(pt []byte) ([]byte, error) {
	out := make([]byte, len(pt))
	for i, b := range pt {
		out[i] = b ^ 0x5a
	}
	return out, nil
}
func (fakeCipher) Open(ct []byte) ([]byte, error) { return fakeCipher{}.Seal(ct) }

// fakeRepo is an in-memory Repository.
type fakeRepo struct {
	secrets map[uuid.UUID]*Secret
	values  map[uuid.UUID][]byte
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{secrets: map[uuid.UUID]*Secret{}, values: map[uuid.UUID][]byte{}}
}

func (r *fakeRepo) Create(_ context.Context, in CreateInput, sealed []byte, h map[string]string) (*Secret, error) {
	for _, s := range r.secrets {
		if s.OrgID == in.OrgID && s.Name == in.Name {
			return nil, domerr.New(domerr.CodeConflict, "a secret with this name already exists in this organization")
		}
	}
	id := uuid.New()
	s := &Secret{ID: id, OrgID: in.OrgID, Name: in.Name, Type: in.Type, Hint: h, CreatedBy: in.CreatedBy}
	r.secrets[id] = s
	r.values[id] = sealed
	return s, nil
}

func (r *fakeRepo) GetByID(_ context.Context, id uuid.UUID) (*Secret, error) {
	s, ok := r.secrets[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "secret not found")
	}
	return s, nil
}

func (r *fakeRepo) List(_ context.Context, p ListParams) ([]*Secret, int, error) {
	var out []*Secret
	for _, s := range r.secrets {
		if s.OrgID != p.OrgID {
			continue
		}
		if p.Type != "" && s.Type != p.Type {
			continue
		}
		out = append(out, s)
	}
	return out, len(out), nil
}

func (r *fakeRepo) Rename(_ context.Context, id uuid.UUID, in RenameInput) (*Secret, error) {
	s, ok := r.secrets[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "secret not found")
	}
	s.Name = in.Name
	s.UpdatedBy = in.UpdatedBy
	return s, nil
}

func (r *fakeRepo) Rotate(_ context.Context, id uuid.UUID, sealed []byte, h map[string]string, updatedBy *uuid.UUID) (*Secret, error) {
	s, ok := r.secrets[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "secret not found")
	}
	r.values[id] = sealed
	s.Hint = h
	s.UpdatedBy = updatedBy
	now := time.Now().UTC()
	s.RotatedAt = &now
	return s, nil
}

func (r *fakeRepo) Delete(_ context.Context, id uuid.UUID) error {
	if _, ok := r.secrets[id]; !ok {
		return domerr.New(domerr.CodeNotFound, "secret not found")
	}
	delete(r.secrets, id)
	delete(r.values, id)
	return nil
}

func (r *fakeRepo) GetValue(_ context.Context, id uuid.UUID) ([]byte, error) {
	v, ok := r.values[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "secret not found")
	}
	return v, nil
}

func newTestService(t *testing.T) (*Service, *fakeRepo) {
	t.Helper()
	repo := newFakeRepo()
	svc := NewService(repo)
	svc.SetCipher(fakeCipher{})
	return svc, repo
}

func TestCreateSealsAndComputesHint(t *testing.T) {
	svc, _ := newTestService(t)
	orgID := uuid.New()
	s, err := svc.Create(context.Background(), CreateInput{
		OrgID: orgID, Name: "openai-key", Type: TypeLLMAPIKey,
		Payload: Payload{"api_key": "sk-abcd1234"},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if s.Hint["last4"] != "****1234" {
		t.Fatalf("hint last4 = %q", s.Hint["last4"])
	}
}

func TestCreateRequiresCipher(t *testing.T) {
	svc := NewService(newFakeRepo())
	_, err := svc.Create(context.Background(), CreateInput{
		OrgID: uuid.New(), Name: "x", Type: TypeLLMAPIKey, Payload: Payload{"api_key": "k"},
	})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("want CodeInvalidInput refusing no-cipher store, got %v", err)
	}
}

func TestCreateValidatesRequiredFieldsPerType(t *testing.T) {
	svc, _ := newTestService(t)
	orgID := uuid.New()
	cases := []struct {
		typ Type
		pl  Payload
	}{
		{TypeLLMAPIKey, Payload{}},
		{TypeDBCredential, Payload{"username": "u"}},    // password missing
		{TypeS3Credential, Payload{"access_key": "ak"}}, // secret_key missing
		{TypeOpaque, Payload{}},
	}
	for _, c := range cases {
		if _, err := svc.Create(context.Background(), CreateInput{
			OrgID: orgID, Name: "n-" + string(c.typ), Type: c.typ, Payload: c.pl,
		}); err == nil {
			t.Fatalf("type %s: expected validation error", c.typ)
		}
	}
}

func TestCreateDuplicateNameConflict(t *testing.T) {
	svc, _ := newTestService(t)
	orgID := uuid.New()
	in := CreateInput{OrgID: orgID, Name: "dup", Type: TypeOpaque, Payload: Payload{"value": "v"}}
	if _, err := svc.Create(context.Background(), in); err != nil {
		t.Fatalf("first create: %v", err)
	}
	_, err := svc.Create(context.Background(), in)
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("want CodeConflict, got %v", err)
	}
}

func TestResolveRoundTrip(t *testing.T) {
	svc, _ := newTestService(t)
	orgID := uuid.New()
	s, err := svc.Create(context.Background(), CreateInput{
		OrgID: orgID, Name: "k", Type: TypeLLMAPIKey, Payload: Payload{"api_key": "sk-live-xyz"},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	payload, err := svc.Resolve(context.Background(), s.ID, string(TypeLLMAPIKey))
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if payload["api_key"] != "sk-live-xyz" {
		t.Fatalf("resolved payload = %v", payload)
	}
}

func TestResolveTypeMismatchRefused(t *testing.T) {
	svc, _ := newTestService(t)
	s, err := svc.Create(context.Background(), CreateInput{
		OrgID: uuid.New(), Name: "k", Type: TypeDBCredential, Payload: Payload{"password": "p"},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	_, err = svc.Resolve(context.Background(), s.ID, string(TypeLLMAPIKey))
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("want type-mismatch CodeInvalidInput, got %v", err)
	}
}

func TestLookupReturnsOrgAndTypeWithoutCipher(t *testing.T) {
	svc, _ := newTestService(t)
	orgID := uuid.New()
	s, err := svc.Create(context.Background(), CreateInput{
		OrgID: orgID, Name: "k", Type: TypeLLMAPIKey, Payload: Payload{"api_key": "k"},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	// A fresh service with no cipher configured can still Lookup (metadata
	// only) — this is what lets a consumer validate a reference at save time
	// even when its own cipher isn't the one that sealed the value.
	noCipherSvc := NewService(&fakeRepo{secrets: map[uuid.UUID]*Secret{s.ID: s}, values: map[uuid.UUID][]byte{}})
	gotOrg, gotType, err := noCipherSvc.Lookup(context.Background(), s.ID)
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if gotOrg != orgID || gotType != string(TypeLLMAPIKey) {
		t.Fatalf("lookup = (%v, %v)", gotOrg, gotType)
	}
}

// countingCounter is a fake ReferenceCounter for the delete guard.
type countingCounter struct{ n int }

func (c countingCounter) CountBySecret(context.Context, uuid.UUID) (int, error) { return c.n, nil }

func TestDeleteRefusedWhileReferenced(t *testing.T) {
	svc, _ := newTestService(t)
	s, err := svc.Create(context.Background(), CreateInput{
		OrgID: uuid.New(), Name: "k", Type: TypeOpaque, Payload: Payload{"value": "v"},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	svc.AddReferenceCounter(countingCounter{n: 2})
	err = svc.Delete(context.Background(), s.ID)
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("want CodeConflict guard, got %v", err)
	}
	if _, getErr := svc.Get(context.Background(), s.ID); getErr != nil {
		t.Fatalf("secret should still exist after refused delete: %v", getErr)
	}
}

func TestDeleteAllowedWhenUnreferenced(t *testing.T) {
	svc, _ := newTestService(t)
	s, err := svc.Create(context.Background(), CreateInput{
		OrgID: uuid.New(), Name: "k", Type: TypeOpaque, Payload: Payload{"value": "v"},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	svc.AddReferenceCounter(countingCounter{n: 0})
	if err := svc.Delete(context.Background(), s.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := svc.Get(context.Background(), s.ID); err == nil {
		t.Fatal("expected not-found after delete")
	}
}

func TestRotateNeverGuardedByReferenceCount(t *testing.T) {
	svc, _ := newTestService(t)
	s, err := svc.Create(context.Background(), CreateInput{
		OrgID: uuid.New(), Name: "k", Type: TypeLLMAPIKey, Payload: Payload{"api_key": "old"},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	svc.AddReferenceCounter(countingCounter{n: 5})
	rotated, err := svc.Rotate(context.Background(), s.ID, RotateInput{Payload: Payload{"api_key": "new"}})
	if err != nil {
		t.Fatalf("rotate should never be guarded by reference count: %v", err)
	}
	if rotated.RotatedAt == nil {
		t.Fatal("rotated_at should be set")
	}
	payload, err := svc.Resolve(context.Background(), s.ID, string(TypeLLMAPIKey))
	if err != nil {
		t.Fatalf("resolve after rotate: %v", err)
	}
	if payload["api_key"] != "new" {
		t.Fatalf("payload after rotate = %v", payload)
	}
}

func TestSecretResponseNeverCarriesPayload(t *testing.T) {
	// Structural guarantee: Secret has no payload/value field at all, so this
	// is enforced at compile time, not runtime. This test just documents it
	// via reflection-free means: Hint only ever contains a masked/derived
	// value (already covered by TestCreateSealsAndComputesHint).
	svc, _ := newTestService(t)
	s, err := svc.Create(context.Background(), CreateInput{
		OrgID: uuid.New(), Name: "k", Type: TypeDBCredential,
		Payload: Payload{"username": "svc", "password": "hunter2"},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if s.Hint["username"] != "svc" {
		t.Fatalf("hint username = %q", s.Hint["username"])
	}
	if _, leaked := s.Hint["password"]; leaked {
		t.Fatal("hint must never carry the password")
	}
}
