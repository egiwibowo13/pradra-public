-- Connectors (P-085). Two tables:
--
-- connectors — the registry: one external source (postgres, mysql, or an
-- S3-compatible object store) that a workspace pulls data from, on demand or on
-- a fixed-interval schedule, into a dataset family. Connection *config* lives
-- here in the clear (host, port, database, table, bucket, key); the connection
-- *secret* (password / secret key) lives only in secret_ciphertext, encrypted
-- with AES-256-GCM (internal/pkg/secret). docs/08 "Secrets for external
-- connections are stored in the secrets store, never in the dataset record" —
-- here that store is a ciphertext column and the plaintext never leaves the
-- process except to reach the external system at sync time.
--
-- connector_syncs — append-only history of ingest runs. Each successful run
-- produces one immutable dataset version (docs/08 lineage: "v3 ── connector
-- sync"), so the sync row is the audit trail linking a source pull to the
-- dataset version it created.
BEGIN;

CREATE TABLE connectors (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id        uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name                text NOT NULL,
    description         text NOT NULL DEFAULT '',

    type                text NOT NULL
                        CHECK (type IN ('postgres', 'mysql', 's3')),

    -- Non-secret connection config, adapter-specific:
    --   postgres/mysql: host, port, database, sslmode, schema, table, query
    --   s3:             endpoint, region, bucket, object_key, use_ssl, format
    config              jsonb NOT NULL DEFAULT '{}',
    -- AES-256-GCM(nonce||ciphertext) of a JSON credential blob. Null when the
    -- source needs no secret. Never returned by the API, never audit-logged.
    secret_ciphertext   bytea,
    -- Optional rename map applied to source columns before profiling, so an
    -- upstream column name can be normalized into the dataset schema.
    schema_mapping      jsonb NOT NULL DEFAULT '{}',

    -- The dataset family this connector feeds. Null until the first sync creates
    -- it; thereafter every sync appends a new version to the same family so the
    -- lineage is one dataset with a growing version history, not N datasets.
    dataset_name        text NOT NULL,
    target_dataset_id   uuid REFERENCES datasets(id) ON DELETE SET NULL,

    -- Arms the scheduled sweep. A disabled connector still accepts a manual
    -- sync: turning the schedule off must not remove the "sync now" button.
    enabled             boolean NOT NULL DEFAULT false,
    -- Fixed-interval schedules only (docs/08 "Pull schedule"). Cron is a later
    -- widening of this column, not a new table.
    schedule_interval   interval,
    next_sync_at        timestamptz,

    last_sync_at        timestamptz,
    last_sync_status    text CHECK (last_sync_status IN ('succeeded', 'failed')),

    status              text NOT NULL DEFAULT 'active'
                        CHECK (status IN ('active', 'disabled')),

    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    created_by          uuid,
    updated_by          uuid,
    deleted_at          timestamptz
);

-- One connector name per workspace among the living rows.
CREATE UNIQUE INDEX idx_connectors_workspace_name
    ON connectors (workspace_id, lower(name))
    WHERE deleted_at IS NULL;
-- The scheduler sweep reads exactly this predicate.
CREATE INDEX idx_connectors_due
    ON connectors (next_sync_at)
    WHERE enabled AND schedule_interval IS NOT NULL AND deleted_at IS NULL;

CREATE TRIGGER trg_connectors_updated_at
    BEFORE UPDATE ON connectors
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

CREATE TABLE connector_syncs (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    connector_id        uuid NOT NULL REFERENCES connectors(id) ON DELETE CASCADE,
    workspace_id        uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,

    trigger             text NOT NULL
                        CHECK (trigger IN ('manual', 'schedule')),
    status              text NOT NULL DEFAULT 'pending'
                        CHECK (status IN ('pending', 'running', 'succeeded', 'failed')),

    -- The dataset version this run produced. Null until the run succeeds; a
    -- failed run keeps its row (and its error) but pins no version.
    dataset_id          uuid REFERENCES datasets(id) ON DELETE SET NULL,
    dataset_version_id  uuid REFERENCES dataset_versions(id) ON DELETE SET NULL,
    row_count           bigint NOT NULL DEFAULT 0,
    error               text NOT NULL DEFAULT '',

    created_by          uuid REFERENCES users(id) ON DELETE SET NULL,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    started_at          timestamptz,
    finished_at         timestamptz
);

CREATE INDEX idx_connector_syncs_connector
    ON connector_syncs (connector_id, created_at DESC);
CREATE INDEX idx_connector_syncs_workspace
    ON connector_syncs (workspace_id, created_at DESC);
-- Backs the "one sync in flight per connector" guard.
CREATE INDEX idx_connector_syncs_active
    ON connector_syncs (connector_id, status)
    WHERE status IN ('pending', 'running');

CREATE TRIGGER trg_connector_syncs_updated_at
    BEFORE UPDATE ON connector_syncs
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

COMMENT ON COLUMN connectors.secret_ciphertext IS
    'AES-256-GCM sealed credential blob (internal/pkg/secret). Plaintext never persisted, returned, or audit-logged.';

COMMIT;
