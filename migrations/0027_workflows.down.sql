BEGIN;

DROP TABLE IF EXISTS workflow_step_runs;
DROP TABLE IF EXISTS workflow_runs;
-- Drop the self-referential FK before the versions table it points at.
ALTER TABLE workflows DROP CONSTRAINT IF EXISTS fk_workflows_current_version;
DROP TABLE IF EXISTS workflow_versions;
DROP TABLE IF EXISTS workflows;

COMMIT;
