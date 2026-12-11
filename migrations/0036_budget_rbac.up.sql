-- Budget & Cost Management UI (P-149). Backend gap fix: GET /generative-budgets
-- had no RBAC check and no org scope at all — any authenticated user of any org
-- could list every org's budgets, capability ids, and USD/token limits. This adds
-- the permission; http.go/service.go/repository.go (this same change set) wire
-- it in and add the org-scoped WHERE clause. No new tables — generative_budgets
-- and generative_spend (migration 0031) are unchanged.
--
-- Permission: manage:budget. Same grant shape as manage:secrets (0035) /
-- manage:model_adapter (0028) / manage:finetune (0034).
BEGIN;

INSERT INTO permissions (action, resource, description) VALUES
  ('manage', 'budget', 'Manage the organization''s generative AI budgets and view spend')
ON CONFLICT (action, resource) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r CROSS JOIN permissions p
WHERE r.name = 'platform_admin' AND r.scope = 'platform'
  AND (p.action, p.resource) = ('manage', 'budget')
ON CONFLICT (role_id, permission_id) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
JOIN permissions p ON (p.action, p.resource) = ('manage', 'budget')
WHERE r.name = 'org_admin' AND r.scope = 'organization'
ON CONFLICT (role_id, permission_id) DO NOTHING;

COMMIT;
