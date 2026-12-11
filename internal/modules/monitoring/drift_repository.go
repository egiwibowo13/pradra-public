package monitoring

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/aiforge/aiforge/internal/pkg/db"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// DriftRepository is the persistence boundary for drift baselines and runs.
type DriftRepository interface {
	GetBaseline(ctx context.Context, modelID uuid.UUID) (*Baseline, error)
	CreateBaseline(ctx context.Context, b *Baseline) (*Baseline, error)
	CreateRun(ctx context.Context, r *DriftRun) (*DriftRun, error)
	GetRun(ctx context.Context, id uuid.UUID) (*DriftRun, error)
	ListRuns(ctx context.Context, p DriftRunListParams) ([]*DriftRun, int, error)
	LatestRun(ctx context.Context, deploymentID uuid.UUID) (*DriftRun, error)
}

type driftRepo struct {
	pool *db.Pool
}

// NewDriftRepository builds a pgx-backed DriftRepository on the shared pool.
func NewDriftRepository(pool *db.Pool) DriftRepository {
	return &driftRepo{pool: pool}
}

const baselineCols = "id, workspace_id, model_id, dataset_version_id, row_count, features, target, created_at"

func scanBaseline(row pgx.Row) (*Baseline, error) {
	b := &Baseline{}
	var features, target []byte
	if err := row.Scan(&b.ID, &b.WorkspaceID, &b.ModelID, &b.DatasetVersionID,
		&b.RowCount, &features, &target, &b.CreatedAt); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(features, &b.Features); err != nil {
		return nil, fmt.Errorf("monitoring: decode baseline features: %w", err)
	}
	if len(target) > 0 && string(target) != "null" {
		var t ColumnBaseline
		if err := json.Unmarshal(target, &t); err != nil {
			return nil, fmt.Errorf("monitoring: decode baseline target: %w", err)
		}
		b.Target = &t
	}
	return b, nil
}

func (r *driftRepo) GetBaseline(ctx context.Context, modelID uuid.UUID) (*Baseline, error) {
	row := r.pool.QueryRow(ctx, `SELECT `+baselineCols+` FROM drift_baselines WHERE model_id = $1`, modelID)
	b, err := scanBaseline(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domerr.New(domerr.CodeNotFound, "drift baseline not found")
	}
	if err != nil {
		return nil, fmt.Errorf("monitoring: get baseline: %w", err)
	}
	return b, nil
}

// CreateBaseline inserts a baseline. Two drift runs for the same model can race
// to build it; ON CONFLICT makes the loser return the winner's row rather than
// erroring, and the two are identical anyway (the dataset version is immutable).
func (r *driftRepo) CreateBaseline(ctx context.Context, b *Baseline) (*Baseline, error) {
	features, err := json.Marshal(orEmptyColumns(b.Features))
	if err != nil {
		return nil, fmt.Errorf("monitoring: encode baseline features: %w", err)
	}
	var target []byte
	if b.Target != nil {
		if target, err = json.Marshal(b.Target); err != nil {
			return nil, fmt.Errorf("monitoring: encode baseline target: %w", err)
		}
	}
	row := r.pool.QueryRow(ctx, `
INSERT INTO drift_baselines (workspace_id, model_id, dataset_version_id, row_count, features, target)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (model_id) DO UPDATE SET model_id = EXCLUDED.model_id
RETURNING `+baselineCols,
		b.WorkspaceID, b.ModelID, b.DatasetVersionID, b.RowCount, db.JSONB(features), db.JSONB(target))
	out, err := scanBaseline(row)
	if err != nil {
		return nil, fmt.Errorf("monitoring: create baseline: %w", err)
	}
	return out, nil
}

const runCols = `id, workspace_id, deployment_id, model_id, status, window_start, window_end,
sample_count, dataset_drift_score, prediction_drift_score, severity, features, error, created_at`

