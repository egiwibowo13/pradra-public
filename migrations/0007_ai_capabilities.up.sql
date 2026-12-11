-- 0007_ai_capabilities.up.sql
-- AI Capability: a modular, contract-bound intelligence unit within a solution
-- (P-021). model_version_id binding arrives in P-022.
BEGIN;

CREATE TABLE ai_capabilities (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    solution_id   uuid NOT NULL REFERENCES ai_solutions(id) ON DELETE CASCADE,
    name          text NOT NULL,
    description   text NOT NULL DEFAULT '',
    type          text NOT NULL
                  CHECK (type IN (
                      'classification', 'regression', 'forecasting', 'clustering',
                      'recommendation', 'anomaly_detection', 'time_series_anomaly'
                  )),
    input_schema  jsonb NOT NULL DEFAULT '{}'::jsonb,
    output_schema jsonb NOT NULL DEFAULT '{}'::jsonb,
    status        text NOT NULL DEFAULT 'draft'
                  CHECK (status IN (
                      'draft', 'configured', 'trained', 'deployed', 'monitored', 'retired'
                  )),
    version       integer NOT NULL DEFAULT 1,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    updated_by    uuid,
    deleted_at    timestamptz,
    UNIQUE (solution_id, name)
);

CREATE INDEX idx_ai_capabilities_solution
    ON ai_capabilities (solution_id) WHERE deleted_at IS NULL;
CREATE TRIGGER trg_ai_capabilities_updated_at
    BEFORE UPDATE ON ai_capabilities
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

COMMIT;
