package user

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/aiforge/aiforge/internal/modules/organization"
	"github.com/aiforge/aiforge/internal/modules/workspace"
	"github.com/aiforge/aiforge/internal/pkg/db"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// OrgProvisioner creates and activates a new organization for a newly
// registered user, grants that user the org_admin role scoped to it, and
// creates a default workspace inside it, all within the caller's transaction
// (self-serve registration, P-109). Implemented by an adapter over the
// organization, rbac, and workspace modules, wired in cmd/aiforge/main.go, so
// this module does not import rbac/workspace concrete services directly.
type OrgProvisioner interface {
	ProvisionTx(ctx context.Context, tx pgx.Tx, userID uuid.UUID, name, slug string) (*organization.Organization, *workspace.Workspace, error)
}

// Repository is the persistence boundary for users and refresh tokens.
type Repository interface {
	Create(ctx context.Context, in CreateUserInput) (*User, error)
	// CreateWithOrg atomically creates a user and provisions their new
	// organization (plus its default workspace) via provisioner (self-serve
	// registration, P-109): the user row, the organization row, the
	// org_admin role assignment, and the default workspace all commit or
	// roll back together (e.g. on a slug conflict).
	CreateWithOrg(ctx context.Context, in CreateUserInput, orgName, orgSlug string, provisioner OrgProvisioner) (*User, *organization.Organization, *workspace.Workspace, error)
	GetByEmail(ctx context.Context, email string) (*User, error)
	GetByID(ctx context.Context, id uuid.UUID) (*User, error)
	UpdateLastLogin(ctx context.Context, id uuid.UUID, at time.Time) error
	Count(ctx context.Context) (int, error)

	// GetOnboardingState returns the user's onboarding state jsonb (P-018),
	// "{}" when unset. SetOnboardingState overwrites it with the merged value.
	GetOnboardingState(ctx context.Context, id uuid.UUID) (json.RawMessage, error)
	SetOnboardingState(ctx context.Context, id uuid.UUID, state json.RawMessage) error

	// List returns a page of users across the whole platform, filtered per
	// params, plus the total matching count (P-193 super-admin console).
	List(ctx context.Context, p ListParams) ([]*User, int, error)
	// CountByStatus returns the number of live users grouped by status.
	CountByStatus(ctx context.Context) (map[Status]int, error)
	// SetStatus updates a user's account status and returns the fresh row.
	SetStatus(ctx context.Context, id uuid.UUID, status Status) (*User, error)
	// RevokeActiveRefreshTokens revokes every active refresh token a user
	// holds — used when an admin suspends/deactivates the account so existing
	// sessions cannot be refreshed once their short-lived access token expires.
	RevokeActiveRefreshTokens(ctx context.Context, userID uuid.UUID) error

	StoreRefreshToken(ctx context.Context, in StoreRefreshInput) error
	GetRefreshToken(ctx context.Context, jti string) (*RefreshToken, error)
	RevokeRefreshToken(ctx context.Context, jti string) error
	RevokeRefreshFamily(ctx context.Context, familyID uuid.UUID) error

	// CreatePasswordResetToken persists a new single-use reset token (P-017).
	CreatePasswordResetToken(ctx context.Context, in CreatePasswordResetTokenInput) (*PasswordResetToken, error)
	// ResetPassword atomically validates tokenHash (must exist, be unused, and
	// unexpired), sets the user's password to newPasswordHash, marks the token
	// used, and revokes every active refresh token the user holds — all in one
	// transaction, so a reset can never leave the account half-updated. Returns
	// the affected user id. A missing/used/expired token maps to the same
	// generic error so the caller cannot distinguish the reason.
	ResetPassword(ctx context.Context, tokenHash, newPasswordHash string) (uuid.UUID, error)

	// CreateEmailVerificationToken persists a new single-use verification
	// token (P-019).
	CreateEmailVerificationToken(ctx context.Context, in CreateEmailVerificationTokenInput) (*EmailVerificationToken, error)
	// MarkEmailVerified sets a user's email_verified_at (idempotent via
	// COALESCE), used when a verified social identity is linked to an existing
	// account (P-019): owning a provider-verified email proves the address.
	MarkEmailVerified(ctx context.Context, userID uuid.UUID) error
	// VerifyEmail atomically validates tokenHash (must exist, be unused, and
	// unexpired), marks it used, and sets the user's email_verified_at — all in
	// one transaction. Returns the verified user id. A missing/used/expired
	// token maps to the same generic error so the caller cannot distinguish the
	// reason. An already-verified user re-consuming a valid token is a no-op on
	// email_verified_at (kept idempotent) but still marks the token used.
	VerifyEmail(ctx context.Context, tokenHash string) (uuid.UUID, error)

	// --- Social login (P-016) ---
	// GetIdentity returns the non-deleted identity for (provider, subject), or a
	// NotFound domain error.
	GetIdentity(ctx context.Context, provider IdentityProvider, subject string) (*Identity, error)
	// CreateIdentity links a provider account to userID. A duplicate
	// (provider, subject) maps to a Conflict domain error (concurrent callback).
	CreateIdentity(ctx context.Context, userID uuid.UUID, provider IdentityProvider, subject, email string) (*Identity, error)
	// UpdateIdentityEmail refreshes the stored email of an identity row.
	UpdateIdentityEmail(ctx context.Context, id uuid.UUID, email string) error
	// ListIdentitiesByUser returns a user's non-deleted linked identities.
	ListIdentitiesByUser(ctx context.Context, userID uuid.UUID) ([]*Identity, error)
	// SoftDeleteIdentity unlinks (provider) from userID; NotFound if absent.
	SoftDeleteIdentity(ctx context.Context, userID uuid.UUID, provider IdentityProvider) error
	// CountIdentitiesByUser counts a user's non-deleted linked identities.
	CountIdentitiesByUser(ctx context.Context, userID uuid.UUID) (int, error)
	// CreateUserWithIdentityAndOrg atomically creates a (password-less) user,
	// links the provider identity, and provisions their org+workspace via
	// provisioner (self-serve social sign-up, P-016). Same transaction as
	// CreateWithOrg plus the identity insert.
	CreateUserWithIdentityAndOrg(ctx context.Context, in CreateUserInput, identity IdentityInput, orgName, orgSlug string, provisioner OrgProvisioner) (*User, *organization.Organization, *workspace.Workspace, error)

	// CreateLoginState persists a single-use OAuth state row.
	CreateLoginState(ctx context.Context, st LoginState) error
	// ConsumeLoginState atomically deletes and returns the (unexpired) state row
	// for state; NotFound when absent/expired (CSRF/replay/expiry).
	ConsumeLoginState(ctx context.Context, state string) (*LoginState, error)
	// SweepLoginStates opportunistically deletes expired state rows.
	SweepLoginStates(ctx context.Context) error
}

