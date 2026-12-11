BEGIN;

DROP TABLE IF EXISTS agent_steps;
DROP TABLE IF EXISTS agent_runs;
DROP TABLE IF EXISTS agent_configs;

-- Restore the 0029 type whitelist. Any rows using 'agent' must be gone first;
-- delete them explicitly so the constraint can be reinstated.
DELETE FROM ai_capabilities WHERE type = 'agent';
ALTER TABLE ai_capabilities DROP CONSTRAINT ai_capabilities_type_check;
ALTER TABLE ai_capabilities ADD CONSTRAINT ai_capabilities_type_check
    CHECK (type IN (
        'classification', 'regression', 'forecasting', 'clustering',
        'recommendation', 'anomaly_detection', 'time_series_anomaly',
        'text_generation', 'summarization', 'extraction', 'embedding'
    ));

COMMIT;
