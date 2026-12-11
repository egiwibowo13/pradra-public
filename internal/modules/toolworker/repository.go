package toolworker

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

// Repository is the persistence boundary for pools, connected workers, and the
// job queue.
type Repository interface {
	CreatePool(ctx context.Context, in PoolUpsertInput) (*Pool, error)
	GetPool(ctx context.Context, id uuid.UUID) (*Pool, error)
	GetPoolByName(ctx context.Context, orgID uuid.UUID, name string) (*Pool, error)
	ListPools(ctx context.Context, orgID uuid.UUID) ([]*Pool, error)
	UpdatePool(ctx context.Context, id uuid.UUID, in PoolUpsertInput) (*Pool, error)
	DeletePool(ctx context.Context, id uuid.UUID) error

	UpsertWorker(ctx context.Context, poolID uuid.UUID, instanceID, sdkVersion string, tools []string) (*Worker, error)
	ListWorkers(ctx context.Context, poolID uuid.UUID) ([]*Worker, error)

	Enqueue(ctx context.Context, j *Job) (*Job, error)
	GetJob(ctx context.Context, id uuid.UUID) (*Job, error)
	// Claim atomically hands the oldest pending job in a pool to one worker.
	// Returns nil (no error) when the queue is empty.
	Claim(ctx context.Context, poolID uuid.UUID, claimedBy string, lease time.Duration) (*Job, error)
	// Complete records a terminal result for a running job the worker still
	// holds the lease on.
	Complete(ctx context.Context, id uuid.UUID, claimedBy string, result map[string]any, errMsg string) (*Job, error)
	Heartbeat(ctx context.Context, id uuid.UUID, claimedBy string, lease time.Duration) error
	// ReapExpired returns lapsed leases to pending (or fails them when their
	// attempts are spent) and reports how many of each it touched.
	ReapExpired(ctx context.Context) (requeued, failed int, err error)
}

type repo struct{ pool *db.Pool }

// NewRepository builds a pgx-backed Repository on the shared pool.
func NewRepository(pool *db.Pool) Repository { return &repo{pool: pool} }

// ── pools ────────────────────────────────────────────────────────────────────

const poolCols = `id, org_id, name, description, status, created_at, updated_at, created_by, updated_by`

