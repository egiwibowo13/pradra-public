package evaluation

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

// Repository is the persistence boundary for evaluation jobs.
type Repository interface {
	Create(ctx context.Context, in SubmitInput, split Split) (*Job, error)
	GetByID(ctx context.Context, id uuid.UUID) (*Job, error)
	List(ctx context.Context, p ListParams) ([]*Job, int, error)
	UpdateStatus(ctx context.Context, id uuid.UUID, status Status, errMsg string) (*Job, error)
	UpdateReport(ctx context.Context, id uuid.UUID, report map[string]any) (*Job, error)
	LatestSucceededByModel(ctx context.Context, modelID uuid.UUID) (*Job, error)
}

type repo struct {
	pool *db.Pool
}

// NewRepository builds a pgx-backed Repository on the shared pool.
func NewRepository(pool *db.Pool) Repository {
	return &repo{pool: pool}
}

const jobCols = "id, workspace_id, model_id, status, split, report, error, created_by, created_at, updated_at, started_at, finished_at"

func scanJob(row pgx.Row) (*Job, error) {
	j := &Job{}
	var splitB, reportB []byte
	if err := row.Scan(
		&j.ID, &j.WorkspaceID, &j.ModelID, &j.Status, &splitB, &reportB, &j.Error,
		&j.CreatedBy, &j.CreatedAt, &j.UpdatedAt, &j.StartedAt, &j.FinishedAt,
	); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(splitB, &j.Split); err != nil {
		return nil, fmt.Errorf("evaluation: decode split: %w", err)
	}
	if err := json.Unmarshal(reportB, &j.Report); err != nil {
		return nil, fmt.Errorf("evaluation: decode report: %w", err)
	}
	return j, nil
}

func mapDBError(err error, notFoundMsg string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return domerr.New(domerr.CodeNotFound, notFoundMsg)
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		return domerr.New(domerr.CodeNotFound, "workspace or model not found")
	}
	return err
}

func (r *repo) Create(ctx context.Context, in SubmitInput, split Split) (*Job, error) {
	splitB, err := json.Marshal(split)
	if err != nil {
		return nil, err
	}
	row := r.pool.QueryRow(ctx, `
INSERT INTO evaluation_jobs (workspace_id, model_id, split, created_by)
VALUES ($1, $2, $3, $4)
RETURNING `+jobCols,
		in.WorkspaceID, in.ModelID, db.JSONB(splitB), in.CreatedBy)
	j, err := scanJob(row)
	if err != nil {
		return nil, mapDBError(err, "")
	}
	return j, nil
}

func (r *repo) GetByID(ctx context.Context, id uuid.UUID) (*Job, error) {
	row := r.pool.QueryRow(ctx, `
SELECT `+jobCols+`
FROM evaluation_jobs
WHERE id = $1`, id)
	j, err := scanJob(row)
	if err != nil {
		return nil, mapDBError(err, "evaluation not found")
	}
	return j, nil
}

func (r *repo) List(ctx context.Context, p ListParams) ([]*Job, int, error) {
	p.Normalize()
	where := []string{"workspace_id = $1"}
	args := []any{p.WorkspaceID}
	n := 2
	if p.ModelID != (uuid.UUID{}) {
		where = append(where, fmt.Sprintf("model_id = $%d", n))
		args = append(args, p.ModelID)
		n++
	}
	if p.Status != "" {
		where = append(where, fmt.Sprintf("status = $%d", n))
		args = append(args, p.Status)
		n++
	}
	whereClause := where[0]
	for _, w := range where[1:] {
		whereClause += " AND " + w
	}
	countArgs := make([]any, len(args))
	copy(countArgs, args)
	args = append(args, p.PageSize, p.Offset())
	q := fmt.Sprintf(`
SELECT %s
FROM evaluation_jobs
WHERE %s
ORDER BY created_at DESC
LIMIT $%d OFFSET $%d`, jobCols, whereClause, n, n+1)
	rows, err := r.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, 0, mapDBError(err, "")
	}
	defer rows.Close()
	var out []*Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, 0, mapDBError(err, "")
		}
		out = append(out, j)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapDBError(err, "")
	}
	var total int
	countQ := fmt.Sprintf(`SELECT count(*) FROM evaluation_jobs WHERE %s`, whereClause)
	if err := r.pool.QueryRow(ctx, countQ, countArgs...).Scan(&total); err != nil {
		return nil, 0, mapDBError(err, "")
	}
	return out, total, nil
}

// UpdateStatus transitions the job status, bumping started_at when entering
// running and finished_at when entering a terminal state.
func (r *repo) UpdateStatus(ctx context.Context, id uuid.UUID, status Status, errMsg string) (*Job, error) {
	row := r.pool.QueryRow(ctx, `
UPDATE evaluation_jobs
SET status = $2,
    error = $3,
    started_at = CASE WHEN $2 = 'running' THEN now() ELSE started_at END,
    finished_at = CASE WHEN $2 IN ('succeeded', 'failed') THEN now() ELSE finished_at END
WHERE id = $1
RETURNING `+jobCols, id, status, errMsg)
	j, err := scanJob(row)
	if err != nil {
		return nil, mapDBError(err, "evaluation not found")
	}
	return j, nil
}

func (r *repo) UpdateReport(ctx context.Context, id uuid.UUID, report map[string]any) (*Job, error) {
	reportB, err := json.Marshal(report)
	if err != nil {
		return nil, err
	}
	if len(reportB) == 0 || string(reportB) == "null" {
		reportB = []byte("{}")
	}
	row := r.pool.QueryRow(ctx, `
UPDATE evaluation_jobs
SET report = $2
WHERE id = $1
RETURNING `+jobCols, id, db.JSONB(reportB))
	j, err := scanJob(row)
	if err != nil {
		return nil, mapDBError(err, "evaluation not found")
	}
	return j, nil
}

// LatestSucceededByModel returns the most recent succeeded evaluation for a
// model, or a not-found error when the model has never been evaluated
// successfully. Used by the acceptance gate (P-051/P-052).
func (r *repo) LatestSucceededByModel(ctx context.Context, modelID uuid.UUID) (*Job, error) {
	row := r.pool.QueryRow(ctx, `
SELECT `+jobCols+`
FROM evaluation_jobs
WHERE model_id = $1 AND status = 'succeeded'
ORDER BY created_at DESC
LIMIT 1`, modelID)
	j, err := scanJob(row)
	if err != nil {
		return nil, mapDBError(err, "no succeeded evaluation for this model")
	}
	return j, nil
}
