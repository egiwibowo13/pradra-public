// Package budget implements token/cost accounting and budgets for generative
// predictions (P-145). LLM inference is metered spend, so every generative
// prediction's tokens + USD cost are booked per capability and per org, and a
// budget-exhausted capability/org is hard-stopped on the serving path with the
// standard 429 — enforced by a cheap synchronous check backed by an
// asynchronously-written per-period spend counter.
//
// See docs/future/05-generative-ai.md ("Cost Control") and plans/P-145.
package budget

import (
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Scope is what a budget (and a spend counter) is keyed by.
type Scope string

const (
	ScopeCapability Scope = "capability"
	ScopeOrg        Scope = "org"
)

// Valid reports whether s is a known scope.
func (s Scope) Valid() bool { return s == ScopeCapability || s == ScopeOrg }

// Budget is a monthly token/cost cap on generative spend for one capability or
// one org. At least one of LimitUSD / LimitTokens is set.
type Budget struct {
	ID           uuid.UUID  `json:"id"`
	Scope        Scope      `json:"scope"`
	CapabilityID *uuid.UUID `json:"capability_id,omitempty"`
	OrgID        *uuid.UUID `json:"org_id,omitempty"`
	Period       string     `json:"period"`
	LimitUSD     *float64   `json:"limit_usd,omitempty"`
	LimitTokens  *int64     `json:"limit_tokens,omitempty"`
	Enabled      bool       `json:"enabled"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	CreatedBy    *uuid.UUID `json:"created_by,omitempty"`
	UpdatedBy    *uuid.UUID `json:"updated_by,omitempty"`
}

// scopeID returns the uuid this budget is keyed by.
func (b Budget) scopeID() uuid.UUID {
	if b.Scope == ScopeOrg && b.OrgID != nil {
		return *b.OrgID
	}
	if b.CapabilityID != nil {
		return *b.CapabilityID
	}
	return uuid.UUID{}
}

// exceeded reports whether the given period spend has hit or passed either cap.
func (b Budget) exceeded(s Spend) bool {
	if b.LimitUSD != nil && s.CostUSD >= *b.LimitUSD {
		return true
	}
	if b.LimitTokens != nil && s.Tokens >= *b.LimitTokens {
		return true
	}
	return false
}

// UpsertBudgetInput creates or replaces the budget for a scope target.
type UpsertBudgetInput struct {
	Scope        Scope
	CapabilityID *uuid.UUID
	OrgID        *uuid.UUID
	LimitUSD     *float64
	LimitTokens  *int64
	Enabled      bool
	ActorID      *uuid.UUID
}

// Validate rejects a malformed budget at save (P-089 posture).
func (in UpsertBudgetInput) Validate() error {
	if !in.Scope.Valid() {
		return domerr.New(domerr.CodeInvalidInput, "scope must be 'capability' or 'org'")
	}
	switch in.Scope {
	case ScopeCapability:
		if in.CapabilityID == nil || *in.CapabilityID == (uuid.UUID{}) {
			return domerr.New(domerr.CodeInvalidInput, "capability_id is required for a capability budget")
		}
		if in.OrgID != nil {
			return domerr.New(domerr.CodeInvalidInput, "org_id must be empty for a capability budget")
		}
	case ScopeOrg:
		if in.OrgID == nil || *in.OrgID == (uuid.UUID{}) {
			return domerr.New(domerr.CodeInvalidInput, "org_id is required for an org budget")
		}
		if in.CapabilityID != nil {
			return domerr.New(domerr.CodeInvalidInput, "capability_id must be empty for an org budget")
		}
	}
	if in.LimitUSD == nil && in.LimitTokens == nil {
		return domerr.New(domerr.CodeInvalidInput, "a budget must set at least one of limit_usd or limit_tokens")
	}
	if in.LimitUSD != nil && *in.LimitUSD < 0 {
		return domerr.New(domerr.CodeInvalidInput, "limit_usd must be >= 0")
	}
	if in.LimitTokens != nil && *in.LimitTokens < 0 {
		return domerr.New(domerr.CodeInvalidInput, "limit_tokens must be >= 0")
	}
	return nil
}

// Spend is the accumulated metered spend of a scope within a period.
type Spend struct {
	Scope       Scope     `json:"scope"`
	ScopeID     uuid.UUID `json:"scope_id"`
	PeriodStart time.Time `json:"period_start"`
	Tokens      int64     `json:"tokens"`
	CostUSD     float64   `json:"cost_usd"`
}

// periodStart returns the first instant of the monthly billing window that t
// falls in, in UTC. A new month is a new period, which is how a budget "resets".
func periodStart(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}
