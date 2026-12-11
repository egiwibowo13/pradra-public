package feature_engineering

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

// Repository is the persistence boundary for feature sets.
type Repository interface {
	Create(ctx context.Context, in CreateInput) (*FeatureSet, error)
	GetByID(ctx context.Context, id uuid.UUID) (*FeatureSet, error)
	List(ctx context.Context, p ListParams) ([]*FeatureSet, int, error)
	Update(ctx context.Context, id uuid.UUID, in UpdateInput) (*FeatureSet, error)
	Delete(ctx context.Context, id uuid.UUID) error
}

type repo struct {
	pool *db.Pool
}

// NewRepository builds a pgx-backed Repository on the shared pool.
func NewRepository(pool *db.Pool) Repository {
	return &repo{pool: pool}
}

const fsCols = "id, dataset_version_id, name, description, features, target_column, problem_type, status, version, created_at, updated_at, updated_by, deleted_at"

func scanFeatureSet(row pgx.Row) (*FeatureSet, error) {
	f := &FeatureSet{}
	var feat []byte
	if err := row.Scan(
		&f.ID, &f.DatasetVersionID, &f.Name, &f.Description, &feat,
		&f.TargetColumn, &f.ProblemType, &f.Status, &f.Version,
		&f.CreatedAt, &f.UpdatedAt, &f.UpdatedBy, &f.DeletedAt,
	); err != nil {
		return nil, err
	}
	if len(feat) > 0 && string(feat) != "null" {
		if err := json.Unmarshal(feat, &f.Features); err != nil {
			return nil, fmt.Errorf("feature_engineering: decode features: %w", err)
		}
	}
	if f.Features == nil {
		f.Features = []Feature{}
	}
	return f, nil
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

func (r *repo) Create(ctx context.Context, in CreateInput) (*FeatureSet, error) {
	feat, err := MarshalableFeatures(in.Features)
	if err != nil {
		return nil, err
	}
	row := r.pool.QueryRow(ctx, `
INSERT INTO feature_sets (dataset_version_id, name, description, features, target_column, problem_type, status)
VALUES ($1, $2, $3, $4::jsonb, $5, $6, $7)
RETURNING `+fsCols,
		in.DatasetVersionID, in.Name, in.Description, string(feat),
		in.TargetColumn, in.ProblemType, StatusDraft)
	f, err := scanFeatureSet(row)
	if err != nil {
		return nil, mapDBError(err, "feature set name already exists for this dataset version", "dataset version not found")
	}
	return f, nil
}

func (r *repo) GetByID(ctx context.Context, id uuid.UUID) (*FeatureSet, error) {
	row := r.pool.QueryRow(ctx, `
SELECT `+fsCols+`
FROM feature_sets
WHERE id = $1 AND deleted_at IS NULL`, id)
	f, err := scanFeatureSet(row)
	if err != nil {
		return nil, mapDBError(err, "", "feature set not found")
	}
	return f, nil
}

func (r *repo) List(ctx context.Context, p ListParams) ([]*FeatureSet, int, error) {
	p.Normalize()
	var (
		rows pgx.Rows
		err  error
	)
	switch {
	case p.DatasetVersionID != (uuid.UUID{}):
		rows, err = r.pool.Query(ctx, `
SELECT `+fsCols+`
FROM feature_sets
WHERE deleted_at IS NULL AND dataset_version_id = $1
ORDER BY created_at DESC
LIMIT $2 OFFSET $3`, p.DatasetVersionID, p.PageSize, p.Offset())
	case p.DatasetID != (uuid.UUID{}):
		// Join via dataset_versions to filter by dataset family.
		rows, err = r.pool.Query(ctx, `
SELECT `+fsColsJoin()+`
FROM feature_sets f
JOIN dataset_versions v ON v.id = f.dataset_version_id
WHERE f.deleted_at IS NULL AND v.dataset_id = $1
ORDER BY f.created_at DESC
LIMIT $2 OFFSET $3`, p.DatasetID, p.PageSize, p.Offset())
	default:
		rows, err = r.pool.Query(ctx, `
SELECT `+fsCols+`
FROM feature_sets
WHERE deleted_at IS NULL
ORDER BY created_at DESC
LIMIT $1 OFFSET $2`, p.PageSize, p.Offset())
	}
	if err != nil {
		return nil, 0, mapDBError(err, "", "dataset version not found")
	}
	defer rows.Close()

	var out []*FeatureSet
	for rows.Next() {
		f, err := scanFeatureSet(rows)
		if err != nil {
			return nil, 0, mapDBError(err, "", "dataset version not found")
		}
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapDBError(err, "", "dataset version not found")
	}

	var total int
	switch {
	case p.DatasetVersionID != (uuid.UUID{}):
		err = r.pool.QueryRow(ctx,
			`SELECT count(*) FROM feature_sets WHERE deleted_at IS NULL AND dataset_version_id = $1`,
			p.DatasetVersionID).Scan(&total)
	case p.DatasetID != (uuid.UUID{}):
		err = r.pool.QueryRow(ctx, `
SELECT count(*) FROM feature_sets f
JOIN dataset_versions v ON v.id = f.dataset_version_id
WHERE f.deleted_at IS NULL AND v.dataset_id = $1`, p.DatasetID).Scan(&total)
	default:
		err = r.pool.QueryRow(ctx,
			`SELECT count(*) FROM feature_sets WHERE deleted_at IS NULL`).Scan(&total)
	}
	if err != nil {
		return nil, 0, mapDBError(err, "", "dataset version not found")
	}
	return out, total, nil
}

// fsColsJoin returns the column list prefixed with `f.` for joins.
func fsColsJoin() string {
	return "f.id, f.dataset_version_id, f.name, f.description, f.features, f.target_column, f.problem_type, f.status, f.version, f.created_at, f.updated_at, f.updated_by, f.deleted_at"
}

func (r *repo) Update(ctx context.Context, id uuid.UUID, in UpdateInput) (*FeatureSet, error) {
	sets := []string{}
	args := []any{}
	n := 1
	if in.Name != nil {
		sets = append(sets, fmt.Sprintf("name = $%d", n))
		args = append(args, *in.Name)
		n++
	}
	if in.Description != nil {
		sets = append(sets, fmt.Sprintf("description = $%d", n))
		args = append(args, *in.Description)
		n++
	}
	if in.Features != nil {
		feat, err := MarshalableFeatures(*in.Features)
		if err != nil {
			return nil, err
		}
		sets = append(sets, fmt.Sprintf("features = $%d::jsonb", n))
		args = append(args, string(feat))
		n++
	}
	if in.TargetColumn != nil {
		sets = append(sets, fmt.Sprintf("target_column = $%d", n))
		args = append(args, *in.TargetColumn)
		n++
	}
	if in.ProblemType != nil {
		sets = append(sets, fmt.Sprintf("problem_type = $%d", n))
		args = append(args, *in.ProblemType)
		n++
	}
	if in.Status != nil {
		sets = append(sets, fmt.Sprintf("status = $%d", n))
		args = append(args, *in.Status)
		n++
	}
	if len(sets) == 0 {
		return r.GetByID(ctx, id)
	}
	args = append(args, id)
	idIdx := n
	q := fmt.Sprintf(`
UPDATE feature_sets
SET %s
WHERE id = $%d AND deleted_at IS NULL
RETURNING `+fsCols, joinStrings(sets, ", "), idIdx)
	row := r.pool.QueryRow(ctx, q, args...)
	f, err := scanFeatureSet(row)
	if err != nil {
		return nil, mapDBError(err, "feature set name already exists for this dataset version", "feature set not found")
	}
	return f, nil
}

func (r *repo) Delete(ctx context.Context, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `
UPDATE feature_sets
SET status = $1, deleted_at = now()
WHERE id = $2 AND deleted_at IS NULL`, StatusDeprecated, id)
	if err != nil {
		return mapDBError(err, "", "feature set not found")
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "feature set not found")
	}
	return nil
}

func joinStrings(ss []string, sep string) string {
	out := ""
	for i, s := range ss {
		if i > 0 {
			out += sep
		}
		out += s
	}
	return out
}
