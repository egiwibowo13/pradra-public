package dataset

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

// Repository is the persistence boundary for datasets.
type Repository interface {
	Create(ctx context.Context, in UploadInput) (*Dataset, error)
	GetByID(ctx context.Context, id uuid.UUID) (*Dataset, error)
	List(ctx context.Context, p ListParams) ([]*Dataset, int, error)
	UpdateStatus(ctx context.Context, id uuid.UUID, status Status) (*Dataset, error)
	UpdateProfile(ctx context.Context, id uuid.UUID, in ProfileUpdate) (*Dataset, error)
	Delete(ctx context.Context, id uuid.UUID) error
}

// ProfileUpdate holds the validation/statistics results persisted by P-031.
type ProfileUpdate struct {
	Status         Status
	SchemaSnapshot []Column
	Statistics     map[string]any
	Validation     map[string]any
	RowCount       int64
}

type repo struct {
	pool *db.Pool
}

// NewRepository builds a pgx-backed Repository on the shared pool.
func NewRepository(pool *db.Pool) Repository {
	return &repo{pool: pool}
}

const dsCols = "id, workspace_id, name, description, source, status, storage_key, format, size_bytes, row_count, schema_snapshot, statistics, validation, is_sample, created_by, version, created_at, updated_at, updated_by, deleted_at"

func scanDataset(row pgx.Row) (*Dataset, error) {
	d := &Dataset{}
	var (
		schema []byte
		stats  []byte
		valid  []byte
	)
	if err := row.Scan(
		&d.ID, &d.WorkspaceID, &d.Name, &d.Description, &d.Source, &d.Status,
		&d.StorageKey, &d.Format, &d.SizeBytes, &d.RowCount,
		&schema, &stats, &valid, &d.IsSample, &d.CreatedBy, &d.Version,
		&d.CreatedAt, &d.UpdatedAt, &d.UpdatedBy, &d.DeletedAt,
	); err != nil {
		return nil, err
	}
	if len(schema) > 0 && string(schema) != "null" {
		if err := json.Unmarshal(schema, &d.SchemaSnapshot); err != nil {
			return nil, fmt.Errorf("dataset: decode schema_snapshot: %w", err)
		}
	}
	if len(stats) > 0 && string(stats) != "null" {
		if err := json.Unmarshal(stats, &d.Statistics); err != nil {
			return nil, fmt.Errorf("dataset: decode statistics: %w", err)
		}
	}
	if len(valid) > 0 && string(valid) != "null" {
		if err := json.Unmarshal(valid, &d.Validation); err != nil {
			return nil, fmt.Errorf("dataset: decode validation: %w", err)
		}
	}
	if d.Statistics == nil {
		d.Statistics = map[string]any{}
	}
	if d.Validation == nil {
		d.Validation = map[string]any{}
	}
	return d, nil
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

func (r *repo) Create(ctx context.Context, in UploadInput) (*Dataset, error) {
	row := r.pool.QueryRow(ctx, `
INSERT INTO datasets (workspace_id, name, description, source, status, storage_key, format, size_bytes, is_sample, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
RETURNING `+dsCols,
		in.WorkspaceID, in.Name, in.Description, in.Source, StatusUploaded,
		in.StorageKey, in.Format, in.SizeBytes, in.IsSample, in.CreatedBy)
	d, err := scanDataset(row)
	if err != nil {
		return nil, mapDBError(err, "dataset name already exists in this workspace", "workspace not found")
	}
	return d, nil
}

func (r *repo) GetByID(ctx context.Context, id uuid.UUID) (*Dataset, error) {
	row := r.pool.QueryRow(ctx, `
SELECT `+dsCols+`
FROM datasets
WHERE id = $1 AND deleted_at IS NULL`, id)
	d, err := scanDataset(row)
	if err != nil {
		return nil, mapDBError(err, "", "dataset not found")
	}
	return d, nil
}

func (r *repo) List(ctx context.Context, p ListParams) ([]*Dataset, int, error) {
	p.Normalize()
	var (
		rows pgx.Rows
		err  error
	)
	if p.Status != "" {
		rows, err = r.pool.Query(ctx, `
SELECT `+dsCols+`
FROM datasets
WHERE deleted_at IS NULL AND workspace_id = $1 AND status = $2
ORDER BY created_at DESC
LIMIT $3 OFFSET $4`, p.WorkspaceID, p.Status, p.PageSize, p.Offset())
	} else {
		rows, err = r.pool.Query(ctx, `
SELECT `+dsCols+`
FROM datasets
WHERE deleted_at IS NULL AND workspace_id = $1
ORDER BY created_at DESC
LIMIT $2 OFFSET $3`, p.WorkspaceID, p.PageSize, p.Offset())
	}
	if err != nil {
		return nil, 0, mapDBError(err, "", "workspace not found")
	}
	defer rows.Close()

	var out []*Dataset
	for rows.Next() {
		d, err := scanDataset(rows)
		if err != nil {
			return nil, 0, mapDBError(err, "", "workspace not found")
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapDBError(err, "", "workspace not found")
	}

	var total int
	if p.Status != "" {
		err = r.pool.QueryRow(ctx,
			`SELECT count(*) FROM datasets WHERE deleted_at IS NULL AND workspace_id = $1 AND status = $2`,
			p.WorkspaceID, p.Status).Scan(&total)
	} else {
		err = r.pool.QueryRow(ctx,
			`SELECT count(*) FROM datasets WHERE deleted_at IS NULL AND workspace_id = $1`,
			p.WorkspaceID).Scan(&total)
	}
	if err != nil {
		return nil, 0, mapDBError(err, "", "workspace not found")
	}
	return out, total, nil
}

func (r *repo) UpdateStatus(ctx context.Context, id uuid.UUID, status Status) (*Dataset, error) {
	row := r.pool.QueryRow(ctx, `
UPDATE datasets
SET status = $1
WHERE id = $2 AND deleted_at IS NULL
RETURNING `+dsCols, status, id)
	d, err := scanDataset(row)
	if err != nil {
		return nil, mapDBError(err, "", "dataset not found")
	}
	return d, nil
}

func (r *repo) UpdateProfile(ctx context.Context, id uuid.UUID, in ProfileUpdate) (*Dataset, error) {
	schema, err := json.Marshal(in.SchemaSnapshot)
	if err != nil {
		return nil, fmt.Errorf("dataset: marshal schema: %w", err)
	}
	stats, err := json.Marshal(in.Statistics)
	if err != nil {
		return nil, fmt.Errorf("dataset: marshal statistics: %w", err)
	}
	valid, err := json.Marshal(in.Validation)
	if err != nil {
		return nil, fmt.Errorf("dataset: marshal validation: %w", err)
	}
	row := r.pool.QueryRow(ctx, `
UPDATE datasets
SET status = $1, schema_snapshot = $2::jsonb, statistics = $3::jsonb, validation = $4::jsonb, row_count = $5
WHERE id = $6 AND deleted_at IS NULL
RETURNING `+dsCols,
		in.Status, string(schema), string(stats), string(valid), in.RowCount, id)
	d, err := scanDataset(row)
	if err != nil {
		return nil, mapDBError(err, "", "dataset not found")
	}
	return d, nil
}

func (r *repo) Delete(ctx context.Context, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `
UPDATE datasets
SET status = $1, deleted_at = now()
WHERE id = $2 AND deleted_at IS NULL`, StatusDeprecated, id)
	if err != nil {
		return mapDBError(err, "", "dataset not found")
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "dataset not found")
	}
	return nil
}
