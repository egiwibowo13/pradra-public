BEGIN;

DELETE FROM role_permissions rp
USING permissions p
WHERE rp.permission_id = p.id
  AND (p.action, p.resource) = ('manage', 'agent_tool');

DELETE FROM permissions WHERE (action, resource) = ('manage', 'agent_tool');

DROP TABLE IF EXISTS agent_tool_grants;
DROP TABLE IF EXISTS agent_tools;

COMMIT;
