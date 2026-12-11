package agent

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/aiforge/aiforge/internal/pkg/db"
)

// EvalRepository is the persistence boundary for golden goal sets and
// evaluation runs.
type EvalRepository interface {
	CreateGoldenSet(ctx context.Context, in CreateGoldenSetInput) (*GoldenSet, error)
	ListGoldenSets(ctx context.Context, capabilityID uuid.UUID) ([]*GoldenSet, error)
	GetActiveGoldenSet(ctx context.Context, capabilityID uuid.UUID) (*GoldenSet, error)
	ActivateGoldenSet(ctx context.Context, capabilityID uuid.UUID, version int) (*GoldenSet, error)

	CreateEvalRun(ctx context.Context, capabilityID, goldenSetID uuid.UUID, goldenSetVersion int) (*EvalRun, error)
	FinishEvalRun(ctx context.Context, id uuid.UUID, status EvalStatus, report map[string]any, goals int, errMsg string) (*EvalRun, error)
	GetEvalRun(ctx context.Context, id uuid.UUID) (*EvalRun, error)
	ListEvalRuns(ctx context.Context, p EvalListParams) ([]*EvalRun, int, error)
	LatestSucceededEvalRun(ctx context.Context, capabilityID uuid.UUID) (*EvalRun, error)
}

type evalRepo struct {
	pool *db.Pool
}

// NewEvalRepository builds a pgx-backed EvalRepository on the shared pool.
func NewEvalRepository(pool *db.Pool) EvalRepository { return &evalRepo{pool: pool} }

const goldenCols = `id, capability_id, version, description, goals, active, created_at, updated_at, created_by`

func scanGoldenSet(row pgx.Row) (*GoldenSet, error) {
	g := &GoldenSet{}
	var goals []byte
	if err := row.Scan(&g.ID, &g.CapabilityID, &g.Version, &g.Description, &goals,
		&g.Active, &g.CreatedAt, &g.UpdatedAt, &g.CreatedBy); err != nil {
		return nil, err
	}
	if len(goals) > 0 && string(goals) != "null" {
		if err := json.Unmarshal(goals, &g.Goals); err != nil {
			return nil, fmt.Errorf("agent: decode goals: %w", err)
		}
	}
	return g, nil
}

func (r *evalRepo) CreateGoldenSet(ctx context.Context, in CreateGoldenSetInput) (*GoldenSet, error) {
	goals, err := json.Marshal(in.Goals)
	if err != nil {
		return nil, fmt.Errorf("agent: encode goals: %w", err)
	}
	var out *GoldenSet
	err = r.pool.InTx(ctx, func(tx pgx.Tx) error {
		// Postgres refuses FOR UPDATE combined with an aggregate, so lock the
		// latest row (if any) instead of locking the max() scan directly — a
		// concurrent second create still serializes on it, and the unique
		// index backstops the case where no row exists yet to lock.
		var last int
		err := tx.QueryRow(ctx,
			`SELECT version FROM agent_golden_sets WHERE capability_id = $1 ORDER BY version DESC LIMIT 1 FOR UPDATE`,
			in.CapabilityID).Scan(&last)
		if err != nil && err != pgx.ErrNoRows {
			return err
		}
		next := last + 1
		if in.Activate {
			if _, err := tx.Exec(ctx,
				`UPDATE agent_golden_sets SET active = false WHERE capability_id = $1 AND active`,
				in.CapabilityID); err != nil {
				return err
			}
		}
		row := tx.QueryRow(ctx, `
INSERT INTO agent_golden_sets (capability_id, version, description, goals, active, created_by)
VALUES ($1, $2, $3, $4::jsonb, $5, $6)
RETURNING `+goldenCols,
			in.CapabilityID, next, in.Description, string(goals), in.Activate, in.CreatedBy)
		g, err := scanGoldenSet(row)
		if err != nil {
			return err
		}
		out = g
		return nil
	})
	if err != nil {
		return nil, mapDBError(err, "capability not found")
	}
	return out, nil
}

