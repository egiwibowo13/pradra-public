-- Knowledge code-first (P-203): knowledge sources gain a FILE origin, chunks
-- gain a page number, retrieval gains a lexical pass and neighbour expansion.
--
-- Everything here is additive and defaulted, because the existing retrieval
-- path is live: a capability already bound under P-143 must keep returning the
-- exact same chunks. `hybrid` therefore defaults to FALSE — hybrid retrieval is
-- an explicit per-binding opt-in, never a silent behaviour change under a
-- deployed capability.
--
-- Four changes:
--   1. knowledge_sources             — the original file (key, mime, bytes, pages)
--   2. knowledge_chunks              — page_number + a lexical (FTS) index
--   3. capability_retrieval_configs  — hybrid opt-in + neighbour window
BEGIN;

-- 1. Where the original bytes live. The key is ALWAYS generated server-side
-- (P-081 rule: a caller-chosen key in a shared bucket is a cross-tenant read),
-- so it is recorded, never accepted. Keeping the original is what makes a
-- re-ingest possible without asking the developer to upload again, and what
-- gives page_number a source to point back at.
ALTER TABLE knowledge_sources
    ADD COLUMN storage_key       text NOT NULL DEFAULT '',
    ADD COLUMN original_filename text NOT NULL DEFAULT '',
    ADD COLUMN mime              text NOT NULL DEFAULT '',
    ADD COLUMN bytes             bigint NOT NULL DEFAULT 0,
    ADD COLUMN page_count        integer NOT NULL DEFAULT 0;

-- 2. page_number is 0 for a source with no pagination (inline text, .txt, .md,
-- .csv) and 1-based for a paginated format (PDF). 0 means "this document has no
-- pages", never "page unknown" — a citation renders the page only when > 0.
ALTER TABLE knowledge_chunks
    ADD COLUMN page_number integer NOT NULL DEFAULT 0;

-- The lexical pass of hybrid retrieval. 'simple' (not 'english') on purpose:
-- the whole reason for a lexical pass is exact rare tokens — part numbers,
-- error codes, chapter titles — and a stemming dictionary is precisely what
-- mangles those. No extension is required: to_tsvector/websearch_to_tsquery are
-- core Postgres (CLAUDE.md §5 — a migration must never assume pg_trgm exists).
CREATE INDEX idx_knowledge_chunks_fts
    ON knowledge_chunks USING gin (to_tsvector('simple', content));

-- Neighbour expansion reads a contiguous ordinal range inside ONE
-- (source_id, source_version); this index makes that range scan ordered.
CREATE INDEX idx_knowledge_chunks_ordinal
    ON knowledge_chunks (source_id, source_version, ordinal);

-- 3. Retrieval binding: hybrid + neighbour window, both opt-in per binding.
-- context_window = 0 means "seed chunks only", i.e. the P-143 behaviour.
ALTER TABLE capability_retrieval_configs
    ADD COLUMN hybrid         boolean NOT NULL DEFAULT false,
    ADD COLUMN context_window integer NOT NULL DEFAULT 0;

-- Separate statement on purpose: a CHECK that references a column added in the
-- same ALTER TABLE relies on subcommand ordering, and this costs nothing.
ALTER TABLE capability_retrieval_configs
    ADD CONSTRAINT capability_retrieval_context_window_chk
        CHECK (context_window >= 0 AND context_window <= 10);

COMMIT;
