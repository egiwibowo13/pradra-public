package plugin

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

// Repository is the persistence boundary for plugins, versions, and grants.
type Repository interface {
	CreatePlugin(ctx context.Context, in RegisterInput) (*Plugin, error)
	GetPlugin(ctx context.Context, id uuid.UUID) (*Plugin, error)
	ListPlugins(ctx context.Context, orgID uuid.UUID, typ Type) ([]*Plugin, error)
	UpdatePluginStatus(ctx context.Context, id uuid.UUID, status Status, actor *uuid.UUID) (*Plugin, error)
	SetCertified(ctx context.Context, id uuid.UUID, certified bool, actor *uuid.UUID) (*Plugin, error)
	DeletePlugin(ctx context.Context, id uuid.UUID) error

	AddVersion(ctx context.Context, in AddVersionInput, version int) (*Version, error)
	NextVersionNumber(ctx context.Context, pluginID uuid.UUID) (int, error)
	GetVersion(ctx context.Context, id uuid.UUID) (*Version, error)
	GetVersionByDigest(ctx context.Context, pluginID uuid.UUID, digest string) (*Version, error)
	ListVersions(ctx context.Context, pluginID uuid.UUID) ([]*Version, error)
	UpdateVersionStatus(ctx context.Context, id uuid.UUID, status Status, markValidated bool) (*Version, error)

	CreateGrant(ctx context.Context, pluginID, workspaceID uuid.UUID, actor *uuid.UUID) (*Grant, error)
	DeleteGrant(ctx context.Context, pluginID, workspaceID uuid.UUID) error
	ListGrants(ctx context.Context, pluginID uuid.UUID) ([]*Grant, error)

	// ── dispatch lookups (used by the seam) ──────────────────────────────────
	// A version is usable from a workspace when its plugin AND the version are
	// both `enabled`, not deleted, and the workspace either holds a grant or the
	// plugin is certified (cross-tenant). Deprecated/disabled never resolve.

	// ResolveUsableVersion resolves a named plugin (+ optional explicit version)
	// of a type usable from workspaceID. version<=0 selects the highest enabled
	// version.
	ResolveUsableVersion(ctx context.Context, workspaceID uuid.UUID, typ Type, name string, version int) (*Plugin, *Version, error)
	// ListUsableByType returns every usable (plugin, latest enabled version) of a
	// type for a workspace — the metric-plugin fan-out.
	ListUsableByType(ctx context.Context, workspaceID uuid.UUID, typ Type) ([]UsablePlugin, error)
	// GetUsableVersionByID resolves a specific version id usable from a workspace
	// (a lineage pin replay: serving re-runs the exact version recorded).
	GetUsableVersionByID(ctx context.Context, workspaceID, versionID uuid.UUID) (*Plugin, *Version, error)
}

// UsablePlugin pairs a plugin with the version resolved for a workspace.
type UsablePlugin struct {
	Plugin  *Plugin
	Version *Version
}

type repo struct{ pool *db.Pool }

// NewRepository builds a pgx-backed Repository on the shared pool.
func NewRepository(pool *db.Pool) Repository { return &repo{pool: pool} }

const pluginCols = `id, org_id, type, name, description, status, certified,
created_by, updated_by, created_at, updated_at`

func scanPlugin(row pgx.Row) (*Plugin, error) {
	p := &Plugin{}
	if err := row.Scan(&p.ID, &p.OrgID, &p.Type, &p.Name, &p.Description,
		&p.Status, &p.Certified, &p.CreatedBy, &p.UpdatedBy,
		&p.CreatedAt, &p.UpdatedAt); err != nil {
		return nil, err
	}
	return p, nil
}

const versionCols = `id, plugin_id, version, image_ref, image_digest, manifest,
interface_version, status, validated_at, created_by, created_at, updated_at`

func scanVersion(row pgx.Row) (*Version, error) {
	v := &Version{}
	var manifestRaw []byte
	if err := row.Scan(&v.ID, &v.PluginID, &v.Version, &v.ImageRef, &v.ImageDigest,
		&manifestRaw, &v.InterfaceVersion, &v.Status, &v.ValidatedAt,
		&v.CreatedBy, &v.CreatedAt, &v.UpdatedAt); err != nil {
		return nil, err
	}
	if len(manifestRaw) > 0 {
		if err := json.Unmarshal(manifestRaw, &v.Manifest); err != nil {
			return nil, fmt.Errorf("plugin: unmarshal manifest: %w", err)
		}
	}
	return v, nil
}

