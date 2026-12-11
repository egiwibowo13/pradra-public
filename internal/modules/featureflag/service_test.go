package featureflag

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// fakeRepo is an in-memory Repository for service/HTTP tests.
type fakeRepo struct {
	flags     map[string]*Flag
	overrides map[string]json.RawMessage // key: orgID|flagKey
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{flags: map[string]*Flag{}, overrides: map[string]json.RawMessage{}}
}

func ovKey(orgID uuid.UUID, key string) string { return orgID.String() + "|" + key }

func (r *fakeRepo) DefineFlag(_ context.Context, in DefineInput) (*Flag, error) {
	f := r.flags[in.Key]
	if f == nil {
		f = &Flag{ID: uuid.New(), Key: in.Key}
		r.flags[in.Key] = f
	}
	f.Type = in.Type
	f.DefaultValue = in.DefaultValue
	f.Description = in.Description
	return f, nil
}

func (r *fakeRepo) GetFlag(_ context.Context, key string) (*Flag, error) {
	if f, ok := r.flags[key]; ok {
		return f, nil
	}
	return nil, domerr.New(domerr.CodeNotFound, "feature flag not found: "+key)
}

func (r *fakeRepo) ListFlags(context.Context) ([]*Flag, error) {
	out := make([]*Flag, 0, len(r.flags))
	for _, f := range r.flags {
		out = append(out, f)
	}
	return out, nil
}

func (r *fakeRepo) DeleteFlag(_ context.Context, key string) error {
	if _, ok := r.flags[key]; !ok {
		return domerr.New(domerr.CodeNotFound, "not found")
	}
	delete(r.flags, key)
	return nil
}

func (r *fakeRepo) GetOverride(_ context.Context, orgID uuid.UUID, key string) (json.RawMessage, error) {
	if v, ok := r.overrides[ovKey(orgID, key)]; ok {
		return v, nil
	}
	return nil, nil
}

func (r *fakeRepo) ListOverrides(_ context.Context, orgID uuid.UUID) (map[string]json.RawMessage, error) {
	out := map[string]json.RawMessage{}
	prefix := orgID.String() + "|"
	for k, v := range r.overrides {
		if len(k) > len(prefix) && k[:len(prefix)] == prefix {
			out[k[len(prefix):]] = v
		}
	}
	return out, nil
}

func (r *fakeRepo) SetOverride(_ context.Context, orgID uuid.UUID, key string, value json.RawMessage, _ *uuid.UUID) error {
	r.overrides[ovKey(orgID, key)] = value
	return nil
}

func (r *fakeRepo) DeleteOverride(_ context.Context, orgID uuid.UUID, key string) error {
	k := ovKey(orgID, key)
	if _, ok := r.overrides[k]; !ok {
		return domerr.New(domerr.CodeNotFound, "no override")
	}
	delete(r.overrides, k)
	return nil
}

func mustDefine(t *testing.T, svc *Service, in DefineInput) {
	t.Helper()
	if _, err := svc.DefineFlag(context.Background(), in); err != nil {
		t.Fatalf("define %q: %v", in.Key, err)
	}
}

func TestEnabledOffByDefault(t *testing.T) {
	svc := NewService(newFakeRepo())
	mustDefine(t, svc, DefineInput{Key: "workflow_engine", Type: TypeBoolean})
	org := uuid.New()
	if svc.Enabled(context.Background(), org, "workflow_engine") {
		t.Fatal("flag must be off by default")
	}
}

func TestEnabledUnknownFlagFailsClosed(t *testing.T) {
	svc := NewService(newFakeRepo())
	if svc.Enabled(context.Background(), uuid.New(), "does_not_exist") {
		t.Fatal("unknown flag must resolve to off")
	}
}

func TestSetOverrideEnablesEffectiveImmediately(t *testing.T) {
	svc := NewService(newFakeRepo())
	ctx := context.Background()
	mustDefine(t, svc, DefineInput{Key: "workflow_engine", Type: TypeBoolean})
	org := uuid.New()

	// Prime the cache with the default (off).
	if svc.Enabled(ctx, org, "workflow_engine") {
		t.Fatal("expected off before override")
	}
	// Enable for this org; the set must invalidate the cache so the next read is
	// on without a restart.
	if _, err := svc.SetOverride(ctx, org, "workflow_engine", json.RawMessage("true"), nil); err != nil {
		t.Fatalf("set override: %v", err)
	}
	if !svc.Enabled(ctx, org, "workflow_engine") {
		t.Fatal("override to true must take effect immediately")
	}
	// Another org is unaffected.
	if svc.Enabled(ctx, uuid.New(), "workflow_engine") {
		t.Fatal("override must be scoped to one org")
	}

	// Unset reverts to default (off).
	if err := svc.UnsetOverride(ctx, org, "workflow_engine"); err != nil {
		t.Fatalf("unset: %v", err)
	}
	if svc.Enabled(ctx, org, "workflow_engine") {
		t.Fatal("unset must revert to default off")
	}
}

func TestSetOverrideRejectsNonBooleanForBooleanFlag(t *testing.T) {
	svc := NewService(newFakeRepo())
	ctx := context.Background()
	mustDefine(t, svc, DefineInput{Key: "workflow_engine", Type: TypeBoolean})
	_, err := svc.SetOverride(ctx, uuid.New(), "workflow_engine", json.RawMessage(`"yes"`), nil)
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("expected invalid_input, got %v", err)
	}
}

func TestConfigFlagCarriesJSON(t *testing.T) {
	svc := NewService(newFakeRepo())
	ctx := context.Background()
	mustDefine(t, svc, DefineInput{Key: "rate_limits", Type: TypeConfig})
	org := uuid.New()
	cfg := json.RawMessage(`{"rpm":100}`)
	res, err := svc.SetOverride(ctx, org, "rate_limits", cfg, nil)
	if err != nil {
		t.Fatalf("set config override: %v", err)
	}
	if !res.Enabled {
		t.Fatal("non-null config value should read as enabled")
	}
	got, err := svc.Resolve(ctx, org, "rate_limits")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if string(got) != `{"rpm":100}` {
		t.Fatalf("resolved config = %s", got)
	}
}

func TestDefineFlagValidatesKey(t *testing.T) {
	svc := NewService(newFakeRepo())
	_, err := svc.DefineFlag(context.Background(), DefineInput{Key: "Bad Key!", Type: TypeBoolean})
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("expected invalid_input for bad key, got %v", err)
	}
}

func TestDefaultValueFilledOnDefine(t *testing.T) {
	svc := NewService(newFakeRepo())
	f, err := svc.DefineFlag(context.Background(), DefineInput{Key: "some_flag", Type: TypeBoolean})
	if err != nil {
		t.Fatalf("define: %v", err)
	}
	if string(f.DefaultValue) != "false" {
		t.Fatalf("boolean default = %s, want false", f.DefaultValue)
	}
}
