package modeladapter

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Cipher seals and opens an adapter's API key at rest. secret.Box satisfies it.
// When nil, the service refuses to store credentials rather than persisting them
// in the clear — the same posture connectors (P-085) take.
type Cipher interface {
	Seal(plaintext []byte) ([]byte, error)
	Open(sealed []byte) ([]byte, error)
}

// CapabilityLookup resolves the organization a capability belongs to, so a pin
// cannot bind another org's capability to this org's adapter. Optional: when
// unwired the cross-tenant check is skipped (P-141 wires it alongside the
// generative capability types that consume pins).
type CapabilityLookup interface {
	OrgOf(ctx context.Context, capabilityID uuid.UUID) (uuid.UUID, error)
}

// SecretStore is the central secret store (P-148), consumed here as a
// narrow, primitive-only interface so this module never imports secretstore
// — *secretstore.Service satisfies this structurally, the same decoupling
// Cipher already gives us in the other direction.
type SecretStore interface {
	// Lookup returns a secret's org and type without decrypting it, for a
	// save-time reference check.
	Lookup(ctx context.Context, id uuid.UUID) (orgID uuid.UUID, secretType string, err error)
	// Resolve decrypts a secret's payload for use at call time.
	Resolve(ctx context.Context, id uuid.UUID, expectedType string) (map[string]string, error)
}

// secretTypeLLMAPIKey is the secret store type an adapter's secret_id must
// carry. Declared locally (not imported) to keep the decoupling total.
const secretTypeLLMAPIKey = "llm_api_key"

// Service is the model adapter registry (P-140): per-org CRUD with API-key
// sealing, resolution of a stored row into a runtime Adapter, and exact-model
// pinning of capability versions.
type Service struct {
	repo    Repository
	cipher  Cipher
	caps    CapabilityLookup
	secrets SecretStore
	// doer is the HTTP transport handed to every built adapter. Swappable so
	// tests resolve adapters against a mock provider; nil selects the default.
	doer httpDoer
	log  *slog.Logger
}

// NewService builds a Service. Collaborators are wired with the Set* methods.
func NewService(repo Repository) *Service {
	return &Service{repo: repo, log: slog.Default()}
}

func (s *Service) SetCipher(c Cipher)                     { s.cipher = c }
func (s *Service) SetCapabilityLookup(c CapabilityLookup) { s.caps = c }
func (s *Service) SetSecretStore(ss SecretStore)          { s.secrets = ss }
func (s *Service) SetHTTPDoer(d httpDoer)                 { s.doer = d }

// SetLogger overrides the default logger.
func (s *Service) SetLogger(l *slog.Logger) {
	if l != nil {
		s.log = l
	}
}

// ── secret sealing ───────────────────────────────────────────────────────────

func (s *Service) sealSecret(cred *Credential) ([]byte, error) {
	if cred == nil || cred.IsZero() {
		return nil, nil
	}
	if s.cipher == nil {
		return nil, domerr.New(domerr.CodeInvalidInput,
			"model adapter secrets cannot be stored: AIFORGE_MODEL_ADAPTER_SECRET_KEY is not configured")
	}
	b, err := json.Marshal(cred)
	if err != nil {
		return nil, fmt.Errorf("modeladapter: encode credential: %w", err)
	}
	return s.cipher.Seal(b)
}

func (s *Service) openSecret(sealed []byte) (Credential, error) {
	if len(sealed) == 0 {
		return Credential{}, nil
	}
	if s.cipher == nil {
		return Credential{}, domerr.New(domerr.CodeInternal,
			"model adapter secret cannot be read: AIFORGE_MODEL_ADAPTER_SECRET_KEY is not configured")
	}
	pt, err := s.cipher.Open(sealed)
	if err != nil {
		return Credential{}, fmt.Errorf("modeladapter: open credential: %w", err)
	}
	var c Credential
	if err := json.Unmarshal(pt, &c); err != nil {
		return Credential{}, fmt.Errorf("modeladapter: decode credential: %w", err)
	}
	return c, nil
}

