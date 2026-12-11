package generative

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/aiforge/aiforge/internal/pkg/db"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// EvalRepository is the persistence boundary for generative evaluation: golden
// sets, their examples, the per-capability config, and evaluation runs.
type EvalRepository interface {
	CreateGoldenSet(ctx context.Context, in CreateGoldenSetInput) (*GoldenSet, error)
	GetActiveGoldenSet(ctx context.Context, capabilityID uuid.UUID) (*GoldenSet, error)
	ListGoldenSets(ctx context.Context, capabilityID uuid.UUID) ([]*GoldenSet, error)
	ActivateGoldenSet(ctx context.Context, capabilityID uuid.UUID, version int) (*GoldenSet, error)

	GetEvalConfig(ctx context.Context, capabilityID uuid.UUID) (*EvalConfig, error)
	UpsertEvalConfig(ctx context.Context, in UpsertEvalConfigInput, rubricVersion int) (*EvalConfig, error)

	CreateEvalRun(ctx context.Context, capabilityID uuid.UUID, promptVersion int, goldenSetID *uuid.UUID, goldenSetVersion int) (*EvalRun, error)
	FinishEvalRun(ctx context.Context, id uuid.UUID, r EvalRunResult) (*EvalRun, error)
	GetEvalRun(ctx context.Context, id uuid.UUID) (*EvalRun, error)
	ListEvalRuns(ctx context.Context, p EvalListParams) ([]*EvalRun, int, error)
	LatestSucceededRun(ctx context.Context, capabilityID uuid.UUID, promptVersion int) (*EvalRun, error)
}

// EvalRunResult carries the finalized fields written when a run terminates.
type EvalRunResult struct {
	Status        EvalStatus
	Report        map[string]any
	JudgeModel    string
	RubricVersion int
	ExamplesCount int
	Error         string
}

type evalRepo struct {
	pool *db.Pool
}

// NewEvalRepository builds a pgx-backed EvalRepository on the shared pool.
func NewEvalRepository(pool *db.Pool) EvalRepository { return &evalRepo{pool: pool} }

// ── golden sets ──────────────────────────────────────────────────────────────

const goldenSetCols = `id, capability_id, version, description, active, created_at, updated_at, created_by`

func scanGoldenSet(row pgx.Row) (*GoldenSet, error) {
	g := &GoldenSet{}
	if err := row.Scan(&g.ID, &g.CapabilityID, &g.Version, &g.Description, &g.Active,
		&g.CreatedAt, &g.UpdatedAt, &g.CreatedBy); err != nil {
		return nil, err
	}
	return g, nil
}

func (r *evalRepo) CreateGoldenSet(ctx context.Context, in CreateGoldenSetInput) (*GoldenSet, error) {
	var out *GoldenSet
	err := r.pool.InTx(ctx, func(tx pgx.Tx) error {
		var next int
		if err := tx.QueryRow(ctx,
			`SELECT COALESCE(max(version), 0) + 1 FROM capability_golden_sets WHERE capability_id = $1 FOR UPDATE`,
			in.CapabilityID).Scan(&next); err != nil {
			return err
		}
		if in.Activate {
			if _, err := tx.Exec(ctx,
				`UPDATE capability_golden_sets SET active = false WHERE capability_id = $1 AND active`,
				in.CapabilityID); err != nil {
				return err
			}
		}
		row := tx.QueryRow(ctx, `
INSERT INTO capability_golden_sets (capability_id, version, description, active, created_by)
VALUES ($1, $2, $3, $4, $5)
RETURNING `+goldenSetCols, in.CapabilityID, next, in.Description, in.Activate, in.CreatedBy)
		g, err := scanGoldenSet(row)
		if err != nil {
			return err
		}
		for i := range in.Examples {
			ex := in.Examples[i]
			inputs, err := json.Marshal(nonNilMap(ex.Inputs))
			if err != nil {
				return fmt.Errorf("generative: encode example inputs: %w", err)
			}
			reference, err := json.Marshal(nonNilMap(ex.Reference))
			if err != nil {
				return fmt.Errorf("generative: encode example reference: %w", err)
			}
			var stored GoldenExample
			if err := tx.QueryRow(ctx, `
INSERT INTO generative_golden_examples (golden_set_id, inputs, reference)
VALUES ($1, $2::jsonb, $3::jsonb)
RETURNING id, inputs, reference, created_at`,
				g.ID, string(inputs), string(reference)).Scan(&stored.ID, &inputsSink{&stored.Inputs}, &inputsSink{&stored.Reference}, &stored.CreatedAt); err != nil {
				return err
			}
			g.Examples = append(g.Examples, stored)
		}
		out = g
		return nil
	})
	if err != nil {
		return nil, mapDBError(err, "golden set version already exists", "capability not found")
	}
	return out, nil
}

