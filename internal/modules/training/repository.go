package training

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

// Repository is the persistence boundary for training jobs.
type Repository interface {
	Create(ctx context.Context, in SubmitInput) (*Job, error)
	GetByID(ctx context.Context, id uuid.UUID) (*Job, error)
	List(ctx context.Context, p ListParams) ([]*Job, int, error)
	UpdateStatus(ctx context.Context, id uuid.UUID, status Status) (*Job, error)
	UpdateResult(ctx context.Context, id uuid.UUID, result map[string]any, jobErr string) (*Job, error)
	CountByStatus(ctx context.Context, status Status) (int, error)
}

type repo struct {
	pool *db.Pool
}

// NewRepository builds a pgx-backed Repository on the shared pool.
func NewRepository(pool *db.Pool) Repository {
	return &repo{pool: pool}
}

const jobCols = "id, workspace_id, feature_set_version_id, algorithm, hyperparams, status, result, error, attempt, max_attempts, created_by, created_at, updated_at, started_at, finished_at"

func scanJob(row pgx.Row) (*Job, error) {
	j := &Job{}
	var hp, res []byte
	if err := row.Scan(
		&j.ID, &j.WorkspaceID, &j.FeatureSetVersionID, &j.Algorithm, &hp,
		&j.Status, &res, &j.Error, &j.Attempt, &j.MaxAttempts, &j.CreatedBy,
		&j.CreatedAt, &j.UpdatedAt, &j.StartedAt, &j.FinishedAt,
	); err != nil {
		return nil, err
	}
	if len(hp) > 0 && string(hp) != "null" {
		if err := json.Unmarshal(hp, &j.Hyperparams); err != nil {
			return nil, fmt.Errorf("training: decode hyperparams: %w", err)
		}
	}
	if len(res) > 0 && string(res) != "null" {
		if err := json.Unmarshal(res, &j.Result); err != nil {
			return nil, fmt.Errorf("training: decode result: %w", err)
		}
	}
	if j.Hyperparams == nil {
		j.Hyperparams = map[string]any{}
	}
	if j.Result == nil {
		j.Result = map[string]any{}
	}
	return j, nil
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

func (r *repo) Create(ctx context.Context, in SubmitInput) (*Job, error) {
	hp, err := json.Marshal(in.Hyperparams)
	if err != nil {
		return nil, fmt.Errorf("training: marshal hyperparams: %w", err)
	}
	if len(hp) == 0 {
		hp = []byte("{}")
	}
	maxAtt := in.MaxAttempts
	if maxAtt < 1 {
		maxAtt = 1
	}
	row := r.pool.QueryRow(ctx, `
INSERT INTO training_jobs (workspace_id, feature_set_version_id, algorithm, hyperparams, status, max_attempts, created_by)
VALUES ($1, $2, $3, $4::jsonb, $5, $6, $7)
RETURNING `+jobCols,
		in.WorkspaceID, in.FeatureSetVersionID, in.Algorithm, string(hp),
		StatusQueued, maxAtt, in.CreatedBy)
	j, err := scanJob(row)
	if err != nil {
		return nil, mapDBError(err, "", "workspace or feature set version not found")
	}
	return j, nil
}

func (r *repo) GetByID(ctx context.Context, id uuid.UUID) (*Job, error) {
	row := r.pool.QueryRow(ctx, `
SELECT `+jobCols+`
FROM training_jobs
WHERE id = $1`, id)
	j, err := scanJob(row)
	if err != nil {
		return nil, mapDBError(err, "", "training job not found")
	}
	return j, nil
}

func (r *repo) List(ctx context.Context, p ListParams) ([]*Job, int, error) {
	p.Normalize()
	var (
		rows pgx.Rows
		err  error
	)
	if p.Status != "" {
		rows, err = r.pool.Query(ctx, `
SELECT `+jobCols+`
FROM training_jobs
WHERE workspace_id = $1 AND status = $2
ORDER BY created_at DESC
LIMIT $3 OFFSET $4`, p.WorkspaceID, p.Status, p.PageSize, p.Offset())
	} else {
		rows, err = r.pool.Query(ctx, `
SELECT `+jobCols+`
FROM training_jobs
WHERE workspace_id = $1
ORDER BY created_at DESC
LIMIT $2 OFFSET $3`, p.WorkspaceID, p.PageSize, p.Offset())
	}
	if err != nil {
		return nil, 0, mapDBError(err, "", "workspace not found")
	}
	defer rows.Close()
	var out []*Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, 0, mapDBError(err, "", "workspace not found")
		}
		out = append(out, j)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapDBError(err, "", "workspace not found")
	}
	var total int
	if p.Status != "" {
		err = r.pool.QueryRow(ctx,
			`SELECT count(*) FROM training_jobs WHERE workspace_id = $1 AND status = $2`,
			p.WorkspaceID, p.Status).Scan(&total)
	} else {
		err = r.pool.QueryRow(ctx,
			`SELECT count(*) FROM training_jobs WHERE workspace_id = $1`,
			p.WorkspaceID).Scan(&total)
	}
	if err != nil {
		return nil, 0, mapDBError(err, "", "workspace not found")
	}
	return out, total, nil
}

func (r *repo) UpdateStatus(ctx context.Context, id uuid.UUID, status Status) (*Job, error) {
	var (
		rows pgx.Rows
		err  error
	)
	if status == StatusRunning {
		rows, err = r.pool.Query(ctx, `
UPDATE training_jobs
SET status = $1, started_at = now(), attempt = attempt + 1
WHERE id = $2
RETURNING `+jobCols, status, id)
	} else if status.IsTerminal() {
		rows, err = r.pool.Query(ctx, `
UPDATE training_jobs
SET status = $1, finished_at = now()
WHERE id = $2
RETURNING `+jobCols, status, id)
	} else {
		rows, err = r.pool.Query(ctx, `
UPDATE training_jobs
SET status = $1
WHERE id = $2
RETURNING `+jobCols, status, id)
	}
	if err != nil {
		return nil, mapDBError(err, "", "training job not found")
	}
	defer rows.Close()
	var j *Job
	for rows.Next() {
		j, err = scanJob(rows)
	}
	if err != nil {
		return nil, mapDBError(err, "", "training job not found")
	}
	if j == nil {
		return nil, domerr.New(domerr.CodeNotFound, "training job not found")
	}
	return j, nil
}

func (r *repo) UpdateResult(ctx context.Context, id uuid.UUID, result map[string]any, jobErr string) (*Job, error) {
	res, err := json.Marshal(result)
	if err != nil {
		return nil, fmt.Errorf("training: marshal result: %w", err)
	}
	if len(res) == 0 {
		res = []byte("{}")
	}
	row := r.pool.QueryRow(ctx, `
UPDATE training_jobs
SET result = $1::jsonb, error = $2
WHERE id = $3
RETURNING `+jobCols, string(res), jobErr, id)
	j, err := scanJob(row)
	if err != nil {
		return nil, mapDBError(err, "", "training job not found")
	}
	return j, nil
}

func (r *repo) CountByStatus(ctx context.Context, status Status) (int, error) {
	var total int
	if err := r.pool.QueryRow(ctx,
		`SELECT count(*) FROM training_jobs WHERE status = $1`, status).Scan(&total); err != nil {
		return 0, mapDBError(err, "", "")
	}
	return total, nil
}
