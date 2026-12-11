package workspace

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

// Repository is the persistence boundary for workspaces and their members. The
// service layer depends on this interface so it can be unit-tested without a
// database.
type Repository interface {
	CreateWorkspace(ctx context.Context, in CreateWorkspaceInput) (*Workspace, error)
	GetWorkspace(ctx context.Context, id uuid.UUID) (*Workspace, error)
	ListWorkspaces(ctx context.Context, p ListParams) ([]*Workspace, int, error)
	// CountByOrg counts an org's live workspaces (P-190 quota).
	CountByOrg(ctx context.Context, orgID uuid.UUID) (int, error)
	UpdateWorkspace(ctx context.Context, id uuid.UUID, in UpdateWorkspaceInput) (*Workspace, error)
	UpdateWorkspaceStatus(ctx context.Context, id uuid.UUID, status Status) (*Workspace, error)
	DeleteWorkspace(ctx context.Context, id uuid.UUID) error

	AddMember(ctx context.Context, in AddMemberInput) (*Member, error)
	RemoveMember(ctx context.Context, workspaceID, userID uuid.UUID) error
	ListMembers(ctx context.Context, workspaceID uuid.UUID) ([]*Member, error)
	GetMember(ctx context.Context, workspaceID, userID uuid.UUID) (*Member, error)
}

type repo struct {
	pool *db.Pool
}

// NewRepository builds a pgx-backed Repository on top of the shared pool.
func NewRepository(pool *db.Pool) Repository {
	return &repo{pool: pool}
}

var (
	wsCols     = "id, organization_id, name, slug, status, config, created_at, updated_at, updated_by, deleted_at"
	memberCols = "id, workspace_id, user_id, role_id, status, created_at, updated_at, updated_by"
)

func scanWorkspace(row pgx.Row) (*Workspace, error) {
	w := &Workspace{}
	var cfg []byte
	if err := row.Scan(
		&w.ID, &w.OrganizationID, &w.Name, &w.Slug, &w.Status, &cfg,
		&w.CreatedAt, &w.UpdatedAt, &w.UpdatedBy, &w.DeletedAt,
	); err != nil {
		return nil, err
	}
	if len(cfg) > 0 && string(cfg) != "null" {
		if err := json.Unmarshal(cfg, &w.Config); err != nil {
			return nil, fmt.Errorf("workspace: decode config: %w", err)
		}
	}
	if w.Config == nil {
		w.Config = map[string]any{}
	}
	return w, nil
}

func scanMember(row pgx.Row) (*Member, error) {
	m := &Member{}
	if err := row.Scan(
		&m.ID, &m.WorkspaceID, &m.UserID, &m.RoleID, &m.Status,
		&m.CreatedAt, &m.UpdatedAt, &m.UpdatedBy,
	); err != nil {
		return nil, err
	}
	return m, nil
}

// mapDBError converts low-level pgx/pgconn errors into domain errors. ErrNoRows
// and foreign-key violations (23503) become not-found; unique violations
// (23505) become conflict. Callers supply context-specific messages.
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

// --- Workspace CRUD ---------------------------------------------------------

// CreateTx inserts a new active workspace within the caller's transaction.
// Self-serve registration (P-109) is the only caller: the default workspace
// created alongside a new organization must commit atomically with the user
// row, organization row, and role assignment created in the same transaction.
func CreateTx(ctx context.Context, tx pgx.Tx, in CreateWorkspaceInput) (*Workspace, error) {
	cfg, err := json.Marshal(in.Config)
	if err != nil {
		return nil, fmt.Errorf("workspace: marshal config: %w", err)
	}
	if len(cfg) == 0 {
		cfg = []byte("{}")
	}
	row := tx.QueryRow(ctx, `
INSERT INTO workspaces (organization_id, name, slug, status, config)
VALUES ($1, $2, $3, $4, $5::jsonb)
RETURNING `+wsCols,
		in.OrganizationID, in.Name, in.Slug, StatusActive, string(cfg),
	)
	w, err := scanWorkspace(row)
	if err != nil {
		return nil, mapDBError(err,
			"slug already exists in this organization",
			"organization not found")
	}
	return w, nil
}

func (r *repo) CountByOrg(ctx context.Context, orgID uuid.UUID) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx,
		`SELECT count(*) FROM workspaces WHERE deleted_at IS NULL AND organization_id = $1`,
		orgID).Scan(&n)
	return n, err
}

func (r *repo) CreateWorkspace(ctx context.Context, in CreateWorkspaceInput) (*Workspace, error) {
	cfg, err := json.Marshal(in.Config)
	if err != nil {
		return nil, fmt.Errorf("workspace: marshal config: %w", err)
	}
	if len(cfg) == 0 {
		cfg = []byte("{}")
	}
	row := r.pool.QueryRow(ctx, `
INSERT INTO workspaces (organization_id, name, slug, status, config)
VALUES ($1, $2, $3, $4, $5::jsonb)
RETURNING `+wsCols,
		in.OrganizationID, in.Name, in.Slug, StatusActive, string(cfg),
	)
	w, err := scanWorkspace(row)
	if err != nil {
		return nil, mapDBError(err,
			"slug already exists in this organization",
			"organization not found")
	}
	return w, nil
}

func (r *repo) GetWorkspace(ctx context.Context, id uuid.UUID) (*Workspace, error) {
	row := r.pool.QueryRow(ctx, `
SELECT `+wsCols+`
FROM workspaces
WHERE id = $1 AND deleted_at IS NULL`, id)
	w, err := scanWorkspace(row)
	if err != nil {
		return nil, mapDBError(err, "", "workspace not found")
	}
	return w, nil
}

