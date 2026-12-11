package rbac

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/aiforge/aiforge/internal/pkg/db"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Repository is the persistence boundary for RBAC.
type Repository interface {
	ListRoles(ctx context.Context) ([]*Role, error)
	GetRoleByName(ctx context.Context, name string, scope ScopeType) (*Role, error)
	AssignRole(ctx context.Context, in AssignRoleInput) error
	ListUserRoles(ctx context.Context, userID uuid.UUID) ([]*UserRole, error)
	// HasPermission reports whether userID holds a role granting (action,resource)
	// at platform scope or at any of the given scope ids.
	HasPermission(ctx context.Context, userID uuid.UUID, action, resource string, scopeIDs []uuid.UUID) (bool, error)
}

type repo struct {
	pool *db.Pool
}

// NewRepository builds a pgx-backed Repository on the shared pool.
func NewRepository(pool *db.Pool) Repository {
	return &repo{pool: pool}
}

func mapRBACDBError(err error, notFoundMsg string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return domerr.New(domerr.CodeNotFound, notFoundMsg)
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23503":
			return domerr.New(domerr.CodeNotFound, notFoundMsg)
		case "23505":
			return domerr.New(domerr.CodeConflict, "role already assigned")
		}
	}
	return err
}

func (r *repo) ListRoles(ctx context.Context) ([]*Role, error) {
	rows, err := r.pool.Query(ctx, `
SELECT id, name, scope, is_custom, organization_id, description, created_at
FROM roles
WHERE deleted_at IS NULL AND is_custom = false
ORDER BY scope, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Role
	for rows.Next() {
		role := &Role{}
		if err := rows.Scan(&role.ID, &role.Name, &role.Scope, &role.IsCustom,
			&role.OrganizationID, &role.Description, &role.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, role)
	}
	return out, rows.Err()
}

func (r *repo) GetRoleByName(ctx context.Context, name string, scope ScopeType) (*Role, error) {
	role := &Role{}
	err := r.pool.QueryRow(ctx, `
SELECT id, name, scope, is_custom, organization_id, description, created_at
FROM roles
WHERE name = $1 AND scope = $2 AND deleted_at IS NULL`, name, scope).
		Scan(&role.ID, &role.Name, &role.Scope, &role.IsCustom,
			&role.OrganizationID, &role.Description, &role.CreatedAt)
	if err != nil {
		return nil, mapRBACDBError(err, "role not found")
	}
	return role, nil
}

func (r *repo) AssignRole(ctx context.Context, in AssignRoleInput) error {
	_, err := r.pool.Exec(ctx, `
INSERT INTO user_roles (user_id, role_id, scope_type, scope_id)
VALUES ($1, $2, $3, $4)
ON CONFLICT (user_id, role_id, scope_type, scope_id) DO NOTHING`,
		in.UserID, in.RoleID, in.ScopeType, in.ScopeID)
	return mapRBACDBError(err, "user or role not found")
}

// AssignOrgAdminTx assigns the predefined org_admin role to userID at
// organization scope orgID, within tx. Self-serve registration (P-109) is the
// only caller: it must commit atomically with the user row and the
// organization row created alongside it in the same transaction.
func AssignOrgAdminTx(ctx context.Context, tx pgx.Tx, userID, orgID uuid.UUID) error {
	role := &Role{}
	err := tx.QueryRow(ctx, `
SELECT id, name, scope, is_custom, organization_id, description, created_at
FROM roles
WHERE name = $1 AND scope = $2 AND deleted_at IS NULL`, "org_admin", ScopeOrganization).
		Scan(&role.ID, &role.Name, &role.Scope, &role.IsCustom,
			&role.OrganizationID, &role.Description, &role.CreatedAt)
	if err != nil {
		return mapRBACDBError(err, "org_admin role not found")
	}
	_, err = tx.Exec(ctx, `
INSERT INTO user_roles (user_id, role_id, scope_type, scope_id)
VALUES ($1, $2, $3, $4)
ON CONFLICT (user_id, role_id, scope_type, scope_id) DO NOTHING`,
		userID, role.ID, ScopeOrganization, orgID)
	return mapRBACDBError(err, "user or organization not found")
}

func (r *repo) ListUserRoles(ctx context.Context, userID uuid.UUID) ([]*UserRole, error) {
	rows, err := r.pool.Query(ctx, `
SELECT id, user_id, role_id, scope_type, scope_id, created_at
FROM user_roles
WHERE user_id = $1
ORDER BY created_at`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*UserRole
	for rows.Next() {
		ur := &UserRole{}
		if err := rows.Scan(&ur.ID, &ur.UserID, &ur.RoleID, &ur.ScopeType, &ur.ScopeID, &ur.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, ur)
	}
	return out, rows.Err()
}

func (r *repo) HasPermission(ctx context.Context, userID uuid.UUID, action, resource string, scopeIDs []uuid.UUID) (bool, error) {
	// pgx's QueryExecModeExec (see internal/pkg/db.New) cannot encode a
	// []uuid.UUID for the uuid[] parameter; pass the string form so the
	// `::uuid[]` cast coerces it (pgx encodes []string as text[]).
	scopeStrs := make([]string, len(scopeIDs))
	for i, id := range scopeIDs {
		scopeStrs[i] = id.String()
	}
	var ok bool
	err := r.pool.QueryRow(ctx, `
SELECT EXISTS (
  SELECT 1
  FROM user_roles ur
  JOIN role_permissions rp ON rp.role_id = ur.role_id
  JOIN permissions p ON p.id = rp.permission_id
  WHERE ur.user_id = $1
    AND p.action = $2
    AND p.resource = $3
    AND (ur.scope_type = 'platform' OR ur.scope_id = ANY($4::uuid[]))
)`, userID, action, resource, scopeStrs).Scan(&ok)
	if err != nil {
		return false, err
	}
	return ok, nil
}
