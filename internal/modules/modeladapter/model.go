package modeladapter

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Provider identifies which backend an adapter talks to. The vocabulary is
// closed: a new provider widens this list (and the migration CHECK), it is not
// free-form.
type Provider string

const (
	// ProviderAnthropic and ProviderOpenAI are closed-weight provider APIs.
	ProviderAnthropic Provider = "anthropic"
	ProviderOpenAI    Provider = "openai"
	// ProviderSelfHosted is an open-weight model served from the Inference Plane
	// over an HTTP endpoint. The choice for data that must not leave the platform.
	ProviderSelfHosted Provider = "selfhosted"
)

// Valid reports whether p is a known provider.
func (p Provider) Valid() bool {
	switch p {
	case ProviderAnthropic, ProviderOpenAI, ProviderSelfHosted:
		return true
	}
	return false
}

// NeedsAPIKey reports whether a provider requires a credential. Self-hosted
// models behind the mesh may need none; the closed providers always do.
func (p Provider) NeedsAPIKey() bool {
	return p == ProviderAnthropic || p == ProviderOpenAI
}

func providerList() string {
	return string(ProviderAnthropic) + ", " + string(ProviderOpenAI) + ", " + string(ProviderSelfHosted)
}

// AdapterConfig is the non-secret half of an adapter's configuration. Only the
// fields relevant to a provider are populated.
type AdapterConfig struct {
	// BaseURL overrides the provider's default API host (self-hosted endpoint,
	// or a gateway in front of a closed provider). Required for selfhosted.
	BaseURL string `json:"base_url,omitempty"`
	// APIVersion pins a provider API version header where the provider uses one
	// (e.g. Anthropic's anthropic-version). Optional; a sensible default applies.
	APIVersion string `json:"api_version,omitempty"`
	// Headers are extra non-secret request headers (org id, routing hints).
	Headers map[string]string `json:"headers,omitempty"`
	// InputCostPerMillion and OutputCostPerMillion are the model's token price in
	// USD per 1,000,000 tokens (P-145). Zero means "unpriced" — tokens are still
	// metered, cost is recorded as 0. Kept on the adapter because the adapter is
	// the model's home; a re-pin to a different model re-prices with it.
	InputCostPerMillion  float64 `json:"input_cost_per_million,omitempty"`
	OutputCostPerMillion float64 `json:"output_cost_per_million,omitempty"`
}

// Credential is the secret half of an adapter: the provider API key. It is
// sealed at rest and decrypted only to reach the provider at call time. It is
// never serialized into an API response or an audit event.
type Credential struct {
	APIKey string `json:"api_key,omitempty"`
}

// IsZero reports whether no secret material is present.
func (c Credential) IsZero() bool { return c.APIKey == "" }

