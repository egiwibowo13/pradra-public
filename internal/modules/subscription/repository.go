package subscription

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/aiforge/aiforge/internal/pkg/db"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Repository is the persistence boundary for plans and org subscriptions.
type Repository interface {
	CreatePlan(ctx context.Context, in CreatePlanInput) (*Plan, error)
	GetPlan(ctx context.Context, id uuid.UUID) (*Plan, error)
	GetPlanByCode(ctx context.Context, code string) (*Plan, error)
	GetDefaultPlan(ctx context.Context) (*Plan, error)
	ListPlans(ctx context.Context, includeInactive bool) ([]*Plan, error)
	UpdatePlan(ctx context.Context, id uuid.UUID, in UpdatePlanInput) (*Plan, error)
	DeletePlan(ctx context.Context, id uuid.UUID) error
	CountActiveSubsForPlan(ctx context.Context, planID uuid.UUID) (int, error)
	// CountByPlan returns, for every plan, how many orgs currently subscribe to
	// it (P-193 super-admin overview). Plans with zero subscribers are included.
	CountByPlan(ctx context.Context) ([]PlanSubCount, error)

	// EnsureDefaultSubscription creates the org's subscription against the
	// default plan if it has none. Idempotent.
	EnsureDefaultSubscription(ctx context.Context, orgID uuid.UUID) (*OrgSubscription, error)
	GetOrgSubscription(ctx context.Context, orgID uuid.UUID) (*OrgSubscription, error)
	ChangePlan(ctx context.Context, orgID, planID uuid.UUID) (*OrgSubscription, error)
}

type repo struct {
	pool *db.Pool
}

// NewRepository builds a pgx-backed Repository on the shared pool.
func NewRepository(pool *db.Pool) Repository { return &repo{pool: pool} }

const planCols = `id, code, name, description, limits, is_default, is_active,
sort_order, created_at, updated_at, created_by, updated_by`

func scanPlan(row pgx.Row) (*Plan, error) {
	p := &Plan{}
	var limitsRaw []byte
	if err := row.Scan(&p.ID, &p.Code, &p.Name, &p.Description, &limitsRaw,
		&p.IsDefault, &p.IsActive, &p.SortOrder,
		&p.CreatedAt, &p.UpdatedAt, &p.CreatedBy, &p.UpdatedBy); err != nil {
		return nil, err
	}
	if len(limitsRaw) > 0 {
		if err := json.Unmarshal(limitsRaw, &p.Limits); err != nil {
			return nil, fmt.Errorf("subscription: unmarshal limits: %w", err)
		}
	}
	if p.Limits == nil {
		p.Limits = Limits{}
	}
	p.Prices = []PlanPrice{}
	return p, nil
}

// rowQuerier is satisfied by both *db.Pool and pgx.Tx — the plan-price helpers
// work inside or outside a transaction.
type rowQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// loadPrices reads a plan's per-currency prices (P-195).
func loadPrices(ctx context.Context, q rowQuerier, planID uuid.UUID) ([]PlanPrice, error) {
	rows, err := q.Query(ctx,
		`SELECT currency, amount FROM plan_prices WHERE plan_id = $1 ORDER BY currency`, planID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PlanPrice{}
	for rows.Next() {
		var pr PlanPrice
		if err := rows.Scan(&pr.Currency, &pr.Amount); err != nil {
			return nil, err
		}
		out = append(out, pr)
	}
	return out, rows.Err()
}

// replacePrices sets a plan's price set to exactly `prices` (delete-all then
// insert). Used by create (delete is a no-op on a fresh id) and by update.
func replacePrices(ctx context.Context, ex rowQuerier, planID uuid.UUID, prices []PlanPrice) error {
	if _, err := ex.Exec(ctx, `DELETE FROM plan_prices WHERE plan_id = $1`, planID); err != nil {
		return err
	}
	for _, pr := range prices {
		if _, err := ex.Exec(ctx,
			`INSERT INTO plan_prices (plan_id, currency, amount) VALUES ($1, $2, $3)`,
			planID, pr.Currency, pr.Amount); err != nil {
			return mapErr(err, "")
		}
	}
	return nil
}

// attachPrices loads and attaches a plan's prices via the shared pool.
func (r *repo) attachPrices(ctx context.Context, p *Plan) error {
	prices, err := loadPrices(ctx, r.pool, p.ID)
	if err != nil {
		return err
	}
	p.Prices = prices
	return nil
}

func mapErr(err error, notFound string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return domerr.New(domerr.CodeNotFound, notFound)
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505": // unique_violation
			if pgErr.ConstraintName == "idx_subscription_plans_code" {
				return domerr.New(domerr.CodeConflict, "a plan with this code already exists")
			}
			if pgErr.ConstraintName == "idx_subscription_plans_one_default" {
				return domerr.New(domerr.CodeConflict, "another plan is already the default")
			}
			return domerr.New(domerr.CodeConflict, "duplicate")
		case "23503": // foreign_key_violation
			return domerr.New(domerr.CodeNotFound, "organization or plan not found")
		}
	}
	return err
}