type repo struct {
	pool *db.Pool
}

// NewRepository builds a pgx-backed Repository on the shared pool.
func NewRepository(pool *db.Pool) Repository {
	return &repo{pool: pool}
}

const userCols = "id, email, display_name, type, status, password_hash, email_verified_at, last_login_at, created_at, updated_at"

// userColsPrefixed is userCols aliased to the `u` table used by List's joins.
const userColsPrefixed = "u.id, u.email, u.display_name, u.type, u.status, u.password_hash, u.email_verified_at, u.last_login_at, u.created_at, u.updated_at"

func scanUser(row pgx.Row) (*User, error) {
	u := &User{}
	if err := row.Scan(
		&u.ID, &u.Email, &u.DisplayName, &u.Type, &u.Status,
		&u.PasswordHash, &u.EmailVerifiedAt, &u.LastLoginAt, &u.CreatedAt, &u.UpdatedAt,
	); err != nil {
		return nil, err
	}
	return u, nil
}

func mapUserDBError(err error, conflictMsg, notFoundMsg string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return domerr.New(domerr.CodeNotFound, notFoundMsg)
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return domerr.New(domerr.CodeConflict, conflictMsg)
	}
	return err
}

func (r *repo) Create(ctx context.Context, in CreateUserInput) (*User, error) {
	row := r.pool.QueryRow(ctx, `
INSERT INTO users (email, display_name, type, password_hash)
VALUES ($1, $2, $3, $4)
RETURNING `+userCols,
		in.Email, in.DisplayName, in.Type, in.PasswordHash)
	u, err := scanUser(row)
	if err != nil {
		return nil, mapUserDBError(err, "email already registered", "user not found")
	}
	return u, nil
}

