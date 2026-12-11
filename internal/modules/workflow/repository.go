package workflow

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

// isUniqueViolation reports whether err is a Postgres unique-constraint
// violation (23505).
func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// Repository is the persistence boundary for workflows, versions, runs and step
// runs.
type Repository interface {
	// CreateWithVersion inserts a workflow and its first version atomically, and
	// points the workflow at that version. Returns the workflow with its version
	// populated.
	CreateWithVersion(ctx context.Context, w *Workflow, v *Version) (*Workflow, error)
	// AddVersion appends a new version to an existing workflow, updates the
	// workflow's schedule/metadata, and — only when the version is valid — moves
	// the current-version pointer to it. An invalid new version is stored (so the
	// editor can show its errors) but does not become current.
	AddVersion(ctx context.Context, w *Workflow, v *Version) (*Workflow, error)

	GetWorkflow(ctx context.Context, id uuid.UUID) (*Workflow, error)
	GetVersion(ctx context.Context, id uuid.UUID) (*Version, error)
	// MarkVersionInvalid flags a stored version invalid with its issues, used
	// when a referenced contract changed after the version was saved.
	MarkVersionInvalid(ctx context.Context, versionID uuid.UUID, issues []ValidationIssue) error
	ListWorkflows(ctx context.Context, workspaceID uuid.UUID, page, pageSize int) ([]*Workflow, int, error)
	ListActive(ctx context.Context) ([]*Workflow, error)
	ListDue(ctx context.Context, now time.Time) ([]*Workflow, error)
	DeleteWorkflow(ctx context.Context, id uuid.UUID) error
	TouchSchedule(ctx context.Context, id uuid.UUID, ranAt time.Time, nextRunAt *time.Time) error

	CreateRun(ctx context.Context, run *Run) (*Run, error)
	GetRun(ctx context.Context, id uuid.UUID) (*Run, error)
	UpdateRun(ctx context.Context, run *Run) (*Run, error)
	ListRuns(ctx context.Context, p RunListParams) ([]*Run, int, error)

	UpsertStepRun(ctx context.Context, sr *StepRun) (*StepRun, error)
	GetStepRun(ctx context.Context, id uuid.UUID) (*StepRun, error)
	ListStepRuns(ctx context.Context, runID uuid.UUID) ([]*StepRun, error)
	ListExpiredApprovals(ctx context.Context, now time.Time) ([]*StepRun, error)
}

type repo struct {
	pool *db.Pool
}

// NewRepository builds a pgx-backed Repository on the shared pool.
func NewRepository(pool *db.Pool) Repository { return &repo{pool: pool} }

// ── workflows ────────────────────────────────────────────────────────────────

const workflowCols = `id, workspace_id, name, description, status, current_version_id,
schedule_enabled, EXTRACT(EPOCH FROM schedule_interval)::bigint, next_run_at, last_run_at,
created_at, updated_at, updated_by`

func scanWorkflow(row pgx.Row) (*Workflow, error) {
	w := &Workflow{}
	if err := row.Scan(
		&w.ID, &w.WorkspaceID, &w.Name, &w.Description, &w.Status, &w.CurrentVersionID,
		&w.ScheduleEnabled, &w.ScheduleIntervalSeconds, &w.NextRunAt, &w.LastRunAt,
		&w.CreatedAt, &w.UpdatedAt, &w.UpdatedBy,
	); err != nil {
		return nil, err
	}
	return w, nil
}

