package budget

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/aiforge/aiforge/internal/pkg/db"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Repository is the persistence boundary for budgets and per-period spend.
type Repository interface {
	UpsertBudget(ctx context.Context, in UpsertBudgetInput) (*Budget, error)
	GetBudget(ctx context.Context, id uuid.UUID) (*Budget, error)
	// ListBudgets returns orgID's own org budget plus every capability budget
	// whose capability is pinned to an adapter owned by orgID (P-149).
	ListBudgets(ctx context.Context, orgID uuid.UUID) ([]*Budget, error)
	DeleteBudget(ctx context.Context, id uuid.UUID) error
	// GetBudgetByScope returns the enabled budget for a scope target, or a
	// not-found domain error when none exists.
	GetBudgetByScope(ctx context.Context, scope Scope, scopeID uuid.UUID) (*Budget, error)

	// AddSpend increments a scope's period counter (upsert).
	AddSpend(ctx context.Context, scope Scope, scopeID uuid.UUID, period time.Time, tokens int64, cost float64) error
	// GetSpend returns a scope's period counter, or a zero Spend when absent.
	GetSpend(ctx context.Context, scope Scope, scopeID uuid.UUID, period time.Time) (Spend, error)
}

type repo struct {
	pool *db.Pool
}

// NewRepository builds a pgx-backed Repository on the shared pool.
func NewRepository(pool *db.Pool) Repository { return &repo{pool: pool} }

const budgetCols = `id, scope, capability_id, org_id, period, limit_usd, limit_tokens, enabled,
created_at, updated_at, created_by, updated_by`

func scanBudget(row pgx.Row) (*Budget, error) {
	b := &Budget{}
	if err := row.Scan(&b.ID, &b.Scope, &b.CapabilityID, &b.OrgID, &b.Period,
		&b.LimitUSD, &b.LimitTokens, &b.Enabled,
		&b.CreatedAt, &b.UpdatedAt, &b.CreatedBy, &b.UpdatedBy); err != nil {
		return nil, err
	}
	return b, nil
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
		case "23505":
			return domerr.New(domerr.CodeConflict, "a budget already exists for this scope")
		case "23503":
			return domerr.New(domerr.CodeNotFound, "capability or org not found")
		}
	}
	return err
}

// UpsertBudget replaces the budget for a scope target (one per capability, one
// per org), so re-saving a scope's budget updates in place rather than colliding
// with the partial unique index.
func (r *repo) UpsertBudget(ctx context.Context, in UpsertBudgetInput) (*Budget, error) {
	conflict := "(capability_id) WHERE scope = 'capability'"
	if in.Scope == ScopeOrg {
		conflict = "(org_id) WHERE scope = 'org'"
	}
	row := r.pool.QueryRow(ctx, `
INSERT INTO generative_budgets (scope, capability_id, org_id, limit_usd, limit_tokens, enabled, created_by, updated_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $7)
ON CONFLICT `+conflict+` DO UPDATE SET
    limit_usd = EXCLUDED.limit_usd,
    limit_tokens = EXCLUDED.limit_tokens,
    enabled = EXCLUDED.enabled,
    updated_by = EXCLUDED.updated_by
RETURNING `+budgetCols,
		in.Scope, in.CapabilityID, in.OrgID, in.LimitUSD, in.LimitTokens, in.Enabled, in.ActorID)
	b, err := scanBudget(row)
	if err != nil {
		return nil, mapErr(err, "budget not found")
	}
	return b, nil
}

func (r *repo) GetBudget(ctx context.Context, id uuid.UUID) (*Budget, error) {
	b, err := scanBudget(r.pool.QueryRow(ctx, `SELECT `+budgetCols+` FROM generative_budgets WHERE id = $1`, id))
	if err != nil {
		return nil, mapErr(err, "budget not found")
	}
	return b, nil
}

func (r *repo) ListBudgets(ctx context.Context, orgID uuid.UUID) ([]*Budget, error) {
	rows, err := r.pool.Query(ctx, `
SELECT `+budgetCols+` FROM generative_budgets b
WHERE (b.scope = 'org' AND b.org_id = $1)
   OR (b.scope = 'capability' AND EXISTS (
        SELECT 1 FROM capability_model_pins cmp
        JOIN model_adapters ma ON ma.id = cmp.adapter_id
        WHERE cmp.capability_id = b.capability_id AND ma.org_id = $1
      ))
ORDER BY b.created_at DESC`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Budget
	for rows.Next() {
		b, err := scanBudget(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (r *repo) DeleteBudget(ctx context.Context, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM generative_budgets WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "budget not found")
	}
	return nil
}

func (r *repo) GetBudgetByScope(ctx context.Context, scope Scope, scopeID uuid.UUID) (*Budget, error) {
	col := "capability_id"
	if scope == ScopeOrg {
		col = "org_id"
	}
	b, err := scanBudget(r.pool.QueryRow(ctx,
		`SELECT `+budgetCols+` FROM generative_budgets WHERE scope = $1 AND `+col+` = $2 AND enabled`,
		scope, scopeID))
	if err != nil {
		return nil, mapErr(err, "no budget for scope")
	}
	return b, nil
}

func (r *repo) AddSpend(ctx context.Context, scope Scope, scopeID uuid.UUID, period time.Time, tokens int64, cost float64) error {
	_, err := r.pool.Exec(ctx, `
INSERT INTO generative_spend (scope, scope_id, period_start, tokens, cost_usd, updated_at)
VALUES ($1, $2, $3, $4, $5, now())
ON CONFLICT (scope, scope_id, period_start) DO UPDATE SET
    tokens = generative_spend.tokens + EXCLUDED.tokens,
    cost_usd = generative_spend.cost_usd + EXCLUDED.cost_usd,
    updated_at = now()`,
		scope, scopeID, period, tokens, cost)
	if err != nil {
		return fmt.Errorf("budget: add spend: %w", err)
	}
	return nil
}

func (r *repo) GetSpend(ctx context.Context, scope Scope, scopeID uuid.UUID, period time.Time) (Spend, error) {
	s := Spend{Scope: scope, ScopeID: scopeID, PeriodStart: period}
	err := r.pool.QueryRow(ctx,
		`SELECT tokens, cost_usd FROM generative_spend WHERE scope = $1 AND scope_id = $2 AND period_start = $3`,
		scope, scopeID, period).Scan(&s.Tokens, &s.CostUSD)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, nil // no spend yet this period → zero
	}
	if err != nil {
		return s, fmt.Errorf("budget: get spend: %w", err)
	}
	return s, nil
}