func (r *evalRepo) loadExamples(ctx context.Context, goldenSetID uuid.UUID) ([]GoldenExample, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT id, inputs, reference, created_at FROM generative_golden_examples WHERE golden_set_id = $1 ORDER BY created_at`,
		goldenSetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GoldenExample
	for rows.Next() {
		var ex GoldenExample
		if err := rows.Scan(&ex.ID, &inputsSink{&ex.Inputs}, &inputsSink{&ex.Reference}, &ex.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, ex)
	}
	return out, rows.Err()
}

func (r *evalRepo) GetActiveGoldenSet(ctx context.Context, capabilityID uuid.UUID) (*GoldenSet, error) {
	row := r.pool.QueryRow(ctx,
		`SELECT `+goldenSetCols+` FROM capability_golden_sets WHERE capability_id = $1 AND active`, capabilityID)
	g, err := scanGoldenSet(row)
	if err != nil {
		return nil, mapDBError(err, "", "capability has no active golden set")
	}
	g.Examples, err = r.loadExamples(ctx, g.ID)
	if err != nil {
		return nil, err
	}
	return g, nil
}

func (r *evalRepo) ListGoldenSets(ctx context.Context, capabilityID uuid.UUID) ([]*GoldenSet, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT `+goldenSetCols+` FROM capability_golden_sets WHERE capability_id = $1 ORDER BY version DESC`,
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

func (r *evalRepo) ActivateGoldenSet(ctx context.Context, capabilityID uuid.UUID, version int) (*GoldenSet, error) {
	var out *GoldenSet
	err := r.pool.InTx(ctx, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx,
			`SELECT true FROM capability_golden_sets WHERE capability_id = $1 AND version = $2`,
			capabilityID, version).Scan(&exists); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`UPDATE capability_golden_sets SET active = false WHERE capability_id = $1 AND active AND version <> $2`,
			capabilityID, version); err != nil {
			return err
		}
		row := tx.QueryRow(ctx,
			`UPDATE capability_golden_sets SET active = true WHERE capability_id = $1 AND version = $2 RETURNING `+goldenSetCols,
			capabilityID, version)
		g, err := scanGoldenSet(row)
		if err != nil {
			return err
		}
		out = g
		return nil
	})
	if err != nil {
		return nil, mapDBError(err, "", "golden set version not found")
	}
	return out, nil
}

// ── eval config ──────────────────────────────────────────────────────────────

const evalConfigCols = `capability_id, judge_adapter_id, rubric, rubric_version, content_filter, updated_at, updated_by`

func scanEvalConfig(row pgx.Row) (*EvalConfig, error) {
	c := &EvalConfig{}
	var filter []byte
	if err := row.Scan(&c.CapabilityID, &c.JudgeAdapterID, &c.Rubric, &c.RubricVersion,
		&filter, &c.UpdatedAt, &c.UpdatedBy); err != nil {
		return nil, err
	}
	if len(filter) > 0 && string(filter) != "null" {
		if err := json.Unmarshal(filter, &c.ContentFilter); err != nil {
			return nil, fmt.Errorf("generative: decode content_filter: %w", err)
		}
	}
	return c, nil
}

func (r *evalRepo) GetEvalConfig(ctx context.Context, capabilityID uuid.UUID) (*EvalConfig, error) {
	row := r.pool.QueryRow(ctx,
		`SELECT `+evalConfigCols+` FROM generative_eval_configs WHERE capability_id = $1`, capabilityID)
	c, err := scanEvalConfig(row)
	if err != nil {
		return nil, mapDBError(err, "", "capability has no evaluation config")
	}
	return c, nil
}

func (r *evalRepo) UpsertEvalConfig(ctx context.Context, in UpsertEvalConfigInput, rubricVersion int) (*EvalConfig, error) {
	filter, err := json.Marshal(in.ContentFilter)
	if err != nil {
		return nil, fmt.Errorf("generative: encode content_filter: %w", err)
	}
	row := r.pool.QueryRow(ctx, `
INSERT INTO generative_eval_configs (capability_id, judge_adapter_id, rubric, rubric_version, content_filter, updated_by)
VALUES ($1, $2, $3, $4, $5::jsonb, $6)
ON CONFLICT (capability_id) DO UPDATE SET
    judge_adapter_id = EXCLUDED.judge_adapter_id,
    rubric = EXCLUDED.rubric,
    rubric_version = EXCLUDED.rubric_version,
    content_filter = EXCLUDED.content_filter,
    updated_by = EXCLUDED.updated_by
RETURNING `+evalConfigCols,
		in.CapabilityID, in.JudgeAdapterID, in.Rubric, rubricVersion, string(filter), in.UpdatedBy)
	c, err := scanEvalConfig(row)
	if err != nil {
		return nil, mapDBError(err, "", "capability or judge adapter not found")
	}
	return c, nil
}

