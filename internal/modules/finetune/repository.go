package finetune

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

// Repository is the persistence boundary for consents and fine-tune jobs.
type Repository interface {
	// GrantConsent records (or restores) an org's consent for a provider.
	GrantConsent(ctx context.Context, orgID uuid.UUID, provider, note string, grantedBy *uuid.UUID) (*Consent, error)
	// RevokeConsent soft-deletes an org's consent for a provider.
	RevokeConsent(ctx context.Context, orgID uuid.UUID, provider string) error
	// GetConsent returns the live consent for (org, provider), or a not-found
	// domain error when none exists.
	GetConsent(ctx context.Context, orgID uuid.UUID, provider string) (*Consent, error)
	// ListConsents returns an org's live consents.
	ListConsents(ctx context.Context, orgID uuid.UUID) ([]*Consent, error)

	Create(ctx context.Context, in SubmitInput) (*Job, error)
	GetByID(ctx context.Context, id uuid.UUID) (*Job, error)
	List(ctx context.Context, p ListParams) ([]*Job, int, error)
	// UpdateProgress persists a running job's outcome fields and status.
	Update(ctx context.Context, j *Job) (*Job, error)
}

type repo struct {
	pool *db.Pool
}

// NewRepository builds a pgx-backed Repository on the shared pool.
func NewRepository(pool *db.Pool) Repository { return &repo{pool: pool} }

func mapErr(err error, conflict, notFound string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return domerr.New(domerr.CodeNotFound, notFound)
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			return domerr.New(domerr.CodeConflict, conflict)
		case "23503":
			return domerr.New(domerr.CodeNotFound, notFound)
		}
	}
	return err
}

// ── consents ─────────────────────────────────────────────────────────────────

const consentCols = `id, org_id, provider, note, granted_by, created_at, updated_at`

func scanConsent(row pgx.Row) (*Consent, error) {
	c := &Consent{}
	if err := row.Scan(&c.ID, &c.OrgID, &c.Provider, &c.Note, &c.GrantedBy,
		&c.CreatedAt, &c.UpdatedAt); err != nil {
		return nil, err
	}
	return c, nil
}

// GrantConsent inserts a fresh grant, restoring a previously revoked one via the
// partial unique index: a revoke soft-deletes, so re-granting cannot collide with
// a live row, and the grant history is preserved as separate soft-deleted rows.
func (r *repo) GrantConsent(ctx context.Context, orgID uuid.UUID, provider, note string, grantedBy *uuid.UUID) (*Consent, error) {
	row := r.pool.QueryRow(ctx, `
INSERT INTO finetune_consents (org_id, provider, note, granted_by)
VALUES ($1, $2, $3, $4)
RETURNING `+consentCols,
		orgID, provider, note, grantedBy)
	c, err := scanConsent(row)
	if err != nil {
		return nil, mapErr(err, "consent already granted for this provider", "organization not found")
	}
	return c, nil
}

