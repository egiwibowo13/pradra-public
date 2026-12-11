package modeladapter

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

// Repository is the persistence boundary for adapters and capability pins.
type Repository interface {
	Create(ctx context.Context, in UpsertInput, sealedSecret []byte) (*ModelAdapter, error)
	Update(ctx context.Context, id uuid.UUID, in UpsertInput, sealedSecret []byte, replaceSecret bool, updatedBy *uuid.UUID) (*ModelAdapter, error)
	GetByID(ctx context.Context, id uuid.UUID) (*ModelAdapter, error)
	List(ctx context.Context, p ListParams) ([]*ModelAdapter, int, error)
	Delete(ctx context.Context, id uuid.UUID) error

	// GetSecret returns the sealed credential blob, or (nil, nil) when the
	// adapter stores none. The only read path to the ciphertext, kept separate
	// so ordinary adapter reads never carry it.
	GetSecret(ctx context.Context, id uuid.UUID) ([]byte, error)

	// CountBySecretID reports how many adapters reference a central secret
	// store (P-148) entry — the reference-count guard secretstore.Delete
	// consults before allowing a secret to go away.
	CountBySecretID(ctx context.Context, secretID uuid.UUID) (int, error)

	UpsertPin(ctx context.Context, in PinInput, provider Provider, modelIdentifier string) (*Pin, error)
	GetPin(ctx context.Context, capabilityID uuid.UUID, version int) (*Pin, error)
	DeletePin(ctx context.Context, capabilityID uuid.UUID, version int) error
	// AdapterHasPins reports whether any capability version is still pinned to an
	// adapter. The soft delete only clears deleted_at, so the FK's ON DELETE
	// RESTRICT never fires; the service uses this to refuse deleting an adapter a
	// served capability still depends on.
	AdapterHasPins(ctx context.Context, adapterID uuid.UUID) (bool, error)
}

type repo struct {
	pool *db.Pool
}

// NewRepository builds a pgx-backed Repository on the shared pool.
func NewRepository(pool *db.Pool) Repository { return &repo{pool: pool} }

// adapterCols exposes only whether a secret exists — never the ciphertext.
// has_secret is true when either the inline secret or a secret store
// reference (secret_id) is set.
const adapterCols = `id, org_id, name, description, provider, model_identifier,
config, (secret_ciphertext IS NOT NULL OR secret_id IS NOT NULL) AS has_secret, secret_id,
enabled, deprecated, deprecation_note,
created_at, updated_at, created_by, updated_by`

