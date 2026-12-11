package ai_capability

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

// Repository is the persistence boundary for AI capabilities.
type Repository interface {
	Create(ctx context.Context, in CreateInput) (*Capability, error)
	GetByID(ctx context.Context, id uuid.UUID) (*Capability, error)
	ListBySolution(ctx context.Context, p ListParams) ([]*Capability, int, error)
	// CountBySolution counts live capabilities in one solution (P-190 quota).
	CountBySolution(ctx context.Context, solutionID uuid.UUID) (int, error)
	ListGenerativeByWorkspace(ctx context.Context, workspaceID uuid.UUID, page, pageSize int) ([]*Capability, int, error)
	Update(ctx context.Context, id uuid.UUID, in UpdateInput) (*Capability, error)
	// UpdateStatus advances the capability lifecycle status (P-198 transitions).
	UpdateStatus(ctx context.Context, id uuid.UUID, status Status) (*Capability, error)
	Delete(ctx context.Context, id uuid.UUID) error
	// WorkspaceOf resolves the workspace a capability belongs to (via its
	// solution). Capabilities carry no workspace_id of their own.
	WorkspaceOf(ctx context.Context, capabilityID uuid.UUID) (uuid.UUID, error)
}

type repo struct {
	pool *db.Pool
}

// NewRepository builds a pgx-backed Repository on the shared pool.
func NewRepository(pool *db.Pool) Repository {
	return &repo{pool: pool}
}

const capCols = "id, solution_id, name, description, type, input_schema, output_schema, acceptance_criteria, status, version, created_at, updated_at, updated_by, deleted_at"