func (r *evalRepo) ListGoldenSets(ctx context.Context, capabilityID uuid.UUID) ([]*GoldenSet, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT `+goldenCols+` FROM agent_golden_sets WHERE capability_id = $1 ORDER BY version DESC`,
		capabilityID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*GoldenSet
	for rows.Next() {
		g, err := scanGoldenSet(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (r *evalRepo) GetActiveGoldenSet(ctx context.Context, capabilityID uuid.UUID) (*GoldenSet, error) {
	row := r.pool.QueryRow(ctx,
		`SELECT `+goldenCols+` FROM agent_golden_sets WHERE capability_id = $1 AND active`, capabilityID)
	g, err := scanGoldenSet(row)
	if err != nil {
		return nil, mapDBError(err, "capability has no active golden goal set")
	}
	return g, nil
}

func (r *evalRepo) ActivateGoldenSet(ctx context.Context, capabilityID uuid.UUID, version int) (*GoldenSet, error) {
	var out *GoldenSet
	err := r.pool.InTx(ctx, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx,
			`SELECT true FROM agent_golden_sets WHERE capability_id = $1 AND version = $2`,
			capabilityID, version).Scan(&exists); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`UPDATE agent_golden_sets SET active = false WHERE capability_id = $1 AND active AND version <> $2`,
			capabilityID, version); err != nil {
			return err
		}
		row := tx.QueryRow(ctx, `
UPDATE agent_golden_sets SET active = true
WHERE capability_id = $1 AND version = $2
RETURNING `+goldenCols, capabilityID, version)
		g, err := scanGoldenSet(row)
		if err != nil {
			return err
		}
		out = g
		return nil
	})
	if err != nil {
		return nil, mapDBError(err, "golden goal set version not found")
	}
	return out, nil
}

// ── eval runs ────────────────────────────────────────────────────────────────

const evalRunCols = `id, capability_id, golden_set_id, golden_set_version, status,
report, goals_count, error, created_at, updated_at, finished_at`

func scanEvalRun(row pgx.Row) (*EvalRun, error) {
	e := &EvalRun{}
	var report []byte
	if err := row.Scan(&e.ID, &e.CapabilityID, &e.GoldenSetID, &e.GoldenSetVersion, &e.Status,
		&report, &e.GoalsCount, &e.Error, &e.CreatedAt, &e.UpdatedAt, &e.FinishedAt); err != nil {
		return nil, err
	}
	if err := decodeJSON(report, &e.Report); err != nil {
		return nil, err
	}
	return e, nil
}

func (r *evalRepo) CreateEvalRun(ctx context.Context, capabilityID, goldenSetID uuid.UUID, goldenSetVersion int) (*EvalRun, error) {
	row := r.pool.QueryRow(ctx, `
INSERT INTO agent_eval_runs (capability_id, golden_set_id, golden_set_version)
VALUES ($1, $2, $3)
RETURNING `+evalRunCols, capabilityID, goldenSetID, goldenSetVersion)
	e, err := scanEvalRun(row)
	if err != nil {
		return nil, mapDBError(err, "capability or golden set not found")
	}
	return e, nil
}

func (r *evalRepo) FinishEvalRun(ctx context.Context, id uuid.UUID, status EvalStatus, report map[string]any, goals int, errMsg string) (*EvalRun, error) {
	raw, err := json.Marshal(report)
	if err != nil {
		return nil, fmt.Errorf("agent: encode report: %w", err)
	}
	row := r.pool.QueryRow(ctx, `
UPDATE agent_eval_runs SET status = $2, report = $3::jsonb, goals_count = $4, error = $5, finished_at = now()
WHERE id = $1
RETURNING `+evalRunCols, id, status, string(raw), goals, errMsg)
	e, serr := scanEvalRun(row)
	if serr != nil {
		return nil, mapDBError(serr, "evaluation run not found")
	}
	return e, nil
}

func (r *evalRepo) GetEvalRun(ctx context.Context, id uuid.UUID) (*EvalRun, error) {
	row := r.pool.QueryRow(ctx, `SELECT `+evalRunCols+` FROM agent_eval_runs WHERE id = $1`, id)
	e, err := scanEvalRun(row)
	if err != nil {
		return nil, mapDBError(err, "evaluation run not found")
	}
	return e, nil
}

func (r *evalRepo) ListEvalRuns(ctx context.Context, p EvalListParams) ([]*EvalRun, int, error) {
	p.Normalize()
	rows, err := r.pool.Query(ctx, `
SELECT `+evalRunCols+` FROM agent_eval_runs
WHERE capability_id = $1
ORDER BY created_at DESC
LIMIT $2 OFFSET $3`, p.CapabilityID, p.PageSize, p.Offset())
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []*EvalRun
	for rows.Next() {
		e, err := scanEvalRun(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	var total int
	if err := r.pool.QueryRow(ctx,
		`SELECT count(*) FROM agent_eval_runs WHERE capability_id = $1`, p.CapabilityID).Scan(&total); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

func (r *evalRepo) LatestSucceededEvalRun(ctx context.Context, capabilityID uuid.UUID) (*EvalRun, error) {
	row := r.pool.QueryRow(ctx, `
SELECT `+evalRunCols+` FROM agent_eval_runs
WHERE capability_id = $1 AND status = 'succeeded'
ORDER BY created_at DESC
LIMIT 1`, capabilityID)
	e, err := scanEvalRun(row)
	if err != nil {
		return nil, mapDBError(err, "no succeeded evaluation run")
	}
	return e, nil
}
