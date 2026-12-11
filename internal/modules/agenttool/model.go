package agenttool

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// SideEffect classifies what a tool call does to the world. Every tool MUST
// carry a class — an unclassified destructive tool cannot exist (P-160 scope).
type SideEffect string

const (
	// ReadOnly tools run freely inside the loop.
	ReadOnly SideEffect = "read_only"
	// ReversibleWrite tools run only when the agent capability config opts in.
	ReversibleWrite SideEffect = "reversible_write"
	// Consequential tools ALWAYS require human approval before executing.
	Consequential SideEffect = "consequential"
)

// Valid reports whether s is a known side-effect class.
func (s SideEffect) Valid() bool {
	switch s {
	case ReadOnly, ReversibleWrite, Consequential:
		return true
	}
	return false
}

// Backing is what executes a tool call.
type Backing string

const (
	BackingNative    Backing = "native"
	BackingConnector Backing = "connector"
	BackingPlugin    Backing = "plugin"
	// BackingExternal executes the tool in the DEVELOPER's own process, on the
	// developer's infrastructure (P-201). Pradra never holds the code. This is
	// the opposite axis from BackingPlugin, which uploads an image and runs it
	// inside Pradra's cluster — the two coexist, neither replaces the other.
	BackingExternal Backing = "external"
)

// Valid reports whether b is a known backing.
func (b Backing) Valid() bool {
	switch b {
	case BackingNative, BackingConnector, BackingPlugin, BackingExternal:
		return true
	}
	return false
}

// Transport is how an external tool call reaches the developer's code.
type Transport string

const (
	// TransportWorker: the developer's process long-polls Pradra and claims the
	// call. Needs no inbound reachability, so it works from a laptop, a private
	// VPC, or a NAT'd self-host box.
	TransportWorker Transport = "worker"
	// TransportWebhook: Pradra calls the developer's HTTPS endpoint. Deferred to
	// P-206 — declared here so the vocabulary is settled, refused at save until
	// the transport exists.
	TransportWebhook Transport = "webhook"
)

// ManagedBy records who owns a tool definition.
type ManagedBy string

const (
	// ManagedByConsole: created by a human through the API/UI.
	ManagedByConsole ManagedBy = "console"
	// ManagedBySDK: auto-registered from a worker manifest (P-200 D2). Its
	// fields are read-only in the console so a console edit is never silently
	// overwritten by the next worker connect.
	ManagedBySDK ManagedBy = "sdk"
)

// Valid reports whether m is a known ownership.
func (m ManagedBy) Valid() bool { return m == ManagedByConsole || m == ManagedBySDK }

// Native backing kinds.
const (
	NativePredict      = "predict"
	NativeDatasetStats = "dataset_stats"
	// NativeKnowledgeSearch searches ONE pinned knowledge source (P-203). The
	// source is named in backing_ref, never in the args: with a source filter as
	// an argument the model has to guess the right value, and a wrong guess
	// silently becomes a search of a different document reported as the user's
	// own. One tool = one document makes the scope configuration, not a guess.
	NativeKnowledgeSearch = "knowledge_search"
)

// Status is a tool's availability. A disabled tool stays granted but refuses
// dispatch (mirrors the plugin registry's enabled-only usability rule).
type Status string

const (
	StatusEnabled  Status = "enabled"
	StatusDisabled Status = "disabled"
)

// Valid reports whether s is a known status.
func (s Status) Valid() bool { return s == StatusEnabled || s == StatusDisabled }

