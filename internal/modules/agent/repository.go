package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/aiforge/aiforge/internal/modules/agenttool"
	"github.com/aiforge/aiforge/internal/pkg/db"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Repository is the persistence boundary for configs, runs, and the trace.
type Repository interface {
	GetConfig(ctx context.Context, capabilityID uuid.UUID) (*Config, error)
	UpsertConfig(ctx context.Context, in UpsertConfigInput) (*Config, error)
	SetActive(ctx context.Context, capabilityID uuid.UUID, active bool) (*Config, error)

	CreateRun(ctx context.Context, run *Run) (*Run, error)
	GetRun(ctx context.Context, id uuid.UUID) (*Run, error)
	UpdateRun(ctx context.Context, run *Run) (*Run, error)
	ListRuns(ctx context.Context, p RunListParams) ([]*Run, int, error)
	// CostSince sums the cost of a capability's runs created at/after since —
	// the per-day cost guardrail reads this.
	CostSince(ctx context.Context, capabilityID uuid.UUID, since time.Time) (float64, error)

	AppendStep(ctx context.Context, step *Step) (*Step, error)
	UpdateStep(ctx context.Context, step *Step) (*Step, error)
	GetStep(ctx context.Context, id uuid.UUID) (*Step, error)
	ListExpiredApprovals(ctx context.Context, now time.Time) ([]*Step, error)
	ListPendingApprovals(ctx context.Context, workspaceID uuid.UUID) ([]*PendingApproval, error)

	// HealthStats aggregates terminal runs since a time for the monitoring
	// summary (P-162).
	HealthStats(ctx context.Context, capabilityID uuid.UUID, since time.Time) (HealthStats, error)
}

// HealthStats are the raw aggregates behind a Health summary.
type HealthStats struct {
	Runs         int
	Succeeded    int
	Violations   int
	ApprovedRuns int
	TotalCostUSD float64
	TotalTurns   int
}

type repo struct {
	pool *db.Pool
}

// NewRepository builds a pgx-backed Repository on the shared pool.
func NewRepository(pool *db.Pool) Repository { return &repo{pool: pool} }

func mapDBError(err error, notFoundMsg string) error {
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
			return domerr.New(domerr.CodeConflict, "conflicting row")
		case "23503", "23514":
			return domerr.New(domerr.CodeInvalidInput, notFoundMsg)
		}
	}
	return err
}

// ── config ───────────────────────────────────────────────────────────────────

const configCols = `capability_id, system_prompt, max_steps, max_wall_time_seconds,
max_cost_usd_per_run, max_cost_usd_per_day, max_tool_cost_per_run,
allow_reversible_write, approval_ttl_seconds, memory_enabled, max_tools_per_turn, active,
created_at, updated_at, updated_by`

func scanConfig(row pgx.Row) (*Config, error) {
	c := &Config{}
	if err := row.Scan(
		&c.CapabilityID, &c.SystemPrompt, &c.MaxSteps, &c.MaxWallTimeSeconds,
		&c.MaxCostUSDPerRun, &c.MaxCostUSDPerDay, &c.MaxToolCostPerRun,
		&c.AllowReversibleWrite, &c.ApprovalTTLSeconds, &c.MemoryEnabled, &c.MaxToolsPerTurn, &c.Active,
		&c.CreatedAt, &c.UpdatedAt, &c.UpdatedBy,
	); err != nil {
		return nil, err
	}
	return c, nil
}

func (r *repo) GetConfig(ctx context.Context, capabilityID uuid.UUID) (*Config, error) {
	row := r.pool.QueryRow(ctx,
		`SELECT `+configCols+` FROM agent_configs WHERE capability_id = $1`, capabilityID)
	c, err := scanConfig(row)
	if err != nil {
		return nil, mapDBError(err, "agent config not found")
	}
	return c, nil
}

func (r *repo) UpsertConfig(ctx context.Context, in UpsertConfigInput) (*Config, error) {
	row := r.pool.QueryRow(ctx, `
INSERT INTO agent_configs (capability_id, system_prompt, max_steps, max_wall_time_seconds,
                           max_cost_usd_per_run, max_cost_usd_per_day, max_tool_cost_per_run,
                           allow_reversible_write, approval_ttl_seconds, memory_enabled,
                           max_tools_per_turn, updated_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
ON CONFLICT (capability_id) DO UPDATE SET
  system_prompt = EXCLUDED.system_prompt,
  max_steps = EXCLUDED.max_steps,
  max_wall_time_seconds = EXCLUDED.max_wall_time_seconds,
  max_cost_usd_per_run = EXCLUDED.max_cost_usd_per_run,
  max_cost_usd_per_day = EXCLUDED.max_cost_usd_per_day,
  max_tool_cost_per_run = EXCLUDED.max_tool_cost_per_run,
  allow_reversible_write = EXCLUDED.allow_reversible_write,
  approval_ttl_seconds = EXCLUDED.approval_ttl_seconds,
  memory_enabled = EXCLUDED.memory_enabled,
  max_tools_per_turn = EXCLUDED.max_tools_per_turn,
  updated_by = EXCLUDED.updated_by
RETURNING `+configCols,
		in.CapabilityID, in.SystemPrompt, in.MaxSteps, in.MaxWallTimeSeconds,
		in.MaxCostUSDPerRun, in.MaxCostUSDPerDay, in.MaxToolCostPerRun,
		in.AllowReversibleWrite, in.ApprovalTTLSeconds, in.MemoryEnabled,
		in.MaxToolsPerTurn, in.UpdatedBy)
	c, err := scanConfig(row)
	if err != nil {
		return nil, mapDBError(err, "capability not found")
	}
	return c, nil
}

