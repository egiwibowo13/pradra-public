package modeladapter

import (
	"context"
	"testing"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// fakeCipher is a reversible transform for tests — it proves the seal/open round
// trip is wired, not that AES is correct (secret.Box has its own tests).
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
	adapters map[uuid.UUID]*ModelAdapter
	secrets  map[uuid.UUID][]byte
	pins     map[string]*Pin // key: capID|version
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{
		adapters: map[uuid.UUID]*ModelAdapter{},
		secrets:  map[uuid.UUID][]byte{},
		pins:     map[string]*Pin{},
	}
}

func pinKey(cap uuid.UUID, v int) string { return cap.String() + "|" + string(rune(v)) }

func (r *fakeRepo) Create(_ context.Context, in UpsertInput, sealed []byte) (*ModelAdapter, error) {
	id := uuid.New()
	m := &ModelAdapter{
		ID: id, OrgID: in.OrgID, Name: in.Name, Description: in.Description,
		Provider: in.Provider, ModelIdentifier: in.ModelIdentifier, Config: in.Config,
		HasSecret: len(sealed) > 0 || in.SecretID != nil, SecretID: in.SecretID,
		Enabled: in.Enabled, Deprecated: in.Deprecated,
		DeprecationNote: in.DeprecationNote, CreatedBy: in.CreatedBy,
	}
	r.adapters[id] = m
	if len(sealed) > 0 {
		r.secrets[id] = sealed
	}
	return m, nil
}

func (r *fakeRepo) Update(_ context.Context, id uuid.UUID, in UpsertInput, sealed []byte, replace bool, by *uuid.UUID) (*ModelAdapter, error) {
	m, ok := r.adapters[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "adapter not found")
	}
	m.Name, m.Description, m.Provider, m.ModelIdentifier, m.Config = in.Name, in.Description, in.Provider, in.ModelIdentifier, in.Config
	m.Enabled, m.Deprecated, m.DeprecationNote, m.UpdatedBy = in.Enabled, in.Deprecated, in.DeprecationNote, by
	if in.SecretID != nil {
		m.SecretID = in.SecretID
	}
	if replace {
		if len(sealed) > 0 {
			r.secrets[id] = sealed
		} else {
			delete(r.secrets, id)
		}
	}
	m.HasSecret = len(r.secrets[id]) > 0 || m.SecretID != nil
	return m, nil
}

func (r *fakeRepo) CountBySecretID(_ context.Context, secretID uuid.UUID) (int, error) {
	n := 0
	for _, m := range r.adapters {
		if m.SecretID != nil && *m.SecretID == secretID {
			n++
		}
	}
	return n, nil
}

func (r *fakeRepo) GetByID(_ context.Context, id uuid.UUID) (*ModelAdapter, error) {
	m, ok := r.adapters[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "adapter not found")
	}
	return m, nil
}

func (r *fakeRepo) List(_ context.Context, p ListParams) ([]*ModelAdapter, int, error) {
	var out []*ModelAdapter
	for _, m := range r.adapters {
		if m.OrgID == p.OrgID {
			out = append(out, m)
		}
	}
	return out, len(out), nil
}

func (r *fakeRepo) Delete(_ context.Context, id uuid.UUID) error {
	if _, ok := r.adapters[id]; !ok {
		return domerr.New(domerr.CodeNotFound, "adapter not found")
	}
	delete(r.adapters, id)
	delete(r.secrets, id)
	return nil
}

func (r *fakeRepo) GetSecret(_ context.Context, id uuid.UUID) ([]byte, error) {
	return r.secrets[id], nil
}

func (r *fakeRepo) UpsertPin(_ context.Context, in PinInput, provider Provider, model string) (*Pin, error) {
	p := &Pin{
		ID: uuid.New(), CapabilityID: in.CapabilityID, CapabilityVersion: in.CapabilityVersion,
		AdapterID: in.AdapterID, Provider: provider, ModelIdentifier: model, CreatedBy: in.CreatedBy,
	}
	r.pins[pinKey(in.CapabilityID, in.CapabilityVersion)] = p
	return p, nil
}

func (r *fakeRepo) GetPin(_ context.Context, cap uuid.UUID, v int) (*Pin, error) {
	p, ok := r.pins[pinKey(cap, v)]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "no model pin for this capability version")
	}
	return p, nil
}

func (r *fakeRepo) DeletePin(_ context.Context, cap uuid.UUID, v int) error {
	k := pinKey(cap, v)
	if _, ok := r.pins[k]; !ok {
		return domerr.New(domerr.CodeNotFound, "no model pin for this capability version")
	}
	delete(r.pins, k)
	return nil
}

func (r *fakeRepo) AdapterHasPins(_ context.Context, id uuid.UUID) (bool, error) {
	for _, p := range r.pins {
		if p.AdapterID == id {
			return true, nil
		}
	}
	return false, nil
}

func newService(repo Repository) *Service {
	s := NewService(repo)
	s.SetCipher(fakeCipher{})
	return s
}

