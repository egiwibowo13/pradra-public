package retraining

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	"github.com/aiforge/aiforge/internal/pkg/db"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Repository is the persistence boundary for retraining policies and runs.
type Repository interface {
	UpsertPolicy(ctx context.Context, in UpsertPolicyInput) (*Policy, error)
	GetPolicy(ctx context.Context, capabilityID uuid.UUID) (*Policy, error)
	DeletePolicy(ctx context.Context, capabilityID uuid.UUID) error
	ListDuePolicies(ctx context.Context, now time.Time) ([]*Policy, error)
	ListDriftPolicies(ctx context.Context) ([]*Policy, error)
	TouchPolicyRun(ctx context.Context, policyID uuid.UUID, ranAt time.Time, nextRunAt *time.Time) error

	CreateRun(ctx context.Context, run *Run) (*Run, error)
	GetRun(ctx context.Context, id uuid.UUID) (*Run, error)
	UpdateRun(ctx context.Context, run *Run) (*Run, error)
	ListRuns(ctx context.Context, p RunListParams) ([]*Run, int, error)

	// LastRunAt returns when a capability last started a retraining run of any
	// trigger, for the cooldown check.
	LastRunAt(ctx context.Context, capabilityID uuid.UUID) (*time.Time, error)
	// CountAutoPromotionsSince counts promotions made without a human approval
	// since `since`, for the rolling promotion budget.
	CountAutoPromotionsSince(ctx context.Context, capabilityID uuid.UUID, since time.Time) (int, error)
	// HasActiveRun reports whether a run is already in flight for a capability.
	HasActiveRun(ctx context.Context, capabilityID uuid.UUID) (bool, error)
}

type repo struct {
	pool *db.Pool
}

// NewRepository builds a pgx-backed Repository on the shared pool.
func NewRepository(pool *db.Pool) Repository { return &repo{pool: pool} }

// policyCols renders both intervals as seconds so Go never parses a Postgres
// interval string.
const policyCols = `id, workspace_id, capability_id, enabled,
schedule_enabled, EXTRACT(EPOCH FROM schedule_interval)::bigint, next_run_at,
drift_enabled, drift_threshold,
EXTRACT(EPOCH FROM min_interval)::bigint, max_auto_promotions, approval_mode,
last_run_at, created_at, updated_at, updated_by`

func scanPolicy(row pgx.Row) (*Policy, error) {
	p := &Policy{}
	if err := row.Scan(
		&p.ID, &p.WorkspaceID, &p.CapabilityID, &p.Enabled,
		&p.ScheduleEnabled, &p.ScheduleIntervalSeconds, &p.NextRunAt,
		&p.DriftEnabled, &p.DriftThreshold,
		&p.MinIntervalSeconds, &p.MaxAutoPromotions, &p.ApprovalMode,
		&p.LastRunAt, &p.CreatedAt, &p.UpdatedAt, &p.UpdatedBy,
	); err != nil {
		return nil, err
	}
	return p, nil
}

// UpsertPolicy creates or replaces a capability's policy. next_run_at is
// recomputed from now whenever the schedule is (re-)armed, so enabling a
// schedule does not immediately fire a run for a policy that was disabled for
// months.
func (r *repo) UpsertPolicy(ctx context.Context, in UpsertPolicyInput) (*Policy, error) {
	var nextRun *time.Time
	if in.ScheduleEnabled && in.ScheduleIntervalSeconds != nil {
		t := time.Now().UTC().Add(time.Duration(*in.ScheduleIntervalSeconds) * time.Second)
		nextRun = &t
	}
	row := r.pool.QueryRow(ctx, `
INSERT INTO retraining_policies (
    workspace_id, capability_id, enabled,
    schedule_enabled, schedule_interval, next_run_at,
    drift_enabled, drift_threshold,
    min_interval, max_auto_promotions, approval_mode, updated_by)
VALUES ($1, $2, $3, $4, make_interval(secs => $5::double precision), $6, $7, $8,
        make_interval(secs => $9::double precision), $10, $11, $12)
ON CONFLICT (capability_id) DO UPDATE SET
    enabled = EXCLUDED.enabled,
    schedule_enabled = EXCLUDED.schedule_enabled,
    schedule_interval = EXCLUDED.schedule_interval,
    next_run_at = EXCLUDED.next_run_at,
    drift_enabled = EXCLUDED.drift_enabled,
    drift_threshold = EXCLUDED.drift_threshold,
    min_interval = EXCLUDED.min_interval,
    max_auto_promotions = EXCLUDED.max_auto_promotions,
    approval_mode = EXCLUDED.approval_mode,
    updated_by = EXCLUDED.updated_by,
    deleted_at = NULL
RETURNING `+policyCols,
		in.WorkspaceID, in.CapabilityID, in.Enabled,
		in.ScheduleEnabled, nullSeconds(in.ScheduleIntervalSeconds), nextRun,
		in.DriftEnabled, in.DriftThreshold,
		in.MinIntervalSeconds, derefInt(in.MaxAutoPromotions), in.ApprovalMode, in.UpdatedBy)
	p, err := scanPolicy(row)
	if err != nil {
		return nil, fmt.Errorf("retraining: upsert policy: %w", err)
	}
	return p, nil
}