// resolveCredential returns the decrypted credential for an adapter. Order:
// the central secret store when secret_id is set, then the adapter's own inline
// secret_ciphertext.
func (s *Service) resolveCredential(ctx context.Context, ma *ModelAdapter) (Credential, error) {
	if ma.SecretID != nil {
		if s.secrets == nil {
			return Credential{}, domerr.New(domerr.CodeInternal, "secret store is not configured")
		}
		payload, err := s.secrets.Resolve(ctx, *ma.SecretID, secretTypeLLMAPIKey)
		if err != nil {
			return Credential{}, err
		}
		return Credential{APIKey: payload["api_key"]}, nil
	}
	sealed, err := s.repo.GetSecret(ctx, ma.ID)
	if err != nil {
		return Credential{}, err
	}
	return s.openSecret(sealed)
}

// CountBySecret reports how many adapters reference a central secret store
// (P-148) entry — satisfies secretstore.ReferenceCounter structurally.
func (s *Service) CountBySecret(ctx context.Context, secretID uuid.UUID) (int, error) {
	return s.repo.CountBySecretID(ctx, secretID)
}

// ── registry CRUD ────────────────────────────────────────────────────────────

// Create registers a new adapter, sealing its API key before persistence. A
// closed-provider adapter must carry a key (the runtime cannot call the provider
// without one); a self-hosted adapter may omit it.
func (s *Service) Create(ctx context.Context, in UpsertInput) (*ModelAdapter, error) {
	in.Normalize()
	if err := in.Validate(); err != nil {
		return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
	}
	if in.OrgID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "org_id is required")
	}
	if err := s.checkSecretRef(ctx, in.OrgID, in.SecretID); err != nil {
		return nil, err
	}
	if in.Provider.NeedsAPIKey() && in.SecretID == nil && (in.Secret == nil || in.Secret.IsZero()) {
		return nil, domerr.New(domerr.CodeInvalidInput,
			fmt.Sprintf("an API key is required for a %s adapter", in.Provider))
	}
	// secret_id is the primary path when set; an inline secret sent alongside
	// it is ignored rather than layered on top.
	var sealed []byte
	if in.SecretID == nil {
		var err error
		if sealed, err = s.sealSecret(in.Secret); err != nil {
			return nil, err
		}
	}
	return s.repo.Create(ctx, in, sealed)
}

// checkSecretRef validates a secret_id reference at save time: the secret
// must exist, belong to the same org (cross-tenant reference is answered
// not-found, never leaked), and be of type llm_api_key. A nil id is a no-op —
// callers still using the inline secret_ciphertext path skip this entirely.
func (s *Service) checkSecretRef(ctx context.Context, orgID uuid.UUID, secretID *uuid.UUID) error {
	if secretID == nil {
		return nil
	}
	if s.secrets == nil {
		return domerr.New(domerr.CodeInvalidInput, "secret store is not configured")
	}
	secOrg, secType, err := s.secrets.Lookup(ctx, *secretID)
	if err != nil {
		return err
	}
	if secOrg != orgID {
		return domerr.New(domerr.CodeNotFound, "secret not found")
	}
	if secType != secretTypeLLMAPIKey {
		return domerr.New(domerr.CodeInvalidInput,
			fmt.Sprintf("secret must be of type %q, not %q", secretTypeLLMAPIKey, secType))
	}
	return nil
}