func codeOf(err error) domerr.Code {
	if de := domerr.As(err); de != nil {
		return de.Code
	}
	return ""
}

func TestCreateSealsSecretAndHidesIt(t *testing.T) {
	repo := newFakeRepo()
	s := newService(repo)
	m, err := s.Create(context.Background(), UpsertInput{
		OrgID: uuid.New(), Name: "claude", Provider: ProviderAnthropic,
		ModelIdentifier: "claude-opus-4-8", Secret: &Credential{APIKey: "sk-abc"}, Enabled: true,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !m.HasSecret {
		t.Error("HasSecret should be true")
	}
	// The stored blob must be ciphertext, not the plaintext key.
	if string(repo.secrets[m.ID]) == `{"api_key":"sk-abc"}` {
		t.Error("secret stored in the clear")
	}
}

func TestCreateClosedProviderRequiresKey(t *testing.T) {
	s := newService(newFakeRepo())
	_, err := s.Create(context.Background(), UpsertInput{
		OrgID: uuid.New(), Name: "x", Provider: ProviderOpenAI, ModelIdentifier: "gpt-4o", Enabled: true,
	})
	if codeOf(err) != domerr.CodeInvalidInput {
		t.Fatalf("want invalid-input, got %v", err)
	}
}

func TestCreateRejectsMissingModelIdentifier(t *testing.T) {
	s := newService(newFakeRepo())
	_, err := s.Create(context.Background(), UpsertInput{
		OrgID: uuid.New(), Name: "x", Provider: ProviderSelfHosted, Config: AdapterConfig{BaseURL: "http://x"}, Enabled: true,
	})
	if codeOf(err) != domerr.CodeInvalidInput {
		t.Fatalf("want invalid-input for missing model_identifier, got %v", err)
	}
}

func TestResolveDecryptsAndBuilds(t *testing.T) {
	repo := newFakeRepo()
	s := newService(repo)
	doer := &mockDoer{status: 200, body: `{"model":"claude-opus-4-8","content":[{"type":"text","text":"ok"}],"usage":{}}`}
	s.SetHTTPDoer(doer)
	m, _ := s.Create(context.Background(), UpsertInput{
		OrgID: uuid.New(), Name: "claude", Provider: ProviderAnthropic,
		ModelIdentifier: "claude-opus-4-8", Secret: &Credential{APIKey: "sk-live"}, Enabled: true,
	})
	a, meta, err := s.Resolve(context.Background(), m.ID)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if meta.ModelIdentifier != "claude-opus-4-8" {
		t.Errorf("meta model = %q", meta.ModelIdentifier)
	}
	if _, err := a.Generate(context.Background(), GenerateRequest{ModelIdentifier: "claude-opus-4-8", Prompt: "hi"}); err != nil {
		t.Fatalf("Generate through resolved adapter: %v", err)
	}
	// Decrypted key reached the header.
	if doer.lastReq.Header.Get("x-api-key") != "sk-live" {
		t.Errorf("decrypted key did not reach header")
	}
}

func TestResolveRefusesDisabled(t *testing.T) {
	s := newService(newFakeRepo())
	m, _ := s.Create(context.Background(), UpsertInput{
		OrgID: uuid.New(), Name: "x", Provider: ProviderSelfHosted,
		ModelIdentifier: "llama", Config: AdapterConfig{BaseURL: "http://x"}, Enabled: false,
	})
	if _, _, err := s.Resolve(context.Background(), m.ID); codeOf(err) != domerr.CodeInvalidInput {
		t.Fatalf("want invalid-input for disabled adapter, got %v", err)
	}
}

func TestPinSnapshotsAndScopesOrg(t *testing.T) {
	s := newService(newFakeRepo())
	orgA := uuid.New()
	m, _ := s.Create(context.Background(), UpsertInput{
		OrgID: orgA, Name: "claude", Provider: ProviderAnthropic,
		ModelIdentifier: "claude-opus-4-8", Secret: &Credential{APIKey: "k"}, Enabled: true,
	})
	capID := uuid.New()
	pin, err := s.Pin(context.Background(), orgA, PinInput{CapabilityID: capID, AdapterID: m.ID})
	if err != nil {
		t.Fatalf("Pin: %v", err)
	}
	if pin.ModelIdentifier != "claude-opus-4-8" || pin.Provider != ProviderAnthropic {
		t.Errorf("pin did not snapshot identifier/provider: %+v", pin)
	}

	// Another org cannot pin against org A's adapter — answered as not-found.
	if _, err := s.Pin(context.Background(), uuid.New(), PinInput{CapabilityID: uuid.New(), AdapterID: m.ID}); codeOf(err) != domerr.CodeNotFound {
		t.Fatalf("cross-org pin want not-found, got %v", err)
	}
}

func TestDeleteRefusedWhilePinned(t *testing.T) {
	s := newService(newFakeRepo())
	org := uuid.New()
	m, _ := s.Create(context.Background(), UpsertInput{
		OrgID: org, Name: "claude", Provider: ProviderAnthropic,
		ModelIdentifier: "claude-opus-4-8", Secret: &Credential{APIKey: "k"}, Enabled: true,
	})
	if _, err := s.Pin(context.Background(), org, PinInput{CapabilityID: uuid.New(), AdapterID: m.ID}); err != nil {
		t.Fatalf("Pin: %v", err)
	}
	if err := s.Delete(context.Background(), m.ID); codeOf(err) != domerr.CodeConflict {
		t.Fatalf("want conflict deleting pinned adapter, got %v", err)
	}
}

// fakeSecretStore is a fake secretstore.Service for the secret_id path.
type fakeSecretStore struct {
	orgOf   map[uuid.UUID]uuid.UUID
	typeOf  map[uuid.UUID]string
	payload map[uuid.UUID]map[string]string
}

func newFakeSecretStore() *fakeSecretStore {
	return &fakeSecretStore{
		orgOf: map[uuid.UUID]uuid.UUID{}, typeOf: map[uuid.UUID]string{},
		payload: map[uuid.UUID]map[string]string{},
	}
}

func (f *fakeSecretStore) add(id, org uuid.UUID, typ string, payload map[string]string) {
	f.orgOf[id], f.typeOf[id], f.payload[id] = org, typ, payload
}

func (f *fakeSecretStore) Lookup(_ context.Context, id uuid.UUID) (uuid.UUID, string, error) {
	org, ok := f.orgOf[id]
	if !ok {
		return uuid.UUID{}, "", domerr.New(domerr.CodeNotFound, "secret not found")
	}
	return org, f.typeOf[id], nil
}

func (f *fakeSecretStore) Resolve(_ context.Context, id uuid.UUID, expectedType string) (map[string]string, error) {
	typ, ok := f.typeOf[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "secret not found")
	}
	if typ != expectedType {
		return nil, domerr.New(domerr.CodeInvalidInput, "type mismatch")
	}
	return f.payload[id], nil
}

func TestCreateWithSecretIDResolvesFromStore(t *testing.T) {
	s := newService(newFakeRepo())
	store := newFakeSecretStore()
	s.SetSecretStore(store)
	org := uuid.New()
	secretID := uuid.New()
	store.add(secretID, org, secretTypeLLMAPIKey, map[string]string{"api_key": "sk-from-store"})

	m, err := s.Create(context.Background(), UpsertInput{
		OrgID: org, Name: "claude", Provider: ProviderAnthropic,
		ModelIdentifier: "claude-opus-4-8", SecretID: &secretID, Enabled: true,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !m.HasSecret || m.SecretID == nil || *m.SecretID != secretID {
		t.Fatalf("adapter should reference the secret: %+v", m)
	}
	adapter, _, err := s.Resolve(context.Background(), m.ID)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if adapter == nil {
		t.Fatal("Resolve returned nil adapter")
	}
}

func TestCreateWithSecretIDCrossOrgRefused(t *testing.T) {
	s := newService(newFakeRepo())
	store := newFakeSecretStore()
	s.SetSecretStore(store)
	otherOrg := uuid.New()
	secretID := uuid.New()
	store.add(secretID, otherOrg, secretTypeLLMAPIKey, map[string]string{"api_key": "k"})

	_, err := s.Create(context.Background(), UpsertInput{
		OrgID: uuid.New(), Name: "claude", Provider: ProviderAnthropic,
		ModelIdentifier: "claude-opus-4-8", SecretID: &secretID, Enabled: true,
	})
	if codeOf(err) != domerr.CodeNotFound {
		t.Fatalf("want not-found for cross-org secret reference, got %v", err)
	}
}

func TestCreateWithSecretIDWrongTypeRefused(t *testing.T) {
	s := newService(newFakeRepo())
	store := newFakeSecretStore()
	s.SetSecretStore(store)
	org := uuid.New()
	secretID := uuid.New()
	store.add(secretID, org, "db_credential", map[string]string{"password": "p"})

	_, err := s.Create(context.Background(), UpsertInput{
		OrgID: org, Name: "claude", Provider: ProviderAnthropic,
		ModelIdentifier: "claude-opus-4-8", SecretID: &secretID, Enabled: true,
	})
	if codeOf(err) != domerr.CodeInvalidInput {
		t.Fatalf("want invalid-input for wrong secret type, got %v", err)
	}
}

func TestCountBySecretDelegatesToRepo(t *testing.T) {
	repo := newFakeRepo()
	s := newService(repo)
	store := newFakeSecretStore()
	s.SetSecretStore(store)
	org := uuid.New()
	secretID := uuid.New()
	store.add(secretID, org, secretTypeLLMAPIKey, map[string]string{"api_key": "k"})

	if _, err := s.Create(context.Background(), UpsertInput{
		OrgID: org, Name: "claude", Provider: ProviderAnthropic,
		ModelIdentifier: "claude-opus-4-8", SecretID: &secretID, Enabled: true,
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	n, err := s.CountBySecret(context.Background(), secretID)
	if err != nil {
		t.Fatalf("CountBySecret: %v", err)
	}
	if n != 1 {
		t.Fatalf("CountBySecret = %d, want 1", n)
	}
}
