-- Reverse P-201. Dropping tool_worker_pools would fail while agent_tools still
-- references it, so the column goes first. Any `external` tool row must also go
-- before the backing CHECK is narrowed back, or the constraint would be
-- rejected on existing data.
BEGIN;

DELETE FROM role_permissions
WHERE permission_id IN (SELECT id FROM permissions WHERE (action, resource) = ('manage', 'tool_worker'));
DELETE FROM permissions WHERE (action, resource) = ('manage', 'tool_worker');

ALTER TABLE agent_runs DROP COLUMN IF EXISTS principal;

DROP INDEX IF EXISTS idx_agent_tools_worker_pool;
ALTER TABLE agent_tools DROP COLUMN IF EXISTS worker_pool_id;
ALTER TABLE agent_tools DROP COLUMN IF EXISTS managed_by;

-- External tools cannot survive the narrowed whitelist.
DELETE FROM agent_tool_grants
WHERE tool_id IN (SELECT id FROM agent_tools WHERE backing = 'external');
DELETE FROM agent_tools WHERE backing = 'external';

ALTER TABLE agent_tools DROP CONSTRAINT agent_tools_backing_check;
ALTER TABLE agent_tools ADD CONSTRAINT agent_tools_backing_check
    CHECK (backing IN ('native', 'connector', 'plugin'));

DROP TABLE IF EXISTS tool_jobs;
DROP TABLE IF EXISTS tool_workers;
DROP TABLE IF EXISTS tool_worker_pools;

COMMIT;
