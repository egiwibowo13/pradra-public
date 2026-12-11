package model_registry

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

// maxVersionRetries bounds the retry loop for the auto-increment version
// race: two concurrent registrations for the same (workspace_id, name) can
// compute the same next version under READ COMMITTED; the UNIQUE constraint
// rejects the loser, which retries with a fresh MAX.
const maxVersionRetries = 5

// Repository is the persistence boundary for models.
type Repository interface {
	Create(ctx context.Context, in RegisterCandidateInput) (*Model, error)
	GetByID(ctx context.Context, id uuid.UUID) (*Model, error)
	List(ctx context.Context, p ListParams) ([]*Model, int, error)
	// UpdateStage transitions the stage optimistically: it only applies when
	// the current stage equals from, returning a conflict otherwise.
	UpdateStage(ctx context.Context, id uuid.UUID, from, to Stage) (*Model, error)
	CreatePromotion(ctx context.Context, in PromotionInput) (*Promotion, error)
	ListPromotionsByModel(ctx context.Context, modelID uuid.UUID) ([]*Promotion, error)
	// ListActivationsByCapability returns activate/rollback promotions for a
	// capability, newest first, for rollback history walks.
	ListActivationsByCapability(ctx context.Context, capabilityID uuid.UUID) ([]*Promotion, error)
}

type repo struct {
	pool *db.Pool
}

// NewRepository builds a pgx-backed Repository on the shared pool.
func NewRepository(pool *db.Pool) Repository {
	return &repo{pool: pool}
}

const modelCols = "id, workspace_id, name, version, stage, experiment_id, feature_set_version_id, algorithm, artifact_ref, created_by, created_at, updated_at"

func scanModel(row pgx.Row) (*Model, error) {
	m := &Model{}
	if err := row.Scan(
		&m.ID, &m.WorkspaceID, &m.Name, &m.Version, &m.Stage,
		&m.ExperimentID, &m.FeatureSetVersionID, &m.Algorithm, &m.ArtifactRef,
		&m.CreatedBy, &m.CreatedAt, &m.UpdatedAt,
	); err != nil {
		return nil, err
	}
	return m, nil
}

func mapDBError(err error, notFoundMsg string) error {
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
			return domerr.New(domerr.CodeConflict, "version already exists for this workspace and name")
		case "23503":
			return domerr.New(domerr.CodeNotFound, "workspace, experiment, or feature set version not found")
		}
	}
	return err
}

// Create registers a candidate, computing the next version for
// (workspace_id, name) atomically via MAX(version)+1 in the same INSERT
// statement, retrying on a UNIQUE-constraint race.
func (r *repo) Create(ctx context.Context, in RegisterCandidateInput) (*Model, error) {
	var (
		m   *Model
		err error
	)
	for attempt := 0; attempt < maxVersionRetries; attempt++ {
		row := r.pool.QueryRow(ctx, `
INSERT INTO models (workspace_id, name, version, stage, experiment_id, feature_set_version_id, algorithm, artifact_ref, created_by)
SELECT $1, $2, COALESCE(MAX(version), 0) + 1, $3, $4, $5, $6, $7, $8
FROM models
WHERE workspace_id = $1 AND name = $2
RETURNING `+modelCols,
			in.WorkspaceID, in.Name, StageCandidate,
			in.ExperimentID, in.FeatureSetVersionID, in.Algorithm, in.ArtifactRef, in.CreatedBy)
		m, err = scanModel(row)
		if err == nil {
			return m, nil
		}
		mapped := mapDBError(err, "")
		de := domerr.As(mapped)
		if de == nil || de.Code != domerr.CodeConflict {
			return nil, mapped
		}
		// Conflict: another registration took this version number. Retry.
	}
	return nil, fmt.Errorf("model_registry: exhausted retries computing next version: %w", err)
}

func (r *repo) GetByID(ctx context.Context, id uuid.UUID) (*Model, error) {
	row := r.pool.QueryRow(ctx, `
SELECT `+modelCols+`
FROM models
WHERE id = $1`, id)
	m, err := scanModel(row)
	if err != nil {
		return nil, mapDBError(err, "model not found")
	}
	return m, nil
}