// ModelAdapter is one configured backend in an org's registry. The credential
// is never a field here — it is sealed in the DB and surfaced only to the
// runtime adapter at call time.
type ModelAdapter struct {
	ID          uuid.UUID `json:"id"`
	OrgID       uuid.UUID `json:"org_id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Provider    Provider  `json:"provider"`
	// ModelIdentifier is the exact pinned model string. No "latest" sentinel.
	ModelIdentifier string        `json:"model_identifier"`
	Config          AdapterConfig `json:"config"`
	// HasSecret tells a client whether a credential is stored, without ever
	// revealing it. True when either secret_ciphertext or secret_id is set.
	HasSecret bool `json:"has_secret"`
	// SecretID references a central secret store (P-148) entry of type
	// llm_api_key. When set, it is the primary credential source at resolve
	// time; secret_ciphertext stays as the additive inline fallback.
	SecretID *uuid.UUID `json:"secret_id,omitempty"`

	Enabled         bool   `json:"enabled"`
	Deprecated      bool   `json:"deprecated"`
	DeprecationNote string `json:"deprecation_note,omitempty"`

	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	CreatedBy *uuid.UUID `json:"created_by,omitempty"`
	UpdatedBy *uuid.UUID `json:"updated_by,omitempty"`
}

// UpsertInput is the validated input for creating or replacing an adapter. A
// nil Secret leaves an existing adapter's stored credential untouched on update;
// on create it means the backend needs none.
type UpsertInput struct {
	OrgID           uuid.UUID
	Name            string
	Description     string
	Provider        Provider
	ModelIdentifier string
	Config          AdapterConfig
	Secret          *Credential
	// SecretID, when set, references a central secret store (P-148) entry
	// instead of an inline credential. It takes priority over Secret; when
	// both are present, Secret is ignored (a request should send one or the
	// other, but a stray inline value never overrides the reference).
	SecretID        *uuid.UUID
	Enabled         bool
	Deprecated      bool
	DeprecationNote string
	CreatedBy       *uuid.UUID
}

// Normalize trims and applies defaults.
func (in *UpsertInput) Normalize() {
	in.Name = strings.TrimSpace(in.Name)
	in.ModelIdentifier = strings.TrimSpace(in.ModelIdentifier)
	in.Config.BaseURL = strings.TrimSpace(in.Config.BaseURL)
	in.Config.APIVersion = strings.TrimSpace(in.Config.APIVersion)
}

// Validate checks required fields per provider. It is called after Normalize.
func (in UpsertInput) Validate() error {
	if in.Name == "" {
		return fmt.Errorf("name is required")
	}
	if len(in.Name) > 128 {
		return fmt.Errorf("name must be at most 128 characters")
	}
	if !in.Provider.Valid() {
		return fmt.Errorf("invalid provider %q: allowed providers are %s", in.Provider, providerList())
	}
	if in.ModelIdentifier == "" {
		// The whole point of the registry: no pin, no adapter. "latest" is refused.
		return fmt.Errorf("model_identifier is required: pin an exact model, not \"latest\"")
	}
	if len(in.ModelIdentifier) > 256 {
		return fmt.Errorf("model_identifier must be at most 256 characters")
	}
	if in.Provider == ProviderSelfHosted && in.Config.BaseURL == "" {
		return fmt.Errorf("config.base_url is required for a self-hosted adapter")
	}
	return nil
}

// ListParams paginates an org's adapters.
type ListParams struct {
	OrgID    uuid.UUID
	Page     int
	PageSize int
}

// Normalize applies defaults and clamps bounds.
func (p *ListParams) Normalize() {
	if p.Page < 1 {
		p.Page = 1
	}
	if p.PageSize < 1 {
		p.PageSize = 20
	}
	if p.PageSize > 100 {
		p.PageSize = 100
	}
}

// Offset returns the SQL offset for the normalized page.
func (p ListParams) Offset() int { return (p.Page - 1) * p.PageSize }

// Pin binds a capability version to an adapter and snapshots the exact model
// identifier at pin time — the lineage anchor an output is attributed to.
type Pin struct {
	ID                uuid.UUID  `json:"id"`
	CapabilityID      uuid.UUID  `json:"capability_id"`
	CapabilityVersion int        `json:"capability_version"`
	AdapterID         uuid.UUID  `json:"adapter_id"`
	Provider          Provider   `json:"provider"`
	ModelIdentifier   string     `json:"model_identifier"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
	CreatedBy         *uuid.UUID `json:"created_by,omitempty"`
}

// PinInput is the validated input for pinning a capability version to an adapter.
type PinInput struct {
	CapabilityID      uuid.UUID
	CapabilityVersion int
	AdapterID         uuid.UUID
	CreatedBy         *uuid.UUID
}

// Validate checks required references.
func (in PinInput) Validate() error {
	if in.CapabilityID == (uuid.UUID{}) {
		return fmt.Errorf("capability_id is required")
	}
	if in.AdapterID == (uuid.UUID{}) {
		return fmt.Errorf("adapter_id is required")
	}
	if in.CapabilityVersion < 0 {
		return fmt.Errorf("capability_version must not be negative")
	}
	return nil
}
