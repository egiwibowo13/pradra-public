package organization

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

// Repository is the persistence boundary for organizations. The service layer
// depends on this interface so it can be unit-tested without a database.
type Repository interface {
	Create(ctx context.Context, in CreateInput) (*Organization, error)
	GetByID(ctx context.Context, id uuid.UUID) (*Organization, error)
	List(ctx context.Context, p ListParams) ([]*Organization, int, error)
	ListByIDs(ctx context.Context, ids []uuid.UUID, p ListParams) ([]*Organization, int, error)
	Update(ctx context.Context, id uuid.UUID, in UpdateInput) (*Organization, error)
	UpdateStatus(ctx context.Context, id uuid.UUID, status Status) (*Organization, error)
	Delete(ctx context.Context, id uuid.UUID) error
	CountByStatus(ctx context.Context) (map[Status]int, error)
}

// repo is the pgx implementation of Repository.
type repo struct {
	pool *db.Pool
}

// NewRepository builds a pgx-backed Repository on top of the shared pool.
func NewRepository(pool *db.Pool) Repository {
	return &repo{pool: pool}
}

var (
	orgCols = "id, name, slug, status, owner_id, config, created_at, updated_at, updated_by, deleted_at"
)

// scanOrg maps a single row to *Organization. config is read as raw JSON bytes
// and decoded into a map; an empty/NULL config becomes an empty map.
func scanOrg(row pgx.Row) (*Organization, error) {
	o := &Organization{}
	var cfg []byte
	if err := row.Scan(
		&o.ID,
		&o.Name,
		&o.Slug,
		&o.Status,
		&o.OwnerID,
		&cfg,
		&o.CreatedAt,
		&o.UpdatedAt,
		&o.UpdatedBy,
		&o.DeletedAt,
	); err != nil {
		return nil, err
	}
	if len(cfg) > 0 && string(cfg) != "null" {
		if err := json.Unmarshal(cfg, &o.Config); err != nil {
			return nil, fmt.Errorf("organization: decode config: %w", err)
		}
	}
	if o.Config == nil {
		o.Config = map[string]any{}
	}
	return o, nil
}

// mapPgError converts low-level pgx/pgconn errors into domain errors. Unique
// violations on the slug become a conflict; no-rows become not-found.
func mapPgError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return domerr.New(domerr.CodeNotFound, "organization not found")
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		if pgErr.Code == "23505" { // unique_violation
			return domerr.New(domerr.CodeConflict, "slug already exists")
		}
	}
	return err
}

// Create inserts a new organization in the provisioned state and returns it.
// The slug UNIQUE constraint is the integrity check; a violation is mapped to a
// conflict domain error.
func (r *repo) Create(ctx context.Context, in CreateInput) (*Organization, error) {
	cfg, err := json.Marshal(in.Config)
	if err != nil {
		return nil, fmt.Errorf("organization: marshal config: %w", err)
	}
	if len(cfg) == 0 {
		cfg = []byte("{}")
	}
	row := r.pool.QueryRow(ctx, `
INSERT INTO organizations (name, slug, status, config)
VALUES ($1, $2, $3, $4::jsonb)
RETURNING `+orgCols,
		in.Name, in.Slug, StatusProvisioned, string(cfg),
	)
	o, err := scanOrg(row)
	if err != nil {
		return nil, mapPgError(err)
	}
	return o, nil
}

// CreateActiveTx inserts a new organization directly in the active status,
// bypassing the normal provisioned-first lifecycle, within the caller's
// transaction. Self-serve registration (P-109) is the only caller: there is no
// external admin to activate the org later, so it must be usable immediately,
// and it must commit atomically with the user row and role assignment created
// alongside it.
func CreateActiveTx(ctx context.Context, tx pgx.Tx, in CreateInput) (*Organization, error) {
	cfg, err := json.Marshal(in.Config)
	if err != nil {
		return nil, fmt.Errorf("organization: marshal config: %w", err)
	}
	if len(cfg) == 0 {
		cfg = []byte("{}")
	}
	row := tx.QueryRow(ctx, `
INSERT INTO organizations (name, slug, status, config)
VALUES ($1, $2, $3, $4::jsonb)
RETURNING `+orgCols,
		in.Name, in.Slug, StatusActive, string(cfg),
	)
	o, err := scanOrg(row)
	if err != nil {
		return nil, mapPgError(err)
	}
	return o, nil
}

// GetByID returns the live (non-deleted) organization with the given id.
func (r *repo) GetByID(ctx context.Context, id uuid.UUID) (*Organization, error) {
	row := r.pool.QueryRow(ctx, `
SELECT `+orgCols+`
FROM organizations
WHERE id = $1 AND deleted_at IS NULL`, id)
	o, err := scanOrg(row)
	if err != nil {
		return nil, mapPgError(err)
	}
	return o, nil
}