func mapErr(err error, notFound string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return domerr.New(domerr.CodeNotFound, notFound)
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		switch pgErr.ConstraintName {
		case "idx_plugins_org_type_name":
			return domerr.New(domerr.CodeConflict, "a plugin with this name and type already exists")
		case "idx_plugin_versions_plugin_digest":
			return domerr.New(domerr.CodeConflict, "this image digest is already registered for the plugin")
		case "idx_plugin_versions_plugin_version":
			return domerr.New(domerr.CodeConflict, "version number already exists")
		case "idx_plugin_grants_plugin_workspace":
			return domerr.New(domerr.CodeConflict, "this workspace already has a grant")
		}
		return domerr.New(domerr.CodeConflict, "duplicate")
	}
	return err
}

// ── plugins ────────────────────────────────────────────────────────────────

func (r *repo) CreatePlugin(ctx context.Context, in RegisterInput) (*Plugin, error) {
	p, err := scanPlugin(r.pool.QueryRow(ctx, `
INSERT INTO plugins (org_id, type, name, description, status, created_by, updated_by)
VALUES ($1, $2, $3, $4, 'submitted', $5, $5)
RETURNING `+pluginCols,
		in.OrgID, in.Type, in.Name, in.Description, in.ActorID))
	if err != nil {
		return nil, mapErr(err, "plugin not found")
	}
	return p, nil
}

func (r *repo) GetPlugin(ctx context.Context, id uuid.UUID) (*Plugin, error) {
	p, err := scanPlugin(r.pool.QueryRow(ctx,
		`SELECT `+pluginCols+` FROM plugins WHERE id = $1 AND deleted_at IS NULL`, id))
	if err != nil {
		return nil, mapErr(err, "plugin not found")
	}
	vs, err := r.ListVersions(ctx, id)
	if err != nil {
		return nil, err
	}
	p.Versions = vs
	return p, nil
}