// Tool is one registered function an agent may be granted.
type Tool struct {
	ID          uuid.UUID `json:"id"`
	OrgID       uuid.UUID `json:"org_id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`

	InputSchema  map[string]any `json:"input_schema"`
	OutputSchema map[string]any `json:"output_schema"`

	SideEffect SideEffect `json:"side_effect_class"`
	CostWeight float64    `json:"cost_weight"`
	// Permission is an optional "action:resource" the invoker must hold.
	Permission string `json:"permission,omitempty"`

	Backing    Backing        `json:"backing"`
	BackingRef map[string]any `json:"backing_ref"`

	// ManagedBy distinguishes a human-created tool from one auto-registered by
	// an SDK worker; WorkerPoolID is set for external/worker tools.
	ManagedBy    ManagedBy  `json:"managed_by"`
	WorkerPoolID *uuid.UUID `json:"worker_pool_id,omitempty"`

	// Routing is the P-206 selection metadata. All of it is optional: a tool
	// that declares none still competes on its own name, it just competes less
	// well.
	Routing Routing `json:"routing"`

	Status    Status     `json:"status"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	CreatedBy *uuid.UUID `json:"created_by,omitempty"`
	UpdatedBy *uuid.UUID `json:"updated_by,omitempty"`
}

// Grant is one allowlist entry: capability X may call tool Y.
type Grant struct {
	ID           uuid.UUID  `json:"id"`
	CapabilityID uuid.UUID  `json:"capability_id"`
	ToolID       uuid.UUID  `json:"tool_id"`
	CreatedAt    time.Time  `json:"created_at"`
	CreatedBy    *uuid.UUID `json:"created_by,omitempty"`
	// Tool is populated on grant listings so the agent runtime and the UI get
	// the full tool definition in one read.
	Tool *Tool `json:"tool,omitempty"`
}

// UpsertInput creates or updates a tool.
type UpsertInput struct {
	OrgID        uuid.UUID
	Name         string
	Description  string
	InputSchema  map[string]any
	OutputSchema map[string]any
	SideEffect   SideEffect
	CostWeight   float64
	Permission   string
	Backing      Backing
	BackingRef   map[string]any
	Status       Status
	ActorID      *uuid.UUID

	// ManagedBy defaults to console; the auto-register path sets sdk.
	ManagedBy    ManagedBy
	WorkerPoolID *uuid.UUID

	// Routing is the optional P-206 selection metadata.
	Routing Routing
}

// Routing is how a tool advertises itself to the deterministic selector
// (P-206). It exists because the tool manifest is paid for on EVERY turn: at
// fifty granted tools the catalogue is both expensive and worse for the model's
// routing accuracy, so the model is offered a budgeted subset chosen from this.
type Routing struct {
	// Keywords are exact words that should surface the tool. Matched
	// case-insensitively against the user's message.
	Keywords []string `json:"keywords,omitempty"`
	// Patterns are regular expressions for shapes a keyword cannot express — an
	// order-number format, an SKU. Compiled at save so a bad one is a 422 at
	// configuration time, never a 500 mid-run (the P-089 posture).
	Patterns []string `json:"patterns,omitempty"`
	// Priority breaks ties between equal scores, before registration order.
	Priority int `json:"priority,omitempty"`
	// Fallback offers the tool when NOTHING scores. Without at least one, a
	// vague opening message reaches the model with an empty catalogue.
	Fallback bool `json:"fallback,omitempty"`
}

// maxRoutingEntries bounds each list so one tool cannot make every selection
// pass expensive for the whole catalogue.
const maxRoutingEntries = 32

// Validate checks the routing metadata's shape and compiles every pattern.
func (r Routing) Validate() []domerr.Detail {
	var details []domerr.Detail
	if len(r.Keywords) > maxRoutingEntries {
		details = append(details, domerr.Detail{Field: "routing.keywords",
			Issue: fmt.Sprintf("must be at most %d entries", maxRoutingEntries)})
	}
	if len(r.Patterns) > maxRoutingEntries {
		details = append(details, domerr.Detail{Field: "routing.patterns",
			Issue: fmt.Sprintf("must be at most %d entries", maxRoutingEntries)})
	}
	for i, k := range r.Keywords {
		if strings.TrimSpace(k) == "" {
			details = append(details, domerr.Detail{
				Field: fmt.Sprintf("routing.keywords[%d]", i), Issue: "must not be blank"})
		}
	}
	for i, p := range r.Patterns {
		if _, err := regexp.Compile("(?i)" + p); err != nil {
			details = append(details, domerr.Detail{
				Field: fmt.Sprintf("routing.patterns[%d]", i),
				Issue: "invalid regular expression: " + err.Error()})
		}
	}
	if r.Priority < 0 || r.Priority > 1000 {
		details = append(details, domerr.Detail{Field: "routing.priority", Issue: "must be between 0 and 1000"})
	}
	return details
}

// Validate applies the save-time checks (P-089 posture: bad configuration is
// stopped at the door, never at dispatch time).
func (in *UpsertInput) Validate() error {
	var details []domerr.Detail
	if strings.TrimSpace(in.Name) == "" {
		details = append(details, domerr.Detail{Field: "name", Issue: "is required"})
	}
	if len(in.Name) > 128 {
		details = append(details, domerr.Detail{Field: "name", Issue: "must be at most 128 characters"})
	}
	if !in.SideEffect.Valid() {
		details = append(details, domerr.Detail{Field: "side_effect_class",
			Issue: "must be one of read_only, reversible_write, consequential"})
	}
	if in.CostWeight < 0 {
		details = append(details, domerr.Detail{Field: "cost_weight", Issue: "must be >= 0"})
	}
	if !in.Backing.Valid() {
		details = append(details, domerr.Detail{Field: "backing", Issue: "must be one of native, connector, plugin"})
	}
	if in.Status == "" {
		in.Status = StatusEnabled
	}
	if !in.Status.Valid() {
		details = append(details, domerr.Detail{Field: "status", Issue: "must be enabled or disabled"})
	}
	if in.ManagedBy == "" {
		in.ManagedBy = ManagedByConsole
	}
	if !in.ManagedBy.Valid() {
		details = append(details, domerr.Detail{Field: "managed_by", Issue: "must be console or sdk"})
	}
	if in.Permission != "" && len(strings.Split(in.Permission, ":")) != 2 {
		details = append(details, domerr.Detail{Field: "permission", Issue: `must be "action:resource"`})
	}
	// The contract schemas use the capability contract shape and whitelist, so
	// one vocabulary validates capabilities and tools alike.
	if err := ai_capability.ValidateContract(in.InputSchema, "inputs"); err != nil {
		details = append(details, domerr.Detail{Field: "input_schema", Issue: err.Error()})
	} else {
		details = append(details, ai_capability.ValidateInputTypes(in.InputSchema)...)
	}
	if err := ai_capability.ValidateContract(in.OutputSchema, "outputs"); err != nil {
		details = append(details, domerr.Detail{Field: "output_schema", Issue: err.Error()})
	}
	details = append(details, validateBackingRef(in.Backing, in.BackingRef)...)
	details = append(details, in.Routing.Validate()...)
	if len(details) > 0 {
		return domerr.NewWithDetails(domerr.CodeInvalidInput, "invalid agent tool", details...)
	}
	if in.InputSchema == nil {
		in.InputSchema = map[string]any{}
	}
	if in.OutputSchema == nil {
		in.OutputSchema = map[string]any{}
	}
	if in.BackingRef == nil {
		in.BackingRef = map[string]any{}
	}
	return nil
}

// validateBackingRef checks the backing-specific reference shape at save.
func validateBackingRef(b Backing, ref map[string]any) []domerr.Detail {
	switch b {
	case BackingNative:
		kind, _ := ref["kind"].(string)
		switch kind {
		case NativePredict:
			if _, err := refUUID(ref, "capability_id"); err != nil {
				return []domerr.Detail{{Field: "backing_ref.capability_id", Issue: "must be the UUID of the capability this tool predicts"}}
			}
		case NativeDatasetStats:
			// dataset id arrives as a tool arg, not in the ref.
		case NativeKnowledgeSearch:
			if _, err := refUUID(ref, "source_id"); err != nil {
				return []domerr.Detail{{Field: "backing_ref.source_id",
					Issue: "must be the UUID of the knowledge source this tool searches"}}
			}
		default:
			return []domerr.Detail{{Field: "backing_ref.kind",
				Issue: "must be one of predict, dataset_stats, knowledge_search"}}
		}
	case BackingConnector:
		if _, err := refUUID(ref, "connector_id"); err != nil {
			return []domerr.Detail{{Field: "backing_ref.connector_id", Issue: "must be the UUID of a registered connector"}}
		}
	case BackingPlugin:
		if name, _ := ref["name"].(string); strings.TrimSpace(name) == "" {
			return []domerr.Detail{{Field: "backing_ref.name", Issue: "must be the plugin name"}}
		}
	case BackingExternal:
		return validateExternalRef(ref)
	}
	return nil
}

// validateExternalRef checks the external backing's transport reference at
// save. Both transports carry the same tool definition; only the way the call
// arrives differs, which is why a product can switch by editing configuration
// and touching no tool code.
func validateExternalRef(ref map[string]any) []domerr.Detail {
	transport, _ := ref["transport"].(string)
	switch Transport(transport) {
	case TransportWorker:
		if pool, _ := ref["pool"].(string); strings.TrimSpace(pool) == "" {
			return []domerr.Detail{{Field: "backing_ref.pool",
				Issue: "must be the name of a registered tool worker pool"}}
		}
		return nil
	case TransportWebhook:
		url, _ := ref["url"].(string)
		details := validateWebhookURL(url)
		// The signing secret's existence is checked in the service (it needs a
		// store lookup); its presence is checked here, where every other
		// shape rule lives.
		if _, err := refUUID(ref, "secret_id"); err != nil {
			details = append(details, domerr.Detail{Field: "backing_ref.secret_id",
				Issue: "must be the UUID of a secret holding the webhook signing key"})
		}
		return details
	default:
		return []domerr.Detail{{Field: "backing_ref.transport", Issue: `must be "worker" or "webhook"`}}
	}
}

// refUUID reads a UUID string field out of a backing ref.
func refUUID(ref map[string]any, key string) (uuid.UUID, error) {
	s, _ := ref[key].(string)
	return uuid.Parse(s)
}

// ListParams paginates an org's tools.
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
		p.PageSize = 50
	}
	if p.PageSize > 200 {
		p.PageSize = 200
	}
}

// Offset returns the SQL offset for the normalized page.
func (p ListParams) Offset() int { return (p.Page - 1) * p.PageSize }
