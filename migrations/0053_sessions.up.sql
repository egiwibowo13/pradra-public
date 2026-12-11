-- Conversation sessions (P-204, M17 Developer Platform).
--
-- WHY THIS EXISTS. Both serving paths are amnesiac today: POST
-- /predict/{capability} and an agent run each stand alone, so a chat-shaped
-- product cannot be built on Pradra at all — turn 3 cannot refer to what was
-- said in turn 1. This migration adds the conversation primitive: a durable
-- transcript plus the two things that keep replaying it affordable (a rolling
-- summary of what fell out of the replay window, and a truncated digest of each
-- turn's tool output).
--
-- WHAT IS DELIBERATELY NOT HERE. Nothing in this migration is required by the
-- existing paths. `POST /predict/{capability}` without a session_id touches none
-- of these tables and behaves exactly as before (P-200 D5). Sessions do NOT
-- replace agent_runs: one session can hold many runs, and the per-run trace in
-- agent_steps stays the audit source of truth. agent_runs gains one nullable
-- correlation column, nothing more.
--
-- WHY principal LIVES HERE. Under P-200 D6 one agent capability serves every
-- customer of the product, so the product's own end-user identity has to ride
-- every call. Carrying it per-turn would mean a client could re-point a live
-- conversation at another customer's data halfway through, so it is stamped
-- once at session creation and is immutable: there is no UPDATE path for it in
-- the service, and every run/dispatch born from the session inherits it.
BEGIN;

CREATE TABLE sessions (
    id                      uuid PRIMARY KEY DEFAULT gen_random_uuid(),

    -- A session belongs to exactly one capability: the transcript is only
    -- meaningful against one contract and one prompt/agent config.
    capability_id           uuid NOT NULL REFERENCES ai_capabilities(id) ON DELETE CASCADE,
    org_id                  uuid NOT NULL REFERENCES organizations(id) ON DELETE RESTRICT,
    workspace_id            uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,

    -- Owner, one of two kinds. user_id is a Pradra user (console chat).
    user_id                 uuid REFERENCES users(id) ON DELETE SET NULL,
    -- external_ref is an identity belonging to the PRODUCT, not to Pradra: the
    -- end user of an e-commerce app is not a Pradra user and must never become
    -- one. Without this a product would have to share one session across all of
    -- its customers, which leaks conversation across end users.
    external_ref            text NOT NULL DEFAULT '',

    -- D6 opaque caller-supplied tenant/user blob. Immutable after creation.
    -- Never rendered into a prompt and never offered as a tool argument, so the
    -- model can neither read it nor forge it.
    principal               jsonb,

    title                   text NOT NULL DEFAULT '',

    -- Rolling summary of the messages that fell out of the replay window, plus
    -- the watermark of the newest message it covers. Deliberately NOT a foreign
    -- key: retention may purge the watermark row, and a dangling id degrades
    -- gracefully (the summary is simply rebuilt) whereas ON DELETE SET NULL
    -- would do the same thing with more machinery.
    context_summary         text NOT NULL DEFAULT '',
    context_summary_upto_id uuid,

    status                  text NOT NULL DEFAULT 'active'
                            CHECK (status IN ('active', 'archived')),

    -- Denormalized for the idle-retention sweep and for "most recent first"
    -- listing without touching session_messages.
    last_message_at         timestamptz,
    message_count           integer NOT NULL DEFAULT 0,

    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now(),
    deleted_at              timestamptz
);

CREATE INDEX idx_sessions_capability ON sessions (capability_id, created_at DESC)
    WHERE deleted_at IS NULL;
CREATE INDEX idx_sessions_workspace ON sessions (workspace_id, created_at DESC)
    WHERE deleted_at IS NULL;
-- A product looks its own end user's conversations up by its own identifier.
CREATE INDEX idx_sessions_external_ref ON sessions (capability_id, external_ref)
    WHERE deleted_at IS NULL AND external_ref <> '';
-- The idle-session retention sweep reads exactly this predicate.
CREATE INDEX idx_sessions_idle ON sessions (last_message_at)
    WHERE deleted_at IS NULL;
-- The purge sweep reads exactly this one.
CREATE INDEX idx_sessions_purge ON sessions (deleted_at)
    WHERE deleted_at IS NOT NULL;

CREATE TRIGGER trg_sessions_updated_at
    BEFORE UPDATE ON sessions
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

CREATE TABLE session_messages (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id    uuid NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,

    -- Monotonic within a session. created_at alone is not a safe order (two
    -- messages of one turn land in the same transaction and can share a
    -- timestamp), and replay order being wrong is indistinguishable from the
    -- model hallucinating who said what.
    seq           integer NOT NULL,

    role          text NOT NULL CHECK (role IN ('user', 'assistant', 'system')),
    content       text NOT NULL DEFAULT '',

    -- Truncated digest of the tool output this assistant turn saw. Replayed
    -- inside a <retrieved-data> tag, never as prose: written as prose the model
    -- imitates the shape and starts emitting raw JSON at the user. Cleared by
    -- retention long before the message itself is deleted — it is the bulkiest
    -- and most PII-dense part of a transcript.
    tool_digest   jsonb,

    -- Per-turn metered spend, so a session's cost is auditable from the
    -- transcript itself and not only from prediction history.
    input_tokens  integer NOT NULL DEFAULT 0,
    output_tokens integer NOT NULL DEFAULT 0,
    cost_usd      numeric NOT NULL DEFAULT 0,

    -- Correlation to the agent run that produced this turn, when the capability
    -- is an agent. The run and its trace remain the audit record; this is a
    -- pointer, not a copy.
    run_id        uuid,

    created_at    timestamptz NOT NULL DEFAULT now(),

    UNIQUE (session_id, seq)
);

CREATE INDEX idx_session_messages_session ON session_messages (session_id, created_at);
-- The digest-clearing sweep skips rows already cleared.
CREATE INDEX idx_session_messages_digest ON session_messages (created_at)
    WHERE tool_digest IS NOT NULL;

-- ── agent_runs correlates back to its session ───────────────────────────────

-- A session is a layer ABOVE runs: many runs per session. ON DELETE SET NULL,
-- because deleting a conversation must never delete the audit trace of what an
-- agent actually did.
ALTER TABLE agent_runs
    ADD COLUMN session_id uuid REFERENCES sessions(id) ON DELETE SET NULL;

CREATE INDEX idx_agent_runs_session ON agent_runs (session_id)
    WHERE session_id IS NOT NULL;

COMMENT ON TABLE sessions IS
    'Conversation sessions (P-204). A session is a layer above agent_runs, never a replacement: one session holds many runs and agent_steps stays the audit source of truth.';
COMMENT ON COLUMN sessions.principal IS
    'D6 opaque caller-supplied tenant/user blob, stamped once at creation and immutable. Never rendered into a prompt, never a tool argument.';
COMMENT ON COLUMN sessions.external_ref IS
    'The PRODUCT''s own end-user identifier. End users of an embedding product are not Pradra users; without this a product shares one session across all of its customers.';
COMMENT ON COLUMN session_messages.tool_digest IS
    'Truncated tool output replayed inside a <retrieved-data> tag so follow-up questions about already-retrieved data can be answered. Cleared by retention ahead of the message body.';

COMMIT;