// Update replaces an adapter's fields. A nil Secret keeps the stored key; a
// non-nil Secret replaces it. Switching provider to a closed one without a
// stored key is refused so a resolvable-looking adapter is never keyless.
func (s *Service) Update(ctx context.Context, id uuid.UUID, in UpsertInput, updatedBy *uuid.UUID) (*ModelAdapter, error) {
	in.Normalize()
	if err := in.Validate(); err != nil {
		return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
	}
	existing, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.checkSecretRef(ctx, existing.OrgID, in.SecretID); err != nil {
		return nil, err
	}
	// secret_id is the primary path when set; an inline secret sent alongside
	// it is ignored. Only touch secret_ciphertext when secret_id is absent.
	replaceSecret := in.SecretID == nil && in.Secret != nil
	settingKey := in.SecretID != nil || (replaceSecret && !in.Secret.IsZero())
	if in.Provider.NeedsAPIKey() && !settingKey {
		// Not sending a new key is fine only if one is already stored.
		if !existing.HasSecret || (replaceSecret && in.Secret.IsZero()) {
			return nil, domerr.New(domerr.CodeInvalidInput,
				fmt.Sprintf("an API key is required for a %s adapter", in.Provider))
		}
	}
	var sealed []byte
	if replaceSecret {
		if sealed, err = s.sealSecret(in.Secret); err != nil {
			return nil, err
		}
	}
	return s.repo.Update(ctx, id, in, sealed, replaceSecret, updatedBy)
}

// Get returns an adapter.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*ModelAdapter, error) {
	return s.repo.GetByID(ctx, id)
}

// List returns a page of an org's adapters.
func (s *Service) List(ctx context.Context, p ListParams) ([]*ModelAdapter, int, error) {
	if p.OrgID == (uuid.UUID{}) {
		return nil, 0, domerr.New(domerr.CodeInvalidInput, "org_id is required")
	}
	return s.repo.List(ctx, p)
}

// Delete soft-deletes an adapter, refusing while any capability version is still
// pinned to it — deleting it would strand a served capability.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	if _, err := s.repo.GetByID(ctx, id); err != nil {
		return err
	}
	pinned, err := s.repo.AdapterHasPins(ctx, id)
	if err != nil {
		return err
	}
	if pinned {
		return domerr.New(domerr.CodeConflict,
			"adapter is pinned by one or more capabilities; re-pin them before deleting")
	}
	return s.repo.Delete(ctx, id)
}

// ── resolution (serving) ─────────────────────────────────────────────────────

// Resolve builds the runtime Adapter for a stored row: it decrypts the API key
// and constructs the provider client. The plaintext key lives only inside the
// returned adapter and only reaches a request header. A disabled adapter is
// refused; a deprecated one still resolves (existing pins keep serving).
func (s *Service) Resolve(ctx context.Context, id uuid.UUID) (Adapter, *ModelAdapter, error) {
	ma, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if !ma.Enabled {
		return nil, nil, domerr.New(domerr.CodeInvalidInput, "adapter is disabled")
	}
	cred, err := s.resolveCredential(ctx, ma)
	if err != nil {
		return nil, nil, err
	}
	a, err := buildAdapter(ma, cred, s.doer)
	if err != nil {
		return nil, nil, domerr.New(domerr.CodeInvalidInput, err.Error())
	}
	return a, ma, nil
}

// ── pinning ──────────────────────────────────────────────────────────────────

// Pin binds a capability version to an adapter and snapshots the adapter's exact
// provider + model identifier at pin time. orgID scopes the operation: the
// adapter must belong to it, and (when a capability lookup is wired) so must the
// capability. A disabled adapter cannot be freshly pinned.
func (s *Service) Pin(ctx context.Context, orgID uuid.UUID, in PinInput) (*Pin, error) {
	if err := in.Validate(); err != nil {
		return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
	}
	ma, err := s.repo.GetByID(ctx, in.AdapterID)
	if err != nil {
		return nil, err
	}
	if ma.OrgID != orgID {
		// Do not reveal another org's adapter; a not-found is the right leak-free
		// answer for a cross-tenant reference.
		return nil, domerr.New(domerr.CodeNotFound, "adapter not found")
	}
	if !ma.Enabled {
		return nil, domerr.New(domerr.CodeInvalidInput, "adapter is disabled; enable it before pinning")
	}
	if s.caps != nil {
		capOrg, err := s.caps.OrgOf(ctx, in.CapabilityID)
		if err != nil {
			return nil, err
		}
		if capOrg != orgID {
			return nil, domerr.New(domerr.CodeNotFound, "capability not found")
		}
	}
	return s.repo.UpsertPin(ctx, in, ma.Provider, ma.ModelIdentifier)
}