func (r *repo) SetActive(ctx context.Context, capabilityID uuid.UUID, active bool) (*Config, error) {
	row := r.pool.QueryRow(ctx, `
UPDATE agent_configs SET active = $2 WHERE capability_id = $1
RETURNING `+configCols, capabilityID, active)
	c, err := scanConfig(row)
	if err != nil {
		return nil, mapDBError(err, "agent config not found")
	}
	return c, nil
}

// ── runs ─────────────────────────────────────────────────────────────────────

const runCols = `id, org_id, workspace_id, capability_id, status, goal, result,
principal, session_id, app_context, model_identifier, eval_mode, turns, input_tokens, output_tokens, cost_usd,
tool_cost_weight, violations, error, created_by, created_at, updated_at,
started_at, finished_at`

func scanRun(row pgx.Row) (*Run, error) {
	run := &Run{}
	var goal, result, principal, appContext []byte
	if err := row.Scan(
		&run.ID, &run.OrgID, &run.WorkspaceID, &run.CapabilityID, &run.Status, &goal, &result,
		&principal, &run.SessionID, &appContext, &run.ModelIdentifier, &run.EvalMode, &run.Turns, &run.InputTokens, &run.OutputTokens,
		&run.CostUSD, &run.ToolCostWeight, &run.Violations, &run.Error,
		&run.CreatedBy, &run.CreatedAt, &run.UpdatedAt, &run.StartedAt, &run.FinishedAt,
	); err != nil {
		return nil, err
	}
	if err := decodeJSON(goal, &run.Goal); err != nil {
		return nil, err
	}
	if err := decodeJSON(principal, &run.Principal); err != nil {
		return nil, err
	}
	if err := decodeJSON(result, &run.Result); err != nil {
		return nil, err
	}
	if len(appContext) > 0 && string(appContext) != "null" {
		var c agenttool.AppContext
		if err := json.Unmarshal(appContext, &c); err != nil {
			return nil, fmt.Errorf("agent: decode app_context: %w", err)
		}
		run.AppContext = &c
	}
	return run, nil
}

func decodeJSON(raw []byte, dst *map[string]any) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("agent: decode jsonb: %w", err)
	}
	return nil
}

func (r *repo) CreateRun(ctx context.Context, run *Run) (*Run, error) {
	goal, err := json.Marshal(orEmpty(run.Goal))
	if err != nil {
		return nil, fmt.Errorf("agent: encode goal: %w", err)
	}
	// A run without a principal stores SQL NULL, keeping "no caller identity"
	// distinct from "an empty one".
	var principalArg any
	if run.Principal != nil {
		b, err := json.Marshal(run.Principal)
		if err != nil {
			return nil, fmt.Errorf("agent: encode principal: %w", err)
		}
		principalArg = string(b)
	}
	// Like the principal, an absent app context stores SQL NULL: "the user was
	// not on a grounded screen" is a different fact from "an empty context".
	var appContextArg any
	if run.AppContext != nil {
		b, err := json.Marshal(run.AppContext)
		if err != nil {
			return nil, fmt.Errorf("agent: encode app_context: %w", err)
		}
		appContextArg = string(b)
	}
	row := r.pool.QueryRow(ctx, `
INSERT INTO agent_runs (org_id, workspace_id, capability_id, status, goal, principal,
                        session_id, app_context, model_identifier, eval_mode, created_by)
VALUES ($1, $2, $3, $4, $5::jsonb, $6::jsonb, $7, $8::jsonb, $9, $10, $11)
RETURNING `+runCols,
		run.OrgID, run.WorkspaceID, run.CapabilityID, run.Status, string(goal), principalArg,
		run.SessionID, appContextArg, run.ModelIdentifier, run.EvalMode, run.CreatedBy)
	out, err := scanRun(row)
	if err != nil {
		return nil, mapDBError(err, "capability not found")
	}
	return out, nil
}

