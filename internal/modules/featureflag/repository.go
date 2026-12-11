package featureflag

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/aiforge/aiforge/internal/pkg/db"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Repository is the persistence boundary for the flag catalog and per-org
// overrides.
type Repository interface {
	// DefineFlag upserts a catalog entry by key (create or update definition).
	DefineFlag(ctx context.Context, in DefineInput) (*Flag, error)
	// GetFlag returns a catalog entry by key.
	GetFlag(ctx context.Context, key string) (*Flag, error)
	// ListFlags returns every live catalog entry, ordered by key.
	ListFlags(ctx context.Context) ([]*Flag, error)
	// DeleteFlag soft-deletes a catalog entry.
	DeleteFlag(ctx context.Context, key string) error

	// GetOverride returns an org's override value for a key, or (nil, nil) when
	// none is set.
	GetOverride(ctx context.Context, orgID uuid.UUID, key string) (json.RawMessage, error)
	// ListOverrides returns every override an org has set, keyed by flag key.
	ListOverrides(ctx context.Context, orgID uuid.UUID) (map[string]json.RawMessage, error)
	// SetOverride upserts an org's override value for a key.
	SetOverride(ctx context.Context, orgID uuid.UUID, key string, value json.RawMessage, by *uuid.UUID) error
	// DeleteOverride removes an org's override (revert to default). Returns
	// CodeNotFound when no override existed.
	DeleteOverride(ctx context.Context, orgID uuid.UUID, key string) error
}

type repo struct {
	pool *db.Pool
}

// NewRepository builds a pgx-backed Repository on the shared pool.
func NewRepository(pool *db.Pool) Repository { return &repo{pool: pool} }

const flagCols = `id, key, type, default_value, description, created_at, updated_at`

func scanFlag(row pgx.Row) (*Flag, error) {
	f := &Flag{}
	var def []byte
	if err := row.Scan(&f.ID, &f.Key, &f.Type, &def, &f.Description, &f.CreatedAt, &f.UpdatedAt); err != nil {
		return nil, err
	}
	f.DefaultValue = json.RawMessage(def)
	return f, nil
}

func (r *repo) DefineFlag(ctx context.Context, in DefineInput) (*Flag, error) {
	// Upsert on the key. A re-define updates type/default/description in place so
	// the same key keeps its id and override rows.
	row := r.pool.QueryRow(ctx, `
		INSERT INTO feature_flags (key, type, default_value, description)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (key)
		DO UPDATE SET type = EXCLUDED.type,
		              default_value = EXCLUDED.default_value,
		              description = EXCLUDED.description
		RETURNING `+flagCols,
		in.Key, in.Type, db.JSONB([]byte(in.DefaultValue)), in.Description)
	return scanFlag(row)
}

func (r *repo) GetFlag(ctx context.Context, key string) (*Flag, error) {
	row := r.pool.QueryRow(ctx,
		`SELECT `+flagCols+` FROM feature_flags WHERE key = $1`, key)
	f, err := scanFlag(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domerr.New(domerr.CodeNotFound, "feature flag not found: "+key)
	}
	if err != nil {
		return nil, fmt.Errorf("featureflag: get flag: %w", err)
	}
	return f, nil
}

func (r *repo) ListFlags(ctx context.Context) ([]*Flag, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT `+flagCols+` FROM feature_flags ORDER BY key`)
	if err != nil {
		return nil, fmt.Errorf("featureflag: list flags: %w", err)
	}
	defer rows.Close()
	var out []*Flag
	for rows.Next() {
		f, err := scanFlag(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (r *repo) DeleteFlag(ctx context.Context, key string) error {
	// Hard delete: ON DELETE CASCADE purges the flag's org overrides with it.
	tag, err := r.pool.Exec(ctx, `DELETE FROM feature_flags WHERE key = $1`, key)
	if err != nil {
		return fmt.Errorf("featureflag: delete flag: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "feature flag not found: "+key)
	}
	return nil
}

func (r *repo) GetOverride(ctx context.Context, orgID uuid.UUID, key string) (json.RawMessage, error) {
	var val []byte
	err := r.pool.QueryRow(ctx,
		`SELECT value FROM org_feature_flags WHERE org_id = $1 AND flag_key = $2`, orgID, key).Scan(&val)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("featureflag: get override: %w", err)
	}
	return json.RawMessage(val), nil
}

func (r *repo) ListOverrides(ctx context.Context, orgID uuid.UUID) (map[string]json.RawMessage, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT flag_key, value FROM org_feature_flags WHERE org_id = $1`, orgID)
	if err != nil {
		return nil, fmt.Errorf("featureflag: list overrides: %w", err)
	}
	defer rows.Close()
	out := map[string]json.RawMessage{}
	for rows.Next() {
		var k string
		var v []byte
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = json.RawMessage(v)
	}
	return out, rows.Err()
}

func (r *repo) SetOverride(ctx context.Context, orgID uuid.UUID, key string, value json.RawMessage, by *uuid.UUID) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO org_feature_flags (org_id, flag_key, value, created_by, updated_by)
		VALUES ($1, $2, $3, $4, $4)
		ON CONFLICT (org_id, flag_key)
		DO UPDATE SET value = EXCLUDED.value, updated_by = EXCLUDED.updated_by`,
		orgID, key, db.JSONB([]byte(value)), by)
	if err != nil {
		return fmt.Errorf("featureflag: set override: %w", err)
	}
	return nil
}

func (r *repo) DeleteOverride(ctx context.Context, orgID uuid.UUID, key string) error {
	tag, err := r.pool.Exec(ctx,
		`DELETE FROM org_feature_flags WHERE org_id = $1 AND flag_key = $2`, orgID, key)
	if err != nil {
		return fmt.Errorf("featureflag: delete override: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "no override set for flag: "+key)
	}
	return nil
}