func scanCapability(row pgx.Row) (*Capability, error) {
	c := &Capability{}
	var in, out, crit []byte
	if err := row.Scan(
		&c.ID, &c.SolutionID, &c.Name, &c.Description, &c.Type,
		&in, &out, &crit, &c.Status, &c.Version,
		&c.CreatedAt, &c.UpdatedAt, &c.UpdatedBy, &c.DeletedAt,
	); err != nil {
		return nil, err
	}
	if len(in) > 0 && string(in) != "null" {
		if err := json.Unmarshal(in, &c.InputSchema); err != nil {
			return nil, fmt.Errorf("ai_capability: decode input_schema: %w", err)
		}
	}
	if len(out) > 0 && string(out) != "null" {
		if err := json.Unmarshal(out, &c.OutputSchema); err != nil {
			return nil, fmt.Errorf("ai_capability: decode output_schema: %w", err)
		}
	}
	if len(crit) > 0 && string(crit) != "null" {
		if err := json.Unmarshal(crit, &c.AcceptanceCriteria); err != nil {
			return nil, fmt.Errorf("ai_capability: decode acceptance_criteria: %w", err)
		}
	}
	if c.InputSchema == nil {
		c.InputSchema = map[string]any{}
	}
	if c.OutputSchema == nil {
		c.OutputSchema = map[string]any{}
	}
	return c, nil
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

func marshalSchema(m map[string]any) ([]byte, error) {
	if m == nil {
		return []byte("{}"), nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	if len(b) == 0 {
		return []byte("{}"), nil
	}
	return b, nil
}

func (r *repo) Create(ctx context.Context, in CreateInput) (*Capability, error) {
	inb, err := marshalSchema(in.InputSchema)
	if err != nil {
		return nil, fmt.Errorf("ai_capability: marshal input_schema: %w", err)
	}
	outb, err := marshalSchema(in.OutputSchema)
	if err != nil {
		return nil, fmt.Errorf("ai_capability: marshal output_schema: %w", err)
	}
	row := r.pool.QueryRow(ctx, `
INSERT INTO ai_capabilities (solution_id, name, description, type, input_schema, output_schema)
VALUES ($1, $2, $3, $4, $5::jsonb, $6::jsonb)
RETURNING `+capCols,
		in.SolutionID, in.Name, in.Description, in.Type, string(inb), string(outb))
	c, err := scanCapability(row)
	if err != nil {
		return nil, mapDBError(err, "capability name already exists in this solution", "solution not found")
	}
	return c, nil
}

func (r *repo) GetByID(ctx context.Context, id uuid.UUID) (*Capability, error) {
	row := r.pool.QueryRow(ctx, `
SELECT `+capCols+`
FROM ai_capabilities
WHERE id = $1 AND deleted_at IS NULL`, id)
	c, err := scanCapability(row)
	if err != nil {
		return nil, mapDBError(err, "", "capability not found")
	}
	return c, nil
}

// capColsC is capCols qualified with the ai_capabilities alias `c`, for the
// workspace JOIN where bare `id`/`name`/etc. would be ambiguous against
// ai_solutions.
const capColsC = "c.id, c.solution_id, c.name, c.description, c.type, c.input_schema, c.output_schema, c.acceptance_criteria, c.status, c.version, c.created_at, c.updated_at, c.updated_by, c.deleted_at"

// generativeTypesSQL is the SQL IN-list of generative capability types (P-141),
// used by the AI Studio workspace-wide list (P-147).
const generativeTypesSQL = `('text_generation', 'summarization', 'extraction', 'embedding')`

// ListGenerativeByWorkspace returns generative capabilities across every solution
// in a workspace (AI Studio flat view, P-147). Capabilities have no workspace_id
// of their own — the workspace is reached via the solution — so this JOINs
// ai_solutions.
func (r *repo) ListGenerativeByWorkspace(ctx context.Context, workspaceID uuid.UUID, page, pageSize int) ([]*Capability, int, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	offset := (page - 1) * pageSize
	rows, err := r.pool.Query(ctx, `
SELECT `+capColsC+`
FROM ai_capabilities c
JOIN ai_solutions s ON s.id = c.solution_id
WHERE c.deleted_at IS NULL AND s.deleted_at IS NULL
  AND s.workspace_id = $1
  AND c.type IN `+generativeTypesSQL+`
ORDER BY c.created_at DESC
LIMIT $2 OFFSET $3`, workspaceID, pageSize, offset)
	if err != nil {
		return nil, 0, mapDBError(err, "", "workspace not found")
	}
	defer rows.Close()

	var out []*Capability
	for rows.Next() {
		c, err := scanCapability(rows)
		if err != nil {
			return nil, 0, mapDBError(err, "", "workspace not found")
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapDBError(err, "", "workspace not found")
	}

	var total int
	if err := r.pool.QueryRow(ctx, `
SELECT count(*)
FROM ai_capabilities c
JOIN ai_solutions s ON s.id = c.solution_id
WHERE c.deleted_at IS NULL AND s.deleted_at IS NULL
  AND s.workspace_id = $1
  AND c.type IN `+generativeTypesSQL, workspaceID).Scan(&total); err != nil {
		return nil, 0, mapDBError(err, "", "workspace not found")
	}
	return out, total, nil
}

func (r *repo) WorkspaceOf(ctx context.Context, capabilityID uuid.UUID) (uuid.UUID, error) {
	var ws uuid.UUID
	err := r.pool.QueryRow(ctx, `
SELECT s.workspace_id
FROM ai_capabilities c
JOIN ai_solutions s ON s.id = c.solution_id
WHERE c.id = $1 AND c.deleted_at IS NULL AND s.deleted_at IS NULL`, capabilityID).Scan(&ws)
	if err != nil {
		return uuid.UUID{}, mapDBError(err, "", "capability not found")
	}
	return ws, nil
}

// CountBySolution counts live capabilities in one solution, for the
// subscription entitlement check (P-190, max_capabilities_per_solution).
func (r *repo) CountBySolution(ctx context.Context, solutionID uuid.UUID) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx,
		`SELECT count(*) FROM ai_capabilities WHERE deleted_at IS NULL AND solution_id = $1`,
		solutionID).Scan(&n)
	return n, err
}

func (r *repo) ListBySolution(ctx context.Context, p ListParams) ([]*Capability, int, error) {
	p.Normalize()
	rows, err := r.pool.Query(ctx, `
SELECT `+capCols+`
FROM ai_capabilities
WHERE deleted_at IS NULL AND solution_id = $1
ORDER BY created_at ASC
LIMIT $2 OFFSET $3`, p.SolutionID, p.PageSize, p.Offset())
	if err != nil {
		return nil, 0, mapDBError(err, "", "solution not found")
	}
	defer rows.Close()

	var out []*Capability
	for rows.Next() {
		c, err := scanCapability(rows)
		if err != nil {
			return nil, 0, mapDBError(err, "", "solution not found")
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapDBError(err, "", "solution not found")
	}

	var total int
	if err := r.pool.QueryRow(ctx,
		`SELECT count(*) FROM ai_capabilities WHERE deleted_at IS NULL AND solution_id = $1`,
		p.SolutionID).Scan(&total); err != nil {
		return nil, 0, mapDBError(err, "", "solution not found")
	}
	return out, total, nil
}

func (r *repo) Update(ctx context.Context, id uuid.UUID, in UpdateInput) (*Capability, error) {
	sets := []string{}
	args := []any{}
	n := 1
	if in.Name != nil {
		sets = append(sets, fmt.Sprintf("name = $%d", n))
		args = append(args, *in.Name)
		n++
	}
	if in.Description != nil {
		sets = append(sets, fmt.Sprintf("description = $%d", n))
		args = append(args, *in.Description)
		n++
	}
	if in.InputSchema != nil {
		b, err := marshalSchema(*in.InputSchema)
		if err != nil {
			return nil, fmt.Errorf("ai_capability: marshal input_schema: %w", err)
		}
		sets = append(sets, fmt.Sprintf("input_schema = $%d::jsonb", n))
		args = append(args, string(b))
		n++
	}
	if in.OutputSchema != nil {
		b, err := marshalSchema(*in.OutputSchema)
		if err != nil {
			return nil, fmt.Errorf("ai_capability: marshal output_schema: %w", err)
		}
		sets = append(sets, fmt.Sprintf("output_schema = $%d::jsonb", n))
		args = append(args, string(b))
		n++
	}
	if in.AcceptanceCriteria != nil {
		b, err := json.Marshal(*in.AcceptanceCriteria)
		if err != nil {
			return nil, fmt.Errorf("ai_capability: marshal acceptance_criteria: %w", err)
		}
		sets = append(sets, fmt.Sprintf("acceptance_criteria = $%d::jsonb", n))
		args = append(args, string(b))
		n++
	}
	if len(sets) == 0 {
		return r.GetByID(ctx, id)
	}
	args = append(args, id)
	idIdx := n
	q := fmt.Sprintf(`
UPDATE ai_capabilities
SET %s
WHERE id = $%d AND deleted_at IS NULL
RETURNING `+capCols, joinStrings(sets, ", "), idIdx)
	row := r.pool.QueryRow(ctx, q, args...)
	c, err := scanCapability(row)
	if err != nil {
		return nil, mapDBError(err, "capability name already exists in this solution", "capability not found")
	}
	return c, nil
}

func (r *repo) UpdateStatus(ctx context.Context, id uuid.UUID, status Status) (*Capability, error) {
	row := r.pool.QueryRow(ctx, `
UPDATE ai_capabilities
SET status = $1, updated_at = now()
WHERE id = $2 AND deleted_at IS NULL
RETURNING `+capCols, status, id)
	c, err := scanCapability(row)
	if err != nil {
		return nil, mapDBError(err, "", "capability not found")
	}
	return c, nil
}

func (r *repo) Delete(ctx context.Context, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE ai_capabilities SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL`, id)
	if err != nil {
		return mapDBError(err, "", "capability not found")
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "capability not found")
	}
	return nil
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
