package agenttool

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// OrgResolver resolves the owning organization of a capability (capability →
// solution → workspace → org), for grant tenancy: a tool may only be granted
// to a capability in its own org. Implemented by an adapter in cmd/aiforge.
type OrgResolver interface {
	OrgOfCapability(ctx context.Context, capabilityID uuid.UUID) (uuid.UUID, error)
}

// WorkerPoolLookup resolves a worker pool by name within an org, so an external
// tool naming a pool that does not exist is refused AT SAVE rather than at
// dispatch (the P-089 posture). Implemented by *toolworker.Service — only
// primitives cross, so neither module imports the other.
type WorkerPoolLookup interface {
	LookupPool(ctx context.Context, orgID uuid.UUID, name string) (uuid.UUID, error)
}

// Service owns the tool registry, the per-capability allowlist, and dispatch.
type Service struct {
	repo Repository
	orgs OrgResolver

	predictor Predictor
	datasets  DatasetStatsSource
	documents DocumentSearcher
	connector ConnectorSyncer
	plugins   PluginToolRunner
	external  ExternalInvoker
	authz     PermissionChecker
	pools     WorkerPoolLookup
	secrets   SecretSource
	webhooks  httpDoer

	log *slog.Logger
	now func() time.Time
}

// NewService builds a Service. Collaborators are wired with Set*.
func NewService(repo Repository) *Service {
	return &Service{
		repo: repo,
		log:  slog.Default(),
		now:  func() time.Time { return time.Now().UTC() },
		// The default client's dialer re-checks every resolved address, so a
		// deployment that forgets SetWebhookClient is still not an SSRF hole.
		webhooks: NewWebhookClient(),
	}
}

func (s *Service) SetOrgResolver(o OrgResolver)               { s.orgs = o }
func (s *Service) SetPredictor(p Predictor)                   { s.predictor = p }
func (s *Service) SetDatasetStatsSource(d DatasetStatsSource) { s.datasets = d }
func (s *Service) SetDocumentSearcher(d DocumentSearcher)     { s.documents = d }
func (s *Service) SetConnectorSyncer(c ConnectorSyncer)       { s.connector = c }
func (s *Service) SetPluginToolRunner(p PluginToolRunner)     { s.plugins = p }
func (s *Service) SetExternalInvoker(e ExternalInvoker)       { s.external = e }
func (s *Service) SetWorkerPoolLookup(p WorkerPoolLookup)     { s.pools = p }
func (s *Service) SetPermissionChecker(a PermissionChecker)   { s.authz = a }

// SetSecretSource wires the central secret store (P-148), which holds webhook
// signing secrets. Without it, webhook tools cannot be saved or dispatched —
// an unsigned webhook is an open door onto the developer's business code.
func (s *Service) SetSecretSource(src SecretSource) { s.secrets = src }

// SetWebhookClient overrides the HTTP client used for webhook calls (tests).
func (s *Service) SetWebhookClient(d httpDoer) {
	if d != nil {
		s.webhooks = d
	}
}

// SetClock overrides the clock (tests assert on the signed timestamp).
func (s *Service) SetClock(now func() time.Time) {
	if now != nil {
		s.now = now
	}
}

// SetLogger overrides the default logger.
func (s *Service) SetLogger(l *slog.Logger) {
	if l != nil {
		s.log = l
	}
}

// ── registry CRUD ────────────────────────────────────────────────────────────

// Create registers a tool after save-time validation (P-089 posture). A native
// predict tool must target a capability inside the same org — the registry is
// a tenant boundary, not just a catalog.
func (s *Service) Create(ctx context.Context, in UpsertInput) (*Tool, error) {
	if err := in.Validate(); err != nil {
		return nil, err
	}
	if err := s.checkPredictTarget(ctx, in); err != nil {
		return nil, err
	}
	if err := s.resolvePool(ctx, &in); err != nil {
		return nil, err
	}
	return s.repo.Create(ctx, in)
}

// Get returns one tool.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Tool, error) {
	return s.repo.Get(ctx, id)
}

// List returns a page of an org's tools.
func (s *Service) List(ctx context.Context, p ListParams) ([]*Tool, int, error) {
	if p.OrgID == (uuid.UUID{}) {
		return nil, 0, domerr.New(domerr.CodeInvalidInput, "org_id is required")
	}
	return s.repo.List(ctx, p)
}

// Update replaces a tool definition. The org never changes.
func (s *Service) Update(ctx context.Context, id uuid.UUID, in UpsertInput) (*Tool, error) {
	existing, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	in.OrgID = existing.OrgID
	if err := in.Validate(); err != nil {
		return nil, err
	}
	if err := s.checkPredictTarget(ctx, in); err != nil {
		return nil, err
	}
	if err := s.resolvePool(ctx, &in); err != nil {
		return nil, err
	}
	return s.repo.Update(ctx, id, in)
}

// resolvePool turns an external tool's backing_ref pool NAME into the pool id
// stored on the row, refusing a pool that does not exist in this org. Resolving
// at save keeps dispatch free of a name lookup and makes a typo a 422 at
// configuration time instead of a mysterious failure mid-run.
//
// The webhook transport has no pool: it validates its signing secret instead,
// with the same posture — a reference that does not resolve is refused at save.
func (s *Service) resolvePool(ctx context.Context, in *UpsertInput) error {
	in.WorkerPoolID = nil
	if in.Backing != BackingExternal {
		return nil
	}
	if transport, _ := in.BackingRef["transport"].(string); Transport(transport) == TransportWebhook {
		return s.checkWebhookSecret(ctx, *in)
	}
	if s.pools == nil {
		return domerr.New(domerr.CodeInternal, "tool worker pools are not configured")
	}
	name, _ := in.BackingRef["pool"].(string)
	poolID, err := s.pools.LookupPool(ctx, in.OrgID, name)
	if err != nil {
		return err
	}
	in.WorkerPoolID = &poolID
	return nil
}