func (r *repo) List(ctx context.Context, p ListParams) ([]*Model, int, error) {
	p.Normalize()
	where := []string{"1=1"}
	args := []any{}
	n := 1
	if p.WorkspaceID != (uuid.UUID{}) {
		where = append(where, fmt.Sprintf("workspace_id = $%d", n))
		args = append(args, p.WorkspaceID)
		n++
	}
	if p.Name != "" {
		where = append(where, fmt.Sprintf("name = $%d", n))
		args = append(args, p.Name)
		n++
	}
	if p.Stage != "" {
		where = append(where, fmt.Sprintf("stage = $%d", n))
		args = append(args, p.Stage)
		n++
	}
	if p.Algorithm != "" {
		where = append(where, fmt.Sprintf("algorithm = $%d", n))
		args = append(args, p.Algorithm)
		n++
	}
	args = append(args, p.PageSize, p.Offset())
	limitIdx := n
	offsetIdx := n + 1
	whereClause := joinStrings(where, " AND ")
	q := fmt.Sprintf(`
SELECT %s
FROM models
WHERE %s
ORDER BY name ASC, version DESC
LIMIT $%d OFFSET $%d`, modelCols, whereClause, limitIdx, offsetIdx)
	rows, err := r.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, 0, mapDBError(err, "")
	}
	defer rows.Close()
	var out []*Model
	for rows.Next() {
		m, err := scanModel(rows)
		if err != nil {
			return nil, 0, mapDBError(err, "")
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapDBError(err, "")
	}

	countArgs := args[:n-1]
	countQ := fmt.Sprintf(`SELECT count(*) FROM models WHERE %s`, whereClause)
	var total int
	if err := r.pool.QueryRow(ctx, countQ, countArgs...).Scan(&total); err != nil {
		return nil, 0, mapDBError(err, "")
	}
	return out, total, nil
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

// UpdateStage transitions id from → to, failing with a conflict when the
// row is no longer in the from stage (lost race or stale client).
func (r *repo) UpdateStage(ctx context.Context, id uuid.UUID, from, to Stage) (*Model, error) {
	row := r.pool.QueryRow(ctx, `
UPDATE models
SET stage = $3
WHERE id = $1 AND stage = $2
RETURNING `+modelCols, id, from, to)
	m, err := scanModel(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// Distinguish "missing" from "wrong stage" for a clear error.
			if _, gerr := r.GetByID(ctx, id); gerr != nil {
				return nil, gerr
			}
			return nil, domerr.New(domerr.CodeConflict,
				fmt.Sprintf("model is not in the %s stage", from))
		}
		return nil, mapDBError(err, "model not found")
	}
	return m, nil
}

const promotionCols = "id, model_id, workspace_id, action, from_stage, to_stage, capability_id, detail, created_by, created_at"

func scanPromotion(row pgx.Row) (*Promotion, error) {
	p := &Promotion{}
	var detail []byte
	if err := row.Scan(
		&p.ID, &p.ModelID, &p.WorkspaceID, &p.Action, &p.FromStage, &p.ToStage,
		&p.CapabilityID, &detail, &p.CreatedBy, &p.CreatedAt,
	); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(detail, &p.Detail); err != nil {
		return nil, fmt.Errorf("model_registry: decode promotion detail: %w", err)
	}
	return p, nil
}

func (r *repo) CreatePromotion(ctx context.Context, in PromotionInput) (*Promotion, error) {
	detail := in.Detail
	if detail == nil {
		detail = map[string]any{}
	}
	b, err := json.Marshal(detail)
	if err != nil {
		return nil, err
	}
	row := r.pool.QueryRow(ctx, `
INSERT INTO model_promotions (model_id, workspace_id, action, from_stage, to_stage, capability_id, detail, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING `+promotionCols,
		in.ModelID, in.WorkspaceID, in.Action, in.FromStage, in.ToStage,
		in.CapabilityID, db.JSONB(b), in.CreatedBy)
	p, err := scanPromotion(row)
	if err != nil {
		return nil, mapDBError(err, "model not found")
	}
	return p, nil
}

func (r *repo) ListPromotionsByModel(ctx context.Context, modelID uuid.UUID) ([]*Promotion, error) {
	rows, err := r.pool.Query(ctx, `
SELECT `+promotionCols+`
FROM model_promotions
WHERE model_id = $1
ORDER BY created_at DESC`, modelID)
	if err != nil {
		return nil, mapDBError(err, "")
	}
	defer rows.Close()
	return collectPromotions(rows)
}

func (r *repo) ListActivationsByCapability(ctx context.Context, capabilityID uuid.UUID) ([]*Promotion, error) {
	rows, err := r.pool.Query(ctx, `
SELECT `+promotionCols+`
FROM model_promotions
WHERE capability_id = $1 AND action IN ('activate', 'rollback')
ORDER BY created_at DESC`, capabilityID)
	if err != nil {
		return nil, mapDBError(err, "")
	}
	defer rows.Close()
	return collectPromotions(rows)
}

func collectPromotions(rows pgx.Rows) ([]*Promotion, error) {
	var out []*Promotion
	for rows.Next() {
		p, err := scanPromotion(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
