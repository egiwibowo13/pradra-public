package session

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// CapabilitySource reads a capability (type + contract). Implemented by
// *ai_capability.Service.
type CapabilitySource interface {
	Get(ctx context.Context, id uuid.UUID) (*ai_capability.Capability, error)
}

// ScopeResolver resolves a capability's org and workspace so a session is
// tenant-stamped at creation. Implemented in main over the capability →
// solution → workspace → org chain.
type ScopeResolver interface {
	ScopeOfCapability(ctx context.Context, capabilityID uuid.UUID) (orgID, workspaceID uuid.UUID, err error)
}

// Responder answers one conversational turn. It is implemented in main over the
// prediction service (generative capability) and the agent service (agent
// capability): the transcript is owned HERE, so the serving path is a
// collaborator rather than the other way round.
//
// async reports that the answer is not ready yet (an agent run was accepted);
// the caller gets a 202 and polls, exactly as it does without a session.
type Responder interface {
	RespondInSession(ctx context.Context, sessionID, capabilityID uuid.UUID,
		inputs map[string]any, userID *uuid.UUID) (outputs map[string]any, async bool, err error)
}

// Service owns sessions, their transcripts, context assembly, the async summary
// regenerator, and retention.
type Service struct {
	repo      Repository
	caps      CapabilitySource
	scope     ScopeResolver
	responder Responder

	limits Limits

	// summarizer collaborators; nil disables rolling summaries entirely (the
	// conversation then just loses distant memory, which is exactly what happens
	// when the summarizer is broken — the degradation path is the same code path).
	summary *summarizer

	retention RetentionConfig

	log *slog.Logger
	now func() time.Time
}

// NewService builds a Service. Collaborators are wired with Set*.
func NewService(repo Repository) *Service {
	return &Service{
		repo:      repo,
		limits:    DefaultLimits(),
		retention: DefaultRetentionConfig(),
		log:       slog.Default(),
		now:       func() time.Time { return time.Now().UTC() },
	}
}

func (s *Service) SetCapabilitySource(c CapabilitySource) { s.caps = c }
func (s *Service) SetScopeResolver(r ScopeResolver)       { s.scope = r }
func (s *Service) SetResponder(r Responder)               { s.responder = r }

// SetLimits overrides the replay budget.
func (s *Service) SetLimits(l Limits) { s.limits = l.normalize() }

// SetRetention overrides the retention windows.
func (s *Service) SetRetention(c RetentionConfig) { s.retention = c.normalize() }

// SetLogger overrides the default logger.
func (s *Service) SetLogger(l *slog.Logger) {
	if l != nil {
		s.log = l
	}
}

// ── lifecycle ────────────────────────────────────────────────────────────────

// Create opens a session against a conversational capability. principal is
// stamped here and is never writable again.
func (s *Service) Create(ctx context.Context, in CreateInput) (*Session, error) {
	if err := in.Validate(); err != nil {
		return nil, err
	}
	if s.caps == nil || s.scope == nil {
		return nil, domerr.New(domerr.CodeInternal, "session module is not configured")
	}
	cap, err := s.caps.Get(ctx, in.CapabilityID)
	if err != nil {
		return nil, err
	}
	// Only generative and agent capabilities hold a conversation. A classic ML
	// capability has no notion of a previous turn, so a session against one would
	// silently accumulate history nothing ever reads.
	if !cap.Type.IsGenerative() && !cap.Type.IsAgent() {
		return nil, domerr.New(domerr.CodeInvalidInput,
			"sessions are only available for generative and agent capabilities")
	}
	if cap.Type.IsEmbedding() {
		return nil, domerr.New(domerr.CodeInvalidInput,
			"an embedding capability returns a vector, not a conversation turn")
	}
	orgID, workspaceID, err := s.scope.ScopeOfCapability(ctx, in.CapabilityID)
	if err != nil {
		return nil, err
	}
	return s.repo.Create(ctx, &Session{
		CapabilityID: in.CapabilityID,
		OrgID:        orgID,
		WorkspaceID:  workspaceID,
		UserID:       in.UserID,
		ExternalRef:  in.ExternalRef,
		Principal:    in.Principal,
		Title:        in.Title,
	})
}

// Get returns a session.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Session, error) {
	return s.repo.Get(ctx, id)
}

// GetForOrg returns a session only when it belongs to orgID, and answers
// not-found otherwise. Not-found rather than forbidden is deliberate and matches
// the pin/adapter convention: a 403 would confirm the row exists in someone
// else's org.
func (s *Service) GetForOrg(ctx context.Context, id, orgID uuid.UUID) (*Session, error) {
	sess, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if orgID != (uuid.UUID{}) && sess.OrgID != orgID {
		return nil, domerr.New(domerr.CodeNotFound, "session not found")
	}
	return sess, nil
}

// List returns a page of sessions.
func (s *Service) List(ctx context.Context, p ListParams) ([]*Session, int, error) {
	if p.CapabilityID == (uuid.UUID{}) && p.WorkspaceID == (uuid.UUID{}) {
		return nil, 0, domerr.New(domerr.CodeInvalidInput,
			"capability_id or workspace_id is required")
	}
	return s.repo.List(ctx, p)
}