func (r *repo) RevokeConsent(ctx context.Context, orgID uuid.UUID, provider string) error {
	tag, err := r.pool.Exec(ctx, `
UPDATE finetune_consents SET deleted_at = now()
WHERE org_id = $1 AND provider = $2 AND deleted_at IS NULL`, orgID, provider)
	if err != nil {
		return fmt.Errorf("finetune: revoke consent: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "no consent granted for this provider")
	}
	return nil
}

func (r *repo) GetConsent(ctx context.Context, orgID uuid.UUID, provider string) (*Consent, error) {
	row := r.pool.QueryRow(ctx,
		`SELECT `+consentCols+` FROM finetune_consents
		 WHERE org_id = $1 AND provider = $2 AND deleted_at IS NULL`, orgID, provider)
	c, err := scanConsent(row)
	if err != nil {
		return nil, mapErr(err, "", "no consent granted for this provider")
	}
	return c, nil
}

func (r *repo) ListConsents(ctx context.Context, orgID uuid.UUID) ([]*Consent, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT `+consentCols+` FROM finetune_consents
		 WHERE org_id = $1 AND deleted_at IS NULL ORDER BY created_at DESC`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Consent
	for rows.Next() {
		c, err := scanConsent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ── jobs ─────────────────────────────────────────────────────────────────────

const jobCols = `id, org_id, workspace_id, capability_id, path, provider,
base_model_identifier, dataset_version_id, hyperparams, status,
provider_job_id, result_model_identifier, artifact_key, candidate_adapter_id,
cost_usd, error, created_by, created_at, updated_at, started_at, finished_at`

func scanJob(row pgx.Row) (*Job, error) {
	j := &Job{}
	var hp []byte
	if err := row.Scan(
		&j.ID, &j.OrgID, &j.WorkspaceID, &j.CapabilityID, &j.Path, &j.Provider,
		&j.BaseModelIdentifier, &j.DatasetVersionID, &hp, &j.Status,
		&j.ProviderJobID, &j.ResultModelIdentifier, &j.ArtifactKey, &j.CandidateAdapterID,
		&j.CostUSD, &j.Error, &j.CreatedBy, &j.CreatedAt, &j.UpdatedAt, &j.StartedAt, &j.FinishedAt,
	); err != nil {
		return nil, err
	}
	if len(hp) > 0 && string(hp) != "null" {
		if err := json.Unmarshal(hp, &j.Hyperparams); err != nil {
			return nil, fmt.Errorf("finetune: decode hyperparams: %w", err)
		}
	}
	if j.Hyperparams == nil {
		j.Hyperparams = map[string]any{}
	}
	return j, nil
}

func (r *repo) Create(ctx context.Context, in SubmitInput) (*Job, error) {
	hp, err := json.Marshal(in.Hyperparams)
	if err != nil {
		return nil, fmt.Errorf("finetune: encode hyperparams: %w", err)
	}
	row := r.pool.QueryRow(ctx, `
INSERT INTO finetune_jobs (
    org_id, workspace_id, capability_id, path, provider,
    base_model_identifier, dataset_version_id, hyperparams, status, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, 'pending', $9)
RETURNING `+jobCols,
		in.OrgID, in.WorkspaceID, in.CapabilityID, in.Path, in.providerValue(),
		in.BaseModelIdentifier, in.DatasetVersionID, string(hp), in.CreatedBy)
	j, err := scanJob(row)
	if err != nil {
		return nil, mapErr(err, "", "organization, workspace, or capability not found")
	}
	return j, nil
}

func (r *repo) GetByID(ctx context.Context, id uuid.UUID) (*Job, error) {
	row := r.pool.QueryRow(ctx, `SELECT `+jobCols+` FROM finetune_jobs WHERE id = $1 AND deleted_at IS NULL`, id)
	j, err := scanJob(row)
	if err != nil {
		return nil, mapErr(err, "", "fine-tune job not found")
	}
	return j, nil
}

func (r *repo) List(ctx context.Context, p ListParams) ([]*Job, int, error) {
	p.Normalize()
	rows, err := r.pool.Query(ctx, `
SELECT `+jobCols+`
FROM finetune_jobs
WHERE deleted_at IS NULL AND capability_id = $1
  AND ($2 = '' OR status = $2)
ORDER BY created_at DESC
LIMIT $3 OFFSET $4`, p.CapabilityID, string(p.Status), p.PageSize, p.Offset())
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []*Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, j)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	var total int
	if err := r.pool.QueryRow(ctx, `
SELECT count(*) FROM finetune_jobs
WHERE deleted_at IS NULL AND capability_id = $1 AND ($2 = '' OR status = $2)`,
		p.CapabilityID, string(p.Status)).Scan(&total); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

// Update persists the mutable job fields. started_at is stamped when the job
// first leaves pending; finished_at when it reaches a terminal state — both by
// the DB clock so the record's timing is the server's, not the caller's.
func (r *repo) Update(ctx context.Context, j *Job) (*Job, error) {
	row := r.pool.QueryRow(ctx, `
UPDATE finetune_jobs SET
    status = $2,
    provider_job_id = $3,
    result_model_identifier = $4,
    artifact_key = $5,
    candidate_adapter_id = $6,
    cost_usd = $7,
    error = $8,
    started_at = CASE WHEN started_at IS NULL AND $2 <> 'pending' THEN now() ELSE started_at END,
    finished_at = CASE WHEN $2 IN ('succeeded','failed','cancelled') THEN now() ELSE finished_at END
WHERE id = $1 AND deleted_at IS NULL
RETURNING `+jobCols,
		j.ID, j.Status, j.ProviderJobID, j.ResultModelIdentifier, j.ArtifactKey,
		j.CandidateAdapterID, j.CostUSD, j.Error)
	out, err := scanJob(row)
	if err != nil {
		return nil, mapErr(err, "", "fine-tune job not found")
	}
	return out, nil
}
