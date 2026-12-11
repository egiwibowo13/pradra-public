BEGIN;

ALTER TABLE prediction_history DROP COLUMN IF EXISTS retrieved_chunks;

DROP TABLE IF EXISTS capability_retrieval_configs;
DROP TABLE IF EXISTS knowledge_chunks;
DROP TABLE IF EXISTS knowledge_sources;

-- The vector extension is left installed: other objects created after this
-- migration may depend on it, and dropping an extension is not reversible data.

COMMIT;