func (r *repo) CreateWithVersion(ctx context.Context, w *Workflow, v *Version) (*Workflow, error) {
	var out *Workflow
	err := r.pool.InTx(ctx, func(tx pgx.Tx) error {
		row := tx.QueryRow(ctx, `
INSERT INTO workflows (workspace_id, name, description, status,
    schedule_enabled, schedule_interval, next_run_at, updated_by)
VALUES ($1, $2, $3, $4, $5, make_interval(secs => $6::double precision), $7, $8)
RETURNING `+workflowCols,
			w.WorkspaceID, w.Name, w.Description, w.Status,
			w.ScheduleEnabled, nullSeconds(w.ScheduleIntervalSeconds), w.NextRunAt, w.UpdatedBy)
		created, err := scanWorkflow(row)
		if err != nil {
			return wrapUnique(err)
		}
		v.WorkflowID = created.ID
		v.Version = 1
		ver, err := insertVersion(ctx, tx, v)
		if err != nil {
			return err
		}
		if ver.ValidationStatus == Valid {
			if err := setCurrentVersion(ctx, tx, created.ID, ver.ID); err != nil {
				return err
			}
			created.CurrentVersionID = &ver.ID
		}
		created.CurrentVersion = ver
		out = created
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (r *repo) AddVersion(ctx context.Context, w *Workflow, v *Version) (*Workflow, error) {
	var out *Workflow
	err := r.pool.InTx(ctx, func(tx pgx.Tx) error {
		var next int
		if err := tx.QueryRow(ctx,
			`SELECT COALESCE(max(version), 0) + 1 FROM workflow_versions WHERE workflow_id = $1`,
			w.ID).Scan(&next); err != nil {
			return fmt.Errorf("workflow: next version: %w", err)
		}
		v.WorkflowID = w.ID
		v.Version = next
		ver, err := insertVersion(ctx, tx, v)
		if err != nil {
			return err
		}
		// Update metadata always; move the current pointer only for a valid version.
		row := tx.QueryRow(ctx, `
UPDATE workflows SET
    name = $2, description = $3, status = $4,
    schedule_enabled = $5, schedule_interval = make_interval(secs => $6::double precision),
    next_run_at = $7, updated_by = $8,
    current_version_id = CASE WHEN $9::uuid IS NOT NULL THEN $9 ELSE current_version_id END
WHERE id = $1 AND deleted_at IS NULL
RETURNING `+workflowCols,
			w.ID, w.Name, w.Description, w.Status,
			w.ScheduleEnabled, nullSeconds(w.ScheduleIntervalSeconds), w.NextRunAt, w.UpdatedBy,
			currentPtr(ver))
		updated, err := scanWorkflow(row)
		if errors.Is(err, pgx.ErrNoRows) {
			return domerr.New(domerr.CodeNotFound, "workflow not found")
		}
		if err != nil {
			return wrapUnique(err)
		}
		updated.CurrentVersion = ver
		out = updated
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// currentPtr returns the version id to promote to current, or nil when the
// version is invalid (an invalid version is stored but never activated).
func currentPtr(v *Version) *uuid.UUID {
	if v.ValidationStatus == Valid {
		return &v.ID
	}
	return nil
}

func setCurrentVersion(ctx context.Context, tx pgx.Tx, workflowID, versionID uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE workflows SET current_version_id = $2 WHERE id = $1`, workflowID, versionID)
	if err != nil {
		return fmt.Errorf("workflow: set current version: %w", err)
	}
	return nil
}

func (r *repo) GetWorkflow(ctx context.Context, id uuid.UUID) (*Workflow, error) {
	row := r.pool.QueryRow(ctx, `SELECT `+workflowCols+` FROM workflows WHERE id = $1 AND deleted_at IS NULL`, id)
	w, err := scanWorkflow(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domerr.New(domerr.CodeNotFound, "workflow not found")
	}
	if err != nil {
		return nil, fmt.Errorf("workflow: get: %w", err)
	}
	if w.CurrentVersionID != nil {
		v, err := r.GetVersion(ctx, *w.CurrentVersionID)
		if err == nil {
			w.CurrentVersion = v
		}
	}
	return w, nil
}

func (r *repo) ListWorkflows(ctx context.Context, workspaceID uuid.UUID, page, pageSize int) ([]*Workflow, int, error) {
	rows, err := r.pool.Query(ctx, `
SELECT `+workflowCols+` FROM workflows
WHERE workspace_id = $1 AND deleted_at IS NULL
ORDER BY created_at DESC
LIMIT $2 OFFSET $3`, workspaceID, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, 0, fmt.Errorf("workflow: list: %w", err)
	}
	defer rows.Close()
	out := []*Workflow{}
	for rows.Next() {
		w, err := scanWorkflow(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	var total int
	if err := r.pool.QueryRow(ctx,
		`SELECT count(*) FROM workflows WHERE workspace_id = $1 AND deleted_at IS NULL`, workspaceID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("workflow: count: %w", err)
	}
	return out, total, nil
}

func (r *repo) ListActive(ctx context.Context) ([]*Workflow, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT `+workflowCols+` FROM workflows WHERE status = 'active' AND deleted_at IS NULL`)
	if err != nil {
		return nil, fmt.Errorf("workflow: list active: %w", err)
	}
	return collectWorkflows(rows)
}

func (r *repo) ListDue(ctx context.Context, now time.Time) ([]*Workflow, error) {
	rows, err := r.pool.Query(ctx, `
SELECT `+workflowCols+` FROM workflows
WHERE status = 'active' AND schedule_enabled AND deleted_at IS NULL
  AND next_run_at IS NOT NULL AND next_run_at <= $1
ORDER BY next_run_at`, now)
	if err != nil {
		return nil, fmt.Errorf("workflow: list due: %w", err)
	}
	return collectWorkflows(rows)
}

func collectWorkflows(rows pgx.Rows) ([]*Workflow, error) {
	defer rows.Close()
	out := []*Workflow{}
	for rows.Next() {
		w, err := scanWorkflow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (r *repo) DeleteWorkflow(ctx context.Context, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `
UPDATE workflows SET deleted_at = now(), schedule_enabled = false
WHERE id = $1 AND deleted_at IS NULL`, id)
	if err != nil {
		return fmt.Errorf("workflow: delete: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "workflow not found")
	}
	return nil
}

func (r *repo) TouchSchedule(ctx context.Context, id uuid.UUID, ranAt time.Time, nextRunAt *time.Time) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE workflows SET last_run_at = $2, next_run_at = COALESCE($3, next_run_at) WHERE id = $1`,
		id, ranAt, nextRunAt)
	if err != nil {
		return fmt.Errorf("workflow: touch schedule: %w", err)
	}
	return nil
}

// ── versions ─────────────────────────────────────────────────────────────────

const versionCols = `id, workflow_id, version, definition, validation_status, validation_errors, created_at, created_by`

func insertVersion(ctx context.Context, tx pgx.Tx, v *Version) (*Version, error) {
	defJSON, err := json.Marshal(v.Definition)
	if err != nil {
		return nil, fmt.Errorf("workflow: encode definition: %w", err)
	}
	var errsJSON []byte
	if len(v.ValidationErrors) > 0 {
		if errsJSON, err = json.Marshal(v.ValidationErrors); err != nil {
			return nil, fmt.Errorf("workflow: encode validation errors: %w", err)
		}
	}
	row := tx.QueryRow(ctx, `
INSERT INTO workflow_versions (workflow_id, version, definition, validation_status, validation_errors, created_by)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING `+versionCols,
		v.WorkflowID, v.Version, db.JSONB(defJSON), v.ValidationStatus, db.JSONB(errsJSON), v.CreatedBy)
	return scanVersion(row)
}

func scanVersion(row pgx.Row) (*Version, error) {
	v := &Version{}
	var defJSON, errsJSON []byte
	if err := row.Scan(&v.ID, &v.WorkflowID, &v.Version, &defJSON,
		&v.ValidationStatus, &errsJSON, &v.CreatedAt, &v.CreatedBy); err != nil {
		return nil, err
	}
	if len(defJSON) > 0 {
		if err := json.Unmarshal(defJSON, &v.Definition); err != nil {
			return nil, fmt.Errorf("workflow: decode definition: %w", err)
		}
	}
	if len(errsJSON) > 0 && string(errsJSON) != "null" {
		if err := json.Unmarshal(errsJSON, &v.ValidationErrors); err != nil {
			return nil, fmt.Errorf("workflow: decode validation errors: %w", err)
		}
	}
	return v, nil
}

func (r *repo) MarkVersionInvalid(ctx context.Context, versionID uuid.UUID, issues []ValidationIssue) error {
	errsJSON, err := json.Marshal(issues)
	if err != nil {
		return fmt.Errorf("workflow: encode validation errors: %w", err)
	}
	_, err = r.pool.Exec(ctx,
		`UPDATE workflow_versions SET validation_status = 'invalid', validation_errors = $2 WHERE id = $1`,
		versionID, db.JSONB(errsJSON))
	if err != nil {
		return fmt.Errorf("workflow: mark version invalid: %w", err)
	}
	return nil
}

func (r *repo) GetVersion(ctx context.Context, id uuid.UUID) (*Version, error) {
	row := r.pool.QueryRow(ctx, `SELECT `+versionCols+` FROM workflow_versions WHERE id = $1`, id)
	v, err := scanVersion(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domerr.New(domerr.CodeNotFound, "workflow version not found")
	}
	if err != nil {
		return nil, fmt.Errorf("workflow: get version: %w", err)
	}
	return v, nil
}

// ── runs ─────────────────────────────────────────────────────────────────────

const runCols = `id, workflow_id, workflow_version_id, workspace_id, trigger, status,
input, snapshot, outputs, current_step_key, error,
created_by, created_at, updated_at, started_at, finished_at`

func scanRun(row pgx.Row) (*Run, error) {
	r := &Run{}
	var input, snapshot, outputs []byte
	if err := row.Scan(
		&r.ID, &r.WorkflowID, &r.WorkflowVersionID, &r.WorkspaceID, &r.Trigger, &r.Status,
		&input, &snapshot, &outputs, &r.CurrentStepKey, &r.Error,
		&r.CreatedBy, &r.CreatedAt, &r.UpdatedAt, &r.StartedAt, &r.FinishedAt,
	); err != nil {
		return nil, err
	}
	if err := unmarshalMap(input, &r.Input); err != nil {
		return nil, err
	}
	if len(snapshot) > 0 {
		if err := json.Unmarshal(snapshot, &r.Snapshot); err != nil {
			return nil, fmt.Errorf("workflow: decode snapshot: %w", err)
		}
	}
	if len(outputs) > 0 && string(outputs) != "null" {
		if err := json.Unmarshal(outputs, &r.Outputs); err != nil {
			return nil, fmt.Errorf("workflow: decode outputs: %w", err)
		}
	}
	return r, nil
}

func (r *repo) CreateRun(ctx context.Context, run *Run) (*Run, error) {
	input, _ := json.Marshal(orEmptyMap(run.Input))
	snapshot, err := json.Marshal(run.Snapshot)
	if err != nil {
		return nil, fmt.Errorf("workflow: encode snapshot: %w", err)
	}
	row := r.pool.QueryRow(ctx, `
INSERT INTO workflow_runs (workflow_id, workflow_version_id, workspace_id, trigger, status, input, snapshot, created_by, started_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, now())
RETURNING `+runCols,
		run.WorkflowID, run.WorkflowVersionID, run.WorkspaceID, run.Trigger, statusOr(run.Status, RunQueued),
		db.JSONB(input), db.JSONB(snapshot), run.CreatedBy)
	out, err := scanRun(row)
	if err != nil {
		return nil, fmt.Errorf("workflow: create run: %w", err)
	}
	return out, nil
}

func (r *repo) GetRun(ctx context.Context, id uuid.UUID) (*Run, error) {
	row := r.pool.QueryRow(ctx, `SELECT `+runCols+` FROM workflow_runs WHERE id = $1`, id)
	run, err := scanRun(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domerr.New(domerr.CodeNotFound, "workflow run not found")
	}
	if err != nil {
		return nil, fmt.Errorf("workflow: get run: %w", err)
	}
	steps, err := r.ListStepRuns(ctx, id)
	if err != nil {
		return nil, err
	}
	run.Steps = steps
	return run, nil
}

func (r *repo) UpdateRun(ctx context.Context, run *Run) (*Run, error) {
	var outputs []byte
	if run.Outputs != nil {
		outputs, _ = json.Marshal(run.Outputs)
	}
	row := r.pool.QueryRow(ctx, `
UPDATE workflow_runs SET
    status = $2, outputs = $3, current_step_key = $4, error = $5,
    finished_at = CASE WHEN $2 IN ('succeeded','failed','expired','cancelled')
                       THEN COALESCE(finished_at, now()) ELSE finished_at END
WHERE id = $1
RETURNING `+runCols,
		run.ID, run.Status, db.JSONB(outputs), run.CurrentStepKey, run.Error)
	out, err := scanRun(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domerr.New(domerr.CodeNotFound, "workflow run not found")
	}
	if err != nil {
		return nil, fmt.Errorf("workflow: update run: %w", err)
	}
	return out, nil
}

func (r *repo) ListRuns(ctx context.Context, p RunListParams) ([]*Run, int, error) {
	p.Normalize()
	where := "workflow_id = $1"
	args := []any{p.WorkflowID}
	if p.Status != "" {
		where += " AND status = $2"
		args = append(args, p.Status)
	}
	listArgs := append(append([]any{}, args...), p.PageSize, p.Offset())
	rows, err := r.pool.Query(ctx, fmt.Sprintf(`
SELECT %s FROM workflow_runs WHERE %s ORDER BY created_at DESC LIMIT $%d OFFSET $%d`,
		runCols, where, len(args)+1, len(args)+2), listArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("workflow: list runs: %w", err)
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
		fmt.Sprintf(`SELECT count(*) FROM workflow_runs WHERE %s`, where), args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("workflow: count runs: %w", err)
	}
	return out, total, nil
}

// ── step runs ────────────────────────────────────────────────────────────────

const stepCols = `id, run_id, step_key, step_type, status, input, output, attempt,
idempotency_key, error, expires_at, approved_by, created_at, updated_at, started_at, finished_at`

func scanStepRun(row pgx.Row) (*StepRun, error) {
	sr := &StepRun{}
	var input, output []byte
	if err := row.Scan(
		&sr.ID, &sr.RunID, &sr.StepKey, &sr.StepType, &sr.Status, &input, &output, &sr.Attempt,
		&sr.IdempotencyKey, &sr.Error, &sr.ExpiresAt, &sr.ApprovedBy,
		&sr.CreatedAt, &sr.UpdatedAt, &sr.StartedAt, &sr.FinishedAt,
	); err != nil {
		return nil, err
	}
	if err := unmarshalMap(input, &sr.Input); err != nil {
		return nil, err
	}
	if err := unmarshalMap(output, &sr.Output); err != nil {
		return nil, err
	}
	return sr, nil
}

// UpsertStepRun inserts a step run or, on a retry of the same step, updates it in
// place and bumps the attempt — the UNIQUE (run_id, step_key) makes one row the
// canonical record of that step.
func (r *repo) UpsertStepRun(ctx context.Context, sr *StepRun) (*StepRun, error) {
	var input, output []byte
	if sr.Input != nil {
		input, _ = json.Marshal(sr.Input)
	}
	if sr.Output != nil {
		output, _ = json.Marshal(sr.Output)
	}
	row := r.pool.QueryRow(ctx, `
INSERT INTO workflow_step_runs (run_id, step_key, step_type, status, input, output, attempt,
    idempotency_key, error, expires_at, approved_by, started_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, now())
ON CONFLICT (run_id, step_key) DO UPDATE SET
    status = EXCLUDED.status,
    input = EXCLUDED.input,
    output = EXCLUDED.output,
    attempt = EXCLUDED.attempt,
    error = EXCLUDED.error,
    expires_at = EXCLUDED.expires_at,
    approved_by = COALESCE(EXCLUDED.approved_by, workflow_step_runs.approved_by),
    finished_at = CASE WHEN EXCLUDED.status IN ('succeeded','failed','expired','skipped','cancelled')
                       THEN COALESCE(workflow_step_runs.finished_at, now()) ELSE NULL END
RETURNING `+stepCols,
		sr.RunID, sr.StepKey, sr.StepType, sr.Status, input, output, sr.Attempt,
		sr.IdempotencyKey, sr.Error, sr.ExpiresAt, sr.ApprovedBy)
	out, err := scanStepRun(row)
	if err != nil {
		return nil, fmt.Errorf("workflow: upsert step run: %w", err)
	}
	return out, nil
}

func (r *repo) GetStepRun(ctx context.Context, id uuid.UUID) (*StepRun, error) {
	row := r.pool.QueryRow(ctx, `SELECT `+stepCols+` FROM workflow_step_runs WHERE id = $1`, id)
	sr, err := scanStepRun(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domerr.New(domerr.CodeNotFound, "workflow step run not found")
	}
	if err != nil {
		return nil, fmt.Errorf("workflow: get step run: %w", err)
	}
	return sr, nil
}

func (r *repo) ListStepRuns(ctx context.Context, runID uuid.UUID) ([]*StepRun, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+stepCols+` FROM workflow_step_runs WHERE run_id = $1 ORDER BY created_at`, runID)
	if err != nil {
		return nil, fmt.Errorf("workflow: list step runs: %w", err)
	}
	defer rows.Close()
	out := []*StepRun{}
	for rows.Next() {
		sr, err := scanStepRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sr)
	}
	return out, rows.Err()
}

// ListExpiredApprovals returns approval step runs whose park TTL has passed.
func (r *repo) ListExpiredApprovals(ctx context.Context, now time.Time) ([]*StepRun, error) {
	rows, err := r.pool.Query(ctx, `
SELECT `+stepCols+` FROM workflow_step_runs
WHERE status = 'awaiting_approval' AND expires_at IS NOT NULL AND expires_at <= $1`, now)
	if err != nil {
		return nil, fmt.Errorf("workflow: list expired approvals: %w", err)
	}
	defer rows.Close()
	out := []*StepRun{}
	for rows.Next() {
		sr, err := scanStepRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sr)
	}
	return out, rows.Err()
}

// ── helpers ──────────────────────────────────────────────────────────────────

func nullSeconds(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

func statusOr(s, def RunStatus) RunStatus {
	if s == "" {
		return def
	}
	return s
}

func orEmptyMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

func unmarshalMap(b []byte, dst *map[string]any) error {
	if len(b) == 0 || string(b) == "null" {
		return nil
	}
	if err := json.Unmarshal(b, dst); err != nil {
		return fmt.Errorf("workflow: decode json map: %w", err)
	}
	return nil
}

// wrapUnique maps a workspace+name unique-violation to a conflict domain error.
func wrapUnique(err error) error {
	if err == nil {
		return nil
	}
	if isUniqueViolation(err) {
		return domerr.New(domerr.CodeConflict, "a workflow with this name already exists in the workspace")
	}
	return fmt.Errorf("workflow: %w", err)
}
