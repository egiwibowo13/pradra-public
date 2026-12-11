package agenttool

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Persistence for app-context descriptors (P-206). They live in this module
// because everything they reference — pinned tools, the prefetch tool — is a
// registry row, and because grounding runs through this module's own Dispatch.

const descriptorCols = `id, org_id, context_type, scope, pinned_tools,
prefetch_tool, prefetch_args, digest_fields, digest_max_chars,
created_at, updated_at, created_by, updated_by`

func scanDescriptor(row pgx.Row) (*ContextDescriptor, error) {
	d := &ContextDescriptor{}
	var args, fields []byte
	if err := row.Scan(
		&d.ID, &d.OrgID, &d.ContextType, &d.Scope, &d.PinnedTools,
		&d.PrefetchTool, &args, &fields, &d.DigestMaxChars,
		&d.CreatedAt, &d.UpdatedAt, &d.CreatedBy, &d.UpdatedBy,
	); err != nil {
		return nil, err
	}
	d.PrefetchArgs = map[string]any{}
	if len(args) > 0 && string(args) != "null" {
		if err := json.Unmarshal(args, &d.PrefetchArgs); err != nil {
			return nil, fmt.Errorf("agenttool: decode prefetch_args: %w", err)
		}
	}
	if len(fields) > 0 && string(fields) != "null" {
		if err := json.Unmarshal(fields, &d.DigestFields); err != nil {
			return nil, fmt.Errorf("agenttool: decode digest_fields: %w", err)
		}
	}
	return d, nil
}

// UpsertDescriptor writes a descriptor, replacing one of the same context type.
// Re-registration on every deploy is the expected pattern (code-first setup), so
// the write has to be idempotent by name rather than by id.
func (r *repo) UpsertDescriptor(ctx context.Context, in DescriptorInput) (*ContextDescriptor, error) {
	args, err := json.Marshal(orEmptyMap(in.PrefetchArgs))
	if err != nil {
		return nil, fmt.Errorf("agenttool: encode prefetch_args: %w", err)
	}
	fields, err := json.Marshal(orEmptyFields(in.DigestFields))
	if err != nil {
		return nil, fmt.Errorf("agenttool: encode digest_fields: %w", err)
	}
	row := r.pool.QueryRow(ctx, `
INSERT INTO app_context_descriptors
    (org_id, context_type, scope, pinned_tools, prefetch_tool, prefetch_args,
     digest_fields, digest_max_chars, created_by, updated_by)
VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7::jsonb, $8, $9, $9)
ON CONFLICT (org_id, lower(context_type)) WHERE deleted_at IS NULL
DO UPDATE SET
    scope = EXCLUDED.scope,
    pinned_tools = EXCLUDED.pinned_tools,
    prefetch_tool = EXCLUDED.prefetch_tool,
    prefetch_args = EXCLUDED.prefetch_args,
    digest_fields = EXCLUDED.digest_fields,
    digest_max_chars = EXCLUDED.digest_max_chars,
    updated_by = EXCLUDED.updated_by
RETURNING `+descriptorCols,
		in.OrgID, in.ContextType, string(in.Scope), stringsOrEmpty(in.PinnedTools),
		in.PrefetchTool, string(args), string(fields), in.DigestMaxChars, in.ActorID)
	d, err := scanDescriptor(row)
	if err != nil {
		return nil, mapDBError(err, "a descriptor for this context type already exists", "organization not found")
	}
	return d, nil
}

// GetDescriptor resolves one by context type. Not-found is the normal path for
// an unknown type, so the caller treats it as "no grounding", not an error.
func (r *repo) GetDescriptor(ctx context.Context, orgID uuid.UUID, contextType string) (*ContextDescriptor, error) {
	row := r.pool.QueryRow(ctx, `
SELECT `+descriptorCols+` FROM app_context_descriptors
WHERE org_id = $1 AND lower(context_type) = lower($2) AND deleted_at IS NULL`, orgID, contextType)
	d, err := scanDescriptor(row)
	if err != nil {
		return nil, mapDBError(err, "", "app context descriptor not found")
	}
	return d, nil
}

// ListDescriptors returns an org's descriptors, by context type.
func (r *repo) ListDescriptors(ctx context.Context, orgID uuid.UUID) ([]*ContextDescriptor, error) {
	rows, err := r.pool.Query(ctx, `
SELECT `+descriptorCols+` FROM app_context_descriptors
WHERE org_id = $1 AND deleted_at IS NULL
ORDER BY lower(context_type)`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*ContextDescriptor
	for rows.Next() {
		d, err := scanDescriptor(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// DeleteDescriptor soft-deletes one by context type.
func (r *repo) DeleteDescriptor(ctx context.Context, orgID uuid.UUID, contextType string) error {
	tag, err := r.pool.Exec(ctx, `
UPDATE app_context_descriptors SET deleted_at = now()
WHERE org_id = $1 AND lower(context_type) = lower($2) AND deleted_at IS NULL`, orgID, contextType)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "app context descriptor not found")
	}
	return nil
}

func orEmptyMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

func orEmptyFields(f []DigestField) []DigestField {
	if f == nil {
		return []DigestField{}
	}
	return f
}