// GetPin returns the pin for a capability version.
func (s *Service) GetPin(ctx context.Context, capabilityID uuid.UUID, version int) (*Pin, error) {
	return s.repo.GetPin(ctx, capabilityID, version)
}

// ResolveForCapability resolves the runtime adapter for a capability version's
// pin and returns it alongside the EXACT pinned model identifier — not the
// adapter's current one. Serving the pinned identifier is deliberate: editing an
// adapter's model must not silently move a capability off the model it was
// evaluated on until it is re-pinned (no silent upgrade, P-140). A pin whose
// provider no longer matches the adapter is refused as a re-pin-required error.
func (s *Service) ResolveForCapability(ctx context.Context, capabilityID uuid.UUID, version int) (Adapter, string, error) {
	pin, err := s.repo.GetPin(ctx, capabilityID, version)
	if err != nil {
		return nil, "", err
	}
	a, ma, err := s.Resolve(ctx, pin.AdapterID)
	if err != nil {
		return nil, "", err
	}
	if ma.Provider != pin.Provider {
		return nil, "", domerr.New(domerr.CodeInvalidInput,
			"adapter provider changed since this capability was pinned; re-pin the capability")
	}
	return a, pin.ModelIdentifier, nil
}

// Unpin removes the pin for a capability version.
func (s *Service) Unpin(ctx context.Context, capabilityID uuid.UUID, version int) error {
	return s.repo.DeletePin(ctx, capabilityID, version)
}

// Pricing is a model's per-token price in USD, derived from the pinned adapter's
// config (P-145). Per-million is the natural provider unit; the caller divides by
// 1e6 per token.
type Pricing struct {
	InputPerMillionUSD  float64
	OutputPerMillionUSD float64
}

// Cost returns the USD cost of a call given input/output token counts.
func (p Pricing) Cost(inputTokens, outputTokens int) float64 {
	return (float64(inputTokens)*p.InputPerMillionUSD + float64(outputTokens)*p.OutputPerMillionUSD) / 1e6
}

// Priced reports whether any price is configured.
func (p Pricing) Priced() bool { return p.InputPerMillionUSD > 0 || p.OutputPerMillionUSD > 0 }

// PriceForCapability returns the token pricing for a capability version's pinned
// adapter. ok is false (and pricing zero) when the capability has no pin or the
// pinned adapter carries no price — the caller still meters tokens, just at zero
// cost.
func (s *Service) PriceForCapability(ctx context.Context, capabilityID uuid.UUID, version int) (Pricing, bool, error) {
	ma, err := s.adapterForCapability(ctx, capabilityID, version)
	if err != nil {
		if de := domerr.As(err); de != nil && de.Code == domerr.CodeNotFound {
			return Pricing{}, false, nil
		}
		return Pricing{}, false, err
	}
	p := Pricing{InputPerMillionUSD: ma.Config.InputCostPerMillion, OutputPerMillionUSD: ma.Config.OutputCostPerMillion}
	return p, p.Priced(), nil
}

// OrgForCapability resolves the owning organization of a capability via its
// pinned adapter (P-145 budget scoping). A capability with no pin yields a
// not-found — org-scoped budgets only apply to pinned (generative) capabilities.
func (s *Service) OrgForCapability(ctx context.Context, capabilityID uuid.UUID) (uuid.UUID, error) {
	ma, err := s.adapterForCapability(ctx, capabilityID, 0)
	if err != nil {
		return uuid.UUID{}, err
	}
	return ma.OrgID, nil
}

func (s *Service) adapterForCapability(ctx context.Context, capabilityID uuid.UUID, version int) (*ModelAdapter, error) {
	pin, err := s.repo.GetPin(ctx, capabilityID, version)
	if err != nil {
		return nil, err
	}
	return s.repo.GetByID(ctx, pin.AdapterID)
}