func scanRun(row pgx.Row) (*DriftRun, error) {
	r := &DriftRun{}
	var features []byte
	if err := row.Scan(&r.ID, &r.WorkspaceID, &r.DeploymentID, &r.ModelID, &r.Status,
		&r.WindowStart, &r.WindowEnd, &r.SampleCount, &r.DatasetDriftScore,
		&r.PredictionDriftScore, &r.Severity, &features, &r.Error, &r.CreatedAt); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(features, &r.Features); err != nil {
		return nil, fmt.Errorf("monitoring: decode drift run features: %w", err)
	}
	if r.Features == nil {
		r.Features = []FeatureDrift{}
	}
	return r, nil
}

func (r *driftRepo) CreateRun(ctx context.Context, run *DriftRun) (*DriftRun, error) {
	features, err := json.Marshal(orEmptyDrifts(run.Features))
	if err != nil {
		return nil, fmt.Errorf("monitoring: encode drift run features: %w", err)
	}
	severity := run.Severity
	if severity == "" {
		severity = SeverityLow
	}
	row := r.pool.QueryRow(ctx, `
INSERT INTO drift_runs (workspace_id, deployment_id, model_id, status, window_start, window_end,
    sample_count, dataset_drift_score, prediction_drift_score, severity, features, error)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
RETURNING `+runCols,
		run.WorkspaceID, run.DeploymentID, run.ModelID, run.Status, run.WindowStart, run.WindowEnd,
		run.SampleCount, run.DatasetDriftScore, run.PredictionDriftScore, severity, db.JSONB(features), run.Error)
	out, err := scanRun(row)
	if err != nil {
		return nil, fmt.Errorf("monitoring: create drift run: %w", err)
	}
	return out, nil
}

func (r *driftRepo) GetRun(ctx context.Context, id uuid.UUID) (*DriftRun, error) {
	row := r.pool.QueryRow(ctx, `SELECT `+runCols+` FROM drift_runs WHERE id = $1`, id)
	run, err := scanRun(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domerr.New(domerr.CodeNotFound, "drift run not found")
	}
	if err != nil {
		return nil, fmt.Errorf("monitoring: get drift run: %w", err)
	}
	return run, nil
}

func (r *driftRepo) ListRuns(ctx context.Context, p DriftRunListParams) ([]*DriftRun, int, error) {
	p.Normalize()
	rows, err := r.pool.Query(ctx, `
SELECT `+runCols+`
FROM drift_runs
WHERE deployment_id = $1
ORDER BY created_at DESC
LIMIT $2 OFFSET $3`, p.DeploymentID, p.PageSize, p.Offset())
	if err != nil {
		return nil, 0, fmt.Errorf("monitoring: list drift runs: %w", err)
	}
	defer rows.Close()
	out := []*DriftRun{}
	for rows.Next() {
		run, err := scanRun(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, run)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	var total int
	if err := r.pool.QueryRow(ctx,
		`SELECT count(*) FROM drift_runs WHERE deployment_id = $1`, p.DeploymentID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("monitoring: count drift runs: %w", err)
	}
	return out, total, nil
}

func (r *driftRepo) LatestRun(ctx context.Context, deploymentID uuid.UUID) (*DriftRun, error) {
	row := r.pool.QueryRow(ctx, `
SELECT `+runCols+`
FROM drift_runs
WHERE deployment_id = $1
ORDER BY created_at DESC
LIMIT 1`, deploymentID)
	run, err := scanRun(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domerr.New(domerr.CodeNotFound, "no drift run recorded for this deployment")
	}
	if err != nil {
		return nil, fmt.Errorf("monitoring: latest drift run: %w", err)
	}
	return run, nil
}

func orEmptyColumns(c []ColumnBaseline) []ColumnBaseline {
	if c == nil {
		return []ColumnBaseline{}
	}
	return c
}

func orEmptyDrifts(d []FeatureDrift) []FeatureDrift {
	if d == nil {
		return []FeatureDrift{}
	}
	return d
}
