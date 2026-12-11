-- Generative Capability Types & Prompt Versioning (P-141). Generative
-- capabilities (text_generation, summarization, extraction, embedding) are
-- contract-bound like classic ones, but backed by an LLM adapter (P-140) plus a
-- versioned prompt instead of a trained model artifact.
--
-- Two changes:
--   1. Widen ai_capabilities.type to admit the four generative types.
--   2. capability_prompts — the versioned prompt store. A prompt is PART OF the
--      capability configuration: any change to the template, system text, or
--      generation config produces a NEW version (rows are immutable once written;
--      there is no in-place edit). Exactly one version is `active` at a time —
--      the one that serves — so deploying a capability means pointing `active` at
--      a version that passed evaluation (the P-142 gate, when built). Prompt
--      edits therefore never reach production unevaluated.
BEGIN;

-- 1. Admit the generative capability types. The inline CHECK from 0007 is
-- auto-named ai_capabilities_type_check.
ALTER TABLE ai_capabilities DROP CONSTRAINT ai_capabilities_type_check;
ALTER TABLE ai_capabilities ADD CONSTRAINT ai_capabilities_type_check
    CHECK (type IN (
        'classification', 'regression', 'forecasting', 'clustering',
        'recommendation', 'anomaly_detection', 'time_series_anomaly',
        'text_generation', 'summarization', 'extraction', 'embedding'
    ));

-- 2. Versioned prompts.
CREATE TABLE capability_prompts (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    capability_id      uuid NOT NULL REFERENCES ai_capabilities(id) ON DELETE CASCADE,
    -- Auto-incremented per capability by the service (max+1 under a row lock),
    -- mirroring how model versions increment per (workspace, name).
    version            integer NOT NULL,

    -- The prompt template: literal text with {{field}} placeholders bound to the
    -- capability's declared input fields. Placeholders are DATA holes, never
    -- instruction holes — user input flows only into a placeholder, so it can
    -- never restructure the template (prompt-injection separation, docs future/05).
    template           text NOT NULL,
    -- Optional system instruction (trusted); separated from user data.
    system_prompt      text NOT NULL DEFAULT '',
    -- Sampling config that is part of THIS version: {temperature, max_tokens, stop}.
    -- Changing it is a new version, exactly like changing the template.
    generation_config  jsonb NOT NULL DEFAULT '{}',

    -- Exactly one active version per capability serves. A partial unique index
    -- enforces the invariant in the DB, not just the app (§6.1).
    active             boolean NOT NULL DEFAULT false,

    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    created_by         uuid
);

-- One row per (capability, version): the version is the immutable identity.
CREATE UNIQUE INDEX idx_capability_prompts_cap_version
    ON capability_prompts (capability_id, version);
-- At most one active version per capability.
CREATE UNIQUE INDEX idx_capability_prompts_active
    ON capability_prompts (capability_id)
    WHERE active;

CREATE TRIGGER trg_capability_prompts_updated_at
    BEFORE UPDATE ON capability_prompts
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

COMMENT ON TABLE capability_prompts IS
    'Versioned prompts for generative capabilities (P-141). Immutable rows; one active version serves; a prompt change is a new version, never an in-place edit.';

COMMIT;
