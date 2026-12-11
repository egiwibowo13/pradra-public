package agenttool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/aiforge/aiforge/internal/pkg/db"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Repository is the persistence boundary for the tool registry + allowlist.
type Repository interface {
	Create(ctx context.Context, in UpsertInput) (*Tool, error)
	Get(ctx context.Context, id uuid.UUID) (*Tool, error)
	GetByName(ctx context.Context, orgID uuid.UUID, name string) (*Tool, error)
	List(ctx context.Context, p ListParams) ([]*Tool, int, error)
	Update(ctx context.Context, id uuid.UUID, in UpsertInput) (*Tool, error)
	Delete(ctx context.Context, id uuid.UUID) error

	Grant(ctx context.Context, capabilityID, toolID uuid.UUID, by *uuid.UUID) (*Grant, error)
	Revoke(ctx context.Context, capabilityID, toolID uuid.UUID) error
	ListGrants(ctx context.Context, capabilityID uuid.UUID) ([]*Grant, error)
	// GetGranted resolves a tool by name IF it is granted to the capability and
	// not deleted. Not-found covers unknown and ungranted alike, so an agent
	// cannot probe the registry for tools outside its allowlist.
	GetGranted(ctx context.Context, capabilityID uuid.UUID, name string) (*Tool, error)

	// ListByPool returns every live tool bound to one worker pool — the set the
	// auto-register sweep reconciles a manifest against.
	ListByPool(ctx context.Context, poolID uuid.UUID) ([]*Tool, error)
	// SetStatus flips a tool enabled/disabled without touching its definition.
	SetStatus(ctx context.Context, id uuid.UUID, status Status, by *uuid.UUID) error

	// App-context descriptors (P-206). They live here rather than in their own
	// module because everything they name is a registry row.
	UpsertDescriptor(ctx context.Context, in DescriptorInput) (*ContextDescriptor, error)
	GetDescriptor(ctx context.Context, orgID uuid.UUID, contextType string) (*ContextDescriptor, error)
	ListDescriptors(ctx context.Context, orgID uuid.UUID) ([]*ContextDescriptor, error)
	DeleteDescriptor(ctx context.Context, orgID uuid.UUID, contextType string) error
}

type repo struct {
	pool *db.Pool
}

// NewRepository builds a pgx-backed Repository on the shared pool.
func NewRepository(pool *db.Pool) Repository { return &repo{pool: pool} }

const toolCols = `id, org_id, name, description, input_schema, output_schema,
side_effect_class, cost_weight, permission, backing, backing_ref, status,
managed_by, worker_pool_id, routing_keywords, routing_patterns, routing_priority,
routing_fallback, created_at, updated_at, created_by, updated_by`

