package session

import (
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Role is who produced a message.
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleSystem    Role = "system"
)

// Valid reports whether r is a storable role.
func (r Role) Valid() bool {
	switch r {
	case RoleUser, RoleAssistant, RoleSystem:
		return true
	}
	return false
}

// Status is a session's lifecycle state. Archived sessions are readable and
// restorable; they simply stop accepting turns.
type Status string

const (
	StatusActive   Status = "active"
	StatusArchived Status = "archived"
)

// Session is one conversation with one capability.
type Session struct {
	ID           uuid.UUID  `json:"id"`
	CapabilityID uuid.UUID  `json:"capability_id"`
	OrgID        uuid.UUID  `json:"org_id"`
	WorkspaceID  uuid.UUID  `json:"workspace_id"`
	UserID       *uuid.UUID `json:"user_id,omitempty"`
	// ExternalRef is an identity owned by the CALLING product, not by Pradra —
	// an e-commerce app's shopper is not a Pradra user and must not become one.
	ExternalRef string `json:"external_ref,omitempty"`
	// Principal is the P-200 D6 opaque caller-supplied tenant/user blob, stamped
	// once at creation and never mutable afterwards: a client that could change
	// it could re-point a live conversation at another customer's data mid-way.
	// It is never rendered into a prompt and never offered as a tool argument.
	Principal map[string]any `json:"principal,omitempty"`

	Title string `json:"title"`

	// ContextSummary is the rolling summary of messages that fell out of the
	// replay window; ContextSummaryUptoID is the newest message it covers.
	ContextSummary       string     `json:"context_summary,omitempty"`
	ContextSummaryUptoID *uuid.UUID `json:"context_summary_upto_id,omitempty"`

	Status        Status     `json:"status"`
	LastMessageAt *time.Time `json:"last_message_at,omitempty"`
	MessageCount  int        `json:"message_count"`

	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	DeletedAt *time.Time `json:"deleted_at,omitempty"`
}

// Message is one turn's utterance.
type Message struct {
	ID        uuid.UUID `json:"id"`
	SessionID uuid.UUID `json:"session_id"`
	Seq       int       `json:"seq"`
	Role      Role      `json:"role"`
	Content   string    `json:"content"`
	// ToolDigest is the truncated tool output this assistant turn saw. Replayed
	// inside a <retrieved-data> tag, never as prose.
	ToolDigest map[string]any `json:"tool_digest,omitempty"`

	InputTokens  int     `json:"input_tokens"`
	OutputTokens int     `json:"output_tokens"`
	CostUSD      float64 `json:"cost_usd"`

	RunID *uuid.UUID `json:"run_id,omitempty"`

	CreatedAt time.Time `json:"created_at"`
}

// maxTitleLen bounds an auto-derived or client-supplied title.
const maxTitleLen = 120

// maxPrincipalBytes bounds the opaque blob, matching the tool-worker cap
// (P-201): it rides every dispatch born from this session.
const maxPrincipalBytes = 2048

// reservedPrincipalKeys are names the dispatch payload already uses; refusing
// them keeps a caller from shadowing a system field in a tool handler's context.
var reservedPrincipalKeys = []string{"job_id", "tool", "args", "run_id", "attempt"}

// maxExternalRefLen bounds the product-owned identifier.
const maxExternalRefLen = 255

// CreateInput creates a session. Principal appears here and nowhere else — it is
// write-once by construction, not by a runtime check that could be forgotten on
// the next endpoint.
type CreateInput struct {
	CapabilityID uuid.UUID
	ExternalRef  string
	Title        string
	Principal    map[string]any
	UserID       *uuid.UUID
}

