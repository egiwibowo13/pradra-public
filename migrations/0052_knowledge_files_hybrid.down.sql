BEGIN;

ALTER TABLE capability_retrieval_configs
    DROP CONSTRAINT IF EXISTS capability_retrieval_context_window_chk,
    DROP COLUMN IF EXISTS context_window,
    DROP COLUMN IF EXISTS hybrid;

DROP INDEX IF EXISTS idx_knowledge_chunks_ordinal;
DROP INDEX IF EXISTS idx_knowledge_chunks_fts;

ALTER TABLE knowledge_chunks
    DROP COLUMN IF EXISTS page_number;

ALTER TABLE knowledge_sources
    DROP COLUMN IF EXISTS page_count,
    DROP COLUMN IF EXISTS bytes,
    DROP COLUMN IF EXISTS mime,
    DROP COLUMN IF EXISTS original_filename,
    DROP COLUMN IF EXISTS storage_key;

COMMIT;