// List returns a page of live organizations ordered by creation time descending.
// The total count reflects the same filter (excluding soft-deleted rows).
func (r *repo) List(ctx context.Context, p ListParams) ([]*Organization, int, error) {
	p.Normalize()

	var (
		rows pgx.Rows
		err  error
	)
	if p.Status != "" {
		rows, err = r.pool.Query(ctx, `
SELECT `+orgCols+`
FROM organizations
WHERE deleted_at IS NULL AND status = $1
ORDER BY created_at DESC
LIMIT $2 OFFSET $3`, p.Status, p.PageSize, p.Offset())
	} else {
		rows, err = r.pool.Query(ctx, `
SELECT `+orgCols+`
FROM organizations
WHERE deleted_at IS NULL
ORDER BY created_at DESC
LIMIT $1 OFFSET $2`, p.PageSize, p.Offset())
	}
	if err != nil {
		return nil, 0, mapPgError(err)
	}
	defer rows.Close()

	out := []*Organization{}
	for rows.Next() {
		o, err := scanOrg(rows)
		if err != nil {
			return nil, 0, mapPgError(err)
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapPgError(err)
	}

	var total int
	if p.Status != "" {
		err = r.pool.QueryRow(ctx,
			`SELECT count(*) FROM organizations WHERE deleted_at IS NULL AND status = $1`,
			p.Status).Scan(&total)
	} else {
		err = r.pool.QueryRow(ctx,
			`SELECT count(*) FROM organizations WHERE deleted_at IS NULL`).Scan(&total)
	}
	if err != nil {
		return nil, 0, mapPgError(err)
	}
	return out, total, nil
}

// ListByIDs returns a page of live organizations restricted to ids, ordered by
// creation time descending. Self-service listing (P-109 follow-up): a
// standard user is not granted the platform-wide read:organization
// permission, so /me/organizations resolves their accessible org ids via RBAC
// first and lists only those, instead of hitting the plain List query (which
// requires that permission).
func (r *repo) ListByIDs(ctx context.Context, ids []uuid.UUID, p ListParams) ([]*Organization, int, error) {
	p.Normalize()
	if len(ids) == 0 {
		return []*Organization{}, 0, nil
	}
	// pgx's QueryExecModeExec (see internal/pkg/db.New) cannot encode a
	// []uuid.UUID for a uuid[] parameter — it has no encode plan for the slice
	// type and errors "unknown type (OID 0)". Passing the ids as their string
	// form lets the `::uuid[]` cast coerce them, which pgx encodes as text[].
	idStrs := make([]string, len(ids))
	for i, id := range ids {
		idStrs[i] = id.String()
	}

	var (
		rows pgx.Rows
		err  error
	)
	if p.Status != "" {
		rows, err = r.pool.Query(ctx, `
SELECT `+orgCols+`
FROM organizations
WHERE deleted_at IS NULL AND status = $1 AND id = ANY($2::uuid[])
ORDER BY created_at DESC
LIMIT $3 OFFSET $4`, p.Status, idStrs, p.PageSize, p.Offset())
	} else {
		rows, err = r.pool.Query(ctx, `
SELECT `+orgCols+`
FROM organizations
WHERE deleted_at IS NULL AND id = ANY($1::uuid[])
ORDER BY created_at DESC
LIMIT $2 OFFSET $3`, idStrs, p.PageSize, p.Offset())
	}
	if err != nil {
		return nil, 0, mapPgError(err)
	}
	defer rows.Close()

	out := []*Organization{}
	for rows.Next() {
		o, err := scanOrg(rows)
		if err != nil {
			return nil, 0, mapPgError(err)
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapPgError(err)
	}

	var total int
	if p.Status != "" {
		err = r.pool.QueryRow(ctx,
			`SELECT count(*) FROM organizations WHERE deleted_at IS NULL AND status = $1 AND id = ANY($2::uuid[])`,
			p.Status, idStrs).Scan(&total)
	} else {
		err = r.pool.QueryRow(ctx,
			`SELECT count(*) FROM organizations WHERE deleted_at IS NULL AND id = ANY($1::uuid[])`,
			idStrs).Scan(&total)
	}
	if err != nil {
		return nil, 0, mapPgError(err)
	}
	return out, total, nil
}

// Update applies a partial update to name and/or config. Fields that are nil in
// in are left untouched. The updated row is returned.
func (r *repo) Update(ctx context.Context, id uuid.UUID, in UpdateInput) (*Organization, error) {
	// Build SET clause incrementally so nil fields are preserved.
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
			return nil, fmt.Errorf("organization: marshal config: %w", err)
		}
		sets = append(sets, fmt.Sprintf("config = $%d::jsonb", n))
		args = append(args, string(cfg))
		n++
	}
	if len(sets) == 0 {
		// Nothing to update; return current state.
		return r.GetByID(ctx, id)
	}
	args = append(args, id)
	idIdx := n

	q := fmt.Sprintf(`
UPDATE organizations
SET %s
WHERE id = $%d AND deleted_at IS NULL
RETURNING `+orgCols, joinStrings(sets, ", "), idIdx)
	row := r.pool.QueryRow(ctx, q, args...)
	o, err := scanOrg(row)
	if err != nil {
		return nil, mapPgError(err)
	}
	return o, nil
}

// UpdateStatus sets the lifecycle status. It does not touch deleted_at; the
// Delete method handles soft deletion. A no-row result is a not-found error.
func (r *repo) UpdateStatus(ctx context.Context, id uuid.UUID, status Status) (*Organization, error) {
	row := r.pool.QueryRow(ctx, `
UPDATE organizations
SET status = $1
WHERE id = $2 AND deleted_at IS NULL
RETURNING `+orgCols, status, id)
	o, err := scanOrg(row)
	if err != nil {
		return nil, mapPgError(err)
	}
	return o, nil
}

// CountByStatus returns the number of live organizations grouped by status
// (P-193 super-admin overview).
func (r *repo) CountByStatus(ctx context.Context) (map[Status]int, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT status, count(*) FROM organizations WHERE deleted_at IS NULL GROUP BY status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[Status]int)
	for rows.Next() {
		var s Status
		var n int
		if err := rows.Scan(&s, &n); err != nil {
			return nil, err
		}
		out[s] = n
	}
	return out, rows.Err()
}

// Delete soft-deletes an organization: sets status='deleted' and deleted_at=now.
func (r *repo) Delete(ctx context.Context, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `
UPDATE organizations
SET status = $1, deleted_at = now()
WHERE id = $2 AND deleted_at IS NULL`, StatusDeleted, id)
	if err != nil {
		return mapPgError(err)
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "organization not found")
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
