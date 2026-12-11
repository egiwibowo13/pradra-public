package user

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/aiforge/aiforge/internal/modules/organization"
	"github.com/aiforge/aiforge/internal/modules/workspace"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

const identityCols = "id, user_id, provider, provider_subject, email, created_at, updated_at"

func scanIdentity(row pgx.Row) (*Identity, error) {
	i := &Identity{}
	if err := row.Scan(&i.ID, &i.UserID, &i.Provider, &i.ProviderSubject, &i.Email, &i.CreatedAt, &i.UpdatedAt); err != nil {
		return nil, err
	}
	return i, nil
}

func (r *repo) GetIdentity(ctx context.Context, provider IdentityProvider, subject string) (*Identity, error) {
	row := r.pool.QueryRow(ctx, `
SELECT `+identityCols+`
FROM user_identities
WHERE provider = $1 AND provider_subject = $2 AND deleted_at IS NULL`,
		provider, subject)
	i, err := scanIdentity(row)
	if err != nil {
		return nil, mapUserDBError(err, "", "identity not found")
	}
	return i, nil
}

func (r *repo) CreateIdentity(ctx context.Context, userID uuid.UUID, provider IdentityProvider, subject, email string) (*Identity, error) {
	row := r.pool.QueryRow(ctx, `
INSERT INTO user_identities (user_id, provider, provider_subject, email)
VALUES ($1, $2, $3, $4)
RETURNING `+identityCols,
		userID, provider, subject, email)
	i, err := scanIdentity(row)
	if err != nil {
		return nil, mapUserDBError(err, "identity already linked", "user not found")
	}
	return i, nil
}

func (r *repo) UpdateIdentityEmail(ctx context.Context, id uuid.UUID, email string) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE user_identities SET email = $1, updated_at = now() WHERE id = $2 AND deleted_at IS NULL`,
		email, id)
	return err
}

func (r *repo) ListIdentitiesByUser(ctx context.Context, userID uuid.UUID) ([]*Identity, error) {
	rows, err := r.pool.Query(ctx, `
SELECT `+identityCols+`
FROM user_identities
WHERE user_id = $1 AND deleted_at IS NULL
ORDER BY created_at ASC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Identity{}
	for rows.Next() {
		i, err := scanIdentity(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

func (r *repo) SoftDeleteIdentity(ctx context.Context, userID uuid.UUID, provider IdentityProvider) error {
	tag, err := r.pool.Exec(ctx, `
UPDATE user_identities SET deleted_at = now(), updated_at = now()
WHERE user_id = $1 AND provider = $2 AND deleted_at IS NULL`, userID, provider)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "identity not found")
	}
	return nil
}

func (r *repo) CountIdentitiesByUser(ctx context.Context, userID uuid.UUID) (int, error) {
	var n int
	if err := r.pool.QueryRow(ctx,
		`SELECT count(*) FROM user_identities WHERE user_id = $1 AND deleted_at IS NULL`,
		userID).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

func (r *repo) CreateUserWithIdentityAndOrg(ctx context.Context, in CreateUserInput, identity IdentityInput, orgName, orgSlug string, provisioner OrgProvisioner) (*User, *organization.Organization, *workspace.Workspace, error) {
	var (
		u   *User
		org *organization.Organization
		ws  *workspace.Workspace
	)
	err := r.pool.InTx(ctx, func(tx pgx.Tx) error {
		created, err := createUserTx(ctx, tx, in)
		if err != nil {
			return err
		}
		// A social sign-up's email is already verified by the provider (P-016
		// only accepts a verified Google email), so mark it verified at create
		// — such a user must never hit the P-019 email-verification gate.
		if _, err := tx.Exec(ctx,
			`UPDATE users SET email_verified_at = now() WHERE id = $1`, created.ID); err != nil {
			return err
		}
		created.EmailVerifiedAt = &created.CreatedAt
		if _, err := tx.Exec(ctx, `
INSERT INTO user_identities (user_id, provider, provider_subject, email)
VALUES ($1, $2, $3, $4)`,
			created.ID, identity.Provider, identity.Subject, identity.Email); err != nil {
			return mapUserDBError(err, "identity already linked", "user not found")
		}
		o, w, err := provisioner.ProvisionTx(ctx, tx, created.ID, orgName, orgSlug)
		if err != nil {
			return err
		}
		u, org, ws = created, o, w
		return nil
	})
	if err != nil {
		return nil, nil, nil, err
	}
	return u, org, ws, nil
}

// --- OAuth login state (single-use) -----------------------------------------

func (r *repo) CreateLoginState(ctx context.Context, st LoginState) error {
	_, err := r.pool.Exec(ctx, `
INSERT INTO oauth_login_states (state, provider, nonce, verifier, expires_at)
VALUES ($1, $2, $3, $4, $5)`,
		st.State, st.Provider, st.Nonce, st.Verifier, st.ExpiresAt)
	return mapUserDBError(err, "state already exists", "")
}

func (r *repo) ConsumeLoginState(ctx context.Context, state string) (*LoginState, error) {
	st := &LoginState{}
	err := r.pool.QueryRow(ctx, `
DELETE FROM oauth_login_states
WHERE state = $1 AND expires_at > now()
RETURNING state, provider, nonce, verifier, expires_at`, state).
		Scan(&st.State, &st.Provider, &st.Nonce, &st.Verifier, &st.ExpiresAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domerr.New(domerr.CodeUnauthorized, "invalid or expired state")
		}
		return nil, err
	}
	return st, nil
}

func (r *repo) SweepLoginStates(ctx context.Context) error {
	_, err := r.pool.Exec(ctx,
		`DELETE FROM oauth_login_states WHERE expires_at <= $1`, time.Now())
	return err
}
