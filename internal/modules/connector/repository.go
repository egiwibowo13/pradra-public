package connector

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

// Repository is the persistence boundary for connectors and their sync history.
type Repository interface {
	Create(ctx context.Context, in UpsertInput, sealedSecret []byte) (*Connector, error)
	Update(ctx context.Context, id uuid.UUID, in UpsertInput, sealedSecret []byte, replaceSecret bool, updatedBy *uuid.UUID) (*Connector, error)
	GetByID(ctx context.Context, id uuid.UUID) (*Connector, error)
	List(ctx context.Context, p ListParams) ([]*Connector, int, error)
	Delete(ctx context.Context, id uuid.UUID) error

	// GetSecret returns the sealed credential blob, or (nil, nil) when the
	// connector stores none. It is the only read path to the ciphertext, kept
	// separate so the ordinary connector reads never carry it.
	GetSecret(ctx context.Context, id uuid.UUID) ([]byte, error)
	// CountBySecretID reports how many connectors reference a central secret
	// store (P-148) entry — the reference-count guard secretstore.Delete
	// consults before allowing a secret to go away.
	CountBySecretID(ctx context.Context, secretID uuid.UUID) (int, error)
	// SetTargetDataset records the dataset family a connector's first sync
	// created, so subsequent syncs append versions to it.
	SetTargetDataset(ctx context.Context, id, datasetID uuid.UUID) error
	// TouchSync records the outcome of a sync and advances the schedule.
	TouchSync(ctx context.Context, id uuid.UUID, at time.Time, status SyncStatus, nextSyncAt *time.Time) error
	// ListDue returns armed connectors whose next_sync_at has passed.
	ListDue(ctx context.Context, now time.Time) ([]*Connector, error)

	CreateSync(ctx context.Context, s *Sync) (*Sync, error)
	GetSync(ctx context.Context, id uuid.UUID) (*Sync, error)
	UpdateSync(ctx context.Context, s *Sync) (*Sync, error)
	ListSyncs(ctx context.Context, p SyncListParams) ([]*Sync, int, error)
	// HasActiveSync reports whether a sync is already in flight for a connector.
	HasActiveSync(ctx context.Context, connectorID uuid.UUID) (bool, error)
}

type repo struct {
	pool *db.Pool
}

// NewRepository builds a pgx-backed Repository on the shared pool.
func NewRepository(pool *db.Pool) Repository { return &repo{pool: pool} }

// connCols renders schedule_interval as seconds and exposes only whether a
// secret exists — never the ciphertext itself. has_secret is true when either
// the inline secret or a secret store reference (secret_id) is set.
const connCols = `id, workspace_id, name, description, type,
config, schema_mapping, (secret_ciphertext IS NOT NULL OR secret_id IS NOT NULL) AS has_secret, secret_id,
dataset_name, target_dataset_id,
enabled, EXTRACT(EPOCH FROM schedule_interval)::bigint, next_sync_at,
last_sync_at, last_sync_status, status,
created_at, updated_at, created_by, updated_by`

