package session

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

// Repository is the persistence boundary for sessions and their transcripts.
type Repository interface {
	Create(ctx context.Context, s *Session) (*Session, error)
	Get(ctx context.Context, id uuid.UUID) (*Session, error)
	List(ctx context.Context, p ListParams) ([]*Session, int, error)
	// Update writes ONLY the mutable fields. There is deliberately no method
	// that writes principal after creation.
	Update(ctx context.Context, id uuid.UUID, title *string, status *Status) (*Session, error)
	SoftDelete(ctx context.Context, id uuid.UUID) error

	// AppendTurn writes the user and assistant messages of one turn in a single
	// transaction and advances the session's counters. One transaction is what
	// keeps two concurrent turns from interleaving their halves.
	AppendTurn(ctx context.Context, in TurnInput) ([]*Message, error)
	ListMessages(ctx context.Context, p MessageListParams) ([]*Message, int, error)
	// MessagesAfterSummary returns the messages newer than the session's summary
	// watermark, chronologically, capped at limit (newest kept when the cap
	// bites).
	MessagesAfterSummary(ctx context.Context, sessionID uuid.UUID, limit int) ([]*Message, error)
	// SetSummary stores a regenerated rolling summary and its watermark.
	SetSummary(ctx context.Context, sessionID uuid.UUID, summary string, uptoID uuid.UUID) error

	// ── retention ──
	// ClearDigestsOlderThan blanks tool digests on messages older than cutoff,
	// at most limit rows per call.
	ClearDigestsOlderThan(ctx context.Context, cutoff time.Time, limit int) (int64, error)
	// SoftDeleteIdleBefore soft-deletes sessions with no activity since cutoff,
	// at most limit rows per call.
	SoftDeleteIdleBefore(ctx context.Context, cutoff time.Time, limit int) (int64, error)
	// PurgeDeletedBefore hard-deletes sessions soft-deleted before cutoff, at
	// most limit rows per call.
	PurgeDeletedBefore(ctx context.Context, cutoff time.Time, limit int) (int64, error)
}

type repo struct{ pool *db.Pool }

// NewRepository builds a pgx-backed Repository on the shared pool.
func NewRepository(pool *db.Pool) Repository { return &repo{pool: pool} }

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
			return domerr.New(domerr.CodeConflict, "conflicting row")
		case "23503", "23514":
			return domerr.New(domerr.CodeInvalidInput, notFoundMsg)
		}
	}
	return err
}

const sessionCols = `id, capability_id, org_id, workspace_id, user_id, external_ref,
principal, title, context_summary, context_summary_upto_id, status,
last_message_at, message_count, created_at, updated_at, deleted_at`

func scanSession(row pgx.Row) (*Session, error) {
	s := &Session{}
	var principal []byte
	if err := row.Scan(
		&s.ID, &s.CapabilityID, &s.OrgID, &s.WorkspaceID, &s.UserID, &s.ExternalRef,
		&principal, &s.Title, &s.ContextSummary, &s.ContextSummaryUptoID, &s.Status,
		&s.LastMessageAt, &s.MessageCount, &s.CreatedAt, &s.UpdatedAt, &s.DeletedAt,
	); err != nil {
		return nil, err
	}
	if err := decodeJSON(principal, &s.Principal); err != nil {
		return nil, err
	}
	return s, nil
}

func decodeJSON(raw []byte, dst *map[string]any) error {
	if len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("session: decode json column: %w", err)
	}
	return nil
}

// encodeJSONArg encodes a map for a jsonb parameter, returning SQL NULL for a
// nil map so "no principal" stays distinct from "an empty one". db.JSONB is
// mandatory here: under the pool's QueryExecModeExec a Go []byte is inferred as
// bytea, which a ::jsonb cast rejects.
func encodeJSONArg(m map[string]any) (any, error) {
	if m == nil {
		return nil, nil
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return nil, fmt.Errorf("session: encode json column: %w", err)
	}
	return db.JSONB(raw), nil
}

func (r *repo) Create(ctx context.Context, s *Session) (*Session, error) {
	principal, err := encodeJSONArg(s.Principal)
	if err != nil {
		return nil, err
	}
	row := r.pool.QueryRow(ctx, `
INSERT INTO sessions (capability_id, org_id, workspace_id, user_id, external_ref,
                      principal, title)
VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7)
RETURNING `+sessionCols,
		s.CapabilityID, s.OrgID, s.WorkspaceID, s.UserID, s.ExternalRef, principal, s.Title)
	out, err := scanSession(row)
	if err != nil {
		return nil, mapDBError(err, "capability not found")
	}
	return out, nil
}