// createUserTx inserts a user row within tx. Shared by CreateWithOrg so the
// user row commits atomically with the organization and role assignment
// created alongside it.
func createUserTx(ctx context.Context, tx pgx.Tx, in CreateUserInput) (*User, error) {
	row := tx.QueryRow(ctx, `
INSERT INTO users (email, display_name, type, password_hash)
VALUES ($1, $2, $3, $4)
RETURNING `+userCols,
		in.Email, in.DisplayName, in.Type, in.PasswordHash)
	u, err := scanUser(row)
	if err != nil {
		return nil, mapUserDBError(err, "email already registered", "user not found")
	}
	return u, nil
}

func (r *repo) CreateWithOrg(ctx context.Context, in CreateUserInput, orgName, orgSlug string, provisioner OrgProvisioner) (*User, *organization.Organization, *workspace.Workspace, error) {
	var u *User
	var org *organization.Organization
	var ws *workspace.Workspace
	err := r.pool.InTx(ctx, func(tx pgx.Tx) error {
		created, err := createUserTx(ctx, tx, in)
		if err != nil {
			return err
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

func (r *repo) GetByEmail(ctx context.Context, email string) (*User, error) {
	row := r.pool.QueryRow(ctx, `
SELECT `+userCols+`
FROM users
WHERE email = $1 AND deleted_at IS NULL`, email)
	u, err := scanUser(row)
	if err != nil {
		return nil, mapUserDBError(err, "", "user not found")
	}
	return u, nil
}

func (r *repo) GetByID(ctx context.Context, id uuid.UUID) (*User, error) {
	row := r.pool.QueryRow(ctx, `
SELECT `+userCols+`
FROM users
WHERE id = $1 AND deleted_at IS NULL`, id)
	u, err := scanUser(row)
	if err != nil {
		return nil, mapUserDBError(err, "", "user not found")
	}
	return u, nil
}

func (r *repo) UpdateLastLogin(ctx context.Context, id uuid.UUID, at time.Time) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE users SET last_login_at = $1 WHERE id = $2`, at, id)
	return err
}

func (r *repo) Count(ctx context.Context) (int, error) {
	var n int
	if err := r.pool.QueryRow(ctx,
		`SELECT count(*) FROM users WHERE deleted_at IS NULL`).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

func (r *repo) GetOnboardingState(ctx context.Context, id uuid.UUID) (json.RawMessage, error) {
	var raw []byte
	err := r.pool.QueryRow(ctx,
		`SELECT onboarding_state FROM users WHERE id = $1 AND deleted_at IS NULL`, id).Scan(&raw)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domerr.New(domerr.CodeNotFound, "user not found")
		}
		return nil, err
	}
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	return json.RawMessage(raw), nil
}

func (r *repo) SetOnboardingState(ctx context.Context, id uuid.UUID, state json.RawMessage) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE users SET onboarding_state = $1::jsonb WHERE id = $2 AND deleted_at IS NULL`,
		string(state), id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "user not found")
	}
	return nil
}

// listWhere builds the shared WHERE clause + args for List/its count so both
// use identical filtering. $-placeholders start at 1.
func listWhere(p ListParams) (string, []any) {
	where := "u.deleted_at IS NULL"
	args := []any{}
	add := func(clause string, val any) {
		args = append(args, val)
		where += clause + "$" + strconv.Itoa(len(args))
	}
	if p.Status != "" {
		add(" AND u.status = ", string(p.Status))
	}
	if p.Type != "" {
		add(" AND u.type = ", string(p.Type))
	}
	if q := strings.TrimSpace(p.Query); q != "" {
		args = append(args, "%"+q+"%")
		where += " AND (u.email ILIKE $" + strconv.Itoa(len(args)) +
			" OR u.display_name ILIKE $" + strconv.Itoa(len(args)) + ")"
	}
	if p.OrgID != nil {
		args = append(args, *p.OrgID)
		n := strconv.Itoa(len(args))
		where += " AND EXISTS (SELECT 1 FROM user_roles ur" +
			" WHERE ur.user_id = u.id" +
			" AND ur.scope_type = 'organization' AND ur.scope_id = $" + n + ")"
	}
	return where, args
}

func (r *repo) List(ctx context.Context, p ListParams) ([]*User, int, error) {
	p.Normalize()
	where, args := listWhere(p)

	var total int
	if err := r.pool.QueryRow(ctx,
		`SELECT count(*) FROM users u WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []*User{}, 0, nil
	}

	pageArgs := append(append([]any{}, args...), p.PageSize, p.Offset())
	rows, err := r.pool.Query(ctx, `
SELECT `+userColsPrefixed+`
FROM users u
WHERE `+where+`
ORDER BY u.created_at DESC
LIMIT $`+strconv.Itoa(len(pageArgs)-1)+` OFFSET $`+strconv.Itoa(len(pageArgs)), pageArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	users := make([]*User, 0, p.PageSize)
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, 0, err
		}
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return users, total, nil
}

func (r *repo) CountByStatus(ctx context.Context) (map[Status]int, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT status, count(*) FROM users WHERE deleted_at IS NULL GROUP BY status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[Status]int)
	for rows.Next() {
		var s Status
		var n int
		if err := rows.Scan(&s, &n); err != nil {
			return nil, err
		}
		out[s] = n
	}
	return out, rows.Err()
}

func (r *repo) SetStatus(ctx context.Context, id uuid.UUID, status Status) (*User, error) {
	row := r.pool.QueryRow(ctx, `
UPDATE users SET status = $1, updated_at = now()
WHERE id = $2 AND deleted_at IS NULL
RETURNING `+userCols, status, id)
	u, err := scanUser(row)
	if err != nil {
		return nil, mapUserDBError(err, "", "user not found")
	}
	return u, nil
}

func (r *repo) RevokeActiveRefreshTokens(ctx context.Context, userID uuid.UUID) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE refresh_tokens SET status = 'revoked' WHERE user_id = $1 AND status = 'active'`, userID)
	return err
}

// --- Refresh tokens ---------------------------------------------------------

const refreshCols = "id, user_id, jti, family_id, status, expires_at, created_at"

func scanRefresh(row pgx.Row) (*RefreshToken, error) {
	rt := &RefreshToken{}
	if err := row.Scan(&rt.ID, &rt.UserID, &rt.JTI, &rt.FamilyID, &rt.Status, &rt.ExpiresAt, &rt.CreatedAt); err != nil {
		return nil, err
	}
	return rt, nil
}

func (r *repo) StoreRefreshToken(ctx context.Context, in StoreRefreshInput) error {
	_, err := r.pool.Exec(ctx, `
INSERT INTO refresh_tokens (user_id, jti, family_id, status, expires_at)
VALUES ($1, $2, $3, 'active', $4)`,
		in.UserID, in.JTI, in.FamilyID, in.ExpiresAt)
	return mapUserDBError(err, "refresh token already exists", "user not found")
}

func (r *repo) GetRefreshToken(ctx context.Context, jti string) (*RefreshToken, error) {
	row := r.pool.QueryRow(ctx, `
SELECT `+refreshCols+`
FROM refresh_tokens
WHERE jti = $1`, jti)
	rt, err := scanRefresh(row)
	if err != nil {
		return nil, mapUserDBError(err, "", "refresh token not found")
	}
	return rt, nil
}

func (r *repo) RevokeRefreshToken(ctx context.Context, jti string) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE refresh_tokens SET status = 'revoked' WHERE jti = $1`, jti)
	if err != nil {
		return mapUserDBError(err, "", "refresh token not found")
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "refresh token not found")
	}
	return nil
}

func (r *repo) RevokeRefreshFamily(ctx context.Context, familyID uuid.UUID) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE refresh_tokens SET status = 'revoked' WHERE family_id = $1`, familyID)
	return err
}