func scanConnector(row pgx.Row) (*Connector, error) {
	c := &Connector{}
	var (
		cfg     []byte
		mapping []byte
		lastSt  *string
	)
	if err := row.Scan(
		&c.ID, &c.WorkspaceID, &c.Name, &c.Description, &c.Type,
		&cfg, &mapping, &c.HasSecret, &c.SecretID,
		&c.DatasetName, &c.TargetDatasetID,
		&c.Enabled, &c.ScheduleIntervalSeconds, &c.NextSyncAt,
		&c.LastSyncAt, &lastSt, &c.Status,
		&c.CreatedAt, &c.UpdatedAt, &c.CreatedBy, &c.UpdatedBy,
	); err != nil {
		return nil, err
	}
	if len(cfg) > 0 && string(cfg) != "null" {
		if err := json.Unmarshal(cfg, &c.Config); err != nil {
			return nil, fmt.Errorf("connector: decode config: %w", err)
		}
	}
	c.SchemaMapping = map[string]string{}
	if len(mapping) > 0 && string(mapping) != "null" {
		if err := json.Unmarshal(mapping, &c.SchemaMapping); err != nil {
			return nil, fmt.Errorf("connector: decode schema_mapping: %w", err)
		}
	}
	if lastSt != nil {
		c.LastSyncStatus = *lastSt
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

// nullSeconds keeps make_interval(secs => NULL) → NULL for an absent schedule.
func nullSeconds(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

func nextSyncFor(in UpsertInput) *time.Time {
	if in.ScheduleIntervalSeconds == nil || *in.ScheduleIntervalSeconds <= 0 {
		return nil
	}
	t := time.Now().UTC().Add(time.Duration(*in.ScheduleIntervalSeconds) * time.Second)
	return &t
}

func (r *repo) Create(ctx context.Context, in UpsertInput, sealedSecret []byte) (*Connector, error) {
	cfg, err := json.Marshal(in.Config)
	if err != nil {
		return nil, fmt.Errorf("connector: encode config: %w", err)
	}
	mapping, err := json.Marshal(in.SchemaMapping)
	if err != nil {
		return nil, fmt.Errorf("connector: encode schema_mapping: %w", err)
	}
	status := StatusActive
	row := r.pool.QueryRow(ctx, `
INSERT INTO connectors (
    workspace_id, name, description, type, config, schema_mapping, secret_ciphertext, secret_id,
    dataset_name, enabled, schedule_interval, next_sync_at, status, created_by)
VALUES ($1, $2, $3, $4, $5::jsonb, $6::jsonb, $7, $8,
        $9, $10, make_interval(secs => $11::double precision), $12, $13, $14)
RETURNING `+connCols,
		in.WorkspaceID, in.Name, in.Description, in.Type, string(cfg), string(mapping), sealedSecret, in.SecretID,
		in.DatasetName, in.Enabled, nullSeconds(in.ScheduleIntervalSeconds), nextSyncFor(in), status, in.CreatedBy)
	c, err := scanConnector(row)
	if err != nil {
		return nil, mapDBError(err, "connector name already exists in this workspace", "workspace not found")
	}
	return c, nil
}

// Update replaces a connector's mutable fields. The stored secret is replaced
// only when replaceSecret is true; otherwise it is left untouched so a plain
// config edit does not require re-sending the password.
func (r *repo) Update(ctx context.Context, id uuid.UUID, in UpsertInput, sealedSecret []byte, replaceSecret bool, updatedBy *uuid.UUID) (*Connector, error) {
	cfg, err := json.Marshal(in.Config)
	if err != nil {
		return nil, fmt.Errorf("connector: encode config: %w", err)
	}
	mapping, err := json.Marshal(in.SchemaMapping)
	if err != nil {
		return nil, fmt.Errorf("connector: encode schema_mapping: %w", err)
	}
	row := r.pool.QueryRow(ctx, `
UPDATE connectors SET
    name = $2, description = $3, type = $4, config = $5::jsonb, schema_mapping = $6::jsonb,
    secret_ciphertext = CASE WHEN $7 THEN $8 ELSE secret_ciphertext END,
    secret_id = COALESCE($9, secret_id),
    dataset_name = $10, enabled = $11,
    schedule_interval = make_interval(secs => $12::double precision),
    next_sync_at = $13, updated_by = $14
WHERE id = $1 AND deleted_at IS NULL
RETURNING `+connCols,
		id, in.Name, in.Description, in.Type, string(cfg), string(mapping),
		replaceSecret, sealedSecret, in.SecretID, in.DatasetName, in.Enabled,
		nullSeconds(in.ScheduleIntervalSeconds), nextSyncFor(in), updatedBy)
	c, err := scanConnector(row)
	if err != nil {
		return nil, mapDBError(err, "connector name already exists in this workspace", "connector not found")
	}
	return c, nil
}

func (r *repo) GetByID(ctx context.Context, id uuid.UUID) (*Connector, error) {
	row := r.pool.QueryRow(ctx, `SELECT `+connCols+` FROM connectors WHERE id = $1 AND deleted_at IS NULL`, id)
	c, err := scanConnector(row)
	if err != nil {
		return nil, mapDBError(err, "", "connector not found")
	}
	return c, nil
}

func (r *repo) List(ctx context.Context, p ListParams) ([]*Connector, int, error) {
	p.Normalize()
	rows, err := r.pool.Query(ctx, `
SELECT `+connCols+`
FROM connectors
WHERE deleted_at IS NULL AND workspace_id = $1
ORDER BY created_at DESC
LIMIT $2 OFFSET $3`, p.WorkspaceID, p.PageSize, p.Offset())
	if err != nil {
		return nil, 0, mapDBError(err, "", "workspace not found")
	}
	defer rows.Close()
	var out []*Connector
	for rows.Next() {
		c, err := scanConnector(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	var total int
	if err := r.pool.QueryRow(ctx,
		`SELECT count(*) FROM connectors WHERE deleted_at IS NULL AND workspace_id = $1`,
		p.WorkspaceID).Scan(&total); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

func (r *repo) Delete(ctx context.Context, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `
UPDATE connectors
SET deleted_at = now(), enabled = false, status = 'disabled'
WHERE id = $1 AND deleted_at IS NULL`, id)
	if err != nil {
		return mapDBError(err, "", "connector not found")
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "connector not found")
	}
	return nil
}

func (r *repo) GetSecret(ctx context.Context, id uuid.UUID) ([]byte, error) {
	var sealed []byte
	err := r.pool.QueryRow(ctx,
		`SELECT secret_ciphertext FROM connectors WHERE id = $1 AND deleted_at IS NULL`, id).Scan(&sealed)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domerr.New(domerr.CodeNotFound, "connector not found")
	}
	if err != nil {
		return nil, fmt.Errorf("connector: get secret: %w", err)
	}
	return sealed, nil
}

func (r *repo) CountBySecretID(ctx context.Context, secretID uuid.UUID) (int, error) {
	var n int
	if err := r.pool.QueryRow(ctx,
		`SELECT count(*) FROM connectors WHERE secret_id = $1 AND deleted_at IS NULL`, secretID).Scan(&n); err != nil {
		return 0, fmt.Errorf("connector: count by secret id: %w", err)
	}
	return n, nil
}

func (r *repo) SetTargetDataset(ctx context.Context, id, datasetID uuid.UUID) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE connectors SET target_dataset_id = $2 WHERE id = $1 AND deleted_at IS NULL`, id, datasetID)
	if err != nil {
		return fmt.Errorf("connector: set target dataset: %w", err)
	}
	return nil
}

func (r *repo) TouchSync(ctx context.Context, id uuid.UUID, at time.Time, status SyncStatus, nextSyncAt *time.Time) error {
	_, err := r.pool.Exec(ctx, `
UPDATE connectors
SET last_sync_at = $2, last_sync_status = $3, next_sync_at = COALESCE($4, next_sync_at)
WHERE id = $1`, id, at, string(status), nextSyncAt)
	if err != nil {
		return fmt.Errorf("connector: touch sync: %w", err)
	}
	return nil
}

func (r *repo) ListDue(ctx context.Context, now time.Time) ([]*Connector, error) {
	rows, err := r.pool.Query(ctx, `
SELECT `+connCols+`
FROM connectors
WHERE enabled AND schedule_interval IS NOT NULL AND deleted_at IS NULL
  AND next_sync_at IS NOT NULL AND next_sync_at <= $1
ORDER BY next_sync_at`, now)
	if err != nil {
		return nil, fmt.Errorf("connector: list due: %w", err)
	}
	defer rows.Close()
	out := []*Connector{}
	for rows.Next() {
		c, err := scanConnector(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

const syncCols = `id, connector_id, workspace_id, trigger, status,
dataset_id, dataset_version_id, row_count, error,
created_by, created_at, updated_at, started_at, finished_at`

func scanSync(row pgx.Row) (*Sync, error) {
	s := &Sync{}
	if err := row.Scan(
		&s.ID, &s.ConnectorID, &s.WorkspaceID, &s.Trigger, &s.Status,
		&s.DatasetID, &s.DatasetVersionID, &s.RowCount, &s.Error,
		&s.CreatedBy, &s.CreatedAt, &s.UpdatedAt, &s.StartedAt, &s.FinishedAt,
	); err != nil {
		return nil, err
	}
	return s, nil
}

func (r *repo) CreateSync(ctx context.Context, s *Sync) (*Sync, error) {
	status := s.Status
	if status == "" {
		status = SyncPending
	}
	row := r.pool.QueryRow(ctx, `
INSERT INTO connector_syncs (connector_id, workspace_id, trigger, status, created_by, started_at)
VALUES ($1, $2, $3, $4, $5, now())
RETURNING `+syncCols,
		s.ConnectorID, s.WorkspaceID, s.Trigger, status, s.CreatedBy)
	out, err := scanSync(row)
	if err != nil {
		return nil, mapDBError(err, "", "connector not found")
	}
	return out, nil
}

func (r *repo) GetSync(ctx context.Context, id uuid.UUID) (*Sync, error) {
	row := r.pool.QueryRow(ctx, `SELECT `+syncCols+` FROM connector_syncs WHERE id = $1`, id)
	s, err := scanSync(row)
	if err != nil {
		return nil, mapDBError(err, "", "connector sync not found")
	}
	return s, nil
}

// UpdateSync writes the mutable columns. finished_at is set exactly when the
// status becomes terminal, so the DB owns that invariant.
func (r *repo) UpdateSync(ctx context.Context, s *Sync) (*Sync, error) {
	row := r.pool.QueryRow(ctx, `
UPDATE connector_syncs SET
    status = $2, dataset_id = $3, dataset_version_id = $4, row_count = $5, error = $6,
    finished_at = CASE WHEN $2 IN ('succeeded','failed')
                       THEN COALESCE(finished_at, now()) ELSE finished_at END
WHERE id = $1
RETURNING `+syncCols,
		s.ID, s.Status, s.DatasetID, s.DatasetVersionID, s.RowCount, s.Error)
	out, err := scanSync(row)
	if err != nil {
		return nil, mapDBError(err, "", "connector sync not found")
	}
	return out, nil
}

func (r *repo) ListSyncs(ctx context.Context, p SyncListParams) ([]*Sync, int, error) {
	p.Normalize()
	rows, err := r.pool.Query(ctx, `
SELECT `+syncCols+`
FROM connector_syncs
WHERE connector_id = $1
ORDER BY created_at DESC
LIMIT $2 OFFSET $3`, p.ConnectorID, p.PageSize, p.Offset())
	if err != nil {
		return nil, 0, fmt.Errorf("connector: list syncs: %w", err)
	}
	defer rows.Close()
	out := []*Sync{}
	for rows.Next() {
		s, err := scanSync(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	var total int
	if err := r.pool.QueryRow(ctx,
		`SELECT count(*) FROM connector_syncs WHERE connector_id = $1`, p.ConnectorID).Scan(&total); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

func (r *repo) HasActiveSync(ctx context.Context, connectorID uuid.UUID) (bool, error) {
	var n int
	err := r.pool.QueryRow(ctx, `
SELECT count(*) FROM connector_syncs
WHERE connector_id = $1 AND status IN ('pending', 'running')`, connectorID).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("connector: has active sync: %w", err)
	}
	return n > 0, nil
}