func marshalLimits(l Limits) ([]byte, error) {
	if l == nil {
		l = Limits{}
	}
	b, err := json.Marshal(l)
	if err != nil {
		return nil, fmt.Errorf("subscription: marshal limits: %w", err)
	}
	return b, nil
}

func (r *repo) CreatePlan(ctx context.Context, in CreatePlanInput) (*Plan, error) {
	limits, err := marshalLimits(in.Limits)
	if err != nil {
		return nil, err
	}
	var out *Plan
	err = r.pool.InTx(ctx, func(tx pgx.Tx) error {
		if in.IsDefault {
			if err := clearDefaultTx(ctx, tx); err != nil {
				return err
			}
		}
		row := tx.QueryRow(ctx, `
INSERT INTO subscription_plans (code, name, description, limits, is_default, is_active, sort_order, created_by, updated_by)
VALUES ($1, $2, $3, $4::jsonb, $5, $6, $7, $8, $8)
RETURNING `+planCols,
			in.Code, in.Name, in.Description, string(limits), in.IsDefault, in.IsActive,
			in.SortOrder, in.ActorID)
		p, err := scanPlan(row)
		if err != nil {
			return mapErr(err, "plan not found")
		}
		if err := replacePrices(ctx, tx, p.ID, in.Prices); err != nil {
			return err
		}
		p.Prices = in.Prices
		if p.Prices == nil {
			p.Prices = []PlanPrice{}
		}
		out = p
		return nil
	})
	return out, err
}

func (r *repo) GetPlan(ctx context.Context, id uuid.UUID) (*Plan, error) {
	p, err := scanPlan(r.pool.QueryRow(ctx,
		`SELECT `+planCols+` FROM subscription_plans WHERE id = $1 AND deleted_at IS NULL`, id))
	if err != nil {
		return nil, mapErr(err, "plan not found")
	}
	if err := r.attachPrices(ctx, p); err != nil {
		return nil, err
	}
	return p, nil
}

func (r *repo) GetPlanByCode(ctx context.Context, code string) (*Plan, error) {
	p, err := scanPlan(r.pool.QueryRow(ctx,
		`SELECT `+planCols+` FROM subscription_plans WHERE lower(code) = lower($1) AND deleted_at IS NULL`, code))
	if err != nil {
		return nil, mapErr(err, "plan not found")
	}
	if err := r.attachPrices(ctx, p); err != nil {
		return nil, err
	}
	return p, nil
}

func (r *repo) GetDefaultPlan(ctx context.Context) (*Plan, error) {
	p, err := scanPlan(r.pool.QueryRow(ctx,
		`SELECT `+planCols+` FROM subscription_plans WHERE is_default AND deleted_at IS NULL`))
	if err != nil {
		return nil, mapErr(err, "no default subscription plan configured")
	}
	if err := r.attachPrices(ctx, p); err != nil {
		return nil, err
	}
	return p, nil
}

