package ai_solution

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

// Repository is the persistence boundary for AI solutions.
type Repository interface {
	Create(ctx context.Context, in CreateInput) (*Solution, error)
	EnsureDefaultGenerative(ctx context.Context, workspaceID uuid.UUID, name string) (*Solution, error)
	GetByID(ctx context.Context, id uuid.UUID) (*Solution, error)
	// CountByOrg counts an org's live solutions across all its workspaces, for
	// the subscription entitlement check (P-190).
	CountByOrg(ctx context.Context, orgID uuid.UUID) (int, error)
	// HasSample reports whether the workspace already holds a seeded sample
	// solution — the onboarding seeder's idempotency guard (P-018).
	HasSample(ctx context.Context, workspaceID uuid.UUID) (bool, error)
	List(ctx context.Context, p ListParams) ([]*Solution, int, error)
	Update(ctx context.Context, id uuid.UUID, in UpdateInput) (*Solution, error)
	UpdateStatus(ctx context.Context, id uuid.UUID, status Status) (*Solution, error)
	Delete(ctx context.Context, id uuid.UUID) error
}

type repo struct {
	pool *db.Pool
}

// NewRepository builds a pgx-backed Repository on the shared pool.
func NewRepository(pool *db.Pool) Repository {
	return &repo{pool: pool}
}

const solCols = "id, workspace_id, name, description, business_domain, status, metadata, is_default_generative, is_sample, owner_id, version, created_at, updated_at, updated_by, deleted_at"

func scanSolution(row pgx.Row) (*Solution, error) {
	s := &Solution{}
	var meta []byte
	if err := row.Scan(
		&s.ID, &s.WorkspaceID, &s.Name, &s.Description, &s.BusinessDomain,
		&s.Status, &meta, &s.IsDefaultGenerative, &s.IsSample, &s.OwnerID, &s.Version,
		&s.CreatedAt, &s.UpdatedAt, &s.UpdatedBy, &s.DeletedAt,
	); err != nil {
		return nil, err
	}
	if len(meta) > 0 && string(meta) != "null" {
		if err := json.Unmarshal(meta, &s.Metadata); err != nil {
			return nil, fmt.Errorf("ai_solution: decode metadata: %w", err)
		}
	}
	if s.Metadata == nil {
		s.Metadata = map[string]any{}
	}
	return s, nil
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

func (r *repo) Create(ctx context.Context, in CreateInput) (*Solution, error) {
	meta, err := json.Marshal(in.Metadata)
	if err != nil {
		return nil, fmt.Errorf("ai_solution: marshal metadata: %w", err)
	}
	if len(meta) == 0 {
		meta = []byte("{}")
	}
	row := r.pool.QueryRow(ctx, `
INSERT INTO ai_solutions (workspace_id, name, description, business_domain, status, metadata, is_sample, owner_id)
VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, $8)
RETURNING `+solCols,
		in.WorkspaceID, in.Name, in.Description, in.BusinessDomain,
		StatusDraft, string(meta), in.IsSample, in.OwnerID)
	s, err := scanSolution(row)
	if err != nil {
		return nil, mapDBError(err, "solution name already exists in this workspace", "workspace not found")
	}
	return s, nil
}

// CountByOrg counts live solutions across every workspace in an org.
func (r *repo) CountByOrg(ctx context.Context, orgID uuid.UUID) (int, error) {
	var n int
	// Sample (onboarding, P-018) solutions are excluded: they are seeded on the
	// user's behalf and must not count against the plan's max_solutions limit.
	err := r.pool.QueryRow(ctx, `
SELECT count(*)
FROM ai_solutions s
JOIN workspaces w ON w.id = s.workspace_id
WHERE w.organization_id = $1 AND s.deleted_at IS NULL AND s.is_sample = false`, orgID).Scan(&n)
	return n, err
}

// HasSample reports whether the workspace already holds a live sample solution.
func (r *repo) HasSample(ctx context.Context, workspaceID uuid.UUID) (bool, error) {
	var exists bool
	err := r.pool.QueryRow(ctx, `
SELECT EXISTS(
	SELECT 1 FROM ai_solutions
	WHERE workspace_id = $1 AND is_sample = true AND deleted_at IS NULL
)`, workspaceID).Scan(&exists)
	return exists, err
}

// EnsureDefaultGenerative returns the workspace's AI Studio system solution,
// creating it (active, is_default_generative=true) on first use. The partial
// unique index on (workspace_id) WHERE is_default_generative makes the INSERT
// race-safe: a concurrent create loses with 23505 and we re-select the winner.
func (r *repo) EnsureDefaultGenerative(ctx context.Context, workspaceID uuid.UUID, name string) (*Solution, error) {
	existing, err := r.getDefaultGenerative(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return existing, nil
	}
	row := r.pool.QueryRow(ctx, `
INSERT INTO ai_solutions (workspace_id, name, description, business_domain, status, metadata, is_default_generative)
VALUES ($1, $2, '', '', $3, '{}'::jsonb, true)
RETURNING `+solCols,
		workspaceID, name, StatusActive)
	s, err := scanSolution(row)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			// Lost the race; the winner exists now.
			s, err = r.getDefaultGenerative(ctx, workspaceID)
			if err != nil {
				return nil, err
			}
			if s == nil {
				return nil, domerr.New(domerr.CodeInternal, "default generative solution vanished after conflict")
			}
			return s, nil
		}
		return nil, mapDBError(err, "solution name already exists in this workspace", "workspace not found")
	}
	return s, nil
}

