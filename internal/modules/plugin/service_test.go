package plugin

import (
	"context"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// ── in-memory repository ─────────────────────────────────────────────────────

type memRepo struct {
	plugins  map[uuid.UUID]*Plugin
	versions map[uuid.UUID]*Version
	grants   map[uuid.UUID]map[uuid.UUID]bool // pluginID → set of workspaceID
}

func newMemRepo() *memRepo {
	return &memRepo{
		plugins:  map[uuid.UUID]*Plugin{},
		versions: map[uuid.UUID]*Version{},
		grants:   map[uuid.UUID]map[uuid.UUID]bool{},
	}
}

func (m *memRepo) CreatePlugin(_ context.Context, in RegisterInput) (*Plugin, error) {
	p := &Plugin{ID: uuid.New(), OrgID: in.OrgID, Type: in.Type, Name: in.Name,
		Description: in.Description, Status: StatusSubmitted}
	m.plugins[p.ID] = p
	return clonePlugin(p), nil
}

func (m *memRepo) GetPlugin(_ context.Context, id uuid.UUID) (*Plugin, error) {
	p, ok := m.plugins[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "plugin not found")
	}
	out := clonePlugin(p)
	out.Versions, _ = m.ListVersions(context.Background(), id)
	return out, nil
}

func (m *memRepo) ListPlugins(_ context.Context, orgID uuid.UUID, typ Type) ([]*Plugin, error) {
	var out []*Plugin
	for _, p := range m.plugins {
		if p.OrgID == orgID && (typ == "" || p.Type == typ) {
			out = append(out, clonePlugin(p))
		}
	}
	return out, nil
}

func (m *memRepo) UpdatePluginStatus(_ context.Context, id uuid.UUID, status Status, _ *uuid.UUID) (*Plugin, error) {
	p, ok := m.plugins[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "plugin not found")
	}
	p.Status = status
	return clonePlugin(p), nil
}

func (m *memRepo) SetCertified(_ context.Context, id uuid.UUID, certified bool, _ *uuid.UUID) (*Plugin, error) {
	p, ok := m.plugins[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "plugin not found")
	}
	p.Certified = certified
	return clonePlugin(p), nil
}

func (m *memRepo) DeletePlugin(_ context.Context, id uuid.UUID) error {
	delete(m.plugins, id)
	return nil
}

func (m *memRepo) NextVersionNumber(_ context.Context, pluginID uuid.UUID) (int, error) {
	n := 0
	for _, v := range m.versions {
		if v.PluginID == pluginID && v.Version > n {
			n = v.Version
		}
	}
	return n + 1, nil
}

func (m *memRepo) AddVersion(_ context.Context, in AddVersionInput, version int) (*Version, error) {
	v := &Version{ID: uuid.New(), PluginID: in.PluginID, Version: version,
		ImageRef: in.ImageRef, ImageDigest: in.ImageDigest, Manifest: in.Manifest,
		InterfaceVersion: in.InterfaceVersion, Status: StatusSubmitted}
	m.versions[v.ID] = v
	return cloneVersion(v), nil
}

func (m *memRepo) GetVersion(_ context.Context, id uuid.UUID) (*Version, error) {
	v, ok := m.versions[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "plugin version not found")
	}
	return cloneVersion(v), nil
}

func (m *memRepo) GetVersionByDigest(_ context.Context, pluginID uuid.UUID, digest string) (*Version, error) {
	for _, v := range m.versions {
		if v.PluginID == pluginID && v.ImageDigest == digest {
			return cloneVersion(v), nil
		}
	}
	return nil, domerr.New(domerr.CodeNotFound, "plugin version not found")
}

func (m *memRepo) ListVersions(_ context.Context, pluginID uuid.UUID) ([]*Version, error) {
	var out []*Version
	for _, v := range m.versions {
		if v.PluginID == pluginID {
			out = append(out, cloneVersion(v))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version > out[j].Version })
	return out, nil
}

func (m *memRepo) UpdateVersionStatus(_ context.Context, id uuid.UUID, status Status, _ bool) (*Version, error) {
	v, ok := m.versions[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "plugin version not found")
	}
	v.Status = status
	return cloneVersion(v), nil
}

func (m *memRepo) CreateGrant(_ context.Context, pluginID, workspaceID uuid.UUID, _ *uuid.UUID) (*Grant, error) {
	if m.grants[pluginID] == nil {
		m.grants[pluginID] = map[uuid.UUID]bool{}
	}
	m.grants[pluginID][workspaceID] = true
	return &Grant{ID: uuid.New(), PluginID: pluginID, WorkspaceID: workspaceID}, nil
}