// --- Password reset tokens ---------------------------------------------------

func (r *repo) CreatePasswordResetToken(ctx context.Context, in CreatePasswordResetTokenInput) (*PasswordResetToken, error) {
	t := &PasswordResetToken{}
	err := r.pool.QueryRow(ctx, `
INSERT INTO password_reset_tokens (user_id, token_hash, expires_at)
VALUES ($1, $2, $3)
RETURNING id, user_id, token_hash, expires_at, used_at, created_at`,
		in.UserID, in.TokenHash, in.ExpiresAt,
	).Scan(&t.ID, &t.UserID, &t.TokenHash, &t.ExpiresAt, &t.UsedAt, &t.CreatedAt)
	if err != nil {
		return nil, mapUserDBError(err, "reset token already exists", "user not found")
	}
	return t, nil
}

// invalidResetTokenErr is returned for every reason a token cannot be
// consumed (not found, already used, expired) so the caller cannot
// distinguish which case occurred.
var invalidResetTokenErr = domerr.New(domerr.CodeUnauthorized, "invalid or expired reset token")

func (r *repo) ResetPassword(ctx context.Context, tokenHash, newPasswordHash string) (uuid.UUID, error) {
	var userID uuid.UUID
	err := r.pool.InTx(ctx, func(tx pgx.Tx) error {
		var (
			id        uuid.UUID
			uid       uuid.UUID
			expiresAt time.Time
			usedAt    *time.Time
		)
		err := tx.QueryRow(ctx, `
SELECT id, user_id, expires_at, used_at
FROM password_reset_tokens
WHERE token_hash = $1
FOR UPDATE`, tokenHash).Scan(&id, &uid, &expiresAt, &usedAt)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return invalidResetTokenErr
			}
			return err
		}
		if usedAt != nil || !expiresAt.After(time.Now()) {
			return invalidResetTokenErr
		}

		if _, err := tx.Exec(ctx,
			`UPDATE password_reset_tokens SET used_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`UPDATE users SET password_hash = $1 WHERE id = $2`, newPasswordHash, uid); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`UPDATE refresh_tokens SET status = 'revoked' WHERE user_id = $1 AND status = 'active'`, uid); err != nil {
			return err
		}
		userID = uid
		return nil
	})
	if err != nil {
		return uuid.Nil, err
	}
	return userID, nil
}

// --- Email verification tokens (P-019) --------------------------------------

func (r *repo) MarkEmailVerified(ctx context.Context, userID uuid.UUID) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE users SET email_verified_at = COALESCE(email_verified_at, now()), updated_at = now()
		 WHERE id = $1 AND deleted_at IS NULL`, userID)
	return err
}

