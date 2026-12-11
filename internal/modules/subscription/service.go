package subscription

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Service owns the plan catalog, org subscriptions, and entitlement checks.
//
// It satisfies, by method shape (no import of the consumer), the local
// QuotaGuard interface each resource module declares — Check — and the
// organization module's SubscriptionInitializer — EnsureDefault.
type Service struct {
	repo Repository
}

// NewService builds a subscription Service.
func NewService(r Repository) *Service { return &Service{repo: r} }

// ── plan catalog (platform_admin) ────────────────────────────────────────────

// CreatePlan validates and creates a catalog plan.
func (s *Service) CreatePlan(ctx context.Context, in CreatePlanInput) (*Plan, error) {
	in.Code = strings.TrimSpace(strings.ToLower(in.Code))
	in.Name = strings.TrimSpace(in.Name)
	if in.Code == "" {
		return nil, domerr.New(domerr.CodeInvalidInput, "code is required")
	}
	if in.Name == "" {
		return nil, domerr.New(domerr.CodeInvalidInput, "name is required")
	}
	if err := in.Limits.validate(); err != nil {
		return nil, err
	}
	prices, err := normalizePrices(in.Prices)
	if err != nil {
		return nil, err
	}
	in.Prices = prices
	return s.repo.CreatePlan(ctx, in)
}

// GetPlan returns one plan.
func (s *Service) GetPlan(ctx context.Context, id uuid.UUID) (*Plan, error) {
	return s.repo.GetPlan(ctx, id)
}

// GetPlanByCode returns one plan by its (case-insensitive) code. Used by the
// billing module (P-191) to resolve a checkout target plan and the free
// downgrade plan.
func (s *Service) GetPlanByCode(ctx context.Context, code string) (*Plan, error) {
	return s.repo.GetPlanByCode(ctx, code)
}

// ListPlans returns the catalog. includeInactive shows disabled plans (admin
// view); the public/upgrade view passes false.
func (s *Service) ListPlans(ctx context.Context, includeInactive bool) ([]*Plan, error) {
	return s.repo.ListPlans(ctx, includeInactive)
}

// CountByPlan returns the subscriber count per plan (P-193 super-admin overview).
func (s *Service) CountByPlan(ctx context.Context) ([]PlanSubCount, error) {
	return s.repo.CountByPlan(ctx)
}

// UpdatePlan applies a partial update. Limits, if provided, are re-validated.
func (s *Service) UpdatePlan(ctx context.Context, id uuid.UUID, in UpdatePlanInput) (*Plan, error) {
	if in.Name != nil {
		if t := strings.TrimSpace(*in.Name); t == "" {
			return nil, domerr.New(domerr.CodeInvalidInput, "name must not be empty")
		} else {
			in.Name = &t
		}
	}
	if in.Limits != nil {
		if err := in.Limits.validate(); err != nil {
			return nil, err
		}
	}
	if in.Prices != nil {
		prices, err := normalizePrices(*in.Prices)
		if err != nil {
			return nil, err
		}
		// Preserve "clear all" intent: a non-nil empty slice must stay non-nil so
		// the repo replaces (deletes) rather than skips.
		if prices == nil {
			prices = []PlanPrice{}
		}
		in.Prices = &prices
	}
	// Refuse turning off the last default: an org registering with no default
	// plan cannot be auto-subscribed. A plan can only be un-defaulted by making
	// another plan the default.
	if in.IsDefault != nil && !*in.IsDefault {
		cur, err := s.repo.GetPlan(ctx, id)
		if err != nil {
			return nil, err
		}
		if cur.IsDefault {
			return nil, domerr.New(domerr.CodeInvalidInput,
				"cannot unset the default plan directly; make another plan the default instead")
		}
	}
	return s.repo.UpdatePlan(ctx, id, in)
}

// DeletePlan soft-deletes a plan. It refuses to delete the default plan or a
// plan any org is still subscribed to (subscriptions FK it with RESTRICT).
func (s *Service) DeletePlan(ctx context.Context, id uuid.UUID) error {
	p, err := s.repo.GetPlan(ctx, id)
	if err != nil {
		return err
	}
	if p.IsDefault {
		return domerr.New(domerr.CodeConflict,
			"cannot delete the default plan; make another plan the default first")
	}
	n, err := s.repo.CountActiveSubsForPlan(ctx, id)
	if err != nil {
		return err
	}
	if n > 0 {
		return domerr.New(domerr.CodeConflict,
			fmt.Sprintf("cannot delete: %d organization(s) are subscribed to this plan; move them to another plan first", n))
	}
	return s.repo.DeletePlan(ctx, id)
}

// ── org subscription ─────────────────────────────────────────────────────────

// EnsureDefault subscribes an org to the default plan if it has none. It is the
// organization module's SubscriptionInitializer port (called on org create) and
// is idempotent.
func (s *Service) EnsureDefault(ctx context.Context, orgID uuid.UUID) error {
	if orgID == (uuid.UUID{}) {
		return domerr.New(domerr.CodeInvalidInput, "org id is required")
	}
	_, err := s.repo.EnsureDefaultSubscription(ctx, orgID)
	return err
}

