package feature_engineering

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

// VersionRepository is the persistence boundary for feature set versions.
// It exposes no Update/Delete methods: versions are immutable (P-034).
type VersionRepository interface {
	Create(ctx context.Context, in fsVersionCreateInput) (*FeatureSetVersion, error)
	GetByID(ctx context.Context, id uuid.UUID) (*FeatureSetVersion, error)
	List(ctx context.Context, p FeatureSetVersionListParams) ([]*FeatureSetVersion, int, error)
	CountByFeatureSet(ctx context.Context, featureSetID uuid.UUID) (int, error)
}

type versionRepo struct {
	pool *db.Pool
}

// NewVersionRepository builds a pgx-backed VersionRepository on the shared pool.
func NewVersionRepository(pool *db.Pool) VersionRepository {
	return &versionRepo{pool: pool}
}

// fsVersionCreateInput is the internal input carried from the service to the
// repo after the materialized output has been uploaded to storage.
type fsVersionCreateInput struct {
	FeatureSetID     uuid.UUID
	VersionNumber    int
	DatasetVersionID uuid.UUID
	StorageKey       string
	RowCount         int64
	SizeBytes        int64
	ConfigSnapshot   map[string]any
	TransformProgram map[string]any
	ReferenceTime    time.Time
	CreatedBy        *uuid.UUID
}

const fsvCols = "id, feature_set_id, version_number, dataset_version_id, storage_key, row_count, size_bytes, config_snapshot, transform_program, reference_time, created_by, created_at"

func scanFeatureSetVersion(row pgx.Row) (*FeatureSetVersion, error) {
	v := &FeatureSetVersion{}
	var cfg, prog []byte
	if err := row.Scan(
		&v.ID, &v.FeatureSetID, &v.VersionNumber, &v.DatasetVersionID,
		&v.StorageKey, &v.RowCount, &v.SizeBytes, &cfg, &prog, &v.ReferenceTime,
		&v.CreatedBy, &v.CreatedAt,
	); err != nil {
		return nil, err
	}
	if len(cfg) > 0 && string(cfg) != "null" {
		if err := json.Unmarshal(cfg, &v.ConfigSnapshot); err != nil {
			return nil, fmt.Errorf("feature_engineering: decode config snapshot: %w", err)
		}
	}
	if v.ConfigSnapshot == nil {
		v.ConfigSnapshot = map[string]any{}
	}
	if len(prog) > 0 && string(prog) != "null" {
		if err := json.Unmarshal(prog, &v.TransformProgram); err != nil {
			return nil, fmt.Errorf("feature_engineering: decode transform program: %w", err)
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
			return domerr.New(domerr.CodeConflict, "version number already exists for this feature set")
		case "23503":
			return domerr.New(domerr.CodeNotFound, "feature set not found")
		case "P0001":
			return domerr.New(domerr.CodeConflict, "feature set versions are immutable")
		}
	}
	return err
}

func (r *versionRepo) Create(ctx context.Context, in fsVersionCreateInput) (*FeatureSetVersion, error) {
	cfg, err := json.Marshal(in.ConfigSnapshot)
	if err != nil {
		return nil, fmt.Errorf("feature_engineering: marshal config snapshot: %w", err)
	}
	if len(cfg) == 0 {
		cfg = []byte("{}")
	}
	prog, err := json.Marshal(in.TransformProgram)
	if err != nil {
		return nil, fmt.Errorf("feature_engineering: marshal transform program: %w", err)
	}
	if len(prog) == 0 || string(prog) == "null" {
		prog = []byte("{}")
	}
	var refTime *time.Time
	if !in.ReferenceTime.IsZero() {
		t := in.ReferenceTime.UTC()
		refTime = &t
	}
	row := r.pool.QueryRow(ctx, `
INSERT INTO feature_set_versions (feature_set_id, version_number, dataset_version_id, storage_key, row_count, size_bytes, config_snapshot, transform_program, reference_time, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8::jsonb, $9, $10)
RETURNING `+fsvCols,
		in.FeatureSetID, in.VersionNumber, in.DatasetVersionID, in.StorageKey,
		in.RowCount, in.SizeBytes, string(cfg), string(prog), refTime, in.CreatedBy)
	v, err := scanFeatureSetVersion(row)
	if err != nil {
		return nil, mapVersionDBError(err, "feature set not found")
	}
	return v, nil
}

func (r *versionRepo) GetByID(ctx context.Context, id uuid.UUID) (*FeatureSetVersion, error) {
	row := r.pool.QueryRow(ctx, `
SELECT `+fsvCols+`
FROM feature_set_versions
WHERE id = $1`, id)
	v, err := scanFeatureSetVersion(row)
	if err != nil {
		return nil, mapVersionDBError(err, "feature set version not found")
	}
	return v, nil
}

func (r *versionRepo) List(ctx context.Context, p FeatureSetVersionListParams) ([]*FeatureSetVersion, int, error) {
	p.Normalize()
	rows, err := r.pool.Query(ctx, `
SELECT `+fsvCols+`
FROM feature_set_versions
WHERE feature_set_id = $1
ORDER BY version_number DESC
LIMIT $2 OFFSET $3`, p.FeatureSetID, p.PageSize, p.Offset())
	if err != nil {
		return nil, 0, mapVersionDBError(err, "feature set not found")
	}
	defer rows.Close()
	var out []*FeatureSetVersion
	for rows.Next() {
		v, err := scanFeatureSetVersion(rows)
		if err != nil {
			return nil, 0, mapVersionDBError(err, "feature set not found")
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("feature_engineering: list versions: %w", err)
	}
	var total int
	if err := r.pool.QueryRow(ctx,
		`SELECT count(*) FROM feature_set_versions WHERE feature_set_id = $1`, p.FeatureSetID).Scan(&total); err != nil {
		return nil, 0, mapVersionDBError(err, "feature set not found")
	}
	return out, total, nil
}

func (r *versionRepo) CountByFeatureSet(ctx context.Context, featureSetID uuid.UUID) (int, error) {
	var total int
	if err := r.pool.QueryRow(ctx,
		`SELECT count(*) FROM feature_set_versions WHERE feature_set_id = $1`, featureSetID).Scan(&total); err != nil {
		return 0, mapVersionDBError(err, "feature set not found")
	}
	return total, nil
}
