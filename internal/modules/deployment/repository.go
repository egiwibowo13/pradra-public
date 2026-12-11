package deployment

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

// Repository is the persistence boundary for deployments.
type Repository interface {
	Create(ctx context.Context, in createRecord) (*Deployment, error)
	GetByID(ctx context.Context, id uuid.UUID) (*Deployment, error)
	List(ctx context.Context, p ListParams) ([]*Deployment, int, error)
	ListByStatus(ctx context.Context, status Status) ([]*Deployment, error)
	UpdateStatus(ctx context.Context, id uuid.UUID, status Status) (*Deployment, error)
	Delete(ctx context.Context, id uuid.UUID) error
}

type repo struct {
	pool *db.Pool
}

// NewRepository builds a pgx-backed Repository on the shared pool.
func NewRepository(pool *db.Pool) Repository {
	return &repo{pool: pool}
}

const deploymentCols = "id, workspace_id, capability_id, model_version_id, environment, status, endpoint, runtime_config, created_by, created_at, updated_at"

func scanDeployment(row pgx.Row) (*Deployment, error) {
	d := &Deployment{}
	var cfg []byte
	if err := row.Scan(
		&d.ID, &d.WorkspaceID, &d.CapabilityID, &d.ModelVersionID,
		&d.Environment, &d.Status, &d.Endpoint, &cfg,
		&d.CreatedBy, &d.CreatedAt, &d.UpdatedAt,
	); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(cfg, &d.RuntimeConfig); err != nil {
		return nil, fmt.Errorf("deployment: decode runtime_config: %w", err)
	}
	return d, nil
}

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
			return domerr.New(domerr.CodeConflict, "a deployment already exists for this capability and environment")
		case "23503":
			return domerr.New(domerr.CodeNotFound, "workspace, capability, or model version not found")
		}
	}
	return err
}

func (r *repo) Create(ctx context.Context, in createRecord) (*Deployment, error) {
	cfg := in.RuntimeConfig
	if cfg == nil {
		cfg = map[string]any{}
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	row := r.pool.QueryRow(ctx, `
INSERT INTO deployments (workspace_id, capability_id, model_version_id, environment, status, endpoint, runtime_config, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING `+deploymentCols,
		in.WorkspaceID, in.CapabilityID, in.ModelVersionID, in.Environment,
		in.Status, in.Endpoint, db.JSONB(b), in.CreatedBy)
	d, err := scanDeployment(row)
	if err != nil {
		return nil, mapDBError(err, "")
	}
	return d, nil
}

func (r *repo) GetByID(ctx context.Context, id uuid.UUID) (*Deployment, error) {
	row := r.pool.QueryRow(ctx, `
SELECT `+deploymentCols+`
FROM deployments
WHERE id = $1`, id)
	d, err := scanDeployment(row)
	if err != nil {
		return nil, mapDBError(err, "deployment not found")
	}
	return d, nil
}

func (r *repo) List(ctx context.Context, p ListParams) ([]*Deployment, int, error) {
	p.Normalize()
	where := []string{"1=1"}
	args := []any{}
	n := 1
	if p.WorkspaceID != (uuid.UUID{}) {
		where = append(where, fmt.Sprintf("workspace_id = $%d", n))
		args = append(args, p.WorkspaceID)
		n++
	}
	if p.CapabilityID != (uuid.UUID{}) {
		where = append(where, fmt.Sprintf("capability_id = $%d", n))
		args = append(args, p.CapabilityID)
		n++
	}
	if p.Environment != "" {
		where = append(where, fmt.Sprintf("environment = $%d", n))
		args = append(args, p.Environment)
		n++
	}
	if p.Status != "" {
		where = append(where, fmt.Sprintf("status = $%d", n))
		args = append(args, p.Status)
		n++
	}
	whereClause := joinAnd(where)
	args = append(args, p.PageSize, p.Offset())
	q := fmt.Sprintf(`
SELECT %s
FROM deployments
WHERE %s
ORDER BY created_at DESC
LIMIT $%d OFFSET $%d`, deploymentCols, whereClause, n, n+1)
	rows, err := r.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, 0, mapDBError(err, "")
	}
	defer rows.Close()
	var out []*Deployment
	for rows.Next() {
		d, err := scanDeployment(rows)
		if err != nil {
			return nil, 0, mapDBError(err, "")
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapDBError(err, "")
	}
	countArgs := args[:n-1]
	countQ := fmt.Sprintf(`SELECT count(*) FROM deployments WHERE %s`, whereClause)
	var total int
	if err := r.pool.QueryRow(ctx, countQ, countArgs...).Scan(&total); err != nil {
		return nil, 0, mapDBError(err, "")
	}
	return out, total, nil
}

// ListByStatus returns every deployment in one status, across all workspaces
// and unpaginated. It backs platform-wide background sweeps (the P-082 drift
// scheduler), not any API surface — a caller-facing list is always workspace
// scoped and paginated via List.
func (r *repo) ListByStatus(ctx context.Context, status Status) ([]*Deployment, error) {
	rows, err := r.pool.Query(ctx, `
SELECT `+deploymentCols+`
FROM deployments
WHERE status = $1
ORDER BY created_at DESC`, status)
	if err != nil {
		return nil, mapDBError(err, "")
	}
	defer rows.Close()
	out := []*Deployment{}
	for rows.Next() {
		d, err := scanDeployment(rows)
		if err != nil {
			return nil, mapDBError(err, "")
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(err, "")
	}
	return out, nil
}

func (r *repo) UpdateStatus(ctx context.Context, id uuid.UUID, status Status) (*Deployment, error) {
	row := r.pool.QueryRow(ctx, `
UPDATE deployments
SET status = $2
WHERE id = $1
RETURNING `+deploymentCols, id, status)
	d, err := scanDeployment(row)
	if err != nil {
		return nil, mapDBError(err, "deployment not found")
	}
	return d, nil
}

func (r *repo) Delete(ctx context.Context, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM deployments WHERE id = $1`, id)
	if err != nil {
		return mapDBError(err, "")
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "deployment not found")
	}
	return nil
}

func joinAnd(ss []string) string {
	out := ""
	for i, s := range ss {
		if i > 0 {
			out += " AND "
		}
		out += s
	}
	return out
}