func scanPool(row pgx.Row) (*Pool, error) {
	p := &Pool{}
	if err := row.Scan(&p.ID, &p.OrgID, &p.Name, &p.Description, &p.Status,
		&p.CreatedAt, &p.UpdatedAt, &p.CreatedBy, &p.UpdatedBy); err != nil {
		return nil, err
	}
	return p, nil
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

func (r *repo) CreatePool(ctx context.Context, in PoolUpsertInput) (*Pool, error) {
	row := r.pool.QueryRow(ctx, `
INSERT INTO tool_worker_pools (org_id, name, description, status, created_by, updated_by)
VALUES ($1, $2, $3, $4, $5, $5)
RETURNING `+poolCols, in.OrgID, in.Name, in.Description, in.Status, in.ActorID)
	p, err := scanPool(row)
	if err != nil {
		return nil, mapDBError(err, "a worker pool with this name already exists in the organization", "organization not found")
	}
	return p, nil
}

func (r *repo) GetPool(ctx context.Context, id uuid.UUID) (*Pool, error) {
	p, err := scanPool(r.pool.QueryRow(ctx,
		`SELECT `+poolCols+` FROM tool_worker_pools WHERE id = $1 AND deleted_at IS NULL`, id))
	if err != nil {
		return nil, mapDBError(err, "", "tool worker pool not found")
	}
	return p, nil
}

func (r *repo) GetPoolByName(ctx context.Context, orgID uuid.UUID, name string) (*Pool, error) {
	p, err := scanPool(r.pool.QueryRow(ctx, `
SELECT `+poolCols+` FROM tool_worker_pools
WHERE org_id = $1 AND lower(name) = lower($2) AND deleted_at IS NULL`, orgID, name))
	if err != nil {
		return nil, mapDBError(err, "", "tool worker pool not found")
	}
	return p, nil
}

func (r *repo) ListPools(ctx context.Context, orgID uuid.UUID) ([]*Pool, error) {
	rows, err := r.pool.Query(ctx, `
SELECT `+poolCols+` FROM tool_worker_pools
WHERE org_id = $1 AND deleted_at IS NULL ORDER BY lower(name)`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Pool
	for rows.Next() {
		p, err := scanPool(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *repo) UpdatePool(ctx context.Context, id uuid.UUID, in PoolUpsertInput) (*Pool, error) {
	p, err := scanPool(r.pool.QueryRow(ctx, `
UPDATE tool_worker_pools SET name = $2, description = $3, status = $4, updated_by = $5
WHERE id = $1 AND deleted_at IS NULL
RETURNING `+poolCols, id, in.Name, in.Description, in.Status, in.ActorID))
	if err != nil {
		return nil, mapDBError(err, "a worker pool with this name already exists in the organization", "tool worker pool not found")
	}
	return p, nil
}

// DeletePool soft-deletes. The FK from agent_tools is ON DELETE RESTRICT, but a
// soft delete would slip past it, so the service checks for bound tools first.
func (r *repo) DeletePool(ctx context.Context, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE tool_worker_pools SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "tool worker pool not found")
	}
	return nil
}

// ── workers ──────────────────────────────────────────────────────────────────

func (r *repo) UpsertWorker(ctx context.Context, poolID uuid.UUID, instanceID, sdkVersion string, tools []string) (*Worker, error) {
	w := &Worker{}
	err := r.pool.QueryRow(ctx, `
INSERT INTO tool_workers (pool_id, instance_id, sdk_version, tool_names, last_seen_at)
VALUES ($1, $2, $3, $4, now())
ON CONFLICT (pool_id, instance_id) DO UPDATE
  SET sdk_version = EXCLUDED.sdk_version,
      tool_names  = EXCLUDED.tool_names,
      last_seen_at = now()
RETURNING id, pool_id, instance_id, sdk_version, tool_names, last_seen_at, created_at`,
		poolID, instanceID, sdkVersion, tools).
		Scan(&w.ID, &w.PoolID, &w.InstanceID, &w.SDKVersion, &w.ToolNames, &w.LastSeenAt, &w.CreatedAt)
	if err != nil {
		return nil, mapDBError(err, "worker already registered", "tool worker pool not found")
	}
	return w, nil
}

func (r *repo) ListWorkers(ctx context.Context, poolID uuid.UUID) ([]*Worker, error) {
	rows, err := r.pool.Query(ctx, `
SELECT id, pool_id, instance_id, sdk_version, tool_names, last_seen_at, created_at
FROM tool_workers WHERE pool_id = $1 ORDER BY last_seen_at DESC`, poolID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Worker
	for rows.Next() {
		w := &Worker{}
		if err := rows.Scan(&w.ID, &w.PoolID, &w.InstanceID, &w.SDKVersion,
			&w.ToolNames, &w.LastSeenAt, &w.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// ── jobs ─────────────────────────────────────────────────────────────────────

const jobCols = `id, pool_id, tool_id, tool_name, args, principal, run_id, status,
attempt, max_attempts, lease_expires_at, claimed_by, result, error,
created_at, updated_at, finished_at`

func scanJob(row pgx.Row) (*Job, error) {
	j := &Job{}
	var args, principal, result []byte
	var claimedBy *string
	if err := row.Scan(&j.ID, &j.PoolID, &j.ToolID, &j.ToolName, &args, &principal, &j.RunID,
		&j.Status, &j.Attempt, &j.MaxAttempts, &j.LeaseExpiresAt, &claimedBy,
		&result, &j.Error, &j.CreatedAt, &j.UpdatedAt, &j.FinishedAt); err != nil {
		return nil, err
	}
	if claimedBy != nil {
		j.ClaimedBy = *claimedBy
	}
	for _, pair := range []struct {
		raw []byte
		dst *map[string]any
	}{{args, &j.Args}, {principal, &j.Principal}, {result, &j.Result}} {
		if len(pair.raw) == 0 || string(pair.raw) == "null" {
			continue
		}
		m := map[string]any{}
		if err := json.Unmarshal(pair.raw, &m); err != nil {
			return nil, fmt.Errorf("toolworker: decode jsonb: %w", err)
		}
		*pair.dst = m
	}
	if j.Args == nil {
		j.Args = map[string]any{}
	}
	return j, nil
}

// jsonOrNil encodes an optional map, keeping SQL NULL for an absent one so the
// distinction between "no principal" and "empty principal" survives.
func jsonOrNil(m map[string]any) (any, error) {
	if m == nil {
		return nil, nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	return string(b), nil
}

func (r *repo) Enqueue(ctx context.Context, j *Job) (*Job, error) {
	args, err := json.Marshal(j.Args)
	if err != nil {
		return nil, fmt.Errorf("toolworker: encode args: %w", err)
	}
	principal, err := jsonOrNil(j.Principal)
	if err != nil {
		return nil, fmt.Errorf("toolworker: encode principal: %w", err)
	}
	row := r.pool.QueryRow(ctx, `
INSERT INTO tool_jobs (pool_id, tool_id, tool_name, args, principal, run_id, max_attempts)
VALUES ($1, $2, $3, $4::jsonb, $5::jsonb, $6, $7)
RETURNING `+jobCols,
		j.PoolID, j.ToolID, j.ToolName, string(args), principal, j.RunID, j.MaxAttempts)
	out, err := scanJob(row)
	if err != nil {
		return nil, mapDBError(err, "", "tool worker pool or tool not found")
	}
	return out, nil
}

func (r *repo) GetJob(ctx context.Context, id uuid.UUID) (*Job, error) {
	j, err := scanJob(r.pool.QueryRow(ctx, `SELECT `+jobCols+` FROM tool_jobs WHERE id = $1`, id))
	if err != nil {
		return nil, mapDBError(err, "", "tool job not found")
	}
	return j, nil
}

// Claim uses FOR UPDATE SKIP LOCKED so N worker replicas polling the same pool
// each get a DIFFERENT job instead of contending on the oldest row. Without
// SKIP LOCKED the replicas serialize behind one lock and, worse, two of them
// can read the same row before either writes.
func (r *repo) Claim(ctx context.Context, poolID uuid.UUID, claimedBy string, lease time.Duration) (*Job, error) {
	row := r.pool.QueryRow(ctx, `
UPDATE tool_jobs SET
  status = 'running',
  attempt = attempt + 1,
  claimed_by = $2,
  lease_expires_at = now() + make_interval(secs => $3)
WHERE id = (
  SELECT id FROM tool_jobs
  WHERE pool_id = $1 AND status = 'pending'
  ORDER BY created_at
  FOR UPDATE SKIP LOCKED
  LIMIT 1
)
RETURNING `+jobCols, poolID, claimedBy, lease.Seconds())
	j, err := scanJob(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil // empty queue is not an error
	}
	if err != nil {
		return nil, err
	}
	return j, nil
}

// Complete is guarded on claimed_by AND status: a worker whose lease already
// lapsed (and whose job was handed to someone else) must not overwrite the
// newer attempt's result.
func (r *repo) Complete(ctx context.Context, id uuid.UUID, claimedBy string, result map[string]any, errMsg string) (*Job, error) {
	res, err := jsonOrNil(result)
	if err != nil {
		return nil, fmt.Errorf("toolworker: encode result: %w", err)
	}
	status := JobSucceeded
	if errMsg != "" {
		status = JobFailed
	}
	row := r.pool.QueryRow(ctx, `
UPDATE tool_jobs SET
  status = $4, result = $5::jsonb, error = $6,
  lease_expires_at = NULL, finished_at = now()
WHERE id = $1 AND claimed_by = $2 AND status = $3
RETURNING `+jobCols, id, claimedBy, JobRunning, status, res, errMsg)
	j, err := scanJob(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domerr.New(domerr.CodeConflict,
			"job is not running under this worker's lease")
	}
	if err != nil {
		return nil, err
	}
	return j, nil
}

func (r *repo) Heartbeat(ctx context.Context, id uuid.UUID, claimedBy string, lease time.Duration) error {
	tag, err := r.pool.Exec(ctx, `
UPDATE tool_jobs SET lease_expires_at = now() + make_interval(secs => $3)
WHERE id = $1 AND claimed_by = $2 AND status = 'running'`, id, claimedBy, lease.Seconds())
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeConflict, "job is not running under this worker's lease")
	}
	return nil
}

// ReapExpired handles workers that died holding a job. A job with attempts left
// goes back to pending; one without is failed. max_attempts is 1 for every
// write tool, so a side-effectful call is never silently re-sent.
func (r *repo) ReapExpired(ctx context.Context) (int, int, error) {
	var requeued, failed int
	if err := r.pool.QueryRow(ctx, `
WITH lapsed AS (
  SELECT id FROM tool_jobs
  WHERE status = 'running' AND lease_expires_at < now()
  FOR UPDATE SKIP LOCKED
),
requeue AS (
  UPDATE tool_jobs SET status = 'pending', claimed_by = NULL, lease_expires_at = NULL
  WHERE id IN (SELECT id FROM lapsed) AND attempt < max_attempts
  RETURNING 1
),
fail AS (
  UPDATE tool_jobs SET status = 'failed', lease_expires_at = NULL, finished_at = now(),
                       error = 'worker lease expired before a result was reported'
  WHERE id IN (SELECT id FROM lapsed) AND attempt >= max_attempts
  RETURNING 1
)
SELECT (SELECT count(*) FROM requeue), (SELECT count(*) FROM fail)`).
		Scan(&requeued, &failed); err != nil {
		return 0, 0, err
	}
	return requeued, failed, nil
}