// GetOrgSubscription returns an org's subscription with its plan attached,
// lazily ensuring the default subscription exists (so an org created before
// P-190 still resolves cleanly).
func (s *Service) GetOrgSubscription(ctx context.Context, orgID uuid.UUID) (*OrgSubscription, error) {
	sub, err := s.repo.EnsureDefaultSubscription(ctx, orgID)
	if err != nil {
		return nil, err
	}
	if plan, err := s.repo.GetPlan(ctx, sub.PlanID); err == nil {
		sub.Plan = plan
	}
	return sub, nil
}

// ChangePlan moves an org onto planID. Called by platform_admin (manual/comp)
// or by the payment module (P-191) after a successful charge — never as a
// free self-serve upgrade. Idempotent.
func (s *Service) ChangePlan(ctx context.Context, orgID, planID uuid.UUID, actor *uuid.UUID) (*OrgSubscription, error) {
	_ = actor // reserved for future audit attribution
	plan, err := s.repo.GetPlan(ctx, planID)
	if err != nil {
		return nil, err
	}
	if !plan.IsActive {
		return nil, domerr.New(domerr.CodeInvalidInput, "cannot switch to an inactive plan")
	}
	sub, err := s.repo.ChangePlan(ctx, orgID, planID)
	if err != nil {
		return nil, err
	}
	sub.Plan = plan
	return sub, nil
}

// ── entitlement guard (QuotaGuard) ───────────────────────────────────────────

// Check reports whether creating one more of `key` is allowed for orgID given
// its current count. It returns CodePlanLimitExceeded (403) when
// current >= the plan's limit for that key, nil when under the limit or the
// plan sets no limit for that key (unlimited).
//
// The consumer module counts `current` (it owns the resource repo); this
// service only resolves the limit from the org's plan and compares — no
// cross-module repo import. Reading the limit live from the plan means a
// platform_admin raising a limit takes effect on the next Check with no
// re-subscribe; lowering a limit blocks the next create but never deletes
// existing (grandfathered) resources.
func (s *Service) Check(ctx context.Context, orgID uuid.UUID, key string, current int) error {
	plan, err := s.planForOrg(ctx, orgID)
	if err != nil {
		// Fail open: a billing-config problem must not wedge all resource
		// creation. The DB invariants still hold; enforcement resumes once a
		// plan resolves.
		return nil
	}
	if plan == nil {
		return nil
	}
	limit, ok := plan.Limits.Get(key)
	if !ok {
		return nil // unlimited for this resource
	}
	if int64(current) >= limit {
		return domerr.New(domerr.CodePlanLimitExceeded, limitMessage(key, limit))
	}
	return nil
}

// planForOrg resolves the plan an org is entitled by: its subscription's plan,
// falling back to the default plan for an org with no subscription yet.
func (s *Service) planForOrg(ctx context.Context, orgID uuid.UUID) (*Plan, error) {
	sub, err := s.repo.GetOrgSubscription(ctx, orgID)
	if err != nil {
		if de := domerr.As(err); de != nil && de.Code == domerr.CodeNotFound {
			return s.repo.GetDefaultPlan(ctx)
		}
		return nil, err
	}
	return s.repo.GetPlan(ctx, sub.PlanID)
}

func limitMessage(key string, limit int64) string {
	noun := map[string]string{
		"max_solutions":                 "AI Solutions",
		"max_capabilities_per_solution": "AI Capabilities per solution",
		"max_workspaces":                "workspaces",
		"max_datasets":                  "datasets",
		"max_deployments":               "deployments",
		"max_members":                   "members",
	}[key]
	if noun == "" {
		noun = key
	}
	return fmt.Sprintf("your plan allows at most %d %s; upgrade your subscription to add more", limit, noun)
}

// EnsureDefaultTx subscribes orgID to the default plan within an existing
// transaction. Used by the self-serve registration path (P-109), which creates
// the org, grants org_admin, and provisions the default workspace all in one
// transaction — the subscription joins that same atomic unit. Idempotent.
func EnsureDefaultTx(ctx context.Context, tx pgx.Tx, orgID uuid.UUID) error {
	var planID uuid.UUID
	err := tx.QueryRow(ctx,
		`SELECT id FROM subscription_plans WHERE is_default AND deleted_at IS NULL`).Scan(&planID)
	if err != nil {
		if err == pgx.ErrNoRows {
			return domerr.New(domerr.CodeInternal, "no default subscription plan configured")
		}
		return err
	}
	_, err = tx.Exec(ctx, `
INSERT INTO org_subscriptions (org_id, plan_id, status)
VALUES ($1, $2, 'active')
ON CONFLICT (org_id) WHERE deleted_at IS NULL DO NOTHING`, orgID, planID)
	return err
}