// derefInt reads a normalized pointer field. Normalize always fills it, so a
// nil here would be a caller that skipped validation; default rather than panic.
func derefInt(v *int) int {
	if v == nil {
		return defaultMaxAutoPromotions
	}
	return *v
}

// nullSeconds keeps make_interval(secs => NULL) → NULL for an absent schedule.
func nullSeconds(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

func (r *repo) GetPolicy(ctx context.Context, capabilityID uuid.UUID) (*Policy, error) {
	row := r.pool.QueryRow(ctx,
		`SELECT `+policyCols+` FROM retraining_policies WHERE capability_id = $1 AND deleted_at IS NULL`,
		capabilityID)
	p, err := scanPolicy(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domerr.New(domerr.CodeNotFound, "retraining policy not found")
	}
	if err != nil {
		return nil, fmt.Errorf("retraining: get policy: %w", err)
	}
	return p, nil
}

// DeletePolicy soft-deletes and disarms. Disarming matters: a soft-deleted row
// that kept enabled=true would still be picked up by a sweep that forgets the
// deleted_at predicate.
func (r *repo) DeletePolicy(ctx context.Context, capabilityID uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `
UPDATE retraining_policies
SET deleted_at = now(), enabled = false, schedule_enabled = false, drift_enabled = false
WHERE capability_id = $1 AND deleted_at IS NULL`, capabilityID)
	if err != nil {
		return fmt.Errorf("retraining: delete policy: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "retraining policy not found")
	}
	return nil
}

// ListDuePolicies returns armed schedules whose next_run_at has passed.
func (r *repo) ListDuePolicies(ctx context.Context, now time.Time) ([]*Policy, error) {
	rows, err := r.pool.Query(ctx, `
SELECT `+policyCols+`
FROM retraining_policies
WHERE enabled AND schedule_enabled AND deleted_at IS NULL
  AND next_run_at IS NOT NULL AND next_run_at <= $1
ORDER BY next_run_at`, now)
	if err != nil {
		return nil, fmt.Errorf("retraining: list due policies: %w", err)
	}
	return collectPolicies(rows)
}

// ListDriftPolicies returns armed drift triggers.
func (r *repo) ListDriftPolicies(ctx context.Context) ([]*Policy, error) {
	rows, err := r.pool.Query(ctx, `
SELECT `+policyCols+`
FROM retraining_policies
WHERE enabled AND drift_enabled AND deleted_at IS NULL
ORDER BY created_at`)
	if err != nil {
		return nil, fmt.Errorf("retraining: list drift policies: %w", err)
	}
	return collectPolicies(rows)
}

func collectPolicies(rows pgx.Rows) ([]*Policy, error) {
	defer rows.Close()
	out := []*Policy{}
	for rows.Next() {
		p, err := scanPolicy(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// TouchPolicyRun records that a run started and moves the schedule forward.
func (r *repo) TouchPolicyRun(ctx context.Context, policyID uuid.UUID, ranAt time.Time, nextRunAt *time.Time) error {
	_, err := r.pool.Exec(ctx, `
UPDATE retraining_policies SET last_run_at = $2, next_run_at = COALESCE($3, next_run_at)
WHERE id = $1`, policyID, ranAt, nextRunAt)
	if err != nil {
		return fmt.Errorf("retraining: touch policy: %w", err)
	}
	return nil
}

const runCols = `id, workspace_id, capability_id, policy_id, trigger, status,
feature_set_version_id, training_job_id, experiment_id, model_id, evaluation_job_id,
acceptance_check, reason, error, created_by, approved_by,
created_at, updated_at, started_at, finished_at`

func scanRun(row pgx.Row) (*Run, error) {
	r := &Run{}
	var check []byte
	if err := row.Scan(
		&r.ID, &r.WorkspaceID, &r.CapabilityID, &r.PolicyID, &r.Trigger, &r.Status,
		&r.FeatureSetVersionID, &r.TrainingJobID, &r.ExperimentID, &r.ModelID, &r.EvaluationJobID,
		&check, &r.Reason, &r.Error, &r.CreatedBy, &r.ApprovedBy,
		&r.CreatedAt, &r.UpdatedAt, &r.StartedAt, &r.FinishedAt,
	); err != nil {
		return nil, err
	}
	if len(check) > 0 && string(check) != "null" {
		var c ai_capability.AcceptanceCheck
		if err := json.Unmarshal(check, &c); err != nil {
			return nil, fmt.Errorf("retraining: decode acceptance_check: %w", err)
		}
		r.AcceptanceCheck = &c
	}
	return r, nil
}

func (r *repo) CreateRun(ctx context.Context, run *Run) (*Run, error) {
	status := run.Status
	if status == "" {
		status = StatusPending
	}
	row := r.pool.QueryRow(ctx, `
INSERT INTO retraining_runs (workspace_id, capability_id, policy_id, trigger, status, created_by, started_at)
VALUES ($1, $2, $3, $4, $5, $6, now())
RETURNING `+runCols,
		run.WorkspaceID, run.CapabilityID, run.PolicyID, run.Trigger, status, run.CreatedBy)
	out, err := scanRun(row)
	if err != nil {
		return nil, fmt.Errorf("retraining: create run: %w", err)
	}
	return out, nil
}

func (r *repo) GetRun(ctx context.Context, id uuid.UUID) (*Run, error) {
	row := r.pool.QueryRow(ctx, `SELECT `+runCols+` FROM retraining_runs WHERE id = $1`, id)
	run, err := scanRun(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domerr.New(domerr.CodeNotFound, "retraining run not found")
	}
	if err != nil {
		return nil, fmt.Errorf("retraining: get run: %w", err)
	}
	return run, nil
}

// UpdateRun writes the mutable columns of a run. finished_at is set exactly
// when the status becomes terminal, so the DB — not the caller — owns that
// invariant.
func (r *repo) UpdateRun(ctx context.Context, run *Run) (*Run, error) {
	var check []byte
	if run.AcceptanceCheck != nil {
		var err error
		if check, err = json.Marshal(run.AcceptanceCheck); err != nil {
			return nil, fmt.Errorf("retraining: encode acceptance_check: %w", err)
		}
	}
	row := r.pool.QueryRow(ctx, `
UPDATE retraining_runs SET
    status = $2,
    feature_set_version_id = $3,
    training_job_id = $4,
    experiment_id = $5,
    model_id = $6,
    evaluation_job_id = $7,
    acceptance_check = $8,
    reason = $9,
    error = $10,
    approved_by = $11,
    finished_at = CASE WHEN $2 IN ('promoted','rejected','failed','cancelled')
                       THEN COALESCE(finished_at, now()) ELSE NULL END
WHERE id = $1
RETURNING `+runCols,
		run.ID, run.Status, run.FeatureSetVersionID, run.TrainingJobID, run.ExperimentID,
		run.ModelID, run.EvaluationJobID, db.JSONB(check), run.Reason, run.Error, run.ApprovedBy)
	out, err := scanRun(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domerr.New(domerr.CodeNotFound, "retraining run not found")
	}
	if err != nil {
		return nil, fmt.Errorf("retraining: update run: %w", err)
	}
	return out, nil
}

func (r *repo) ListRuns(ctx context.Context, p RunListParams) ([]*Run, int, error) {
	p.Normalize()
	where := "capability_id = $1"
	args := []any{p.CapabilityID}
	if p.Status != "" {
		where += " AND status = $2"
		args = append(args, p.Status)
	}
	listArgs := append(append([]any{}, args...), p.PageSize, p.Offset())
	rows, err := r.pool.Query(ctx, fmt.Sprintf(`
SELECT %s FROM retraining_runs WHERE %s
ORDER BY created_at DESC
LIMIT $%d OFFSET $%d`, runCols, where, len(args)+1, len(args)+2), listArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("retraining: list runs: %w", err)
	}
	defer rows.Close()
	out := []*Run{}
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
		fmt.Sprintf(`SELECT count(*) FROM retraining_runs WHERE %s`, where), args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("retraining: count runs: %w", err)
	}
	return out, total, nil
}

func (r *repo) LastRunAt(ctx context.Context, capabilityID uuid.UUID) (*time.Time, error) {
	var t *time.Time
	err := r.pool.QueryRow(ctx, `
SELECT max(created_at) FROM retraining_runs
WHERE capability_id = $1 AND status <> 'cancelled'`, capabilityID).Scan(&t)
	if err != nil {
		return nil, fmt.Errorf("retraining: last run at: %w", err)
	}
	return t, nil
}

// CountAutoPromotionsSince counts promotions that no human approved. A run
// promoted after an explicit approval carries approved_by and is excluded: the
// budget exists to bound *automation*, not to stop an owner from shipping.
func (r *repo) CountAutoPromotionsSince(ctx context.Context, capabilityID uuid.UUID, since time.Time) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx, `
SELECT count(*) FROM retraining_runs
WHERE capability_id = $1 AND status = 'promoted' AND approved_by IS NULL AND finished_at >= $2`,
		capabilityID, since).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("retraining: count auto promotions: %w", err)
	}
	return n, nil
}

// HasActiveRun reports whether a non-terminal run exists. awaiting_approval is
// non-terminal but must not block a new run: a candidate parked for a human
// could otherwise wedge the capability's automation forever.
func (r *repo) HasActiveRun(ctx context.Context, capabilityID uuid.UUID) (bool, error) {
	var n int
	err := r.pool.QueryRow(ctx, `
SELECT count(*) FROM retraining_runs
WHERE capability_id = $1 AND status IN ('pending', 'training', 'evaluating')`, capabilityID).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("retraining: has active run: %w", err)
	}
	return n > 0, nil
}