func (m *memRepo) DeleteGrant(_ context.Context, pluginID, workspaceID uuid.UUID) error {
	if m.grants[pluginID] != nil {
		delete(m.grants[pluginID], workspaceID)
	}
	return nil
}

func (m *memRepo) ListGrants(_ context.Context, pluginID uuid.UUID) ([]*Grant, error) {
	var out []*Grant
	for ws := range m.grants[pluginID] {
		out = append(out, &Grant{PluginID: pluginID, WorkspaceID: ws})
	}
	return out, nil
}

// usable applies the enabled+granted/certified predicate.
func (m *memRepo) usable(p *Plugin, v *Version, workspaceID uuid.UUID) bool {
	if p.Status != StatusEnabled || v.Status != StatusEnabled {
		return false
	}
	if p.Certified {
		return true
	}
	return m.grants[p.ID][workspaceID]
}

func (m *memRepo) ResolveUsableVersion(_ context.Context, workspaceID uuid.UUID, typ Type, name string, version int) (*Plugin, *Version, error) {
	var bp *Plugin
	var bv *Version
	for _, v := range m.versions {
		p := m.plugins[v.PluginID]
		if p == nil || p.Type != typ || !strings.EqualFold(p.Name, name) {
			continue
		}
		if version > 0 && v.Version != version {
			continue
		}
		if !m.usable(p, v, workspaceID) {
			continue
		}
		if bv == nil || v.Version > bv.Version {
			bp, bv = p, v
		}
	}
	if bv == nil {
		return nil, nil, domerr.New(domerr.CodeNotFound, "no usable plugin for this workspace")
	}
	return clonePlugin(bp), cloneVersion(bv), nil
}

func (m *memRepo) GetUsableVersionByID(_ context.Context, workspaceID, versionID uuid.UUID) (*Plugin, *Version, error) {
	v, ok := m.versions[versionID]
	if ok {
		p := m.plugins[v.PluginID]
		if p != nil && m.usable(p, v, workspaceID) {
			return clonePlugin(p), cloneVersion(v), nil
		}
	}
	return nil, nil, domerr.New(domerr.CodeNotFound, "no usable plugin for this workspace")
}

func (m *memRepo) ListUsableByType(_ context.Context, workspaceID uuid.UUID, typ Type) ([]UsablePlugin, error) {
	best := map[uuid.UUID]UsablePlugin{}
	for _, v := range m.versions {
		p := m.plugins[v.PluginID]
		if p == nil || p.Type != typ || !m.usable(p, v, workspaceID) {
			continue
		}
		if cur, ok := best[p.ID]; !ok || v.Version > cur.Version.Version {
			best[p.ID] = UsablePlugin{Plugin: clonePlugin(p), Version: cloneVersion(v)}
		}
	}
	out := make([]UsablePlugin, 0, len(best))
	for _, up := range best {
		out = append(out, up)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Plugin.Name < out[j].Plugin.Name })
	return out, nil
}

func clonePlugin(p *Plugin) *Plugin    { c := *p; c.Versions = nil; return &c }
func cloneVersion(v *Version) *Version { c := *v; return &c }

// ── fakes ────────────────────────────────────────────────────────────────────

type fakeRunner struct {
	fn func(Invocation) (Result, error)
}

func (f fakeRunner) Invoke(_ context.Context, in Invocation) (Result, error) { return f.fn(in) }

type fakeWSLookup struct{ org uuid.UUID }

func (f fakeWSLookup) OrgOf(_ context.Context, _ uuid.UUID) (uuid.UUID, error) { return f.org, nil }

// smokeRunner conforms every smoke check.
func smokeRunner() fakeRunner {
	return fakeRunner{fn: func(in Invocation) (Result, error) {
		if in.Op == OpSmoke {
			return Result{Output: map[string]any{"conforms": true}}, nil
		}
		return Result{}, domerr.New(domerr.CodeInternal, "unexpected op")
	}}
}

