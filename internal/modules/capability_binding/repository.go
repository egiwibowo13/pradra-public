package capability_binding

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/aiforge/aiforge/internal/pkg/db"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Repository is the persistence boundary for capability bindings.
type Repository interface {
	SetActive(ctx context.Context, in SetActiveInput) (*Binding, error)
	GetActive(ctx context.Context, capabilityID uuid.UUID) (*Binding, error)
	ListByCapability(ctx context.Context, capabilityID uuid.UUID) ([]*Binding, error)
}

type repo struct {
	pool *db.Pool
}

// NewRepository builds a pgx-backed Repository on the shared pool.
func NewRepository(pool *db.Pool) Repository {
	return &repo{pool: pool}
}

const bindCols = "id, capability_id, model_version_id, active, note, version, created_at, updated_at, updated_by"

func scanBinding(row pgx.Row) (*Binding, error) {
	b := &Binding{}
	if err := row.Scan(
		&b.ID, &b.CapabilityID, &b.ModelVersionID, &b.Active, &b.Note,
		&b.Version, &b.CreatedAt, &b.UpdatedAt, &b.UpdatedBy,
	); err != nil {
		return nil, err
	}
	return b, nil
}

func mapDBError(err error, notFoundMsg string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return domerr.New(domerr.CodeNotFound, notFoundMsg)
	}
	return err
}

// SetActive atomically deactivates any currently-active binding for the
// capability and upserts the target (capability, model_version) binding as
// active. The partial unique index guarantees a single active binding. If the
// binding already exists (inactive), it is reactivated and its version bumped.
func (r *repo) SetActive(ctx context.Context, in SetActiveInput) (*Binding, error) {
	var out *Binding
	err := r.pool.InTx(ctx, func(tx pgx.Tx) error {
		// 1. Deactivate the currently active binding for this capability.
		if _, err := tx.Exec(ctx, `
UPDATE capability_bindings SET active = false, updated_at = now()
WHERE capability_id = $1 AND active = true`, in.CapabilityID); err != nil {
			return err
		}
		// 2. Upsert the target binding as active.
		row := tx.QueryRow(ctx, `
INSERT INTO capability_bindings (capability_id, model_version_id, active, note)
VALUES ($1, $2, true, $3)
ON CONFLICT (capability_id, model_version_id) DO UPDATE
SET active = true,
    note = EXCLUDED.note,
    version = capability_bindings.version + 1,
    updated_at = now()
RETURNING `+bindCols, in.CapabilityID, in.ModelVersionID, in.Note)
		b, err := scanBinding(row)
		if err != nil {
			return mapDBError(err, "capability not found")
		}
		out = b
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (r *repo) GetActive(ctx context.Context, capabilityID uuid.UUID) (*Binding, error) {
	row := r.pool.QueryRow(ctx, `
SELECT `+bindCols+`
FROM capability_bindings
WHERE capability_id = $1 AND active = true`, capabilityID)
	b, err := scanBinding(row)
	if err != nil {
		return nil, mapDBError(err, "no active binding for capability")
	}
	return b, nil
}

func (r *repo) ListByCapability(ctx context.Context, capabilityID uuid.UUID) ([]*Binding, error) {
	rows, err := r.pool.Query(ctx, `
SELECT `+bindCols+`
FROM capability_bindings
WHERE capability_id = $1
ORDER BY active DESC, updated_at DESC`, capabilityID)
	if err != nil {
		return nil, mapDBError(err, "capability not found")
	}
	defer rows.Close()

	var out []*Binding
	for rows.Next() {
		b, err := scanBinding(rows)
		if err != nil {
			return nil, mapDBError(err, "capability not found")
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("capability_binding: list: %w", err)
	}
	return out, nil
}
