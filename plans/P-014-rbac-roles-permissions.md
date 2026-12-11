# P-014 — RBAC Roles & Permissions

- Milestone: M1
- Status: DONE
- Dependencies: P-011, P-012
- Doc Ref: docs/21-role-permission.md
- Started: 2026-07-07
- Finished: 2026-07-07

## Goal
Roles & permissions + enforcement pada handlers untuk kontrol akses berbasis peran.

## Scope
In:
- Tabel `roles`, `permissions`, `role_permissions`, `user_roles`
- Predefined roles: `org_admin`, `workspace_member`, `viewer`
- Permission checker middleware
- Enforce pada endpoint org/workspace/user/token
Out:
- Custom roles (post-MVP)
- Attribute-based access control (post-MVP)

## Tasks
- [x] Migration roles, permissions, role_permissions, user_roles — tabel sudah di 0001; migration 0004 seed predefined roles+permissions+role_permissions
- [x] Seed predefined roles + permissions (platform_admin, org_admin, workspace_member, viewer)
- [x] Permission service (check user → role → permission)
- [x] require-permission middleware (httpserver.RequirePermission + Authorizer interface)
- [x] Enforce existing endpoints (org/workspace via MountRoutesWithAuthz; role-assignment via admin:platform)
- [x] Tests unit + integration

## Acceptance Criteria
- [x] viewer → 403 pada operasi write
- [x] org_admin dapat manage workspace
- [x] workspace_member dapat read workspace
- [x] permission checks tested untuk setiap role

## Notes
Permission disimpan sebagai `action:resource` (mis. `workspace:read`) per docs/21; mapping role → permission explicit via role_permissions, hindari hardcode di handler.

Implementasi: internal/modules/rbac (model/repository/service/http). Migration 0004_rbac_seed idempotent (ON CONFLICT DO NOTHING). Permissions: organization(create/read/update/delete/manage), workspace(create/read/update/delete/manage/manage_members), user(read/manage), platform(admin). Roles: platform_admin (all, scope=platform), org_admin (workspace CRUD+manage+manage_members + org read/update + user read, scope=organization), workspace_member (workspace:read, scope=workspace), viewer (workspace:read + organization:read, scope=workspace). rbac.Service.Check = EXISTS user_roles JOIN role_permissions JOIN permissions WHERE user_id + action + resource AND (scope_type=platform OR scope_id = ANY(scopeIDs)). httpserver.RequirePermission(authz, action, resource, scopeResolver) middleware; nil authz = no enforcement (tests). org/workspace dapat MountRoutesWithAuthz; scope resolver: org by {id}; workspace create from body organization_id, list from query, by-id load workspace → [wsID, orgID] (org-scoped roles apply). Bootstrap: user pertama yang register di-assign platform_admin (user.RoleAssigner interface, rbac.Service.AssignPlatformAdmin, user.repo.Count). Endpoint: GET /roles, POST /users/{userID}/roles (admin:platform). /me & /me/tokens tetap self-service (tanpa RBAC). Custom roles & ABAC out-of-scope (post-MVP).

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-07 | DONE | RBAC: internal/modules/rbac (model/repository/service/http). Migration 0004_rbac_seed (permissions 14, roles 4, role_permissions; ON CONFLICT idempotent). rbac.Service.Check via SQL EXISTS (platform scope OR scope_id ANY). httpserver.Authorizer interface + RequirePermission middleware + ScopeResolver. organization & workspace: MountRoutesWithAuthz dengan scope resolver per route (org by {id}; ws create from body, list from query, by-id load ws → [wsID,orgID]). Bootstrap first-user → platform_admin (user.RoleAssigner + Count). Endpoint GET /roles + POST /users/{userID}/roles (admin:platform). OpenAPI: /roles, /users/{userID}/roles + schema (Role/RoleScope/RoleList/AssignRoleRequest) + Forbidden response. Tests: rbac service unit (platform/org/workspace scope, viewer-deny-write, assign validation, AssignPlatformAdmin), enforcement integration via DB real (platform_admin create org 201, viewer 403 write + 200 read, org_admin create ws 201 + 403 create org, workspace_member 200 read + 403 update, no-role 403), user bootstrap unit (first user admin, second not). go build/vet/test green, openapi-lint + codegen green. M1: 5/6. |