// checkWebhookSecret refuses a webhook tool whose signing secret does not exist
// in this org, or is of the wrong type. A cross-org reference answers not-found
// rather than forbidden — confirming the row exists elsewhere is itself a leak
// (the P-148 convention).
func (s *Service) checkWebhookSecret(ctx context.Context, in UpsertInput) error {
	if s.secrets == nil {
		return domerr.New(domerr.CodeInternal,
			"webhook tools require the secret store to be configured")
	}
	id, err := refUUID(in.BackingRef, "secret_id")
	if err != nil {
		return domerr.NewWithDetails(domerr.CodeInvalidInput, "invalid agent tool",
			domerr.Detail{Field: "backing_ref.secret_id",
				Issue: "must be the UUID of a secret holding the webhook signing key"})
	}
	orgID, typ, err := s.secrets.Lookup(ctx, id)
	if err != nil {
		return err
	}
	if orgID != in.OrgID {
		return domerr.New(domerr.CodeNotFound, "secret not found")
	}
	if typ != WebhookSecretType {
		return domerr.NewWithDetails(domerr.CodeInvalidInput, "invalid agent tool",
			domerr.Detail{Field: "backing_ref.secret_id",
				Issue: "must reference a secret of type " + WebhookSecretType})
	}
	return nil
}

// Delete soft-deletes a tool. Grants keep their rows but a deleted tool no
// longer resolves for dispatch (GetGranted filters deleted).
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	return s.repo.Delete(ctx, id)
}

// checkPredictTarget refuses a native predict tool whose target capability
// lives in another org — otherwise a tool would be a cross-tenant prediction
// proxy.
func (s *Service) checkPredictTarget(ctx context.Context, in UpsertInput) error {
	if in.Backing != BackingNative {
		return nil
	}
	if kind, _ := in.BackingRef["kind"].(string); kind != NativePredict {
		return nil
	}
	if s.orgs == nil {
		return domerr.New(domerr.CodeInternal, "capability org resolver not configured")
	}
	target, err := refUUID(in.BackingRef, "capability_id")
	if err != nil {
		return domerr.New(domerr.CodeInvalidInput, "backing_ref.capability_id must be a UUID")
	}
	orgID, err := s.orgs.OrgOfCapability(ctx, target)
	if err != nil {
		return err
	}
	if orgID != in.OrgID {
		// Answer not-found, never confirm the other org's capability exists.
		return domerr.New(domerr.CodeNotFound, "target capability not found")
	}
	return nil
}

// ── allowlist ────────────────────────────────────────────────────────────────

// Grant adds a tool to a capability's allowlist. Both must belong to the same
// org; a cross-org grant answers not-found (never leaks the other org's row).
func (s *Service) Grant(ctx context.Context, capabilityID, toolID uuid.UUID, by *uuid.UUID) (*Grant, error) {
	tool, err := s.repo.Get(ctx, toolID)
	if err != nil {
		return nil, err
	}
	if s.orgs == nil {
		return nil, domerr.New(domerr.CodeInternal, "capability org resolver not configured")
	}
	capOrg, err := s.orgs.OrgOfCapability(ctx, capabilityID)
	if err != nil {
		return nil, err
	}
	if capOrg != tool.OrgID {
		return nil, domerr.New(domerr.CodeNotFound, "agent tool not found")
	}
	return s.repo.Grant(ctx, capabilityID, toolID, by)
}

// Revoke removes a tool from a capability's allowlist.
func (s *Service) Revoke(ctx context.Context, capabilityID, toolID uuid.UUID) error {
	return s.repo.Revoke(ctx, capabilityID, toolID)
}

// ListGrants returns a capability's allowlist with the full tool definitions —
// what the agent runtime advertises to the model and what the UI shows.
func (s *Service) ListGrants(ctx context.Context, capabilityID uuid.UUID) ([]*Grant, error) {
	return s.repo.ListGrants(ctx, capabilityID)
}

// GrantedTools returns the granted tool definitions only.
func (s *Service) GrantedTools(ctx context.Context, capabilityID uuid.UUID) ([]*Tool, error) {
	grants, err := s.repo.ListGrants(ctx, capabilityID)
	if err != nil {
		return nil, err
	}
	out := make([]*Tool, 0, len(grants))
	for _, g := range grants {
		if g.Tool != nil {
			out = append(out, g.Tool)
		}
	}
	return out, nil
}

// CountByPool reports how many live tools are bound to a worker pool. The
// toolworker module reads it to refuse deleting a pool that is still in use.
func (s *Service) CountByPool(ctx context.Context, poolID uuid.UUID) (int, error) {
	tools, err := s.repo.ListByPool(ctx, poolID)
	if err != nil {
		return 0, err
	}
	return len(tools), nil
}

// OrgOfCapabilityTool resolves a tool's org for the HTTP layer's scope checks.
func (s *Service) OrgOfTool(ctx context.Context, id uuid.UUID) (uuid.UUID, error) {
	t, err := s.repo.Get(ctx, id)
	if err != nil {
		return uuid.UUID{}, err
	}
	return t.OrgID, nil
}
