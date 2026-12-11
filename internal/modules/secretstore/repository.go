package secretstore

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

// Repository is the persistence boundary for secrets.
type Repository interface {
	Create(ctx context.Context, in CreateInput, sealed []byte, hint map[string]string) (*Secret, error)
	GetByID(ctx context.Context, id uuid.UUID) (*Secret, error)
	List(ctx context.Context, p ListParams) ([]*Secret, int, error)
	Rename(ctx context.Context, id uuid.UUID, in RenameInput) (*Secret, error)
	Rotate(ctx context.Context, id uuid.UUID, sealed []byte, hint map[string]string, updatedBy *uuid.UUID) (*Secret, error)
	Delete(ctx context.Context, id uuid.UUID) error

	// GetValue returns the sealed payload blob. The only read path to
	// value_ciphertext, kept separate so ordinary secret reads never carry it.
	GetValue(ctx context.Context, id uuid.UUID) ([]byte, error)
}

type repo struct {
	pool *db.Pool
}

// NewRepository builds a pgx-backed Repository on the shared pool.
func NewRepository(pool *db.Pool) Repository { return &repo{pool: pool} }

// secretCols selects everything except value_ciphertext.
const secretCols = `id, org_id, name, type, hint, rotated_at,
created_at, updated_at, created_by, updated_by`

func scanSecret(row pgx.Row) (*Secret, error) {
	s := &Secret{}
	var hintRaw []byte
	if err := row.Scan(
		&s.ID, &s.OrgID, &s.Name, &s.Type, &hintRaw, &s.RotatedAt,
		&s.CreatedAt, &s.UpdatedAt, &s.CreatedBy, &s.UpdatedBy,
	); err != nil {
		return nil, err
	}
	if len(hintRaw) > 0 && string(hintRaw) != "null" {
		if err := json.Unmarshal(hintRaw, &s.Hint); err != nil {
			return nil, fmt.Errorf("secretstore: decode hint: %w", err)
		}
	}
	if s.Hint == nil {
		s.Hint = map[string]string{}
	}
	return s, nil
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

func (r *repo) Create(ctx context.Context, in CreateInput, sealed []byte, h map[string]string) (*Secret, error) {
	hintJSON, err := json.Marshal(h)
	if err != nil {
		return nil, fmt.Errorf("secretstore: encode hint: %w", err)
	}
	row := r.pool.QueryRow(ctx, `
INSERT INTO secrets (org_id, name, type, value_ciphertext, hint, created_by, updated_by)
VALUES ($1, $2, $3, $4, $5::jsonb, $6, $6)
RETURNING `+secretCols,
		in.OrgID, in.Name, in.Type, sealed, string(hintJSON), in.CreatedBy)
	s, err := scanSecret(row)
	if err != nil {
		return nil, mapDBError(err, "a secret with this name already exists in this organization", "organization not found")
	}
	return s, nil
}

func (r *repo) GetByID(ctx context.Context, id uuid.UUID) (*Secret, error) {
	row := r.pool.QueryRow(ctx, `SELECT `+secretCols+` FROM secrets WHERE id = $1 AND deleted_at IS NULL`, id)
	s, err := scanSecret(row)
	if err != nil {
		return nil, mapDBError(err, "", "secret not found")
	}
	return s, nil
}

func (r *repo) List(ctx context.Context, p ListParams) ([]*Secret, int, error) {
	p.Normalize()
	args := []any{p.OrgID}
	where := `deleted_at IS NULL AND org_id = $1`
	if p.Type != "" {
		args = append(args, p.Type)
		where += fmt.Sprintf(" AND type = $%d", len(args))
	}
	args = append(args, p.PageSize, p.Offset())
	rows, err := r.pool.Query(ctx, `
SELECT `+secretCols+`
FROM secrets
WHERE `+where+`
ORDER BY created_at DESC
LIMIT $`+fmt.Sprint(len(args)-1)+` OFFSET $`+fmt.Sprint(len(args)), args...)
	if err != nil {
		return nil, 0, mapDBError(err, "", "organization not found")
	}
	defer rows.Close()
	var out []*Secret
	for rows.Next() {
		s, err := scanSecret(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	countArgs := []any{p.OrgID}
	countWhere := `deleted_at IS NULL AND org_id = $1`
	if p.Type != "" {
		countArgs = append(countArgs, p.Type)
		countWhere += " AND type = $2"
	}
	var total int
	if err := r.pool.QueryRow(ctx,
		`SELECT count(*) FROM secrets WHERE `+countWhere, countArgs...).Scan(&total); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

func (r *repo) Rename(ctx context.Context, id uuid.UUID, in RenameInput) (*Secret, error) {
	row := r.pool.QueryRow(ctx, `
UPDATE secrets SET name = $2, updated_by = $3
WHERE id = $1 AND deleted_at IS NULL
RETURNING `+secretCols,
		id, in.Name, in.UpdatedBy)
	s, err := scanSecret(row)
	if err != nil {
		return nil, mapDBError(err, "a secret with this name already exists in this organization", "secret not found")
	}
	return s, nil
}

func (r *repo) Rotate(ctx context.Context, id uuid.UUID, sealed []byte, h map[string]string, updatedBy *uuid.UUID) (*Secret, error) {
	hintJSON, err := json.Marshal(h)
	if err != nil {
		return nil, fmt.Errorf("secretstore: encode hint: %w", err)
	}
	row := r.pool.QueryRow(ctx, `
UPDATE secrets SET value_ciphertext = $2, hint = $3::jsonb, rotated_at = now(), updated_by = $4
WHERE id = $1 AND deleted_at IS NULL
RETURNING `+secretCols,
		id, sealed, string(hintJSON), updatedBy)
	s, err := scanSecret(row)
	if err != nil {
		return nil, mapDBError(err, "", "secret not found")
	}
	return s, nil
}

func (r *repo) Delete(ctx context.Context, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE secrets SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL`, id)
	if err != nil {
		return mapDBError(err, "", "secret not found")
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "secret not found")
	}
	return nil
}

func (r *repo) GetValue(ctx context.Context, id uuid.UUID) ([]byte, error) {
	var sealed []byte
	err := r.pool.QueryRow(ctx,
		`SELECT value_ciphertext FROM secrets WHERE id = $1 AND deleted_at IS NULL`, id).Scan(&sealed)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domerr.New(domerr.CodeNotFound, "secret not found")
	}
	if err != nil {
		return nil, fmt.Errorf("secretstore: get value: %w", err)
	}
	return sealed, nil
}