func (r *repo) GetRun(ctx context.Context, id uuid.UUID) (*Run, error) {
	row := r.pool.QueryRow(ctx, `SELECT `+runCols+` FROM agent_runs WHERE id = $1`, id)
	run, err := scanRun(row)
	if err != nil {
		return nil, mapDBError(err, "agent run not found")
	}
	steps, err := r.listSteps(ctx, id)
	if err != nil {
		return nil, err
	}
	run.Steps = steps
	return run, nil
}

func (r *repo) UpdateRun(ctx context.Context, run *Run) (*Run, error) {
	result, err := json.Marshal(run.Result)
	if err != nil {
		return nil, fmt.Errorf("agent: encode result: %w", err)
	}
	row := r.pool.QueryRow(ctx, `
UPDATE agent_runs SET
  status = $2, result = $3::jsonb, model_identifier = $4, turns = $5,
  input_tokens = $6, output_tokens = $7, cost_usd = $8, tool_cost_weight = $9,
  violations = $10, error = $11, started_at = $12, finished_at = $13
WHERE id = $1
RETURNING `+runCols,
		run.ID, run.Status, string(result), run.ModelIdentifier, run.Turns,
		run.InputTokens, run.OutputTokens, run.CostUSD, run.ToolCostWeight,
		run.Violations, run.Error, run.StartedAt, run.FinishedAt)
	out, err := scanRun(row)
	if err != nil {
		return nil, mapDBError(err, "agent run not found")
	}
	out.Steps = run.Steps
	return out, nil
}

func (r *repo) ListRuns(ctx context.Context, p RunListParams) ([]*Run, int, error) {
	p.Normalize()
	where := `capability_id = $1`
	args := []any{p.CapabilityID}
	if p.Status != "" {
		where += ` AND status = $2`
		args = append(args, p.Status)
	}
	query := `SELECT ` + runCols + ` FROM agent_runs WHERE ` + where +
		fmt.Sprintf(` ORDER BY created_at DESC LIMIT %d OFFSET %d`, p.PageSize, p.Offset())
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []*Run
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
		`SELECT count(*) FROM agent_runs WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

func (r *repo) CostSince(ctx context.Context, capabilityID uuid.UUID, since time.Time) (float64, error) {
	var total float64
	err := r.pool.QueryRow(ctx, `
SELECT COALESCE(sum(cost_usd), 0) FROM agent_runs
WHERE capability_id = $1 AND created_at >= $2`, capabilityID, since).Scan(&total)
	return total, err
}

// ── steps ────────────────────────────────────────────────────────────────────

const stepCols = `id, run_id, seq, kind, status, tool_id, tool_name, input, output,
input_tokens, output_tokens, cost_weight, cost_usd, violation, error,
expires_at, approved_by, created_at, updated_at`

func scanStep(row pgx.Row) (*Step, error) {
	s := &Step{}
	var input, output []byte
	if err := row.Scan(
		&s.ID, &s.RunID, &s.Seq, &s.Kind, &s.Status, &s.ToolID, &s.ToolName, &input, &output,
		&s.InputTokens, &s.OutputTokens, &s.CostWeight, &s.CostUSD, &s.Violation, &s.Error,
		&s.ExpiresAt, &s.ApprovedBy, &s.CreatedAt, &s.UpdatedAt,
	); err != nil {
		return nil, err
	}
	if err := decodeJSON(input, &s.Input); err != nil {
		return nil, err
	}
	if err := decodeJSON(output, &s.Output); err != nil {
		return nil, err
	}
	return s, nil
}

func (r *repo) AppendStep(ctx context.Context, step *Step) (*Step, error) {
	input, err := json.Marshal(step.Input)
	if err != nil {
		return nil, fmt.Errorf("agent: encode step input: %w", err)
	}
	output, err := json.Marshal(step.Output)
	if err != nil {
		return nil, fmt.Errorf("agent: encode step output: %w", err)
	}
	row := r.pool.QueryRow(ctx, `
INSERT INTO agent_steps (run_id, seq, kind, status, tool_id, tool_name, input, output,
                         input_tokens, output_tokens, cost_weight, cost_usd, violation,
                         error, expires_at, approved_by)
VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8::jsonb, $9, $10, $11, $12, $13, $14, $15, $16)
RETURNING `+stepCols,
		step.RunID, step.Seq, step.Kind, step.Status, step.ToolID, step.ToolName, string(input), string(output),
		step.InputTokens, step.OutputTokens, step.CostWeight, step.CostUSD, step.Violation,
		step.Error, step.ExpiresAt, step.ApprovedBy)
	out, err := scanStep(row)
	if err != nil {
		return nil, mapDBError(err, "agent run not found")
	}
	return out, nil
}

func (r *repo) UpdateStep(ctx context.Context, step *Step) (*Step, error) {
	output, err := json.Marshal(step.Output)
	if err != nil {
		return nil, fmt.Errorf("agent: encode step output: %w", err)
	}
	row := r.pool.QueryRow(ctx, `
