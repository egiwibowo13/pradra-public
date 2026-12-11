package plugin

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// WorkspaceOrgLookup resolves the organization a workspace belongs to. Plugins
// are org-scoped but grants target workspaces, so granting must confirm the
// workspace belongs to the plugin's org (a plugin cannot be granted into
// another tenant's workspace — that is what certification is for). Implemented
// over workspace.Service in cmd/aiforge; the module never imports workspace.
type WorkspaceOrgLookup interface {
	OrgOf(ctx context.Context, workspaceID uuid.UUID) (uuid.UUID, error)
}

// Stager stages an invocation's input under a scoped object-storage prefix and
// mints a short-lived token granting access to that prefix (and the paired
// output prefix) only. When nil, invocations carry empty staging — the stub
// runner and the test runner both tolerate that; the production isolated runner
// requires a real Stager. It is the mechanism behind "no ambient credentials".
type Stager interface {
	Stage(ctx context.Context, workspaceID uuid.UUID, op Op) (Staging, error)
}

// Staging is a scoped I/O grant for one invocation.
type Staging struct {
	InputPrefix  string
	OutputPrefix string
	Token        string
}

// Service owns the plugin registry: CRUD, the lifecycle, grants, certification,
// and dispatch (dispatch.go). It runs plugin code only through the Runner, and
// only ever out-of-process.
type Service struct {
	repo       Repository
	runner     Runner
	workspaces WorkspaceOrgLookup
	stager     Stager
	log        *slog.Logger
}

// NewService builds a Service. A nil runner defaults to the local stub (control
// plane only); collaborators are wired with Set*.
func NewService(repo Repository) *Service {
	return &Service{repo: repo, runner: NewLocalStubRunner(), log: slog.Default()}
}

// SetRunner wires the isolated plugin runtime. Nil is ignored.
func (s *Service) SetRunner(r Runner) {
	if r != nil {
		s.runner = r
	}
}

// SetWorkspaceOrgLookup wires the workspace→org resolver (required for grants).
func (s *Service) SetWorkspaceOrgLookup(w WorkspaceOrgLookup) { s.workspaces = w }

// SetStager wires input staging (required for the production runner).
func (s *Service) SetStager(st Stager) { s.stager = st }

// SetLogger overrides the default logger.
func (s *Service) SetLogger(l *slog.Logger) {
	if l != nil {
		s.log = l
	}
}

// ── registry CRUD ────────────────────────────────────────────────────────────

// Register creates a new plugin in the Submitted state.
func (s *Service) Register(ctx context.Context, in RegisterInput) (*Plugin, error) {
	in.Normalize()
	if err := in.Validate(); err != nil {
		return nil, err
	}
	return s.repo.CreatePlugin(ctx, in)
}

// Get returns a plugin with its versions.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Plugin, error) {
	return s.repo.GetPlugin(ctx, id)
}

// List returns an org's plugins, optionally filtered by type.
func (s *Service) List(ctx context.Context, orgID uuid.UUID, typ Type) ([]*Plugin, error) {
	if orgID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "org_id is required")
	}
	if typ != "" && !typ.Valid() {
		return nil, domerr.New(domerr.CodeInvalidInput, "invalid type filter")
	}
	return s.repo.ListPlugins(ctx, orgID, typ)
}

// Delete soft-deletes a plugin. Registered as a hard-stop only when nothing
// references it — but references (feature-set lineage, model experiments) live
// outside this module, so deletion is left as a soft-delete; a deprecated
// status is the softer, recommended path. FKs use RESTRICT so a grant must be
// revoked first is not required (grants are cheap) — callers typically Disable
// instead of Delete when a plugin is in use.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	return s.repo.DeletePlugin(ctx, id)
}

// ── versions ─────────────────────────────────────────────────────────────────

// AddVersion registers a new immutable, digest-pinned version. Re-registering
// the same digest is idempotent: the existing version is returned rather than a
// duplicate created (a digest IS the identity).
func (s *Service) AddVersion(ctx context.Context, in AddVersionInput) (*Version, error) {
	in.Normalize()
	p, err := s.repo.GetPlugin(ctx, in.PluginID)
	if err != nil {
		return nil, err
	}
	if err := validateVersion(p.Type, &in); err != nil {
		return nil, err
	}
	if existing, err := s.repo.GetVersionByDigest(ctx, in.PluginID, in.ImageDigest); err == nil {
		return existing, nil
	}
	num, err := s.repo.NextVersionNumber(ctx, in.PluginID)
	if err != nil {
		return nil, err
	}
	return s.repo.AddVersion(ctx, in, num)
}

// GetVersion returns one version.
func (s *Service) GetVersion(ctx context.Context, id uuid.UUID) (*Version, error) {
	return s.repo.GetVersion(ctx, id)
}

// ── lifecycle ────────────────────────────────────────────────────────────────

