package experiment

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

// Repository is the persistence boundary for experiments.
type Repository interface {
	Create(ctx context.Context, in CreateInput) (*Experiment, error)
	GetByID(ctx context.Context, id uuid.UUID) (*Experiment, error)
	GetByJobID(ctx context.Context, jobID uuid.UUID) (*Experiment, error)
	List(ctx context.Context, p ListParams) ([]*Experiment, int, error)
	Finalize(ctx context.Context, experimentID uuid.UUID, in FinalizeInput) (*Experiment, error)
}

type repo struct {
	pool *db.Pool
}

// NewRepository builds a pgx-backed Repository on the shared pool.
func NewRepository(pool *db.Pool) Repository {
	return &repo{pool: pool}
}

const expCols = "id, workspace_id, job_id, feature_set_version_id, algorithm, params, metrics, status, logs_ref, artifact_ref, error, created_by, created_at, updated_at, ended_at"

func scanExperiment(row pgx.Row) (*Experiment, error) {
	e := &Experiment{}
	var params, metrics []byte
	if err := row.Scan(
		&e.ID, &e.WorkspaceID, &e.JobID, &e.FeatureSetVersionID, &e.Algorithm,
		&params, &metrics, &e.Status, &e.LogsRef, &e.ArtifactRef, &e.Error,
		&e.CreatedBy, &e.CreatedAt, &e.UpdatedAt, &e.EndedAt,
	); err != nil {
		return nil, err
	}
	if len(params) > 0 && string(params) != "null" {
		if err := json.Unmarshal(params, &e.Params); err != nil {
			return nil, fmt.Errorf("experiment: decode params: %w", err)
		}
	}
	if len(metrics) > 0 && string(metrics) != "null" {
		if err := json.Unmarshal(metrics, &e.Metrics); err != nil {
			return nil, fmt.Errorf("experiment: decode metrics: %w", err)
		}
	}
	if e.Params == nil {
		e.Params = map[string]any{}
	}
	if e.Metrics == nil {
		e.Metrics = map[string]any{}
	}
	return e, nil
}

func mapDBError(err error, conflictMsg, notFoundMsg string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return domerr.New(domerr.CodeNotFound, notFoundMsg)
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			return domerr.New(domerr.CodeConflict, conflictMsg)
		case "23503":
			return domerr.New(domerr.CodeNotFound, notFoundMsg)
		}
	}
	return err
}

func (r *repo) Create(ctx context.Context, in CreateInput) (*Experiment, error) {
	params, err := marshalJSON(in.Params)
	if err != nil {
		return nil, err
	}
	row := r.pool.QueryRow(ctx, `
INSERT INTO experiments (workspace_id, job_id, feature_set_version_id, algorithm, params, status, created_by)
VALUES ($1, $2, $3, $4, $5::jsonb, $6, $7)
RETURNING `+expCols,
		in.WorkspaceID, in.JobID, in.FeatureSetVersionID, in.Algorithm,
		string(params), StatusRunning, in.CreatedBy)
	e, err := scanExperiment(row)
	if err != nil {
		return nil, mapDBError(err, "experiment already exists for this job", "workspace, job, or feature set version not found")
	}
	return e, nil
}

func (r *repo) GetByID(ctx context.Context, id uuid.UUID) (*Experiment, error) {
	row := r.pool.QueryRow(ctx, `
SELECT `+expCols+`
FROM experiments
WHERE id = $1`, id)
	e, err := scanExperiment(row)
	if err != nil {
		return nil, mapDBError(err, "", "experiment not found")
	}
	return e, nil
}

func (r *repo) GetByJobID(ctx context.Context, jobID uuid.UUID) (*Experiment, error) {
	row := r.pool.QueryRow(ctx, `
SELECT `+expCols+`
FROM experiments
WHERE job_id = $1`, jobID)
	e, err := scanExperiment(row)
	if err != nil {
		return nil, mapDBError(err, "", "experiment not found")
	}
	return e, nil
}

func (r *repo) List(ctx context.Context, p ListParams) ([]*Experiment, int, error) {
	p.Normalize()
	// Build a dynamic WHERE clause for the optional filters.
	where := []string{"1=1"}
	args := []any{}
	n := 1
	if p.WorkspaceID != (uuid.UUID{}) {
		where = append(where, fmt.Sprintf("workspace_id = $%d", n))
		args = append(args, p.WorkspaceID)
		n++
	}
	if p.Status != "" {
		where = append(where, fmt.Sprintf("status = $%d", n))
		args = append(args, p.Status)
		n++
	}
	if p.Algorithm != "" {
		where = append(where, fmt.Sprintf("algorithm = $%d", n))
		args = append(args, p.Algorithm)
		n++
	}
	if p.From != nil {
		where = append(where, fmt.Sprintf("created_at >= $%d", n))
		args = append(args, *p.From)
		n++
	}
	if p.To != nil {
		where = append(where, fmt.Sprintf("created_at <= $%d", n))
		args = append(args, *p.To)
		n++
	}
	args = append(args, p.PageSize, p.Offset())
	limitIdx := n
	offsetIdx := n + 1
	q := fmt.Sprintf(`
SELECT %s
FROM experiments
WHERE %s
ORDER BY created_at DESC
LIMIT $%d OFFSET $%d`, expCols, joinStrings(where, " AND "), limitIdx, offsetIdx)
	rows, err := r.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, 0, mapDBError(err, "", "workspace not found")
	}
	defer rows.Close()
	var out []*Experiment
	for rows.Next() {
		e, err := scanExperiment(rows)
		if err != nil {
			return nil, 0, mapDBError(err, "", "workspace not found")
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapDBError(err, "", "workspace not found")
	}

	countArgs := args[:n-1]
	countQ := fmt.Sprintf(`SELECT count(*) FROM experiments WHERE %s`, joinStrings(where, " AND "))
	var total int
	if err := r.pool.QueryRow(ctx, countQ, countArgs...).Scan(&total); err != nil {
		return nil, 0, mapDBError(err, "", "workspace not found")
	}
	return out, total, nil
}

func (r *repo) Finalize(ctx context.Context, experimentID uuid.UUID, in FinalizeInput) (*Experiment, error) {
	metrics, err := marshalJSON(in.Metrics)
	if err != nil {
		return nil, err
	}
	row := r.pool.QueryRow(ctx, `
UPDATE experiments
SET status = $1, metrics = $2::jsonb, logs_ref = $3, artifact_ref = $4, error = $5, ended_at = now()
WHERE id = $6
RETURNING `+expCols,
		in.Status, string(metrics), in.LogsRef, in.ArtifactRef, in.Error, experimentID)
	e, err := scanExperiment(row)
	if err != nil {
		return nil, mapDBError(err, "", "experiment not found")
	}
	return e, nil
}

func joinStrings(ss []string, sep string) string {
	out := ""
	for i, s := range ss {
		if i > 0 {
			out += sep
		}
		out += s
	}
	return out
}
