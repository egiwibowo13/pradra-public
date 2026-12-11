package api_token

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/aiforge/aiforge/internal/pkg/db"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Repository is the persistence boundary for API tokens.
type Repository interface {
	Create(ctx context.Context, in createInput) (*APIToken, error)
	ListByUser(ctx context.Context, userID uuid.UUID) ([]*APIToken, error)
	GetByHash(ctx context.Context, hash string) (*APIToken, error)
	UpdateLastUsed(ctx context.Context, id uuid.UUID, at time.Time) error
	Revoke(ctx context.Context, id, userID uuid.UUID) error
}

type createInput struct {
	UserID    uuid.UUID
	Name      string
	Hash      string
	Prefix    string
	Scopes    []Scope
	ExpiresAt *time.Time
}

type repo struct {
	pool *db.Pool
}

// NewRepository builds a pgx-backed Repository on the shared pool.
func NewRepository(pool *db.Pool) Repository {
	return &repo{pool: pool}
}

const tokenCols = "id, user_id, name, token_prefix, scopes, status, last_used_at, expires_at, created_at, updated_at, revoked_at"

func scanToken(row pgx.Row) (*APIToken, error) {
	t := &APIToken{}
	var scopes []string
	if err := row.Scan(
		&t.ID, &t.UserID, &t.Name, &t.Prefix, &scopes, &t.Status,
		&t.LastUsedAt, &t.ExpiresAt, &t.CreatedAt, &t.UpdatedAt, &t.RevokedAt,
	); err != nil {
		return nil, err
	}
	t.Scopes = toScopes(scopes)
	return t, nil
}

func toScopes(ss []string) []Scope {
	out := make([]Scope, 0, len(ss))
	for _, s := range ss {
		out = append(out, Scope(s))
	}
	return out
}

func mapTokenDBError(err error, notFoundMsg string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return domerr.New(domerr.CodeNotFound, notFoundMsg)
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return domerr.New(domerr.CodeConflict, "token already exists")
	}
	return err
}

func (r *repo) Create(ctx context.Context, in createInput) (*APIToken, error) {
	row := r.pool.QueryRow(ctx, `
INSERT INTO api_tokens (user_id, name, token_hash, token_prefix, scopes, expires_at)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING `+tokenCols,
		in.UserID, in.Name, in.Hash, in.Prefix, toStringSlice(in.Scopes), in.ExpiresAt)
	t, err := scanToken(row)
	if err != nil {
		return nil, mapTokenDBError(err, "user not found")
	}
	return t, nil
}

func (r *repo) ListByUser(ctx context.Context, userID uuid.UUID) ([]*APIToken, error) {
	rows, err := r.pool.Query(ctx, `
SELECT `+tokenCols+`
FROM api_tokens
WHERE user_id = $1
ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, mapTokenDBError(err, "user not found")
	}
	defer rows.Close()

	var out []*APIToken
	for rows.Next() {
		t, err := scanToken(rows)
		if err != nil {
			return nil, mapTokenDBError(err, "user not found")
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, mapTokenDBError(err, "user not found")
	}
	return out, nil
}

func (r *repo) GetByHash(ctx context.Context, hash string) (*APIToken, error) {
	row := r.pool.QueryRow(ctx, `
SELECT `+tokenCols+`
FROM api_tokens
WHERE token_hash = $1`, hash)
	t, err := scanToken(row)
	if err != nil {
		return nil, mapTokenDBError(err, "token not found")
	}
	return t, nil
}

func (r *repo) UpdateLastUsed(ctx context.Context, id uuid.UUID, at time.Time) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE api_tokens SET last_used_at = $1 WHERE id = $2`, at, id)
	return err
}

func (r *repo) Revoke(ctx context.Context, id, userID uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `
UPDATE api_tokens
SET status = 'revoked', revoked_at = now()
WHERE id = $1 AND user_id = $2 AND status = 'active'`,
		id, userID)
	if err != nil {
		return mapTokenDBError(err, "token not found")
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "token not found")
	}
	return nil
}

func toStringSlice(s []Scope) []string {
	out := make([]string, 0, len(s))
	for _, v := range s {
		out = append(out, string(v))
	}
	return out
}