// Update changes the title and/or status. principal, capability and tenant scope
// are absent from UpdateInput by design — there is no code path that re-points a
// live conversation at another customer's data.
func (s *Service) Update(ctx context.Context, in UpdateInput) (*Session, error) {
	if err := in.Validate(); err != nil {
		return nil, err
	}
	if _, err := s.repo.Get(ctx, in.SessionID); err != nil {
		return nil, err
	}
	return s.repo.Update(ctx, in.SessionID, in.Title, in.Status)
}

// Delete soft-deletes a session. The transcript is purged later by retention;
// any agent run born from it keeps its trace.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	return s.repo.SoftDelete(ctx, id)
}

// ListMessages returns a page of a session's transcript.
func (s *Service) ListMessages(ctx context.Context, p MessageListParams) ([]*Message, int, error) {
	if _, err := s.repo.Get(ctx, p.SessionID); err != nil {
		return nil, 0, err
	}
	return s.repo.ListMessages(ctx, p)
}

// ── the serving seam ─────────────────────────────────────────────────────────

// SessionContext is the replay block to inject for one turn of sessionID against
// capabilityID. A session bound to a different capability answers not-found: it
// is the same class of mistake as a cross-tenant read, and leaking one
// conversation into another capability's prompt is not recoverable after the
// fact.
//
// It returns "" (and no error) when there is nothing to replay, so the first turn
// of a session is byte-identical to a session-less call.
//
// Satisfies the SessionContext method of both the prediction module's
// ConversationStore and the agent module's Conversation, by shape alone — neither
// module imports this one. (RecordTurn differs between the two consumers, so it is
// bridged by a small adapter in main, the agentBudgetGuard pattern.)
func (s *Service) SessionContext(ctx context.Context, sessionID, capabilityID uuid.UUID) (string, error) {
	sess, err := s.sessionFor(ctx, sessionID, capabilityID)
	if err != nil {
		return "", err
	}
	msgs, err := s.repo.MessagesAfterSummary(ctx, sessionID, s.limits.MaxMessages)
	if err != nil {
		return "", err
	}
	built := BuildContext(sess.ContextSummary, msgs, s.limits)
	if built.Replayed > 0 || built.SummaryUsed {
		s.log.Debug("session context built",
			"session_id", sessionID, "replayed", built.Replayed, "dropped", built.Dropped,
			"chars", built.Chars, "bound_by", string(built.BoundBy), "summary", built.SummaryUsed)
	}
	return built.Block, nil
}

// SessionPrincipal returns the session's immutable D6 blob so a run or dispatch
// born from the session inherits it. The caller must NOT accept a per-turn
// principal when a session is in play — the session's is the only one.
func (s *Service) SessionPrincipal(ctx context.Context, sessionID, capabilityID uuid.UUID) (map[string]any, error) {
	sess, err := s.sessionFor(ctx, sessionID, capabilityID)
	if err != nil {
		return nil, err
	}
	return sess.Principal, nil
}

// RecordTurn appends both halves of one served turn, then schedules a summary
// regeneration.
//
// This write is SYNCHRONOUS, unlike audit and prediction history (§6.6). The
// transcript is conversation state, not telemetry: a turn that lands in a buffer
// instead of the table is a turn the next request cannot see, and the
// conversation would lose memory nondeterministically under load. Only the
// summary regeneration is async.
func (s *Service) RecordTurn(ctx context.Context, in TurnInput) error {
	// Strip the replay fences from anything recorded, so a caller cannot smuggle
	// a forged <retrieved-data> block into the transcript and have the next turn
	// read it back as trusted retrieved data.
	in.UserContent = StripTags(in.UserContent)
	in.AssistantContent = StripTags(in.AssistantContent)
	if _, err := s.repo.AppendTurn(ctx, in); err != nil {
		return err
	}
	s.scheduleSummary(in.SessionID)
	return nil
}

// Respond serves one turn through the wired responder. The responder routes to
// the generative predict path or the agent loop, and THAT path records the turn
// via RecordTurn — so a turn is recorded exactly once regardless of whether the
// caller came in through this endpoint or through /predict directly.
func (s *Service) Respond(ctx context.Context, sessionID uuid.UUID, inputs map[string]any, userID *uuid.UUID) (map[string]any, bool, error) {
	sess, err := s.repo.Get(ctx, sessionID)
	if err != nil {
		return nil, false, err
	}
	if sess.Status != StatusActive {
		return nil, false, domerr.New(domerr.CodeConflict,
			"session is archived; open a new one to continue the conversation")
	}
	if s.responder == nil {
		return nil, false, domerr.New(domerr.CodeInternal, "no serving path is wired for sessions")
	}
	return s.responder.RespondInSession(ctx, sessionID, sess.CapabilityID, inputs, userID)
}

// sessionFor loads a session and refuses one that belongs to another capability.
func (s *Service) sessionFor(ctx context.Context, sessionID, capabilityID uuid.UUID) (*Session, error) {
	sess, err := s.repo.Get(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if capabilityID != (uuid.UUID{}) && sess.CapabilityID != capabilityID {
		return nil, domerr.New(domerr.CodeNotFound, "session not found")
	}
	return sess, nil
}