// enableTestPlugin registers → adds a digest version → validates → enables it,
// returning the plugin and version ids. It uses a smoke-conforming runner.
func enableTestPlugin(t *testing.T, svc *Service, orgID uuid.UUID, typ Type, name, digest string) (uuid.UUID, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	p, err := svc.Register(ctx, RegisterInput{OrgID: orgID, Type: typ, Name: name})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	v, err := svc.AddVersion(ctx, AddVersionInput{
		PluginID: p.ID, ImageRef: "r/" + name + "@sha256:" + digest, ImageDigest: "sha256:" + digest,
		InterfaceVersion: string(typ) + "/v1",
		Manifest:         Manifest{Type: typ, InterfaceVersion: string(typ) + "/v1", Entrypoint: []string{"/run"}},
	})
	if err != nil {
		t.Fatalf("add version: %v", err)
	}
	if _, err := svc.Validate(ctx, v.ID); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if _, err := svc.Enable(ctx, v.ID); err != nil {
		t.Fatalf("enable: %v", err)
	}
	return p.ID, v.ID
}

// ── tests ────────────────────────────────────────────────────────────────────

func TestAddVersionIdempotentOnDigest(t *testing.T) {
	svc := NewService(newMemRepo())
	svc.SetRunner(smokeRunner())
	ctx := context.Background()
	org := uuid.New()
	p, _ := svc.Register(ctx, RegisterInput{OrgID: org, Type: TypeAlgorithm, Name: "xgb"})
	in := AddVersionInput{PluginID: p.ID, ImageRef: "r/xgb@sha256:" + hex64, ImageDigest: "sha256:" + hex64,
		InterfaceVersion: "algorithm/v1", Manifest: Manifest{Entrypoint: []string{"/run"}}}
	v1, err := svc.AddVersion(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	v2, err := svc.AddVersion(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if v1.ID != v2.ID {
		t.Fatal("re-registering the same digest must return the existing version, not a duplicate")
	}
}

func TestEnableRequiresValidation(t *testing.T) {
	svc := NewService(newMemRepo())
	svc.SetRunner(smokeRunner())
	ctx := context.Background()
	org := uuid.New()
	p, _ := svc.Register(ctx, RegisterInput{OrgID: org, Type: TypeAlgorithm, Name: "xgb"})
	v, _ := svc.AddVersion(ctx, AddVersionInput{PluginID: p.ID, ImageRef: "r@sha256:" + hex64,
		ImageDigest: "sha256:" + hex64, InterfaceVersion: "algorithm/v1", Manifest: Manifest{Entrypoint: []string{"/run"}}})
	if _, err := svc.Enable(ctx, v.ID); err == nil {
		t.Fatal("enabling an unvalidated version must be refused")
	}
}

func TestGrantRefusesForeignWorkspace(t *testing.T) {
	svc := NewService(newMemRepo())
	pluginOrg := uuid.New()
	svc.SetWorkspaceOrgLookup(fakeWSLookup{org: uuid.New()}) // workspace's org != plugin's org
	ctx := context.Background()
	pid, _ := enableTestPlugin(t, svc, pluginOrg, TypeAlgorithm, "xgb", hex64)
	if _, err := svc.Grant(ctx, pid, uuid.New(), nil); err == nil {
		t.Fatal("granting a plugin into another org's workspace must be refused")
	} else if de := domerr.As(err); de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("want not-found (no leak), got %v", err)
	}
}

func TestUngrantedWorkspaceCannotResolve(t *testing.T) {
	repo := newMemRepo()
	svc := NewService(repo)
	svc.SetRunner(smokeRunner())
	org := uuid.New()
	pid, _ := enableTestPlugin(t, svc, org, TypeAlgorithm, "xgb", hex64)
	// Grant workspace A only.
	wsA, wsB := uuid.New(), uuid.New()
	svc.SetWorkspaceOrgLookup(fakeWSLookup{org: org})
	if _, err := svc.Grant(context.Background(), pid, wsA, nil); err != nil {
		t.Fatal(err)
	}
	// Workspace B (no grant) must not be able to train with the plugin.
	_, err := svc.RunAlgorithmTrain(context.Background(), wsB, "plugin:xgb", TrainRequest{})
	if err == nil {
		t.Fatal("acceptance: a plugin without a grant must not be usable by another workspace")
	}
}

func TestRunAlgorithmTrainDispatch(t *testing.T) {
	repo := newMemRepo()
	svc := NewService(repo)
	// Runner: smoke conforms; train echoes deterministic metrics + artifact.
	svc.SetRunner(fakeRunner{fn: func(in Invocation) (Result, error) {
		switch in.Op {
		case OpSmoke:
			return Result{Output: map[string]any{"conforms": true}}, nil
		case OpTrain:
			return Result{Output: map[string]any{
				"metrics":      map[string]any{"accuracy": 0.91},
				"artifact_key": in.Payload["artifact_key"],
			}}, nil
		}
		return Result{}, domerr.New(domerr.CodeInternal, "unexpected op")
	}})
	org := uuid.New()
	ws := uuid.New()
	pid, _ := enableTestPlugin(t, svc, org, TypeAlgorithm, "xgb-fair", hex64)
	svc.SetWorkspaceOrgLookup(fakeWSLookup{org: org})
	if _, err := svc.Grant(context.Background(), pid, ws, nil); err != nil {
		t.Fatal(err)
	}
	res, err := svc.RunAlgorithmTrain(context.Background(), ws, "plugin:xgb-fair", TrainRequest{
		ProblemType: "classification", TargetColumn: "y", SourceKey: "fs/1.csv",
		ArtifactKey: "models/ws/job/artifact.bin",
	})
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if res.Metrics["accuracy"] != 0.91 {
		t.Errorf("metrics not returned: %+v", res.Metrics)
	}
	if res.ArtifactKey != "models/ws/job/artifact.bin" {
		t.Errorf("artifact key not round-tripped: %q", res.ArtifactKey)
	}
	if res.Provenance != "plugin:xgb-fair@1" {
		t.Errorf("provenance = %q, want plugin:xgb-fair@1", res.Provenance)
	}
}

func TestRunMetricsFanOutMergeAndSkipFailures(t *testing.T) {
	repo := newMemRepo()
	svc := NewService(repo)
	// good metric plugin returns fairness_gap; bad one errors and must be skipped.
	svc.SetRunner(fakeRunner{fn: func(in Invocation) (Result, error) {
		if in.Op == OpSmoke {
			return Result{Output: map[string]any{"conforms": true}}, nil
		}
		if in.Digest == "sha256:"+badHex {
			return Result{}, domerr.New(domerr.CodeInternal, "boom")
		}
		return Result{Output: map[string]any{"metrics": map[string]any{"fairness_gap": 0.03}}}, nil
	}})
	org := uuid.New()
	ws := uuid.New()
	svc.SetWorkspaceOrgLookup(fakeWSLookup{org: org})
	good, _ := enableTestPlugin(t, svc, org, TypeMetric, "fairness", hex64)
	bad, _ := enableTestPlugin(t, svc, org, TypeMetric, "broken", badHex)
	for _, pid := range []uuid.UUID{good, bad} {
		if _, err := svc.Grant(context.Background(), pid, ws, nil); err != nil {
			t.Fatal(err)
		}
	}
	out, err := svc.RunMetrics(context.Background(), ws, MetricRequest{ProblemType: "classification", FrameKey: "eval/frame.csv"})
	if err != nil {
		t.Fatalf("RunMetrics: %v", err)
	}
	if out.Metrics["fairness_gap"] != 0.03 {
		t.Errorf("good metric missing: %+v", out.Metrics)
	}
	if out.Provenance["fairness_gap"] != "plugin:fairness@1" {
		t.Errorf("provenance wrong: %+v", out.Provenance)
	}
	if len(out.Metrics) != 1 {
		t.Errorf("failing plugin must be skipped, got metrics %+v", out.Metrics)
	}
}

func TestCertifiedPluginCrossTenant(t *testing.T) {
	repo := newMemRepo()
	svc := NewService(repo)
	svc.SetRunner(smokeRunner())
	ownerOrg := uuid.New()
	pid, _ := enableTestPlugin(t, svc, ownerOrg, TypeAlgorithm, "shared", hex64)
	// Certify → usable by a workspace of a DIFFERENT org with no grant.
	if _, err := svc.Certify(context.Background(), pid, true, nil); err != nil {
		t.Fatal(err)
	}
	otherWS := uuid.New()
	svc.SetRunner(fakeRunner{fn: func(in Invocation) (Result, error) {
		if in.Op == OpTrain {
			return Result{Output: map[string]any{"metrics": map[string]any{"acc": 1.0}}}, nil
		}
		return Result{Output: map[string]any{"conforms": true}}, nil
	}})
	if _, err := svc.RunAlgorithmTrain(context.Background(), otherWS, "plugin:shared", TrainRequest{}); err != nil {
		t.Fatalf("a certified plugin must be usable cross-tenant without a grant: %v", err)
	}
}

const badHex = "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