UPDATE agent_steps SET
  status = $2, output = $3::jsonb, error = $4, approved_by = $5, expires_at = $6
WHERE id = $1
RETURNING `+stepCols,
		step.ID, step.Status, string(output), step.Error, step.ApprovedBy, step.ExpiresAt)
	out, err := scanStep(row)
	if err != nil {
		return nil, mapDBError(err, "agent step not found")
	}
	return out, nil
}

func (r *repo) GetStep(ctx context.Context, id uuid.UUID) (*Step, error) {
	row := r.pool.QueryRow(ctx, `SELECT `+stepCols+` FROM agent_steps WHERE id = $1`, id)
	s, err := scanStep(row)
	if err != nil {
		return nil, mapDBError(err, "agent step not found")
	}
	return s, nil
}

func (r *repo) listSteps(ctx context.Context, runID uuid.UUID) ([]*Step, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT `+stepCols+` FROM agent_steps WHERE run_id = $1 ORDER BY seq`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Step
	for rows.Next() {
		s, err := scanStep(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *repo) ListExpiredApprovals(ctx context.Context, now time.Time) ([]*Step, error) {
	rows, err := r.pool.Query(ctx, `
SELECT `+stepCols+` FROM agent_steps
WHERE status = 'awaiting_approval' AND expires_at IS NOT NULL AND expires_at <= $1`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Step
	for rows.Next() {
		s, err := scanStep(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *repo) ListPendingApprovals(ctx context.Context, workspaceID uuid.UUID) ([]*PendingApproval, error) {
	rows, err := r.pool.Query(ctx, `
SELECT `+prefixedStepCols("s")+`, r.capability_id, r.workspace_id, r.goal
FROM agent_steps s
JOIN agent_runs r ON r.id = s.run_id
WHERE s.status = 'awaiting_approval' AND r.workspace_id = $1
ORDER BY s.created_at`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*PendingApproval
	for rows.Next() {
		s := &Step{}
		p := &PendingApproval{}
		var input, output, goal []byte
		if err := rows.Scan(
			&s.ID, &s.RunID, &s.Seq, &s.Kind, &s.Status, &s.ToolID, &s.ToolName, &input, &output,
			&s.InputTokens, &s.OutputTokens, &s.CostWeight, &s.CostUSD, &s.Violation, &s.Error,
			&s.ExpiresAt, &s.ApprovedBy, &s.CreatedAt, &s.UpdatedAt,
			&p.CapabilityID, &p.WorkspaceID, &goal,
		); err != nil {
			return nil, err
		}
		if err := decodeJSON(input, &s.Input); err != nil {
			return nil, err
		}
		if err := decodeJSON(output, &s.Output); err != nil {
			return nil, err
		}
		if err := decodeJSON(goal, &p.Goal); err != nil {
			return nil, err
		}
		p.Step, p.RunID = s, s.RunID
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *repo) HealthStats(ctx context.Context, capabilityID uuid.UUID, since time.Time) (HealthStats, error) {
	var st HealthStats
	err := r.pool.QueryRow(ctx, `
SELECT count(*),
       count(*) FILTER (WHERE status = 'succeeded'),
       COALESCE(sum(violations), 0),
       count(*) FILTER (WHERE EXISTS (
           SELECT 1 FROM agent_steps s
           WHERE s.run_id = agent_runs.id AND s.status = 'approved')),
       COALESCE(sum(cost_usd), 0),
       COALESCE(sum(turns), 0)
FROM agent_runs
WHERE capability_id = $1 AND created_at >= $2 AND eval_mode = false
  AND status IN ('succeeded', 'failed', 'expired', 'cancelled')`,
		capabilityID, since).Scan(
		&st.Runs, &st.Succeeded, &st.Violations, &st.ApprovedRuns, &st.TotalCostUSD, &st.TotalTurns)
	return st, err
}

func prefixedStepCols(alias string) string {
	return alias + `.id, ` + alias + `.run_id, ` + alias + `.seq, ` + alias + `.kind, ` + alias + `.status, ` +
		alias + `.tool_id, ` + alias + `.tool_name, ` + alias + `.input, ` + alias + `.output, ` +
		alias + `.input_tokens, ` + alias + `.output_tokens, ` + alias + `.cost_weight, ` + alias + `.cost_usd, ` +
		alias + `.violation, ` + alias + `.error, ` + alias + `.expires_at, ` + alias + `.approved_by, ` +
		alias + `.created_at, ` + alias + `.updated_at`
}

func orEmpty(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}