// ── eval runs ────────────────────────────────────────────────────────────────

const evalRunCols = `id, capability_id, prompt_version, golden_set_id, golden_set_version, status,
report, judge_model, rubric_version, examples_count, error, created_at, updated_at, finished_at`

func scanEvalRun(row pgx.Row) (*EvalRun, error) {
	e := &EvalRun{}
	var report []byte
	if err := row.Scan(&e.ID, &e.CapabilityID, &e.PromptVersion, &e.GoldenSetID, &e.GoldenSetVersion,
		&e.Status, &report, &e.JudgeModel, &e.RubricVersion, &e.ExamplesCount, &e.Error,
		&e.CreatedAt, &e.UpdatedAt, &e.FinishedAt); err != nil {
		return nil, err
	}
	if len(report) > 0 && string(report) != "null" {
		if err := json.Unmarshal(report, &e.Report); err != nil {
			return nil, fmt.Errorf("generative: decode eval report: %w", err)
		}
	}
	return e, nil
}

func (r *evalRepo) CreateEvalRun(ctx context.Context, capabilityID uuid.UUID, promptVersion int, goldenSetID *uuid.UUID, goldenSetVersion int) (*EvalRun, error) {
	row := r.pool.QueryRow(ctx, `
INSERT INTO generative_eval_runs (capability_id, prompt_version, golden_set_id, golden_set_version, status)
VALUES ($1, $2, $3, $4, 'running')
RETURNING `+evalRunCols, capabilityID, promptVersion, goldenSetID, goldenSetVersion)
	e, err := scanEvalRun(row)
	if err != nil {
		return nil, mapDBError(err, "", "capability not found")
	}
	return e, nil
}

func (r *evalRepo) FinishEvalRun(ctx context.Context, id uuid.UUID, res EvalRunResult) (*EvalRun, error) {
	report, err := json.Marshal(nonNilMap(res.Report))
	if err != nil {
		return nil, fmt.Errorf("generative: encode eval report: %w", err)
	}
	now := time.Now().UTC()
	row := r.pool.QueryRow(ctx, `
UPDATE generative_eval_runs SET
    status = $2, report = $3::jsonb, judge_model = $4, rubric_version = $5,
    examples_count = $6, error = $7, finished_at = $8
WHERE id = $1
RETURNING `+evalRunCols,
		id, res.Status, string(report), res.JudgeModel, res.RubricVersion, res.ExamplesCount, res.Error, now)
	e, err := scanEvalRun(row)
	if err != nil {
		return nil, mapDBError(err, "", "evaluation run not found")
	}
	return e, nil
}

func (r *evalRepo) GetEvalRun(ctx context.Context, id uuid.UUID) (*EvalRun, error) {
	row := r.pool.QueryRow(ctx, `SELECT `+evalRunCols+` FROM generative_eval_runs WHERE id = $1`, id)
	e, err := scanEvalRun(row)
	if err != nil {
		return nil, mapDBError(err, "", "evaluation run not found")
	}
	return e, nil
}

func (r *evalRepo) ListEvalRuns(ctx context.Context, p EvalListParams) ([]*EvalRun, int, error) {
	p.Normalize()
	rows, err := r.pool.Query(ctx, `
SELECT `+evalRunCols+` FROM generative_eval_runs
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
		`SELECT count(*) FROM generative_eval_runs WHERE capability_id = $1`, p.CapabilityID).Scan(&total); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

func (r *evalRepo) LatestSucceededRun(ctx context.Context, capabilityID uuid.UUID, promptVersion int) (*EvalRun, error) {
	row := r.pool.QueryRow(ctx, `
SELECT `+evalRunCols+` FROM generative_eval_runs
WHERE capability_id = $1 AND prompt_version = $2 AND status = 'succeeded'
ORDER BY created_at DESC
LIMIT 1`, capabilityID, promptVersion)
	e, err := scanEvalRun(row)
	if err != nil {
		return nil, mapDBError(err, "", "no succeeded evaluation for this prompt version")
	}
	return e, nil
}

// nonNilMap returns m or an empty map so jsonb columns never store SQL NULL.
func nonNilMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

// inputsSink scans a jsonb column into a map[string]any.
type inputsSink struct{ dst *map[string]any }

func (s inputsSink) Scan(src any) error {
	var b []byte
	switch v := src.(type) {
	case []byte:
		b = v
	case string:
		b = []byte(v)
	case nil:
		*s.dst = map[string]any{}
		return nil
	default:
		return domerr.New(domerr.CodeInternal, "unexpected jsonb scan type")
	}
	if len(b) == 0 || string(b) == "null" {
		*s.dst = map[string]any{}
		return nil
	}
	m := map[string]any{}
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	*s.dst = m
	return nil
}
