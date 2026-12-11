// Package subscription implements the per-org subscription plan catalog and
// resource-count entitlements (P-190).
//
// A plan is a platform-level record (managed by platform_admin) carrying
// `limits`: the maximum number of a given resource an org on that plan may
// create. Every org has exactly one active subscription; new orgs auto-
// subscribe to the single default plan. Entitlement is checked at create time
// by consumer modules (ai_solution, ai_capability, workspace, …) via the
// QuotaGuard seam — the consumer counts what it already has, this module
// resolves the plan limit and compares. Over-limit → CodePlanLimitExceeded (403).
//
// This is resource-count entitlement, NOT usage metering — token/cost budgets
// live in the separate budget module (P-145). Paid upgrades live in the
// separate payment module (P-191), which drives ChangePlan; this module exposes
// the seam, never the checkout.
package subscription

import (
	"strings"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// limitKeys is the whitelist of accepted `limits` keys. A plan may set any
// subset; an absent key means "unlimited" for that resource. Adding a key here
// needs no migration — the column is JSONB.
var limitKeys = map[string]bool{
	"max_solutions":                 true,
	"max_capabilities_per_solution": true,
	"max_workspaces":                true,
	"max_datasets":                  true,
	"max_deployments":               true,
	"max_members":                   true,
}

// LimitKeys returns the whitelisted limit keys (for docs/FE hints).
func LimitKeys() []string {
	out := make([]string, 0, len(limitKeys))
	for k := range limitKeys {
		out = append(out, k)
	}
	return out
}

// Limits maps a whitelisted key to its maximum. Absent key = unlimited.
type Limits map[string]int64

// Get returns the limit for key and whether one is set. A missing key is
// unlimited (ok=false).
func (l Limits) Get(key string) (int64, bool) {
	if l == nil {
		return 0, false
	}
	v, ok := l[key]
	return v, ok
}

// validate rejects unknown keys and negative caps at save time.
func (l Limits) validate() error {
	for k, v := range l {
		if !limitKeys[k] {
			return domerr.NewWithDetails(domerr.CodeInvalidInput,
				"unknown limit key",
				domerr.Detail{Field: "limits." + k, Issue: "not a recognized entitlement key"})
		}
		if v < 0 {
			return domerr.NewWithDetails(domerr.CodeInvalidInput,
				"limit must be >= 0",
				domerr.Detail{Field: "limits." + k, Issue: "must be >= 0"})
		}
	}
	return nil
}

// PlanPrice is a plan's operator-set price in one currency (P-195). There is no
// FX conversion — each currency carries its own amount. Currency is an
// upper-case ISO-4217 code.
type PlanPrice struct {
	Currency string  `json:"currency"`
	Amount   float64 `json:"amount"`
}

// Plan is one catalog entry. Platform-level: not scoped to an org.
type Plan struct {
	ID          uuid.UUID `json:"id"`
	Code        string    `json:"code"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Limits      Limits    `json:"limits"`
	IsDefault   bool      `json:"is_default"`
	IsActive    bool      `json:"is_active"`
	// Prices holds one amount per currency (P-195). Empty = the plan has no
	// self-serve price (contact sales). A currency may be present here before any
	// gateway charges it (dormant, e.g. a pre-set USD price while USD is off).
	Prices    []PlanPrice `json:"prices"`
	SortOrder int         `json:"sort_order"`
	CreatedAt time.Time   `json:"created_at"`
	UpdatedAt time.Time   `json:"updated_at"`
	CreatedBy *uuid.UUID  `json:"created_by,omitempty"`
	UpdatedBy *uuid.UUID  `json:"updated_by,omitempty"`
}

// PlanSubCount is the number of orgs subscribed to a plan (P-193 overview).
type PlanSubCount struct {
	Code  string `json:"code"`
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// SubStatus is the lifecycle of an org subscription.
type SubStatus string

const (
	StatusActive   SubStatus = "active"
	StatusPastDue  SubStatus = "past_due"
	StatusCanceled SubStatus = "canceled"
)

// OrgSubscription is an org's single active subscription. Limits are read live
// from the referenced plan, never snapshotted here.
type OrgSubscription struct {
	ID                 uuid.UUID  `json:"id"`
	OrgID              uuid.UUID  `json:"org_id"`
	PlanID             uuid.UUID  `json:"plan_id"`
	Plan               *Plan      `json:"plan,omitempty"`
	Status             SubStatus  `json:"status"`
	CurrentPeriodStart *time.Time `json:"current_period_start,omitempty"`
	CurrentPeriodEnd   *time.Time `json:"current_period_end,omitempty"`
	StartedAt          time.Time  `json:"started_at"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

// CreatePlanInput creates a catalog plan.
type CreatePlanInput struct {
	Code        string
	Name        string
	Description string
	Limits      Limits
	IsDefault   bool
	IsActive    bool
	Prices      []PlanPrice
	SortOrder   int
	ActorID     *uuid.UUID
}

// UpdatePlanInput is a partial update; nil fields are unchanged.
type UpdatePlanInput struct {
	Name        *string
	Description *string
	Limits      *Limits
	IsDefault   *bool
	IsActive    *bool
	// Prices, when non-nil, REPLACES the plan's price set (an empty non-nil slice
	// clears all prices). Nil leaves prices unchanged.
	Prices    *[]PlanPrice
	SortOrder *int
	ActorID   *uuid.UUID
}

// normalizePrices upper-cases currencies, validates amounts, and rejects
// duplicate currencies. A blank currency or a negative amount is a 422.
func normalizePrices(in []PlanPrice) ([]PlanPrice, error) {
	if len(in) == 0 {
		return nil, nil
	}
	seen := make(map[string]bool, len(in))
	out := make([]PlanPrice, 0, len(in))
	for _, p := range in {
		cur := strings.ToUpper(strings.TrimSpace(p.Currency))
		if len(cur) != 3 {
			return nil, domerr.New(domerr.CodeInvalidInput,
				"price currency must be a 3-letter ISO-4217 code")
		}
		if p.Amount < 0 {
			return nil, domerr.New(domerr.CodeInvalidInput, "price amount must be >= 0")
		}
		if seen[cur] {
			return nil, domerr.New(domerr.CodeInvalidInput, "duplicate price currency "+cur)
		}
		seen[cur] = true
		out = append(out, PlanPrice{Currency: cur, Amount: p.Amount})
	}
	return out, nil
}
