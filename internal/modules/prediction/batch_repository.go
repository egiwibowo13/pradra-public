package prediction

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/aiforge/aiforge/internal/pkg/db"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// BatchRepository is the persistence boundary for batch prediction jobs.
type BatchRepository interface {
	Create(ctx context.Context, in createBatchJob) (*BatchJob, error)
	GetByID(ctx context.Context, id uuid.UUID) (*BatchJob, error)
	List(ctx context.Context, p BatchListParams) ([]*BatchJob, int, error)
	UpdateStatus(ctx context.Context, id uuid.UUID, status BatchStatus) (*BatchJob, error)
	// UpdateProgress overwrites the row counters mid-run so a long job's status
	// endpoint reports real progress rather than jumping 0 → done.
	UpdateProgress(ctx context.Context, id uuid.UUID, processed, failed int) error
	// Finish records the terminal outcome in one statement: counters, output
	// key, error text and status, so a reader never observes "succeeded" with
	// no output key. total is written too — a file input's row count is not
	// known until the file has been read.
	Finish(ctx context.Context, id uuid.UUID, status BatchStatus, total, processed, failed int, outputKey, jobErr string) (*BatchJob, error)
}

type batchRepo struct {
	pool *db.Pool
}

// NewBatchRepository builds a pgx-backed BatchRepository on the shared pool.
func NewBatchRepository(pool *db.Pool) BatchRepository {
	return &batchRepo{pool: pool}
}

const batchCols = `id, workspace_id, capability_id, deployment_id, artifact_ref, input_schema, output_schema,
status, input_key, input_format, output_key, reference_time, total_rows, processed_rows, failed_rows,
error, created_by, created_at, updated_at, started_at, finished_at`

func scanBatchJob(row pgx.Row) (*BatchJob, error) {
	j := &BatchJob{}
	var inSchema, outSchema []byte
	if err := row.Scan(
		&j.ID, &j.WorkspaceID, &j.CapabilityID, &j.DeploymentID, &j.ArtifactRef, &inSchema, &outSchema,
		&j.Status, &j.InputKey, &j.InputFormat, &j.OutputKey, &j.ReferenceTime,
		&j.TotalRows, &j.ProcessedRows, &j.FailedRows,
		&j.Error, &j.CreatedBy, &j.CreatedAt, &j.UpdatedAt, &j.StartedAt, &j.FinishedAt,
	); err != nil {
		return nil, err
	}
	if err := decodeSchema(inSchema, &j.InputSchema); err != nil {
		return nil, fmt.Errorf("batch prediction: decode input_schema: %w", err)
	}
	if err := decodeSchema(outSchema, &j.OutputSchema); err != nil {
		return nil, fmt.Errorf("batch prediction: decode output_schema: %w", err)
	}
	return j, nil
}

func decodeSchema(raw []byte, dst *map[string]any) error {
	if len(raw) == 0 || string(raw) == "null" {
		*dst = map[string]any{}
		return nil
	}
	return json.Unmarshal(raw, dst)
}

func mapBatchDBError(err error, notFoundMsg string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return domerr.New(domerr.CodeNotFound, notFoundMsg)
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		return domerr.New(domerr.CodeNotFound, notFoundMsg)
	}
	return err
}

func (r *batchRepo) Create(ctx context.Context, in createBatchJob) (*BatchJob, error) {
	inSchema, err := json.Marshal(orEmpty(in.InputSchema))
	if err != nil {
		return nil, fmt.Errorf("batch prediction: marshal input_schema: %w", err)
	}
	outSchema, err := json.Marshal(orEmpty(in.OutputSchema))
	if err != nil {
		return nil, fmt.Errorf("batch prediction: marshal output_schema: %w", err)
	}
	row := r.pool.QueryRow(ctx, `
INSERT INTO batch_prediction_jobs
    (workspace_id, capability_id, deployment_id, artifact_ref, input_schema, output_schema,
     status, input_key, input_format, reference_time, total_rows, created_by)
VALUES ($1, $2, $3, $4, $5::jsonb, $6::jsonb, $7, $8, $9, $10, $11, $12)
RETURNING `+batchCols,
		in.WorkspaceID, in.CapabilityID, in.DeploymentID, in.ArtifactRef, string(inSchema), string(outSchema),
		BatchQueued, in.InputKey, in.InputFormat, in.ReferenceTime, in.TotalRows, in.CreatedBy)
	j, err := scanBatchJob(row)
	if err != nil {
		return nil, mapBatchDBError(err, "workspace or capability not found")
	}
	return j, nil
}