func (r *repo) ListPlugins(ctx context.Context, orgID uuid.UUID, typ Type) ([]*Plugin, error) {
	q := `SELECT ` + pluginCols + ` FROM plugins WHERE org_id = $1 AND deleted_at IS NULL`
	args := []any{orgID}
	if typ != "" {
		q += ` AND type = $2`
		args = append(args, typ)
	}
	q += ` ORDER BY created_at DESC`
	rows, err := r.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Plugin{}
	for rows.Next() {
		p, err := scanPlugin(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *repo) UpdatePluginStatus(ctx context.Context, id uuid.UUID, status Status, actor *uuid.UUID) (*Plugin, error) {
	p, err := scanPlugin(r.pool.QueryRow(ctx, `
UPDATE plugins SET status = $2, updated_by = $3, updated_at = now()
WHERE id = $1 AND deleted_at IS NULL
RETURNING `+pluginCols, id, status, actor))
	if err != nil {
		return nil, mapErr(err, "plugin not found")
	}
	return p, nil
}

func (r *repo) SetCertified(ctx context.Context, id uuid.UUID, certified bool, actor *uuid.UUID) (*Plugin, error) {
	p, err := scanPlugin(r.pool.QueryRow(ctx, `
UPDATE plugins SET certified = $2, updated_by = $3, updated_at = now()
WHERE id = $1 AND deleted_at IS NULL
RETURNING `+pluginCols, id, certified, actor))
	if err != nil {
		return nil, mapErr(err, "plugin not found")
	}
	return p, nil
}

func (r *repo) DeletePlugin(ctx context.Context, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE plugins SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL`, id)
	if err != nil {
		return mapErr(err, "plugin not found")
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "plugin not found")
	}
	return nil
}

// ── versions ─────────────────────────────────────────────────────────────────

func (r *repo) NextVersionNumber(ctx context.Context, pluginID uuid.UUID) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx,
		`SELECT COALESCE(MAX(version), 0) + 1 FROM plugin_versions WHERE plugin_id = $1 AND deleted_at IS NULL`,
		pluginID).Scan(&n)
	return n, err
}

func (r *repo) AddVersion(ctx context.Context, in AddVersionInput, version int) (*Version, error) {
	manifest, err := json.Marshal(in.Manifest)
	if err != nil {
		return nil, fmt.Errorf("plugin: marshal manifest: %w", err)
	}
	v, err := scanVersion(r.pool.QueryRow(ctx, `
INSERT INTO plugin_versions (plugin_id, version, image_ref, image_digest, manifest, interface_version, status, created_by)
VALUES ($1, $2, $3, $4, $5::jsonb, $6, 'submitted', $7)
RETURNING `+versionCols,
		in.PluginID, version, in.ImageRef, in.ImageDigest, string(manifest), in.InterfaceVersion, in.ActorID))
	if err != nil {
		return nil, mapErr(err, "plugin not found")
	}
	return v, nil
}

func (r *repo) GetVersion(ctx context.Context, id uuid.UUID) (*Version, error) {
	v, err := scanVersion(r.pool.QueryRow(ctx,
		`SELECT `+versionCols+` FROM plugin_versions WHERE id = $1 AND deleted_at IS NULL`, id))
	if err != nil {
		return nil, mapErr(err, "plugin version not found")
	}
	return v, nil
}

func (r *repo) GetVersionByDigest(ctx context.Context, pluginID uuid.UUID, digest string) (*Version, error) {
	v, err := scanVersion(r.pool.QueryRow(ctx,
		`SELECT `+versionCols+` FROM plugin_versions WHERE plugin_id = $1 AND image_digest = $2 AND deleted_at IS NULL`,
		pluginID, digest))
	if err != nil {
		return nil, mapErr(err, "plugin version not found")
	}
	return v, nil
}

func (r *repo) ListVersions(ctx context.Context, pluginID uuid.UUID) ([]*Version, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT `+versionCols+` FROM plugin_versions WHERE plugin_id = $1 AND deleted_at IS NULL ORDER BY version DESC`,
		pluginID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Version{}
	for rows.Next() {
		v, err := scanVersion(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (r *repo) UpdateVersionStatus(ctx context.Context, id uuid.UUID, status Status, markValidated bool) (*Version, error) {
	q := `
UPDATE plugin_versions SET status = $2, updated_at = now()`
	if markValidated {
		q += `, validated_at = now()`
	}
	q += ` WHERE id = $1 AND deleted_at IS NULL RETURNING ` + versionCols
	v, err := scanVersion(r.pool.QueryRow(ctx, q, id, status))
	if err != nil {
		return nil, mapErr(err, "plugin version not found")
	}
	return v, nil
}

// ── grants ─────────────────────────────────────────────────────────────────

func (r *repo) CreateGrant(ctx context.Context, pluginID, workspaceID uuid.UUID, actor *uuid.UUID) (*Grant, error) {
	g := &Grant{}
	err := r.pool.QueryRow(ctx, `
INSERT INTO plugin_grants (plugin_id, workspace_id, created_by)
VALUES ($1, $2, $3)
RETURNING id, plugin_id, workspace_id, created_by, created_at`,
		pluginID, workspaceID, actor).
		Scan(&g.ID, &g.PluginID, &g.WorkspaceID, &g.CreatedBy, &g.CreatedAt)
	if err != nil {
		return nil, mapErr(err, "plugin not found")
	}
	return g, nil
}

func (r *repo) DeleteGrant(ctx context.Context, pluginID, workspaceID uuid.UUID) error {
	tag, err := r.pool.Exec(ctx,
		`DELETE FROM plugin_grants WHERE plugin_id = $1 AND workspace_id = $2`, pluginID, workspaceID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "grant not found")
	}
	return nil
}

func (r *repo) ListGrants(ctx context.Context, pluginID uuid.UUID) ([]*Grant, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT id, plugin_id, workspace_id, created_by, created_at FROM plugin_grants WHERE plugin_id = $1 ORDER BY created_at`,
		pluginID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Grant{}
	for rows.Next() {
		g := &Grant{}
		if err := rows.Scan(&g.ID, &g.PluginID, &g.WorkspaceID, &g.CreatedBy, &g.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// ── dispatch lookups ─────────────────────────────────────────────────────────

// usableWhere is the shared predicate: plugin+version both enabled, not
// deleted, and reachable from the workspace (granted OR certified).
const usableJoin = `
FROM plugin_versions v
JOIN plugins p ON p.id = v.plugin_id
WHERE p.deleted_at IS NULL AND v.deleted_at IS NULL
  AND p.status = 'enabled' AND v.status = 'enabled'
  AND p.type = $1
  AND (p.certified OR EXISTS (
        SELECT 1 FROM plugin_grants g WHERE g.plugin_id = p.id AND g.workspace_id = $2))`

func (r *repo) ResolveUsableVersion(ctx context.Context, workspaceID uuid.UUID, typ Type, name string, version int) (*Plugin, *Version, error) {
	q := `SELECT ` + pluginColsP + `, ` + versionColsV + usableJoin + ` AND lower(p.name) = lower($3)`
	args := []any{typ, workspaceID, name}
	if version > 0 {
		q += ` AND v.version = $4`
		args = append(args, version)
	}
	q += ` ORDER BY v.version DESC LIMIT 1`
	return r.scanJoin(ctx, q, args...)
}

func (r *repo) GetUsableVersionByID(ctx context.Context, workspaceID, versionID uuid.UUID) (*Plugin, *Version, error) {
	// Any type: pass the version's own type by not filtering on $1. We reuse the
	// join with a type placeholder bound to the version's type via a subquery.
	q := `SELECT ` + pluginColsP + `, ` + versionColsV + `
FROM plugin_versions v
JOIN plugins p ON p.id = v.plugin_id
WHERE p.deleted_at IS NULL AND v.deleted_at IS NULL
  AND p.status = 'enabled' AND v.status = 'enabled'
  AND v.id = $1
  AND (p.certified OR EXISTS (
        SELECT 1 FROM plugin_grants g WHERE g.plugin_id = p.id AND g.workspace_id = $2))
LIMIT 1`
	return r.scanJoin(ctx, q, versionID, workspaceID)
}

func (r *repo) ListUsableByType(ctx context.Context, workspaceID uuid.UUID, typ Type) ([]UsablePlugin, error) {
	// The highest enabled version per plugin: DISTINCT ON (plugin) ordered by
	// version desc.
	q := `SELECT DISTINCT ON (p.id) ` + pluginColsP + `, ` + versionColsV + usableJoin +
		` ORDER BY p.id, v.version DESC`
	rows, err := r.pool.Query(ctx, q, typ, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []UsablePlugin{}
	for rows.Next() {
		p, v, err := scanJoinRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, UsablePlugin{Plugin: p, Version: v})
	}
	return out, rows.Err()
}

// pluginColsP / versionColsV are the table-qualified column lists for the join
// scans (scanJoinRow reads plugin columns then version columns).
const pluginColsP = `p.id, p.org_id, p.type, p.name, p.description, p.status, p.certified,
p.created_by, p.updated_by, p.created_at, p.updated_at`
const versionColsV = `v.id, v.plugin_id, v.version, v.image_ref, v.image_digest, v.manifest,
v.interface_version, v.status, v.validated_at, v.created_by, v.created_at, v.updated_at`

func (r *repo) scanJoin(ctx context.Context, q string, args ...any) (*Plugin, *Version, error) {
	p, v, err := scanJoinRow(r.pool.QueryRow(ctx, q, args...))
	if err != nil {
		return nil, nil, mapErr(err, "no usable plugin for this workspace")
	}
	return p, v, nil
}

func scanJoinRow(row pgx.Row) (*Plugin, *Version, error) {
	p := &Plugin{}
	v := &Version{}
	var manifestRaw []byte
	if err := row.Scan(
		&p.ID, &p.OrgID, &p.Type, &p.Name, &p.Description, &p.Status, &p.Certified,
		&p.CreatedBy, &p.UpdatedBy, &p.CreatedAt, &p.UpdatedAt,
		&v.ID, &v.PluginID, &v.Version, &v.ImageRef, &v.ImageDigest, &manifestRaw,
		&v.InterfaceVersion, &v.Status, &v.ValidatedAt, &v.CreatedBy, &v.CreatedAt, &v.UpdatedAt,
	); err != nil {
		return nil, nil, err
	}
	if len(manifestRaw) > 0 {
		if err := json.Unmarshal(manifestRaw, &v.Manifest); err != nil {
			return nil, nil, fmt.Errorf("plugin: unmarshal manifest: %w", err)
		}
	}
	return p, v, nil
}
