-- LLM Fine-Tuning (P-144). Two paths, one lifecycle: a self-hosted path
-- (LoRA/QLoRA, weights the platform owns, artifact in object storage) and a
-- provider path (submit to a provider fine-tune API, the artifact is the
-- provider's model id). Both produce a candidate model adapter (P-140) that is
-- pinned + evaluated (P-142 golden set) + activated through the EXISTING
-- generative promotion path — there is no new promotion path here, so a
-- fine-tuned model cannot ship without clearing the same acceptance gate a
-- hand-built one does.
--
-- finetune_consents — per-org, per-provider consent to upload training data to a
-- closed provider. Refused by default (no row = no consent); an explicit grant is
-- recorded like a license acceptance, with who granted it and when. The
-- self-hosted path needs none — that data never leaves the platform.
--
-- finetune_jobs — the experiment record for one fine-tune run: dataset version,
-- hyperparameters, provider job id, cost, and the resulting model identifier /
-- artifact. It is the lineage anchor that states, in the open, that a
-- provider-path model's portability is limited — the record does not hide it.
BEGIN;

CREATE TABLE finetune_consents (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id              uuid NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,

    -- Which provider the org has consented to upload training data to. Same
    -- closed vocabulary as model_adapters.provider; 'selfhosted' never needs a
    -- consent row but is permitted so the CHECK stays aligned.
    provider            text NOT NULL
                        CHECK (provider IN ('anthropic', 'openai', 'selfhosted')),

    -- Who accepted, when, and any note. granted_by is a plain uuid (no FK), the
    -- 0028 convention for actor columns.
    granted_by          uuid,
    note                text NOT NULL DEFAULT '',

    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    deleted_at          timestamptz
);

-- One live consent per (org, provider). Revoking soft-deletes; re-granting is a
-- fresh row, so the grant history is preserved.
CREATE UNIQUE INDEX idx_finetune_consents_org_provider
    ON finetune_consents (org_id, provider)
    WHERE deleted_at IS NULL;

CREATE TRIGGER trg_finetune_consents_updated_at
    BEFORE UPDATE ON finetune_consents
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

CREATE TABLE finetune_jobs (
    id                      uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id                  uuid NOT NULL REFERENCES organizations(id) ON DELETE RESTRICT,
    workspace_id            uuid NOT NULL REFERENCES workspaces(id) ON DELETE RESTRICT,
    -- The capability the fine-tuned model is a candidate for. RESTRICT so a job's
    -- lineage cannot be deleted out from under it.
    capability_id           uuid NOT NULL REFERENCES ai_capabilities(id) ON DELETE RESTRICT,

    -- Which path produced this candidate. 'selfhosted' weights live in object
    -- storage (artifact_key); 'provider' weights live at the provider
    -- (result_model_identifier is the provider's model id).
    path                    text NOT NULL CHECK (path IN ('selfhosted', 'provider')),
    provider                text NOT NULL
                            CHECK (provider IN ('anthropic', 'openai', 'selfhosted')),

    -- The base model fine-tuned from, and the prepared training data.
    base_model_identifier   text NOT NULL,
    dataset_version_id      uuid NOT NULL,
    hyperparams             jsonb NOT NULL DEFAULT '{}',

    status                  text NOT NULL DEFAULT 'pending'
                            CHECK (status IN ('pending', 'running', 'succeeded', 'failed', 'cancelled')),

    -- Filled as the run progresses. provider_job_id is the backend's handle (the
    -- portability caveat made explicit); result_model_identifier + artifact_key
    -- are the candidate's coordinates; candidate_adapter_id is the registry row
    -- created on success (the "candidate → registry" step).
    provider_job_id         text NOT NULL DEFAULT '',
    result_model_identifier text NOT NULL DEFAULT '',
    artifact_key            text NOT NULL DEFAULT '',
    candidate_adapter_id    uuid REFERENCES model_adapters(id) ON DELETE SET NULL,

    -- USD cost of the fine-tune job, booked against the org budget (P-145).
    cost_usd                numeric(14,6) NOT NULL DEFAULT 0,
    error                   text NOT NULL DEFAULT '',

    created_by              uuid,
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now(),
    started_at              timestamptz,
    finished_at             timestamptz,
    deleted_at              timestamptz
);

CREATE INDEX idx_finetune_jobs_capability
    ON finetune_jobs (capability_id)
    WHERE deleted_at IS NULL;
CREATE INDEX idx_finetune_jobs_org
    ON finetune_jobs (org_id)
    WHERE deleted_at IS NULL;

CREATE TRIGGER trg_finetune_jobs_updated_at
    BEFORE UPDATE ON finetune_jobs
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

COMMENT ON TABLE finetune_consents IS
    'Per-org, per-provider consent to upload training data to a closed provider (P-144). Refused by default; an explicit grant is recorded like a license acceptance.';
COMMENT ON TABLE finetune_jobs IS
    'Fine-tune experiment record (P-144): dataset version, hyperparams, provider job id, cost, resulting model. The lineage anchor for both the self-hosted and provider paths.';
COMMENT ON COLUMN finetune_jobs.provider_job_id IS
    'Provider-side fine-tune job id. Present for provider-path jobs; the portability caveat stated in the open, not hidden.';

-- ---------------------------------------------------------------------------
-- Permission: manage:finetune. Same grant shape as manage:model_adapter (0028).
-- ---------------------------------------------------------------------------
INSERT INTO permissions (action, resource, description) VALUES
  ('manage', 'finetune', 'Manage LLM fine-tune jobs and provider data-upload consent')
ON CONFLICT (action, resource) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r CROSS JOIN permissions p
WHERE r.name = 'platform_admin' AND r.scope = 'platform'
  AND (p.action, p.resource) = ('manage', 'finetune')
ON CONFLICT (role_id, permission_id) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
JOIN permissions p ON (p.action, p.resource) = ('manage', 'finetune')
WHERE r.name = 'org_admin' AND r.scope = 'organization'
ON CONFLICT (role_id, permission_id) DO NOTHING;

COMMIT;
