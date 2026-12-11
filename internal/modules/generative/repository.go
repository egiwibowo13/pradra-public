package generative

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

// Repository is the persistence boundary for versioned prompts.
type Repository interface {
	// Create inserts a new version (version = max+1 for the capability). When
	// activate is true it becomes the sole active version atomically.
	Create(ctx context.Context, in CreateInput) (*PromptVersion, error)
	GetVersion(ctx context.Context, capabilityID uuid.UUID, version int) (*PromptVersion, error)
	GetActive(ctx context.Context, capabilityID uuid.UUID) (*PromptVersion, error)
	List(ctx context.Context, p ListParams) ([]*PromptVersion, int, error)
	// Activate makes one version the sole active version for its capability.
	Activate(ctx context.Context, capabilityID uuid.UUID, version int) (*PromptVersion, error)
	// Deactivate clears the active version (capability retired / undeployed).
	Deactivate(ctx context.Context, capabilityID uuid.UUID) error
}

type repo struct {
	pool *db.Pool
}

// NewRepository builds a pgx-backed Repository on the shared pool.
func NewRepository(pool *db.Pool) Repository { return &repo{pool: pool} }

const promptCols = `id, capability_id, version, template, system_prompt, generation_config,
active, created_at, updated_at, created_by`

func scanPrompt(row pgx.Row) (*PromptVersion, error) {
	p := &PromptVersion{}
	var cfg []byte
	if err := row.Scan(
		&p.ID, &p.CapabilityID, &p.Version, &p.Template, &p.SystemPrompt, &cfg,
		&p.Active, &p.CreatedAt, &p.UpdatedAt, &p.CreatedBy,
	); err != nil {
		return nil, err
	}
	if len(cfg) > 0 && string(cfg) != "null" {
		if err := json.Unmarshal(cfg, &p.GenerationConfig); err != nil {
			return nil, fmt.Errorf("generative: decode generation_config: %w", err)
		}
	}
	return p, nil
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

func (r *repo) Create(ctx context.Context, in CreateInput) (*PromptVersion, error) {
	cfg, err := json.Marshal(in.GenerationConfig)
	if err != nil {
		return nil, fmt.Errorf("generative: encode generation_config: %w", err)
	}
	var out *PromptVersion
	err = r.pool.InTx(ctx, func(tx pgx.Tx) error {
		// Next version under a row lock over the capability's existing prompts, so
		// two concurrent creates cannot claim the same version number.
		var next int
		if err := tx.QueryRow(ctx,
			`SELECT COALESCE(max(version), 0) + 1 FROM capability_prompts WHERE capability_id = $1 FOR UPDATE`,
			in.CapabilityID).Scan(&next); err != nil {
			return err
		}
		if in.Activate {
			// Only one active version: clear the current one before inserting the
			// new active row (the partial unique index would otherwise reject it).
			if _, err := tx.Exec(ctx,
				`UPDATE capability_prompts SET active = false WHERE capability_id = $1 AND active`,
				in.CapabilityID); err != nil {
				return err
			}
		}
		row := tx.QueryRow(ctx, `
INSERT INTO capability_prompts (capability_id, version, template, system_prompt, generation_config, active, created_by)
VALUES ($1, $2, $3, $4, $5::jsonb, $6, $7)
RETURNING `+promptCols,
			in.CapabilityID, next, in.Template, in.SystemPrompt, string(cfg), in.Activate, in.CreatedBy)
		p, err := scanPrompt(row)
		if err != nil {
			return err
		}
		out = p
		return nil
	})
	if err != nil {
		return nil, mapDBError(err, "prompt version already exists", "capability not found")
	}
	return out, nil
}

func (r *repo) GetVersion(ctx context.Context, capabilityID uuid.UUID, version int) (*PromptVersion, error) {
	row := r.pool.QueryRow(ctx,
		`SELECT `+promptCols+` FROM capability_prompts WHERE capability_id = $1 AND version = $2`,
		capabilityID, version)
	p, err := scanPrompt(row)
	if err != nil {
		return nil, mapDBError(err, "", "prompt version not found")
	}
	return p, nil
}

func (r *repo) GetActive(ctx context.Context, capabilityID uuid.UUID) (*PromptVersion, error) {
	row := r.pool.QueryRow(ctx,
		`SELECT `+promptCols+` FROM capability_prompts WHERE capability_id = $1 AND active`,
		capabilityID)
	p, err := scanPrompt(row)
	if err != nil {
		return nil, mapDBError(err, "", "capability has no active prompt version")
	}
	return p, nil
}

func (r *repo) List(ctx context.Context, p ListParams) ([]*PromptVersion, int, error) {
	p.Normalize()
	rows, err := r.pool.Query(ctx, `
SELECT `+promptCols+`
FROM capability_prompts
WHERE capability_id = $1
ORDER BY version DESC
LIMIT $2 OFFSET $3`, p.CapabilityID, p.PageSize, p.Offset())
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []*PromptVersion
	for rows.Next() {
		pv, err := scanPrompt(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, pv)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	var total int
	if err := r.pool.QueryRow(ctx,
		`SELECT count(*) FROM capability_prompts WHERE capability_id = $1`, p.CapabilityID).Scan(&total); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

func (r *repo) Activate(ctx context.Context, capabilityID uuid.UUID, version int) (*PromptVersion, error) {
	var out *PromptVersion
	err := r.pool.InTx(ctx, func(tx pgx.Tx) error {
		// The target must exist first, so activating a missing version is a clean
		// not-found rather than silently clearing the current active one.
		var exists bool
		if err := tx.QueryRow(ctx,
			`SELECT true FROM capability_prompts WHERE capability_id = $1 AND version = $2`,
			capabilityID, version).Scan(&exists); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`UPDATE capability_prompts SET active = false WHERE capability_id = $1 AND active AND version <> $2`,
			capabilityID, version); err != nil {
			return err
		}
		row := tx.QueryRow(ctx, `
UPDATE capability_prompts SET active = true
WHERE capability_id = $1 AND version = $2
RETURNING `+promptCols, capabilityID, version)
		p, err := scanPrompt(row)
		if err != nil {
			return err
		}
		out = p
		return nil
	})
	if err != nil {
		return nil, mapDBError(err, "", "prompt version not found")
	}
	return out, nil
}

func (r *repo) Deactivate(ctx context.Context, capabilityID uuid.UUID) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE capability_prompts SET active = false WHERE capability_id = $1 AND active`, capabilityID)
	if err != nil {
		return fmt.Errorf("generative: deactivate: %w", err)
	}
	return nil
}