func (r *batchRepo) GetByID(ctx context.Context, id uuid.UUID) (*BatchJob, error) {
	row := r.pool.QueryRow(ctx, `SELECT `+batchCols+` FROM batch_prediction_jobs WHERE id = $1`, id)
	j, err := scanBatchJob(row)
	if err != nil {
		return nil, mapBatchDBError(err, "batch prediction job not found")
	}
	return j, nil
}

func (r *batchRepo) List(ctx context.Context, p BatchListParams) ([]*BatchJob, int, error) {
	p.Normalize()
	where := "workspace_id = $1"
	args := []any{p.WorkspaceID}
	n := 2
	if p.CapabilityID != (uuid.UUID{}) {
		where += fmt.Sprintf(" AND capability_id = $%d", n)
		args = append(args, p.CapabilityID)
		n++
	}
	if p.Status != "" {
		where += fmt.Sprintf(" AND status = $%d", n)
		args = append(args, p.Status)
		n++
	}
	listArgs := append(append([]any{}, args...), p.PageSize, p.Offset())
	query := fmt.Sprintf(`
SELECT %s
FROM batch_prediction_jobs
WHERE %s
ORDER BY created_at DESC
LIMIT $%d OFFSET $%d`, batchCols, where, n, n+1)
	rows, err := r.pool.Query(ctx, query, listArgs...)
	if err != nil {
		return nil, 0, mapBatchDBError(err, "workspace not found")
	}
	defer rows.Close()
	var out []*BatchJob
	for rows.Next() {
		j, err := scanBatchJob(rows)
		if err != nil {
			return nil, 0, mapBatchDBError(err, "workspace not found")
		}
		out = append(out, j)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapBatchDBError(err, "workspace not found")
	}
	var total int
	countQ := fmt.Sprintf(`SELECT count(*) FROM batch_prediction_jobs WHERE %s`, where)
	if err := r.pool.QueryRow(ctx, countQ, args...).Scan(&total); err != nil {
		return nil, 0, mapBatchDBError(err, "workspace not found")
	}
	return out, total, nil
}

func (r *batchRepo) UpdateStatus(ctx context.Context, id uuid.UUID, status BatchStatus) (*BatchJob, error) {
	var query string
	switch {
	case status == BatchRunning:
		query = `UPDATE batch_prediction_jobs SET status = $1, started_at = now() WHERE id = $2 RETURNING ` + batchCols
	case status.IsTerminal():
		query = `UPDATE batch_prediction_jobs SET status = $1, finished_at = now() WHERE id = $2 RETURNING ` + batchCols
	default:
		query = `UPDATE batch_prediction_jobs SET status = $1 WHERE id = $2 RETURNING ` + batchCols
	}
	row := r.pool.QueryRow(ctx, query, status, id)
	j, err := scanBatchJob(row)
	if err != nil {
		return nil, mapBatchDBError(err, "batch prediction job not found")
	}
	return j, nil
}

func (r *batchRepo) UpdateProgress(ctx context.Context, id uuid.UUID, processed, failed int) error {
	_, err := r.pool.Exec(ctx, `
UPDATE batch_prediction_jobs SET processed_rows = $1, failed_rows = $2 WHERE id = $3`,
		processed, failed, id)
	if err != nil {
		return fmt.Errorf("batch prediction: update progress: %w", err)
	}
	return nil
}

func (r *batchRepo) Finish(ctx context.Context, id uuid.UUID, status BatchStatus, total, processed, failed int, outputKey, jobErr string) (*BatchJob, error) {
	row := r.pool.QueryRow(ctx, `
UPDATE batch_prediction_jobs
SET status = $1, total_rows = $2, processed_rows = $3, failed_rows = $4, output_key = $5, error = $6, finished_at = now()
WHERE id = $7
RETURNING `+batchCols,
		status, total, processed, failed, outputKey, jobErr, id)
	j, err := scanBatchJob(row)
	if err != nil {
		return nil, mapBatchDBError(err, "batch prediction job not found")
	}
	return j, nil
}

// batchDownloadTTL bounds how long a presigned result URL stays valid.
const batchDownloadTTL = 15 * time.Minute