func (r *repo) ListWorkspaces(ctx context.Context, p ListParams) ([]*Workspace, int, error) {
	p.Normalize()

	var (
		rows pgx.Rows
		err  error
	)
	if p.Status != "" {
		rows, err = r.pool.Query(ctx, `
SELECT `+wsCols+`
FROM workspaces
WHERE deleted_at IS NULL AND organization_id = $1 AND status = $2
ORDER BY created_at DESC
LIMIT $3 OFFSET $4`, p.OrganizationID, p.Status, p.PageSize, p.Offset())
	} else {
		rows, err = r.pool.Query(ctx, `
SELECT `+wsCols+`
FROM workspaces
WHERE deleted_at IS NULL AND organization_id = $1
ORDER BY created_at DESC
LIMIT $2 OFFSET $3`, p.OrganizationID, p.PageSize, p.Offset())
	}
	if err != nil {
		return nil, 0, mapDBError(err, "", "workspace not found")
	}
	defer rows.Close()

	out := []*Workspace{}
	for rows.Next() {
		w, err := scanWorkspace(rows)
		if err != nil {
			return nil, 0, mapDBError(err, "", "workspace not found")
		}
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapDBError(err, "", "workspace not found")
	}

	var total int
	if p.Status != "" {
		err = r.pool.QueryRow(ctx,
			`SELECT count(*) FROM workspaces WHERE deleted_at IS NULL AND organization_id = $1 AND status = $2`,
			p.OrganizationID, p.Status).Scan(&total)
	} else {
		err = r.pool.QueryRow(ctx,
			`SELECT count(*) FROM workspaces WHERE deleted_at IS NULL AND organization_id = $1`,
			p.OrganizationID).Scan(&total)
	}
	if err != nil {
		return nil, 0, mapDBError(err, "", "workspace not found")
	}
	return out, total, nil
}

func (r *repo) UpdateWorkspace(ctx context.Context, id uuid.UUID, in UpdateWorkspaceInput) (*Workspace, error) {
	sets := []string{}
	args := []any{}
	n := 1
	if in.Name != nil {
		sets = append(sets, fmt.Sprintf("name = $%d", n))
		args = append(args, *in.Name)
		n++
	}
	if in.Config != nil {
		cfg, err := json.Marshal(*in.Config)
		if err != nil {
			return nil, fmt.Errorf("workspace: marshal config: %w", err)
		}
		sets = append(sets, fmt.Sprintf("config = $%d::jsonb", n))
		args = append(args, string(cfg))
		n++
	}
	if len(sets) == 0 {
		return r.GetWorkspace(ctx, id)
	}
	args = append(args, id)
	idIdx := n

	q := fmt.Sprintf(`
UPDATE workspaces
SET %s
WHERE id = $%d AND deleted_at IS NULL
RETURNING `+wsCols, joinStrings(sets, ", "), idIdx)
	row := r.pool.QueryRow(ctx, q, args...)
	w, err := scanWorkspace(row)
	if err != nil {
		return nil, mapDBError(err, "", "workspace not found")
	}
	return w, nil
}

func (r *repo) UpdateWorkspaceStatus(ctx context.Context, id uuid.UUID, status Status) (*Workspace, error) {
	row := r.pool.QueryRow(ctx, `
UPDATE workspaces
SET status = $1
WHERE id = $2 AND deleted_at IS NULL
RETURNING `+wsCols, status, id)
	w, err := scanWorkspace(row)
	if err != nil {
		return nil, mapDBError(err, "", "workspace not found")
	}
	return w, nil
}

func (r *repo) DeleteWorkspace(ctx context.Context, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `
UPDATE workspaces
SET status = $1, deleted_at = now()
WHERE id = $2 AND deleted_at IS NULL`, StatusDeleted, id)
	if err != nil {
		return mapDBError(err, "", "workspace not found")
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "workspace not found")
	}
	return nil
}

// --- Membership -------------------------------------------------------------

func (r *repo) AddMember(ctx context.Context, in AddMemberInput) (*Member, error) {
	row := r.pool.QueryRow(ctx, `
INSERT INTO workspace_members (workspace_id, user_id, role_id, status)
VALUES ($1, $2, $3, $4)
RETURNING `+memberCols,
		in.WorkspaceID, in.UserID, in.RoleID, MemberActive)
	m, err := scanMember(row)
	if err != nil {
		return nil, mapDBError(err,
			"user is already a member of this workspace",
			"workspace or user not found")
	}
	return m, nil
}

func (r *repo) RemoveMember(ctx context.Context, workspaceID, userID uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `
DELETE FROM workspace_members
WHERE workspace_id = $1 AND user_id = $2`, workspaceID, userID)
	if err != nil {
		return mapDBError(err, "", "workspace not found")
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "member not found")
	}
	return nil
}

func (r *repo) ListMembers(ctx context.Context, workspaceID uuid.UUID) ([]*Member, error) {
	rows, err := r.pool.Query(ctx, `
SELECT `+memberCols+`
FROM workspace_members
WHERE workspace_id = $1
ORDER BY created_at ASC`, workspaceID)
	if err != nil {
		return nil, mapDBError(err, "", "workspace not found")
	}
	defer rows.Close()

	var out []*Member
	for rows.Next() {
		m, err := scanMember(rows)
		if err != nil {
			return nil, mapDBError(err, "", "workspace not found")
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(err, "", "workspace not found")
	}
	return out, nil
}

func (r *repo) GetMember(ctx context.Context, workspaceID, userID uuid.UUID) (*Member, error) {
	row := r.pool.QueryRow(ctx, `
SELECT `+memberCols+`
FROM workspace_members
WHERE workspace_id = $1 AND user_id = $2`, workspaceID, userID)
	m, err := scanMember(row)
	if err != nil {
		return nil, mapDBError(err, "", "member not found")
	}
	return m, nil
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