// getDefaultGenerative returns the workspace's system solution, or nil when none
// exists yet (not an error — it is created lazily).
func (r *repo) getDefaultGenerative(ctx context.Context, workspaceID uuid.UUID) (*Solution, error) {
	row := r.pool.QueryRow(ctx, `
SELECT `+solCols+`
FROM ai_solutions
WHERE workspace_id = $1 AND is_default_generative AND deleted_at IS NULL`, workspaceID)
	s, err := scanSolution(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, mapDBError(err, "", "workspace not found")
	}
	return s, nil
}

func (r *repo) GetByID(ctx context.Context, id uuid.UUID) (*Solution, error) {
	row := r.pool.QueryRow(ctx, `
SELECT `+solCols+`
FROM ai_solutions
WHERE id = $1 AND deleted_at IS NULL`, id)
	s, err := scanSolution(row)
	if err != nil {
		return nil, mapDBError(err, "", "solution not found")
	}
	return s, nil
}

func (r *repo) List(ctx context.Context, p ListParams) ([]*Solution, int, error) {
	p.Normalize()
	var (
		rows pgx.Rows
		err  error
	)
	if p.Status != "" {
		rows, err = r.pool.Query(ctx, `
SELECT `+solCols+`
FROM ai_solutions
WHERE deleted_at IS NULL AND workspace_id = $1 AND status = $2
ORDER BY created_at DESC
LIMIT $3 OFFSET $4`, p.WorkspaceID, p.Status, p.PageSize, p.Offset())
	} else {
		rows, err = r.pool.Query(ctx, `
SELECT `+solCols+`
FROM ai_solutions
WHERE deleted_at IS NULL AND workspace_id = $1
ORDER BY created_at DESC
LIMIT $2 OFFSET $3`, p.WorkspaceID, p.PageSize, p.Offset())
	}
	if err != nil {
		return nil, 0, mapDBError(err, "", "workspace not found")
	}
	defer rows.Close()

	var out []*Solution
	for rows.Next() {
		s, err := scanSolution(rows)
		if err != nil {
			return nil, 0, mapDBError(err, "", "workspace not found")
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapDBError(err, "", "workspace not found")
	}

	var total int
	if p.Status != "" {
		err = r.pool.QueryRow(ctx,
			`SELECT count(*) FROM ai_solutions WHERE deleted_at IS NULL AND workspace_id = $1 AND status = $2`,
			p.WorkspaceID, p.Status).Scan(&total)
	} else {
		err = r.pool.QueryRow(ctx,
			`SELECT count(*) FROM ai_solutions WHERE deleted_at IS NULL AND workspace_id = $1`,
			p.WorkspaceID).Scan(&total)
	}
	if err != nil {
		return nil, 0, mapDBError(err, "", "workspace not found")
	}
	return out, total, nil
}

func (r *repo) Update(ctx context.Context, id uuid.UUID, in UpdateInput) (*Solution, error) {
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
	if in.BusinessDomain != nil {
		sets = append(sets, fmt.Sprintf("business_domain = $%d", n))
		args = append(args, *in.BusinessDomain)
		n++
	}
	if in.Metadata != nil {
		meta, err := json.Marshal(*in.Metadata)
		if err != nil {
			return nil, fmt.Errorf("ai_solution: marshal metadata: %w", err)
		}
		sets = append(sets, fmt.Sprintf("metadata = $%d::jsonb", n))
		args = append(args, string(meta))
		n++
	}
	if in.OwnerID != nil {
		sets = append(sets, fmt.Sprintf("owner_id = $%d", n))
		args = append(args, *in.OwnerID)
		n++
	}
	if len(sets) == 0 {
		return r.GetByID(ctx, id)
	}
	args = append(args, id)
	idIdx := n
	q := fmt.Sprintf(`
UPDATE ai_solutions
SET %s
WHERE id = $%d AND deleted_at IS NULL
RETURNING `+solCols, joinStrings(sets, ", "), idIdx)
	row := r.pool.QueryRow(ctx, q, args...)
	s, err := scanSolution(row)
	if err != nil {
		return nil, mapDBError(err, "solution name already exists in this workspace", "solution not found")
	}
	return s, nil
}

func (r *repo) UpdateStatus(ctx context.Context, id uuid.UUID, status Status) (*Solution, error) {
	row := r.pool.QueryRow(ctx, `
UPDATE ai_solutions
SET status = $1
WHERE id = $2 AND deleted_at IS NULL
RETURNING `+solCols, status, id)
	s, err := scanSolution(row)
	if err != nil {
		return nil, mapDBError(err, "", "solution not found")
	}
	return s, nil
}

func (r *repo) Delete(ctx context.Context, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `
UPDATE ai_solutions
SET status = $1, deleted_at = now()
WHERE id = $2 AND deleted_at IS NULL`, StatusArchived, id)
	if err != nil {
		return mapDBError(err, "", "solution not found")
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "solution not found")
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