func (r *repo) Get(ctx context.Context, id uuid.UUID) (*Session, error) {
	s, err := scanSession(r.pool.QueryRow(ctx,
		`SELECT `+sessionCols+` FROM sessions WHERE id = $1 AND deleted_at IS NULL`, id))
	if err != nil {
		return nil, mapDBError(err, "session not found")
	}
	return s, nil
}

func (r *repo) List(ctx context.Context, p ListParams) ([]*Session, int, error) {
	p.Normalize()
	where := `WHERE deleted_at IS NULL`
	args := []any{}
	add := func(clause string, v any) {
		args = append(args, v)
		where += fmt.Sprintf(" AND %s $%d", clause, len(args))
	}
	if p.CapabilityID != (uuid.UUID{}) {
		add("capability_id =", p.CapabilityID)
	}
	if p.WorkspaceID != (uuid.UUID{}) {
		add("workspace_id =", p.WorkspaceID)
	}
	if p.ExternalRef != "" {
		add("external_ref =", p.ExternalRef)
	}
	if p.Status != "" {
		add("status =", p.Status)
	}

	var total int
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM sessions `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, p.PageSize, p.Offset())
	rows, err := r.pool.Query(ctx, fmt.Sprintf(
		`SELECT %s FROM sessions %s ORDER BY coalesce(last_message_at, created_at) DESC, created_at DESC LIMIT $%d OFFSET $%d`,
		sessionCols, where, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []*Session{}
	for rows.Next() {
		s, serr := scanSession(rows)
		if serr != nil {
			return nil, 0, serr
		}
		out = append(out, s)
	}
	return out, total, rows.Err()
}

func (r *repo) Update(ctx context.Context, id uuid.UUID, title *string, status *Status) (*Session, error) {
	s, err := scanSession(r.pool.QueryRow(ctx, `
UPDATE sessions SET
  title  = coalesce($2, title),
  status = coalesce($3, status)
WHERE id = $1 AND deleted_at IS NULL
RETURNING `+sessionCols, id, title, status))
	if err != nil {
		return nil, mapDBError(err, "session not found")
	}
	return s, nil
}

func (r *repo) SoftDelete(ctx context.Context, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE sessions SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "session not found")
	}
	return nil
}

// ── messages ─────────────────────────────────────────────────────────────────

const messageCols = `id, session_id, seq, role, content, tool_digest,
input_tokens, output_tokens, cost_usd, run_id, created_at`

func scanMessage(row pgx.Row) (*Message, error) {
	m := &Message{}
	var digest []byte
	if err := row.Scan(
		&m.ID, &m.SessionID, &m.Seq, &m.Role, &m.Content, &digest,
		&m.InputTokens, &m.OutputTokens, &m.CostUSD, &m.RunID, &m.CreatedAt,
	); err != nil {
		return nil, err
	}
	if err := decodeJSON(digest, &m.ToolDigest); err != nil {
		return nil, err
	}
	return m, nil
}

func (r *repo) AppendTurn(ctx context.Context, in TurnInput) ([]*Message, error) {
	digest, err := encodeJSONArg(in.ToolDigest)
	if err != nil {
		return nil, err
	}
	out := make([]*Message, 0, 2)
	txErr := r.pool.InTx(ctx, func(tx pgx.Tx) error {
		// Lock the session row so two concurrent turns cannot pick the same seq,
		// and so one turn's two messages stay contiguous instead of interleaving
		// with another turn's. Replay order being wrong is indistinguishable from
		// the model hallucinating who said what.
		var locked uuid.UUID
		if err := tx.QueryRow(ctx,
			`SELECT id FROM sessions WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`,
			in.SessionID).Scan(&locked); err != nil {
			return mapDBError(err, "session not found")
		}
		var lastSeq int
		if err := tx.QueryRow(ctx,
			`SELECT coalesce(max(seq), 0) FROM session_messages WHERE session_id = $1`,
			in.SessionID).Scan(&lastSeq); err != nil {
			return err
		}

		insert := func(seq int, role Role, content string, dig any, inTok, outTok int, cost float64) (*Message, error) {
			return scanMessage(tx.QueryRow(ctx, `
INSERT INTO session_messages (session_id, seq, role, content, tool_digest,
                              input_tokens, output_tokens, cost_usd, run_id)
VALUES ($1, $2, $3, $4, $5::jsonb, $6, $7, $8, $9)
RETURNING `+messageCols,
				in.SessionID, seq, role, content, dig, inTok, outTok, cost, in.RunID))
		}

		// The user turn carries no spend of its own; the whole turn's tokens are
		// booked on the assistant message so a transcript sums to the served cost.
		userMsg, err := insert(lastSeq+1, RoleUser, in.UserContent, nil, 0, 0, 0)
		if err != nil {
			return mapDBError(err, "session not found")
		}
		asstMsg, err := insert(lastSeq+2, RoleAssistant, in.AssistantContent, digest,
			in.InputTokens, in.OutputTokens, in.CostUSD)
		if err != nil {
			return mapDBError(err, "session not found")
		}
		out = append(out, userMsg, asstMsg)

		_, err = tx.Exec(ctx, `
UPDATE sessions SET
  message_count   = $2,
  last_message_at = $3,
  -- The first user message doubles as the title until an explicit one is set. A
  -- model-generated title is a follow-up (out of P-204 scope); a blank list row
  -- is worse than a truncated one.
  title = CASE WHEN title = '' THEN left($4, 120) ELSE title END
WHERE id = $1`, in.SessionID, asstMsg.Seq, asstMsg.CreatedAt, in.UserContent)
		return err
	})
	if txErr != nil {
		return nil, txErr
	}
	return out, nil
}

func (r *repo) ListMessages(ctx context.Context, p MessageListParams) ([]*Message, int, error) {
	p.Normalize()
	var total int
	if err := r.pool.QueryRow(ctx,
		`SELECT count(*) FROM session_messages WHERE session_id = $1`, p.SessionID).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.pool.Query(ctx, `
SELECT `+messageCols+` FROM session_messages
WHERE session_id = $1 ORDER BY seq LIMIT $2 OFFSET $3`, p.SessionID, p.PageSize, p.Offset())
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []*Message{}
	for rows.Next() {
		m, serr := scanMessage(rows)
		if serr != nil {
			return nil, 0, serr
		}
		out = append(out, m)
	}
	return out, total, rows.Err()
}

func (r *repo) MessagesAfterSummary(ctx context.Context, sessionID uuid.UUID, limit int) ([]*Message, error) {
	if limit <= 0 {
		limit = MaxContextMessages
	}
	// The watermark is resolved to its seq inline. A watermark whose message was
	// purged by retention resolves to 0, which replays everything that is left —
	// degrading to "more context than needed", never to "wrong order".
	rows, err := r.pool.Query(ctx, `
SELECT * FROM (
  SELECT `+messageCols+` FROM session_messages
  WHERE session_id = $1
    AND seq > coalesce((
      SELECT seq FROM session_messages
      WHERE id = (SELECT context_summary_upto_id FROM sessions WHERE id = $1)
    ), 0)
  ORDER BY seq DESC
  LIMIT $2
) t ORDER BY seq`, sessionID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Message{}
	for rows.Next() {
		m, serr := scanMessage(rows)
		if serr != nil {
			return nil, serr
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (r *repo) SetSummary(ctx context.Context, sessionID uuid.UUID, summary string, uptoID uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `
UPDATE sessions SET context_summary = $2, context_summary_upto_id = $3
WHERE id = $1 AND deleted_at IS NULL`, sessionID, summary, uptoID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domerr.New(domerr.CodeNotFound, "session not found")
	}
	return nil
}

// ── retention ────────────────────────────────────────────────────────────────

// Every sweep statement is bounded by a LIMIT-ed subselect: chat history is the
// fastest-growing table on the platform, and an unbounded DELETE on it would
// hold locks long enough to stall the serving path it is meant to protect.

func (r *repo) ClearDigestsOlderThan(ctx context.Context, cutoff time.Time, limit int) (int64, error) {
	tag, err := r.pool.Exec(ctx, `
UPDATE session_messages SET tool_digest = NULL
WHERE id IN (
  SELECT id FROM session_messages
  WHERE tool_digest IS NOT NULL AND created_at < $1
  ORDER BY created_at LIMIT $2
)`, cutoff, limit)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

func (r *repo) SoftDeleteIdleBefore(ctx context.Context, cutoff time.Time, limit int) (int64, error) {
	tag, err := r.pool.Exec(ctx, `
UPDATE sessions SET deleted_at = now()
WHERE id IN (
  SELECT id FROM sessions
  WHERE deleted_at IS NULL AND coalesce(last_message_at, created_at) < $1
  ORDER BY coalesce(last_message_at, created_at) LIMIT $2
)`, cutoff, limit)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

func (r *repo) PurgeDeletedBefore(ctx context.Context, cutoff time.Time, limit int) (int64, error) {
	// session_messages goes with the row via ON DELETE CASCADE; agent_runs keeps
	// its trace (ON DELETE SET NULL) because deleting a conversation must never
	// delete the audit record of what an agent actually did.
	tag, err := r.pool.Exec(ctx, `
DELETE FROM sessions
WHERE id IN (
  SELECT id FROM sessions
  WHERE deleted_at IS NOT NULL AND deleted_at < $1
  ORDER BY deleted_at LIMIT $2
)`, cutoff, limit)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