// Validate runs the smoke invocation for a version in the isolated runtime and,
// on conformance, transitions the version Submitted → Validated (and the plugin
// to Validated if it was still Submitted). A runtime failure leaves the version
// Submitted with the error surfaced.
func (s *Service) Validate(ctx context.Context, versionID uuid.UUID) (*Version, error) {
	v, err := s.repo.GetVersion(ctx, versionID)
	if err != nil {
		return nil, err
	}
	if !v.Status.CanTransitionTo(StatusValidated) {
		return nil, domerr.New(domerr.CodeConflict,
			fmt.Sprintf("cannot validate a %s version", v.Status))
	}
	p, err := s.repo.GetPlugin(ctx, v.PluginID)
	if err != nil {
		return nil, err
	}
	res, err := s.runner.Invoke(ctx, Invocation{
		Op: OpSmoke, Type: p.Type, Image: pinnedImageRef(v), Digest: v.ImageDigest, Manifest: v.Manifest,
	})
	if err != nil {
		return nil, domerr.Wrap(domerr.CodeInvalidInput, "smoke invocation failed", err)
	}
	if conforms, _ := res.Output["conforms"].(bool); !conforms {
		return nil, domerr.New(domerr.CodeInvalidInput,
			"plugin did not conform to its interface during smoke invocation")
	}
	out, err := s.repo.UpdateVersionStatus(ctx, versionID, StatusValidated, true)
	if err != nil {
		return nil, err
	}
	if p.Status == StatusSubmitted {
		if _, err := s.repo.UpdatePluginStatus(ctx, p.ID, StatusValidated, nil); err != nil {
			s.log.Warn("plugin: bubble plugin to validated", "plugin_id", p.ID, "err", err)
		}
	}
	return out, nil
}

// Enable transitions a Validated version to Enabled (usable) and marks the
// plugin Enabled. A version must be validated first — an unvalidated image
// cannot serve traffic.
func (s *Service) Enable(ctx context.Context, versionID uuid.UUID) (*Version, error) {
	v, err := s.repo.GetVersion(ctx, versionID)
	if err != nil {
		return nil, err
	}
	if !v.Status.CanTransitionTo(StatusEnabled) {
		return nil, domerr.New(domerr.CodeConflict,
			fmt.Sprintf("cannot enable a %s version; validate it first", v.Status))
	}
	out, err := s.repo.UpdateVersionStatus(ctx, versionID, StatusEnabled, false)
	if err != nil {
		return nil, err
	}
	if _, err := s.repo.UpdatePluginStatus(ctx, v.PluginID, StatusEnabled, nil); err != nil {
		s.log.Warn("plugin: bubble plugin to enabled", "plugin_id", v.PluginID, "err", err)
	}
	return out, nil
}

// SetPluginStatus applies a plugin-level lifecycle transition (deprecate,
// disable, re-enable). It validates the transition from the current status.
func (s *Service) SetPluginStatus(ctx context.Context, id uuid.UUID, next Status, actor *uuid.UUID) (*Plugin, error) {
	if !next.Valid() {
		return nil, domerr.New(domerr.CodeInvalidInput, "invalid status")
	}
	p, err := s.repo.GetPlugin(ctx, id)
	if err != nil {
		return nil, err
	}
	if p.Status == next {
		return p, nil
	}
	if !p.Status.CanTransitionTo(next) {
		return nil, domerr.New(domerr.CodeConflict,
			fmt.Sprintf("cannot transition plugin from %s to %s", p.Status, next))
	}
	return s.repo.UpdatePluginStatus(ctx, id, next, actor)
}

// Certify flips the cross-tenant certified flag. Gated platform-admin-only at
// the HTTP layer (certify:plugin); a certified plugin is usable by every org,
// so this is the single manual cross-tenant path.
func (s *Service) Certify(ctx context.Context, id uuid.UUID, certified bool, actor *uuid.UUID) (*Plugin, error) {
	return s.repo.SetCertified(ctx, id, certified, actor)
}

// ── grants ─────────────────────────────────────────────────────────────────

// Grant permits a workspace of the plugin's org to use the plugin. It refuses a
// workspace that belongs to a different org — cross-tenant sharing is
// certification, never a grant.
func (s *Service) Grant(ctx context.Context, pluginID, workspaceID uuid.UUID, actor *uuid.UUID) (*Grant, error) {
	p, err := s.repo.GetPlugin(ctx, pluginID)
	if err != nil {
		return nil, err
	}
	if s.workspaces == nil {
		return nil, domerr.New(domerr.CodeInternal, "workspace lookup is not configured")
	}
	orgID, err := s.workspaces.OrgOf(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	if orgID != p.OrgID {
		// Do not leak the other org's workspace existence: answer not-found.
		return nil, domerr.New(domerr.CodeNotFound, "workspace not found in this organization")
	}
	return s.repo.CreateGrant(ctx, pluginID, workspaceID, actor)
}

// Revoke removes a workspace's grant.
func (s *Service) Revoke(ctx context.Context, pluginID, workspaceID uuid.UUID) error {
	return s.repo.DeleteGrant(ctx, pluginID, workspaceID)
}

// ListGrants returns a plugin's grants.
func (s *Service) ListGrants(ctx context.Context, pluginID uuid.UUID) ([]*Grant, error) {
	return s.repo.ListGrants(ctx, pluginID)
}
