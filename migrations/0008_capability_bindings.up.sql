-- 0008_capability_bindings.up.sql
-- Capability ↔ model version binding (P-022). Exactly one binding is active per
-- capability at a time, enforced by a partial unique index.
--
-- NOTE: model_version_id is an opaque uuid reference for now (P-052 model
-- registry is not yet implemented). P-052 will add the models/model_versions
-- tables and a foreign key; the plan explicitly allows this stub binding.
BEGIN;

CREATE TABLE capability_bindings (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    capability_id    uuid NOT NULL REFERENCES ai_capabilities(id) ON DELETE CASCADE,
    model_version_id uuid NOT NULL,
    active           boolean NOT NULL DEFAULT false,
    note             text NOT NULL DEFAULT '',
    version          integer NOT NULL DEFAULT 1,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    updated_by       uuid,
    UNIQUE (capability_id, model_version_id)
);

CREATE INDEX idx_capability_bindings_capability
    ON capability_bindings (capability_id);
-- At most one active binding per capability.
CREATE UNIQUE INDEX idx_capability_bindings_active
    ON capability_bindings (capability_id) WHERE active = true;

COMMIT;