func scanAdapter(row pgx.Row) (*ModelAdapter, error) {
	m := &ModelAdapter{}
	var cfg []byte
	if err := row.Scan(
		&m.ID, &m.OrgID, &m.Name, &m.Description, &m.Provider, &m.ModelIdentifier,
		&cfg, &m.HasSecret, &m.SecretID,
		&m.Enabled, &m.Deprecated, &m.DeprecationNote,
		&m.CreatedAt, &m.UpdatedAt, &m.CreatedBy, &m.UpdatedBy,
	); err != nil {
		return nil, err
	}
	if len(cfg) > 0 && string(cfg) != "null" {
		if err := json.Unmarshal(cfg, &m.Config); err != nil {
			return nil, fmt.Errorf("modeladapter: decode config: %w", err)
		}
	}
	return m, nil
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

func (r *repo) Create(ctx context.Context, in UpsertInput, sealedSecret []byte) (*ModelAdapter, error) {
	cfg, err := json.Marshal(in.Config)
	if err != nil {
		return nil, fmt.Errorf("modeladapter: encode config: %w", err)
	}
	row := r.pool.QueryRow(ctx, `
INSERT INTO model_adapters (
    org_id, name, description, provider, model_identifier, config, secret_ciphertext, secret_id,
    enabled, deprecated, deprecation_note, created_by)
VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, $8, $9, $10, $11, $12)
RETURNING `+adapterCols,
		in.OrgID, in.Name, in.Description, in.Provider, in.ModelIdentifier, string(cfg), sealedSecret, in.SecretID,
		in.Enabled, in.Deprecated, in.DeprecationNote, in.CreatedBy)
	m, err := scanAdapter(row)
	if err != nil {
		return nil, mapDBError(err, "an adapter with this name already exists in this organization", "organization not found")
	}
	return m, nil
}

func (r *repo) Update(ctx context.Context, id uuid.UUID, in UpsertInput, sealedSecret []byte, replaceSecret bool, updatedBy *uuid.UUID) (*ModelAdapter, error) {
	cfg, err := json.Marshal(in.Config)
	if err != nil {
		return nil, fmt.Errorf("modeladapter: encode config: %w", err)
	}
	row := r.pool.QueryRow(ctx, `
UPDATE model_adapters SET
    name = $2, description = $3, provider = $4, model_identifier = $5, config = $6::jsonb,
    secret_ciphertext = CASE WHEN $7 THEN $8 ELSE secret_ciphertext END,
    secret_id = COALESCE($9, secret_id),
    enabled = $10, deprecated = $11, deprecation_note = $12, updated_by = $13
WHERE id = $1 AND deleted_at IS NULL
RETURNING `+adapterCols,
		id, in.Name, in.Description, in.Provider, in.ModelIdentifier, string(cfg),
		replaceSecret, sealedSecret, in.SecretID, in.Enabled, in.Deprecated, in.DeprecationNote, updatedBy)
	m, err := scanAdapter(row)
	if err != nil {
		return nil, mapDBError(err, "an adapter with this name already exists in this organization", "adapter not found")
	}
	return m, nil
}

func (r *repo) GetByID(ctx context.Context, id uuid.UUID) (*ModelAdapter, error) {
	row := r.pool.QueryRow(ctx, `SELECT `+adapterCols+` FROM model_adapters WHERE id = $1 AND deleted_at IS NULL`, id)
	m, err := scanAdapter(row)
	if err != nil {
		return nil, mapDBError(err, "", "adapter not found")
	}
	return m, nil
}

func (r *repo) List(ctx context.Context, p ListParams) ([]*ModelAdapter, int, error) {
	p.Normalize()
	rows, err := r.pool.Query(ctx, `
SELECT `+adapterCols+`
FROM model_adapters
WHERE deleted_at IS NULL AND org_id = $1
ORDER BY created_at DESC
LIMIT $2 OFFSET $3`, p.OrgID, p.PageSize, p.Offset())
	if err != nil {
		return nil, 0, mapDBError(err, "", "organization not found")
	}
	defer rows.Close()
	var out []*ModelAdapter
	for rows.Next() {
		m, err := scanAdapter(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	var total int
	if err := r.pool.QueryRow(ctx,
		`SELECT count(*) FROM model_adapters WHERE deleted_at IS NULL AND org_id = $1`,
		p.OrgID).Scan(&total); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

func (r *repo) Delete(ctx context.Context, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `
UPDATE model_adapters
SET deleted_at = now(), enabled = false
WHERE id = $1 AND deleted_at IS NULL`, id)
	if err != nil {
		// A live pin's ON DELETE RESTRICT FK would raise 23503 only on a hard
		// delete; this is a soft delete, so guard the invariant in the service.
		return mapDBError(err, "", "adapter not found")
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "adapter not found")
	}
	return nil
}

func (r *repo) GetSecret(ctx context.Context, id uuid.UUID) ([]byte, error) {
	var sealed []byte
	err := r.pool.QueryRow(ctx,
		`SELECT secret_ciphertext FROM model_adapters WHERE id = $1 AND deleted_at IS NULL`, id).Scan(&sealed)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domerr.New(domerr.CodeNotFound, "adapter not found")
	}
	if err != nil {
		return nil, fmt.Errorf("modeladapter: get secret: %w", err)
	}
	return sealed, nil
}

func (r *repo) CountBySecretID(ctx context.Context, secretID uuid.UUID) (int, error) {
	var n int
	if err := r.pool.QueryRow(ctx,
		`SELECT count(*) FROM model_adapters WHERE secret_id = $1 AND deleted_at IS NULL`, secretID).Scan(&n); err != nil {
		return 0, fmt.Errorf("modeladapter: count by secret id: %w", err)
	}
	return n, nil
}

const pinCols = `id, capability_id, capability_version, adapter_id, provider, model_identifier,
created_at, updated_at, created_by`

func scanPin(row pgx.Row) (*Pin, error) {
	p := &Pin{}
	if err := row.Scan(
		&p.ID, &p.CapabilityID, &p.CapabilityVersion, &p.AdapterID, &p.Provider, &p.ModelIdentifier,
		&p.CreatedAt, &p.UpdatedAt, &p.CreatedBy,
	); err != nil {
		return nil, err
	}
	return p, nil
}

// UpsertPin sets (or replaces) the pin for a capability version, snapshotting
// the provider + exact model identifier passed in. One row per (capability,
// version): re-pinning updates the snapshot in place.
func (r *repo) UpsertPin(ctx context.Context, in PinInput, provider Provider, modelIdentifier string) (*Pin, error) {
	row := r.pool.QueryRow(ctx, `
INSERT INTO capability_model_pins (capability_id, capability_version, adapter_id, provider, model_identifier, created_by)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (capability_id, capability_version)
DO UPDATE SET adapter_id = EXCLUDED.adapter_id, provider = EXCLUDED.provider,
              model_identifier = EXCLUDED.model_identifier
RETURNING `+pinCols,
		in.CapabilityID, in.CapabilityVersion, in.AdapterID, provider, modelIdentifier, in.CreatedBy)
	p, err := scanPin(row)
	if err != nil {
		return nil, mapDBError(err, "", "capability or adapter not found")
	}
	return p, nil
}

func (r *repo) GetPin(ctx context.Context, capabilityID uuid.UUID, version int) (*Pin, error) {
	row := r.pool.QueryRow(ctx,
		`SELECT `+pinCols+` FROM capability_model_pins WHERE capability_id = $1 AND capability_version = $2`,
		capabilityID, version)
	p, err := scanPin(row)
	if err != nil {
		return nil, mapDBError(err, "", "no model pin for this capability version")
	}
	return p, nil
}

func (r *repo) AdapterHasPins(ctx context.Context, adapterID uuid.UUID) (bool, error) {
	var n int
	if err := r.pool.QueryRow(ctx,
		`SELECT count(*) FROM capability_model_pins WHERE adapter_id = $1`, adapterID).Scan(&n); err != nil {
		return false, fmt.Errorf("modeladapter: adapter has pins: %w", err)
	}
	return n > 0, nil
}

func (r *repo) DeletePin(ctx context.Context, capabilityID uuid.UUID, version int) error {
	tag, err := r.pool.Exec(ctx,
		`DELETE FROM capability_model_pins WHERE capability_id = $1 AND capability_version = $2`,
		capabilityID, version)
	if err != nil {
		return fmt.Errorf("modeladapter: delete pin: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "no model pin for this capability version")
	}
	return nil
}