func (r *repo) ListPlans(ctx context.Context, includeInactive bool) ([]*Plan, error) {
	q := `SELECT ` + planCols + ` FROM subscription_plans WHERE deleted_at IS NULL`
	if !includeInactive {
		q += ` AND is_active`
	}
	q += ` ORDER BY sort_order, created_at`
	rows, err := r.pool.Query(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Plan
	for rows.Next() {
		p, err := scanPlan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Attach prices after the plan rows are fully read (can't run a second query
	// while the plan rows are still streaming on the same connection).
	for _, p := range out {
		if err := r.attachPrices(ctx, p); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *repo) UpdatePlan(ctx context.Context, id uuid.UUID, in UpdatePlanInput) (*Plan, error) {
	var out *Plan
	err := r.pool.InTx(ctx, func(tx pgx.Tx) error {
		if in.IsDefault != nil && *in.IsDefault {
			if err := clearDefaultTxExcept(ctx, tx, id); err != nil {
				return err
			}
		}
		// limitsArg is nil when Limits is unset (→ SQL NULL, COALESCE keeps the
		// existing value). It must NOT be an empty string: "" fails the ::jsonb
		// cast under pgx's Exec mode (a Go []byte would infer as bytea, so json is
		// passed as a string — see internal/pkg/db).
		var limitsArg any
		if in.Limits != nil {
			b, err := marshalLimits(*in.Limits)
			if err != nil {
				return err
			}
			limitsArg = string(b)
		}
		row := tx.QueryRow(ctx, `
UPDATE subscription_plans SET
    name = COALESCE($2, name),
    description = COALESCE($3, description),
    limits = COALESCE($4::jsonb, limits),
    is_default = COALESCE($5, is_default),
    is_active = COALESCE($6, is_active),
    sort_order = COALESCE($7, sort_order),
    updated_by = $8
WHERE id = $1 AND deleted_at IS NULL
RETURNING `+planCols,
			id, in.Name, in.Description, limitsArg, in.IsDefault, in.IsActive,
			in.SortOrder, in.ActorID)
		p, err := scanPlan(row)
		if err != nil {
			return mapErr(err, "plan not found")
		}
		if in.Prices != nil {
			if err := replacePrices(ctx, tx, p.ID, *in.Prices); err != nil {
				return err
			}
		}
		prices, err := loadPrices(ctx, tx, p.ID)
		if err != nil {
			return err
		}
		p.Prices = prices
		out = p
		return nil
	})
	return out, err
}

func (r *repo) DeletePlan(ctx context.Context, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE subscription_plans SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL`, id)
	if err != nil {
		return mapErr(err, "plan not found")
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "plan not found")
	}
	return nil
}

func (r *repo) CountActiveSubsForPlan(ctx context.Context, planID uuid.UUID) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx,
		`SELECT count(*) FROM org_subscriptions WHERE plan_id = $1 AND deleted_at IS NULL`, planID).Scan(&n)
	return n, err
}

func (r *repo) CountByPlan(ctx context.Context) ([]PlanSubCount, error) {
	rows, err := r.pool.Query(ctx, `
SELECT p.code, p.name, count(s.id)
FROM subscription_plans p
LEFT JOIN org_subscriptions s ON s.plan_id = p.id AND s.deleted_at IS NULL
WHERE p.deleted_at IS NULL
GROUP BY p.id, p.code, p.name, p.sort_order
ORDER BY p.sort_order, p.code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PlanSubCount{}
	for rows.Next() {
		var c PlanSubCount
		if err := rows.Scan(&c.Code, &c.Name, &c.Count); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// clearDefaultTx unsets whatever plan is currently the default (used before
// inserting a new default so the partial unique index does not collide).
func clearDefaultTx(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx,
		`UPDATE subscription_plans SET is_default = false WHERE is_default AND deleted_at IS NULL`)
	return err
}

func clearDefaultTxExcept(ctx context.Context, tx pgx.Tx, keep uuid.UUID) error {
	_, err := tx.Exec(ctx,
		`UPDATE subscription_plans SET is_default = false WHERE is_default AND deleted_at IS NULL AND id <> $1`, keep)
	return err
}

const subCols = `id, org_id, plan_id, status, current_period_start, current_period_end,
started_at, created_at, updated_at`

func scanSub(row pgx.Row) (*OrgSubscription, error) {
	s := &OrgSubscription{}
	if err := row.Scan(&s.ID, &s.OrgID, &s.PlanID, &s.Status,
		&s.CurrentPeriodStart, &s.CurrentPeriodEnd, &s.StartedAt,
		&s.CreatedAt, &s.UpdatedAt); err != nil {
		return nil, err
	}
	return s, nil
}

func (r *repo) EnsureDefaultSubscription(ctx context.Context, orgID uuid.UUID) (*OrgSubscription, error) {
	// Fast path: already subscribed.
	if s, err := r.GetOrgSubscription(ctx, orgID); err == nil {
		return s, nil
	} else if de := domerr.As(err); de == nil || de.Code != domerr.CodeNotFound {
		return nil, err
	}
	plan, err := r.GetDefaultPlan(ctx)
	if err != nil {
		return nil, err
	}
	_, err = r.pool.Exec(ctx, `
INSERT INTO org_subscriptions (org_id, plan_id, status)
VALUES ($1, $2, 'active')
ON CONFLICT (org_id) WHERE deleted_at IS NULL DO NOTHING`, orgID, plan.ID)
	if err != nil {
		return nil, mapErr(err, "organization not found")
	}
	return r.GetOrgSubscription(ctx, orgID)
}

func (r *repo) GetOrgSubscription(ctx context.Context, orgID uuid.UUID) (*OrgSubscription, error) {
	s, err := scanSub(r.pool.QueryRow(ctx,
		`SELECT `+subCols+` FROM org_subscriptions WHERE org_id = $1 AND deleted_at IS NULL`, orgID))
	if err != nil {
		return nil, mapErr(err, "organization has no subscription")
	}
	return s, nil
}

func (r *repo) ChangePlan(ctx context.Context, orgID, planID uuid.UUID) (*OrgSubscription, error) {
	tag, err := r.pool.Exec(ctx, `
UPDATE org_subscriptions SET plan_id = $2, status = 'active'
WHERE org_id = $1 AND deleted_at IS NULL`, orgID, planID)
	if err != nil {
		return nil, mapErr(err, "plan not found")
	}
	if tag.RowsAffected() == 0 {
		// No subscription yet — create one on the target plan.
		_, err = r.pool.Exec(ctx, `
INSERT INTO org_subscriptions (org_id, plan_id, status) VALUES ($1, $2, 'active')`, orgID, planID)
		if err != nil {
			return nil, mapErr(err, "organization or plan not found")
		}
	}
	return r.GetOrgSubscription(ctx, orgID)
}