func (r *repo) CreateEmailVerificationToken(ctx context.Context, in CreateEmailVerificationTokenInput) (*EmailVerificationToken, error) {
	t := &EmailVerificationToken{}
	err := r.pool.QueryRow(ctx, `
INSERT INTO email_verification_tokens (user_id, token_hash, expires_at)
VALUES ($1, $2, $3)
RETURNING id, user_id, token_hash, expires_at, used_at, created_at`,
		in.UserID, in.TokenHash, in.ExpiresAt,
	).Scan(&t.ID, &t.UserID, &t.TokenHash, &t.ExpiresAt, &t.UsedAt, &t.CreatedAt)
	if err != nil {
		return nil, mapUserDBError(err, "verification token already exists", "user not found")
	}
	return t, nil
}

// invalidVerificationTokenErr is returned for every reason a verification token
// cannot be consumed (not found, already used, expired) so the caller cannot
// distinguish which case occurred.
var invalidVerificationTokenErr = domerr.New(domerr.CodeUnauthorized, "invalid or expired verification token")

func (r *repo) VerifyEmail(ctx context.Context, tokenHash string) (uuid.UUID, error) {
	var userID uuid.UUID
	err := r.pool.InTx(ctx, func(tx pgx.Tx) error {
		var (
			id        uuid.UUID
			uid       uuid.UUID
			expiresAt time.Time
			usedAt    *time.Time
		)
		err := tx.QueryRow(ctx, `
SELECT id, user_id, expires_at, used_at
FROM email_verification_tokens
WHERE token_hash = $1
FOR UPDATE`, tokenHash).Scan(&id, &uid, &expiresAt, &usedAt)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return invalidVerificationTokenErr
			}
			return err
		}
		if usedAt != nil || !expiresAt.After(time.Now()) {
			return invalidVerificationTokenErr
		}

		if _, err := tx.Exec(ctx,
			`UPDATE email_verification_tokens SET used_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		// COALESCE keeps the first verification time if somehow already set —
		// verifying twice must not move the timestamp forward.
		if _, err := tx.Exec(ctx,
			`UPDATE users SET email_verified_at = COALESCE(email_verified_at, now()), updated_at = now() WHERE id = $1`, uid); err != nil {
			return err
		}
		userID = uid
		return nil
	})
	if err != nil {
		return uuid.Nil, err
	}
	return userID, nil
}
