-- Tool routing metadata + app-context grounding (P-206, M17 Developer Platform).
--
-- WHY THIS EXISTS. Two problems only appear once a real product is running on
-- the platform:
--
--   1. THE MANIFEST IS PAID FOR EVERY TURN. Every granted tool's name, schema
--      and description are tokens in the system prompt of EVERY iteration of the
--      loop. At ~50 tools that is expensive and, worse, it degrades the model's
--      routing accuracy — a long catalogue is a harder choice, not an easier one.
--      So the model gets a BUDGETED subset, chosen deterministically from
--      routing metadata the developer declares. Keyword scoring, not a model
--      router: free, reproducible, and debuggable (a routing miss can be
--      re-run and explained; an LLM router's cannot).
--
--   2. THE FIRST QUESTION ON A RECORD PAGE IS ALWAYS ABOUT THAT RECORD. "Why is
--      this late?" asked while looking at order 12345 is answerable only if the
--      assistant knows which record is on screen. The product sends an opaque
--      {context_type, context_id, filters}; a registered descriptor says which
--      already-granted tool fetches it and which fields become the digest.
--
-- Two columns groups + one table:
--   agent_tools.routing_*         — declared by the developer in tool(), read
--                                   by the selector. All optional: a tool with
--                                   no metadata still competes on its name.
--   agent_configs.max_tools_per_turn — the budget N (0 = platform default).
--   agent_runs.app_context        — what the user was looking at, recorded so a
--                                   run resumed after an approval re-grounds on
--                                   the same record, and so the trace shows it.
--   app_context_descriptors       — org-scoped registry of context types.
--
-- The dispatch policy chain (allowlist → arg schema → RBAC → side-effect gate)
-- is untouched: the selector only decides what is OFFERED to the model, never
-- what may run, and the prefetch goes through the very same Dispatch() as a
-- model-proposed call.
BEGIN;

-- ── 1. routing metadata ──────────────────────────────────────────────────────

ALTER TABLE agent_tools
    -- Exact words that should surface this tool ("refund", "invoice"). Matched
    -- case-insensitively against the user's message.
    ADD COLUMN routing_keywords text[] NOT NULL DEFAULT '{}',
    -- Regular expressions for shapes a keyword cannot express — an order number
    -- format, an SKU pattern. Compiled and validated at save (P-089 posture: a
    -- bad regex is refused at the door, never at request time).
    ADD COLUMN routing_patterns text[] NOT NULL DEFAULT '{}',
    -- Tie-break for equal scores, before registration order. Higher wins.
    ADD COLUMN routing_priority integer NOT NULL DEFAULT 0,
    -- Offered when NOTHING scores. Without a fallback, a vague first message
    -- would reach the model with an empty catalogue and it could only guess.
    ADD COLUMN routing_fallback boolean NOT NULL DEFAULT false;

-- ── 2. the budget ────────────────────────────────────────────────────────────

ALTER TABLE agent_configs
    -- 0 means "use the platform default" rather than "offer no tools" — a zero
    -- read as a literal cap would silently mute every existing agent on upgrade.
    ADD COLUMN max_tools_per_turn integer NOT NULL DEFAULT 0
        CHECK (max_tools_per_turn >= 0 AND max_tools_per_turn <= 50);

-- ── 3. what the user was looking at ──────────────────────────────────────────

ALTER TABLE agent_runs
    -- {"context_type":"order_detail","context_id":"12345","filters":{…}} exactly
    -- as the product sent it. Never contains a client-supplied LABEL: anything a
    -- client can write is free text that would be injected into a prompt, so the
    -- API has no field to carry one. The model names the record from the DIGEST,
    -- which came out of a tool.
    ADD COLUMN app_context jsonb;

-- ── 4. context descriptors ───────────────────────────────────────────────────

CREATE TABLE app_context_descriptors (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id        uuid NOT NULL REFERENCES organizations(id) ON DELETE RESTRICT,

    -- The product's own name for a screen or view ("order_detail").
    context_type  text NOT NULL,

    -- entity = one record (an id is expected); list = many rows (filters are).
    scope         text NOT NULL CHECK (scope IN ('entity', 'list')),

    -- At most two tools get a guaranteed slot in the selector budget. Two,
    -- because a guaranteed slot is taken from the scored ones — pinning more
    -- than a couple turns the budget back into "send everything".
    pinned_tools  text[] NOT NULL DEFAULT '{}'
                  CHECK (cardinality(pinned_tools) <= 2),

    -- The already-registered tool that fetches the record, and a DECLARATIVE
    -- argument mapping ({"order_id":"$context_id"}). Declarative because the
    -- prefetch runs on the server: a closure in the developer's process cannot
    -- be called from here, so the mapping has to be data.
    prefetch_tool text NOT NULL DEFAULT '',
    prefetch_args jsonb NOT NULL DEFAULT '{}'::jsonb,

    -- Which output fields become the digest, in order, with their labels. A
    -- CURATED PROJECTION, never a raw slice of the tool output: a raw slice can
    -- cut mid-record and lets an audit column crowd out the field that mattered.
    digest_fields jsonb NOT NULL DEFAULT '[]'::jsonb,
    -- Hard ceiling on the rendered digest. The block rides in every turn's
    -- prompt, so an unbounded one is an unbounded per-turn cost.
    digest_max_chars integer NOT NULL DEFAULT 800
                     CHECK (digest_max_chars > 0 AND digest_max_chars <= 8000),

    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    created_by    uuid,
    updated_by    uuid,
    deleted_at    timestamptz
);

-- One descriptor per context type per org; the product addresses it by name.
CREATE UNIQUE INDEX idx_app_context_descriptors_org_type
    ON app_context_descriptors (org_id, lower(context_type))
    WHERE deleted_at IS NULL;

CREATE TRIGGER trg_app_context_descriptors_updated_at
    BEFORE UPDATE ON app_context_descriptors
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

COMMIT;