func scanTool(row pgx.Row) (*Tool, error) {
	t := &Tool{}
	var inSchema, outSchema, ref []byte
	if err := row.Scan(
		&t.ID, &t.OrgID, &t.Name, &t.Description, &inSchema, &outSchema,
		&t.SideEffect, &t.CostWeight, &t.Permission, &t.Backing, &ref, &t.Status,
		&t.ManagedBy, &t.WorkerPoolID,
		&t.Routing.Keywords, &t.Routing.Patterns, &t.Routing.Priority, &t.Routing.Fallback,
		&t.CreatedAt, &t.UpdatedAt, &t.CreatedBy, &t.UpdatedBy,
	); err != nil {
		return nil, err
	}
	for _, pair := range []struct {
		raw []byte
		dst *map[string]any
	}{{inSchema, &t.InputSchema}, {outSchema, &t.OutputSchema}, {ref, &t.BackingRef}} {
		*pair.dst = map[string]any{}
		if len(pair.raw) > 0 && string(pair.raw) != "null" {
			if err := json.Unmarshal(pair.raw, pair.dst); err != nil {
				return nil, fmt.Errorf("agenttool: decode jsonb: %w", err)
			}
		}
	}
	return t, nil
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

// managedByOrDefault mirrors the column's DEFAULT so a caller reaching the
// repository directly (tests, future internal callers) cannot write the empty
// string into a CHECK-constrained column. Service.Validate also defaults it;
// this is the storage-level backstop.
func managedByOrDefault(m ManagedBy) ManagedBy {
	if m == "" {
		return ManagedByConsole
	}
	return m
}

// stringsOrEmpty maps a nil slice to an empty one so the NOT NULL text[]
// columns receive '{}' rather than NULL, matching the column defaults.
func stringsOrEmpty(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

func encodeTool(in UpsertInput) (inSchema, outSchema, ref []byte, err error) {
	if inSchema, err = json.Marshal(in.InputSchema); err != nil {
		return nil, nil, nil, err
	}
	if outSchema, err = json.Marshal(in.OutputSchema); err != nil {
		return nil, nil, nil, err
	}
	if ref, err = json.Marshal(in.BackingRef); err != nil {
		return nil, nil, nil, err
	}
	return inSchema, outSchema, ref, nil
}

func (r *repo) Create(ctx context.Context, in UpsertInput) (*Tool, error) {
	inSchema, outSchema, ref, err := encodeTool(in)
	if err != nil {
		return nil, fmt.Errorf("agenttool: encode: %w", err)
	}
	row := r.pool.QueryRow(ctx, `
INSERT INTO agent_tools (org_id, name, description, input_schema, output_schema,
                         side_effect_class, cost_weight, permission, backing, backing_ref,
                         status, managed_by, worker_pool_id,
                         routing_keywords, routing_patterns, routing_priority, routing_fallback,
                         created_by, updated_by)
VALUES ($1, $2, $3, $4::jsonb, $5::jsonb, $6, $7, $8, $9, $10::jsonb, $11, $12, $13,
        $14, $15, $16, $17, $18, $18)
RETURNING `+toolCols,
		in.OrgID, in.Name, in.Description, string(inSchema), string(outSchema),
		in.SideEffect, in.CostWeight, in.Permission, in.Backing, string(ref), in.Status,
		managedByOrDefault(in.ManagedBy), in.WorkerPoolID,
		stringsOrEmpty(in.Routing.Keywords), stringsOrEmpty(in.Routing.Patterns),
		in.Routing.Priority, in.Routing.Fallback,
		in.ActorID)
	t, err := scanTool(row)
	if err != nil {
		return nil, mapDBError(err, "a tool with this name already exists in the organization", "organization not found")
	}
	return t, nil
}

func (r *repo) Get(ctx context.Context, id uuid.UUID) (*Tool, error) {
	row := r.pool.QueryRow(ctx,
		`SELECT `+toolCols+` FROM agent_tools WHERE id = $1 AND deleted_at IS NULL`, id)
	t, err := scanTool(row)
	if err != nil {
		return nil, mapDBError(err, "", "agent tool not found")
	}
	return t, nil
}

func (r *repo) GetByName(ctx context.Context, orgID uuid.UUID, name string) (*Tool, error) {
	row := r.pool.QueryRow(ctx, `
SELECT `+toolCols+` FROM agent_tools
WHERE org_id = $1 AND lower(name) = lower($2) AND deleted_at IS NULL`, orgID, name)
	t, err := scanTool(row)
	if err != nil {
		return nil, mapDBError(err, "", "agent tool not found")
	}
	return t, nil
}

func (r *repo) List(ctx context.Context, p ListParams) ([]*Tool, int, error) {
	p.Normalize()
	rows, err := r.pool.Query(ctx, `
SELECT `+toolCols+` FROM agent_tools
WHERE org_id = $1 AND deleted_at IS NULL
ORDER BY lower(name)
LIMIT $2 OFFSET $3`, p.OrgID, p.PageSize, p.Offset())
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []*Tool
	for rows.Next() {
		t, err := scanTool(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	var total int
	if err := r.pool.QueryRow(ctx,
		`SELECT count(*) FROM agent_tools WHERE org_id = $1 AND deleted_at IS NULL`, p.OrgID).Scan(&total); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

func (r *repo) Update(ctx context.Context, id uuid.UUID, in UpsertInput) (*Tool, error) {
	inSchema, outSchema, ref, err := encodeTool(in)
	if err != nil {
		return nil, fmt.Errorf("agenttool: encode: %w", err)
	}
	row := r.pool.QueryRow(ctx, `
UPDATE agent_tools SET
  name = $2, description = $3, input_schema = $4::jsonb, output_schema = $5::jsonb,
  side_effect_class = $6, cost_weight = $7, permission = $8, backing = $9,
  backing_ref = $10::jsonb, status = $11, managed_by = $12, worker_pool_id = $13,
  routing_keywords = $14, routing_patterns = $15, routing_priority = $16,
  routing_fallback = $17, updated_by = $18
WHERE id = $1 AND deleted_at IS NULL
RETURNING `+toolCols,
		id, in.Name, in.Description, string(inSchema), string(outSchema),
		in.SideEffect, in.CostWeight, in.Permission, in.Backing, string(ref), in.Status,
		managedByOrDefault(in.ManagedBy), in.WorkerPoolID,
		stringsOrEmpty(in.Routing.Keywords), stringsOrEmpty(in.Routing.Patterns),
		in.Routing.Priority, in.Routing.Fallback,
		in.ActorID)
	t, err := scanTool(row)
	if err != nil {
		return nil, mapDBError(err, "a tool with this name already exists in the organization", "agent tool not found")
	}
	return t, nil
}

func (r *repo) Delete(ctx context.Context, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE agent_tools SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "agent tool not found")
	}
	return nil
}

func (r *repo) ListByPool(ctx context.Context, poolID uuid.UUID) ([]*Tool, error) {
	rows, err := r.pool.Query(ctx, `
SELECT `+toolCols+` FROM agent_tools
WHERE worker_pool_id = $1 AND deleted_at IS NULL
ORDER BY lower(name)`, poolID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Tool
	for rows.Next() {
		t, err := scanTool(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (r *repo) SetStatus(ctx context.Context, id uuid.UUID, status Status, by *uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `
UPDATE agent_tools SET status = $2, updated_by = $3
WHERE id = $1 AND deleted_at IS NULL`, id, status, by)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "agent tool not found")
	}
	return nil
}

// ── grants ───────────────────────────────────────────────────────────────────

const grantCols = `g.id, g.capability_id, g.tool_id, g.created_at, g.created_by`

func (r *repo) Grant(ctx context.Context, capabilityID, toolID uuid.UUID, by *uuid.UUID) (*Grant, error) {
	g := &Grant{}
	err := r.pool.QueryRow(ctx, `
INSERT INTO agent_tool_grants (capability_id, tool_id, created_by)
VALUES ($1, $2, $3)
RETURNING id, capability_id, tool_id, created_at, created_by`,
		capabilityID, toolID, by).Scan(&g.ID, &g.CapabilityID, &g.ToolID, &g.CreatedAt, &g.CreatedBy)
	if err != nil {
		return nil, mapDBError(err, "tool is already granted to this capability", "capability or tool not found")
	}
	return g, nil
}

func (r *repo) Revoke(ctx context.Context, capabilityID, toolID uuid.UUID) error {
	tag, err := r.pool.Exec(ctx,
		`DELETE FROM agent_tool_grants WHERE capability_id = $1 AND tool_id = $2`, capabilityID, toolID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "grant not found")
	}
	return nil
}

func (r *repo) ListGrants(ctx context.Context, capabilityID uuid.UUID) ([]*Grant, error) {
	rows, err := r.pool.Query(ctx, `
SELECT `+grantCols+`, `+prefixedToolCols("t")+`
FROM agent_tool_grants g
JOIN agent_tools t ON t.id = g.tool_id AND t.deleted_at IS NULL
WHERE g.capability_id = $1
ORDER BY lower(t.name)`, capabilityID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Grant
	for rows.Next() {
		g := &Grant{}
		t := &Tool{}
		var inSchema, outSchema, ref []byte
		if err := rows.Scan(
			&g.ID, &g.CapabilityID, &g.ToolID, &g.CreatedAt, &g.CreatedBy,
			&t.ID, &t.OrgID, &t.Name, &t.Description, &inSchema, &outSchema,
			&t.SideEffect, &t.CostWeight, &t.Permission, &t.Backing, &ref, &t.Status,
			&t.ManagedBy, &t.WorkerPoolID,
			&t.Routing.Keywords, &t.Routing.Patterns, &t.Routing.Priority, &t.Routing.Fallback,
			&t.CreatedAt, &t.UpdatedAt, &t.CreatedBy, &t.UpdatedBy,
		); err != nil {
			return nil, err
		}
		if err := decodeToolJSON(t, inSchema, outSchema, ref); err != nil {
			return nil, err
		}
		g.Tool = t
		out = append(out, g)
	}
	return out, rows.Err()
}

func (r *repo) GetGranted(ctx context.Context, capabilityID uuid.UUID, name string) (*Tool, error) {
	row := r.pool.QueryRow(ctx, `
SELECT `+prefixedToolCols("t")+`
FROM agent_tool_grants g
JOIN agent_tools t ON t.id = g.tool_id AND t.deleted_at IS NULL
WHERE g.capability_id = $1 AND lower(t.name) = lower($2)`, capabilityID, name)
	t, err := scanTool(row)
	if err != nil {
		return nil, mapDBError(err, "", "tool is not granted to this capability")
	}
	return t, nil
}

func decodeToolJSON(t *Tool, inSchema, outSchema, ref []byte) error {
	for _, pair := range []struct {
		raw []byte
		dst *map[string]any
	}{{inSchema, &t.InputSchema}, {outSchema, &t.OutputSchema}, {ref, &t.BackingRef}} {
		*pair.dst = map[string]any{}
		if len(pair.raw) > 0 && string(pair.raw) != "null" {
			if err := json.Unmarshal(pair.raw, pair.dst); err != nil {
				return fmt.Errorf("agenttool: decode jsonb: %w", err)
			}
		}
	}
	return nil
}

// prefixedToolCols is DERIVED from toolCols rather than repeated, so adding a
// column cannot leave the joined queries selecting a different set from the
// plain ones. That drift is not hypothetical: this function was a hand-written
// copy, and the first column added after it silently produced a scan mismatch
// that only a real-database test could catch.
func prefixedToolCols(alias string) string {
	parts := strings.Split(toolCols, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		out = append(out, alias+"."+strings.TrimSpace(p))
	}
	return strings.Join(out, ", ")
}
