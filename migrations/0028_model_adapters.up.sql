-- LLM Model Adapter Registry (P-140). The neutral registry that lets open- and
-- closed-weight models sit side by side as backends for generative capabilities
-- (P-141), chosen per use case for quality, cost, and data sensitivity.
--
-- model_adapters — per-organization registry: one row = one configured model
-- backend (a closed provider API like Anthropic/OpenAI, or a self-hosted open
-- model on the Inference Plane). Non-secret config (base URL, provider options)
-- lives here in the clear; the provider API key lives ONLY in secret_ciphertext,
-- AES-256-GCM sealed (internal/pkg/secret, the P-085 pattern) — never returned
-- by the API, never audit-logged. Each adapter pins an EXACT model identifier
-- (e.g. 'claude-opus-4-8'); "the latest model" without a pin is refused, because
-- a silent provider upgrade is a lineage violation.
--
-- capability_model_pins — binds a capability (version) to one adapter and
-- SNAPSHOTS the exact model identifier at pin time, so a generative output can
-- always be traced to prompt version + model identifier + config even if the
-- adapter's current identifier is later changed. Swapping the adapter is a
-- config change here, not a caller code change (P-140 acceptance).
BEGIN;

CREATE TABLE model_adapters (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id              uuid NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    name                text NOT NULL,
    description         text NOT NULL DEFAULT '',

    -- Which backend this adapter talks to. Two closed providers plus the
    -- self-hosted path (Inference Plane) ship in P-140; new providers widen this
    -- CHECK, they are not a new table.
    provider            text NOT NULL
                        CHECK (provider IN ('anthropic', 'openai', 'selfhosted')),

    -- The EXACT pinned model identifier. Not nullable, no "latest" sentinel: an
    -- output must always trace to a concrete model string.
    model_identifier    text NOT NULL,

    -- Non-secret provider config: base_url override, self-hosted endpoint, org
    -- headers, etc. The API key is never here — it is sealed in secret_ciphertext.
    config              jsonb NOT NULL DEFAULT '{}',
    -- AES-256-GCM(nonce||ciphertext) of a JSON credential blob (the API key).
    -- Null when the backend needs none (a self-hosted model behind the mesh).
    -- Never returned by the API, never audit-logged.
    secret_ciphertext   bytea,

    -- Which adapters an org has turned on. A disabled adapter cannot be resolved
    -- for serving and cannot be freshly pinned.
    enabled             boolean NOT NULL DEFAULT true,
    -- Surfaced provider deprecation: an adapter still resolves (existing pins
    -- keep serving) but the deprecation is visible so operators can migrate.
    deprecated          boolean NOT NULL DEFAULT false,
    deprecation_note    text NOT NULL DEFAULT '',

    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    created_by          uuid,
    updated_by          uuid,
    deleted_at          timestamptz
);

-- One adapter name per org among the living rows.
CREATE UNIQUE INDEX idx_model_adapters_org_name
    ON model_adapters (org_id, lower(name))
    WHERE deleted_at IS NULL;
CREATE INDEX idx_model_adapters_org
    ON model_adapters (org_id)
    WHERE deleted_at IS NULL;

CREATE TRIGGER trg_model_adapters_updated_at
    BEFORE UPDATE ON model_adapters
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

CREATE TABLE capability_model_pins (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    capability_id       uuid NOT NULL REFERENCES ai_capabilities(id) ON DELETE CASCADE,
    -- The capability version this pin is for. P-141 pins per generative
    -- capability version; 0 means "the capability's current configuration" so
    -- the pin is usable before P-141 introduces version rows — no migration
    -- needed when it does.
    capability_version  integer NOT NULL DEFAULT 0,

    -- RESTRICT, not CASCADE: an adapter with a live pin must not be deleted out
    -- from under a served capability. The service surfaces the conflict.
    adapter_id          uuid NOT NULL REFERENCES model_adapters(id) ON DELETE RESTRICT,
    -- Snapshot of the adapter's provider + exact identifier AT PIN TIME. This is
    -- the lineage anchor: it is what an output is attributed to, independent of
    -- any later edit to the adapter row.
    provider            text NOT NULL,
    model_identifier    text NOT NULL,

    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    created_by          uuid
);

-- One pin per (capability, version): re-pinning is an upsert, not a second row.
CREATE UNIQUE INDEX idx_capability_model_pins_cap_version
    ON capability_model_pins (capability_id, capability_version);
CREATE INDEX idx_capability_model_pins_adapter
    ON capability_model_pins (adapter_id);

CREATE TRIGGER trg_capability_model_pins_updated_at
    BEFORE UPDATE ON capability_model_pins
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

COMMENT ON COLUMN model_adapters.secret_ciphertext IS
    'AES-256-GCM sealed provider API key (internal/pkg/secret). Plaintext never persisted, returned, or audit-logged.';
COMMENT ON COLUMN model_adapters.model_identifier IS
    'Exact pinned model id. No "latest" sentinel: outputs must trace to a concrete model.';

-- ---------------------------------------------------------------------------
-- Permission: manage:model_adapter. Granted to platform_admin (all scopes) and
-- org_admin (their org), following the 0026 feature-flag seed style.
-- ---------------------------------------------------------------------------
INSERT INTO permissions (action, resource, description) VALUES
  ('manage', 'model_adapter', 'Manage LLM model adapters and capability model pins')
ON CONFLICT (action, resource) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r CROSS JOIN permissions p
WHERE r.name = 'platform_admin' AND r.scope = 'platform'
  AND (p.action, p.resource) = ('manage', 'model_adapter')
ON CONFLICT (role_id, permission_id) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
JOIN permissions p ON (p.action, p.resource) = ('manage', 'model_adapter')
WHERE r.name = 'org_admin' AND r.scope = 'organization'
ON CONFLICT (role_id, permission_id) DO NOTHING;

COMMENT ON TABLE model_adapters IS
    'Per-org LLM model adapter registry (P-140). Open + closed weights side by side; API keys sealed, model identifiers pinned exactly.';

COMMIT;
