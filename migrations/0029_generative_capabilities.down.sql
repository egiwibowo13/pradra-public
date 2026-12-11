BEGIN;

DROP TABLE IF EXISTS capability_prompts;

-- Restore the original 0007 type whitelist. This will fail if any capability
-- was created with a generative type — intended: down-migrating with live
-- generative capabilities would strand rows the older constraint rejects.
ALTER TABLE ai_capabilities DROP CONSTRAINT ai_capabilities_type_check;
ALTER TABLE ai_capabilities ADD CONSTRAINT ai_capabilities_type_check
    CHECK (type IN (
        'classification', 'regression', 'forecasting', 'clustering',
        'recommendation', 'anomaly_detection', 'time_series_anomaly'
    ));

COMMIT;
