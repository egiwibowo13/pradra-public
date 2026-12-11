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

// VersionRepository is the persistence boundary for dataset versions.
// It exposes no Update/Delete methods: versions are immutable (P-032).
type VersionRepository interface {
	Create(ctx context.Context, in versionCreateInput) (*Version, error)
	GetByID(ctx context.Context, id uuid.UUID) (*Version, error)
	GetByVersion(ctx context.Context, datasetID uuid.UUID, number int) (*Version, error)
	List(ctx context.Context, p VersionListParams) ([]*Version, int, error)
	CountByDataset(ctx context.Context, datasetID uuid.UUID) (int, error)
}

type versionRepo struct {
	pool *db.Pool
}

// NewVersionRepository builds a pgx-backed VersionRepository on the shared pool.
func NewVersionRepository(pool *db.Pool) VersionRepository {
	return &versionRepo{pool: pool}
}

// versionCreateInput is the internal input carried from the service to the
// repo after the storage copy has been performed.
type versionCreateInput struct {
	DatasetID      uuid.UUID
	VersionNumber  int
	StorageKey     string
	SchemaSnapshot []Column
	RowCount       int64
	SizeBytes      int64
	CreatedBy      *uuid.UUID
}

const verCols = "id, dataset_id, version_number, storage_key, schema_snapshot, row_count, size_bytes, created_by, created_at"

func scanVersion(row pgx.Row) (*Version, error) {
	v := &Version{}
	var schema []byte
	if err := row.Scan(
		&v.ID, &v.DatasetID, &v.VersionNumber, &v.StorageKey,
		&schema, &v.RowCount, &v.SizeBytes, &v.CreatedBy, &v.CreatedAt,
	); err != nil {
		return nil, err
	}
	if len(schema) > 0 && string(schema) != "null" {
		if err := json.Unmarshal(schema, &v.SchemaSnapshot); err != nil {
			return nil, fmt.Errorf("dataset: decode version schema: %w", err)
		}
	}
	return v, nil
}

func mapVersionDBError(err error, notFoundMsg string) error {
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
			return domerr.New(domerr.CodeConflict, "version number already exists for this dataset")
		case "23503":
			return domerr.New(domerr.CodeNotFound, "dataset not found")
		case "P0001": // RAISE EXCEPTION from the immutability trigger
			return domerr.New(domerr.CodeConflict, "dataset versions are immutable")
		}
	}
	return err
}

func (r *versionRepo) Create(ctx context.Context, in versionCreateInput) (*Version, error) {
	schema, err := versionSchemaJSON(in.SchemaSnapshot)
	if err != nil {
		return nil, err
	}
	row := r.pool.QueryRow(ctx, `
INSERT INTO dataset_versions (dataset_id, version_number, storage_key, schema_snapshot, row_count, size_bytes, created_by)
VALUES ($1, $2, $3, $4::jsonb, $5, $6, $7)
RETURNING `+verCols,
		in.DatasetID, in.VersionNumber, in.StorageKey, string(schema),
		in.RowCount, in.SizeBytes, in.CreatedBy)
	v, err := scanVersion(row)
	if err != nil {
		return nil, mapVersionDBError(err, "dataset not found")
	}
	return v, nil
}

func (r *versionRepo) GetByID(ctx context.Context, id uuid.UUID) (*Version, error) {
	row := r.pool.QueryRow(ctx, `
SELECT `+verCols+`
FROM dataset_versions
WHERE id = $1`, id)
	v, err := scanVersion(row)
	if err != nil {
		return nil, mapVersionDBError(err, "dataset version not found")
	}
	return v, nil
}

func (r *versionRepo) GetByVersion(ctx context.Context, datasetID uuid.UUID, number int) (*Version, error) {
	row := r.pool.QueryRow(ctx, `
SELECT `+verCols+`
FROM dataset_versions
WHERE dataset_id = $1 AND version_number = $2`, datasetID, number)
	v, err := scanVersion(row)
	if err != nil {
		return nil, mapVersionDBError(err, "dataset version not found")
	}
	return v, nil
}

func (r *versionRepo) List(ctx context.Context, p VersionListParams) ([]*Version, int, error) {
	p.Normalize()
	rows, err := r.pool.Query(ctx, `
SELECT `+verCols+`
FROM dataset_versions
WHERE dataset_id = $1
ORDER BY version_number DESC
LIMIT $2 OFFSET $3`, p.DatasetID, p.PageSize, p.Offset())
	if err != nil {
		return nil, 0, mapVersionDBError(err, "dataset not found")
	}
	defer rows.Close()
	var out []*Version
	for rows.Next() {
		v, err := scanVersion(rows)
		if err != nil {
			return nil, 0, mapVersionDBError(err, "dataset not found")
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("dataset: list versions: %w", err)
	}
	var total int
	if err := r.pool.QueryRow(ctx,
		`SELECT count(*) FROM dataset_versions WHERE dataset_id = $1`, p.DatasetID).Scan(&total); err != nil {
		return nil, 0, mapVersionDBError(err, "dataset not found")
	}
	return out, total, nil
}

func (r *versionRepo) CountByDataset(ctx context.Context, datasetID uuid.UUID) (int, error) {
	var total int
	if err := r.pool.QueryRow(ctx,
		`SELECT count(*) FROM dataset_versions WHERE dataset_id = $1`, datasetID).Scan(&total); err != nil {
		return 0, mapVersionDBError(err, "dataset not found")
	}
	return total, nil
}