// Validate bounds the client-supplied fields.
func (in *CreateInput) Validate() error {
	var details []domerr.Detail
	if in.CapabilityID == (uuid.UUID{}) {
		details = append(details, domerr.Detail{Field: "capability_id", Issue: "is required"})
	}
	in.ExternalRef = strings.TrimSpace(in.ExternalRef)
	if len(in.ExternalRef) > maxExternalRefLen {
		details = append(details, domerr.Detail{Field: "external_ref", Issue: "must be at most 255 characters"})
	}
	in.Title = truncate(strings.TrimSpace(in.Title), maxTitleLen)
	details = append(details, principalDetails(in.Principal)...)
	if len(details) > 0 {
		return domerr.NewWithDetails(domerr.CodeInvalidInput, "invalid session", details...)
	}
	return nil
}

// principalDetails checks the opaque blob's SHAPE only. Its contents are never
// interpreted: Pradra does not know what a tenant of the product is, and
// deliberately does not use this for its own authorization (that stays API
// token + RBAC).
func principalDetails(p map[string]any) []domerr.Detail {
	if p == nil {
		return nil
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return []domerr.Detail{{Field: "principal", Issue: "must be JSON-encodable"}}
	}
	if len(raw) > maxPrincipalBytes {
		return []domerr.Detail{{Field: "principal", Issue: "must encode to at most 2048 bytes"}}
	}
	for k := range p {
		for _, reserved := range reservedPrincipalKeys {
			if strings.EqualFold(k, reserved) {
				return []domerr.Detail{{Field: "principal." + k, Issue: "is a reserved key"}}
			}
		}
	}
	return nil
}

// UpdateInput is everything a client may change after creation. Note what is
// absent: principal, capability, and tenant scope. The struct IS the immutability
// guarantee — there is no field to carry a re-pointed principal through.
type UpdateInput struct {
	SessionID uuid.UUID
	Title     *string
	Status    *Status
}

// Validate bounds the mutable fields.
func (in *UpdateInput) Validate() error {
	var details []domerr.Detail
	if in.Title != nil {
		t := truncate(strings.TrimSpace(*in.Title), maxTitleLen)
		in.Title = &t
	}
	if in.Status != nil && *in.Status != StatusActive && *in.Status != StatusArchived {
		details = append(details, domerr.Detail{Field: "status", Issue: "must be active or archived"})
	}
	if in.Title == nil && in.Status == nil {
		details = append(details, domerr.Detail{Field: "title", Issue: "nothing to update"})
	}
	if len(details) > 0 {
		return domerr.NewWithDetails(domerr.CodeInvalidInput, "invalid session update", details...)
	}
	return nil
}

// TurnInput records both halves of one served turn. Both messages are written
// together so replay order can never interleave two concurrent turns.
type TurnInput struct {
	SessionID uuid.UUID
	// UserContent is what the caller said, already reduced to text.
	UserContent string
	// AssistantContent is what was served back. On a content-filter hit (P-142)
	// this is the WITHHELD message, not the flagged text — the transcript stores
	// what the consumer actually received.
	AssistantContent string
	// ToolDigest is the truncated tool output of this turn, or nil.
	ToolDigest map[string]any

	InputTokens  int
	OutputTokens int
	CostUSD      float64

	RunID *uuid.UUID
}

// ListParams filters and paginates a capability's or workspace's sessions.
type ListParams struct {
	CapabilityID uuid.UUID
	WorkspaceID  uuid.UUID
	ExternalRef  string
	Status       Status
	Page         int
	PageSize     int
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

// MessageListParams paginates a session's transcript.
type MessageListParams struct {
	SessionID uuid.UUID
	Page      int
	PageSize  int
}

// Normalize applies defaults and clamps bounds.
func (p *MessageListParams) Normalize() {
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
func (p MessageListParams) Offset() int { return (p.Page - 1) * p.PageSize }

// truncate cuts s to at most n bytes, backing off to a rune boundary so a
// multi-byte character is never split into invalid UTF-8 (which Postgres rejects
// outright on a text column).
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := s[:n]
	for len(cut) > 0 {
		if r, size := utf8.DecodeLastRuneInString(cut); r != utf8.RuneError || size > 1 {
			break
		}
		cut = cut[:len(cut)-1]
	}
	return cut
}
