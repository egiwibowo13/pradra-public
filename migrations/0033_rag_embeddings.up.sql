-- Embeddings Store & RAG (P-143). Knowledge sources are workspace-scoped like
-- datasets: ingested (chunk -> embed -> store) into pgvector on the EXISTING
-- Postgres, retrieved as part of a generative capability version, and every RAG
-- answer records which chunks it saw so it is explainable after the fact.
--
-- Boring where it matters: pgvector inside the Postgres we already run, not a
-- second stateful service (docs future/05 "RAG and Embeddings Store").
--
-- Four changes:
--   1. the vector extension on the existing database
--   2. knowledge_sources             — a versioned, workspace-scoped source
--   3. knowledge_chunks              — chunk text + embedding, keyed by source version
--   4. capability_retrieval_configs  — retrieval binding pinned to a source version
--   5. retrieved_chunks on prediction_history — the RAG answer's chunk lineage
BEGIN;

-- 1. pgvector. The dev image ships it (pgvector/pgvector:pg16); prod Postgres
-- must have the extension available. Idempotent, like the other extensions.
CREATE EXTENSION IF NOT EXISTS vector;

-- 2. A knowledge source is workspace-scoped and versioned: re-ingesting bumps
-- version and writes a fresh generation of chunks, so a capability can pin an
-- exact source version and never see a source shift under it. The embedding
-- model is pinned per source (adapter + exact identifier) — retrieval MUST embed
-- the query with the same model the chunks were embedded with, or the vectors
-- are not comparable.
CREATE TABLE knowledge_sources (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id              uuid NOT NULL,
    workspace_id        uuid NOT NULL,
    name                text NOT NULL,
    description         text NOT NULL DEFAULT '',
    -- draft -> ingesting -> ready | flagged | failed. `flagged` = PII found and
    -- not yet acknowledged; retrieval refuses a source that is not `ready`.
    status              text NOT NULL DEFAULT 'draft',
    version             integer NOT NULL DEFAULT 0,      -- 0 = never ingested
    adapter_id          uuid NOT NULL,                   -- embedding model adapter (P-140)
    embedding_model     text NOT NULL,                   -- exact pinned embedding identifier
    chunk_size          integer NOT NULL DEFAULT 1000,   -- target chars per chunk
    chunk_overlap       integer NOT NULL DEFAULT 100,    -- chars of overlap between chunks
    pii_scan_enabled    boolean NOT NULL DEFAULT false,
    pii_flagged         boolean NOT NULL DEFAULT false,
    pii_findings        jsonb NOT NULL DEFAULT '[]'::jsonb,
    pii_acknowledged_at timestamptz,
    pii_acknowledged_by uuid,
    chunk_count         integer NOT NULL DEFAULT 0,
    last_error          text NOT NULL DEFAULT '',
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    created_by          uuid,
    deleted_at          timestamptz,
    CONSTRAINT knowledge_sources_status_chk
        CHECK (status IN ('draft', 'ingesting', 'ready', 'flagged', 'failed')),
    CONSTRAINT knowledge_sources_chunk_size_chk CHECK (chunk_size > 0),
    CONSTRAINT knowledge_sources_overlap_chk CHECK (chunk_overlap >= 0 AND chunk_overlap < chunk_size)
);
CREATE INDEX idx_knowledge_sources_workspace
    ON knowledge_sources (workspace_id) WHERE deleted_at IS NULL;

-- 3. One row per chunk of one source version. The embedding column is an
-- unbounded `vector` (dimension fixed per row by the embedding model), so a
-- source using a 768-dim model and one using a 1536-dim model coexist. Retrieval
-- is exact KNN filtered to a single (source_id, source_version) — no ANN index
-- until scale demands one (plan: out of scope), and because a source_id maps to
-- exactly one workspace, a query can never reach another workspace's chunks.
CREATE TABLE knowledge_chunks (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    source_id      uuid NOT NULL REFERENCES knowledge_sources (id) ON DELETE RESTRICT,
    source_version integer NOT NULL,
    workspace_id   uuid NOT NULL,
    ordinal        integer NOT NULL,       -- position in the source, for stable ordering
    content        text NOT NULL,
    token_count    integer NOT NULL DEFAULT 0,
    embedding      vector NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_knowledge_chunks_source ON knowledge_chunks (source_id, source_version);

-- 4. The retrieval binding is part of the capability configuration: which source
-- version to retrieve from, how many chunks, and a minimum similarity floor.
-- One active binding per capability (mirrors the single active prompt version).
CREATE TABLE capability_retrieval_configs (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    capability_id  uuid NOT NULL,
    workspace_id   uuid NOT NULL,
    source_id      uuid NOT NULL REFERENCES knowledge_sources (id) ON DELETE RESTRICT,
    source_version integer NOT NULL,        -- pinned: source updates do not move the capability
    top_k          integer NOT NULL DEFAULT 4,
    min_score      double precision NOT NULL DEFAULT 0,  -- cosine similarity floor [0,1]
    active         boolean NOT NULL DEFAULT true,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    created_by     uuid,
    CONSTRAINT capability_retrieval_top_k_chk CHECK (top_k > 0 AND top_k <= 50),
    CONSTRAINT capability_retrieval_min_score_chk CHECK (min_score >= 0 AND min_score <= 1)
);
CREATE UNIQUE INDEX uq_capability_retrieval_active
    ON capability_retrieval_configs (capability_id) WHERE active;

-- 5. RAG answer lineage: which chunks were retrieved for this prediction. Empty
-- array for a non-RAG prediction (classic ML or a generative capability with no
-- retrieval binding), so the column is uniform across all history rows.
ALTER TABLE prediction_history
    ADD COLUMN retrieved_chunks jsonb NOT NULL DEFAULT '[]'::jsonb;

COMMIT;
