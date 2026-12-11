# 21-role-permission.md

# Role & Permission

## Purpose

This document describes how access to Pradra Studio is controlled.

Role & Permission is the authorization layer that decides what a user is allowed to do after they have authenticated.

This document covers role-based access control, permissions, roles, and authorization.

---

# Authorization Definition

Authorization decides whether an authenticated user may perform an action on a resource.

Authorization is:

* **Identity-aware** — based on who the user is
* **Role-driven** — permissions are grouped into roles, not granted one by one
* **Scope-aware** — permissions apply within an organization or workspace
* **Enforced** — checked at every service, not only at the API Gateway
* **Auditable** — every authorization decision can be traced

```text
User
    │
    ▼
Role Assignment (scope + role)
    │
    ▼
Permissions
    │
    ▼
Authorization Decision (allow / deny)
```

Authorization is distinct from authentication: authentication proves who the user is; authorization decides what they may do.

---

# RBAC

Pradra Studio uses Role-Based Access Control (RBAC).

## RBAC Model

```text
User ── assigned ──► Role (within a Scope)
                        │
                        ▼
                   Permissions
                        │
                        ▼
                   Actions on Resources
```

| Concept | Description |
| --- | --- |
| User | The identity requesting an action |
| Role | A named bundle of permissions |
| Scope | Where the role applies (organization or workspace) |
| Permission | The right to perform an action on a resource type |
| Resource | The target of the action (dataset, model, deployment, etc.) |

## Why RBAC

* Permissions are grouped into meaningful roles, not granted one by one
* Users gain and lose access by role assignment, not by individual permission edits
* Roles map to real-world responsibilities
* Auditing is simpler: "what role did they have?" rather than "which permissions did they have?"

## Assignment Scopes

| Scope | Assignment | Example |
| --- | --- | --- |
| Platform | Platform-wide roles | Platform Administrator |
| Organization | Roles within an organization | Organization Owner, Organization Administrator |
| Workspace | Roles within a workspace | Workspace Owner, Workspace Contributor |

A user's effective permissions are the union of their role assignments across scopes.

---

# Permissions

Permissions are the atomic rights that roles grant.

## Permission Structure

A permission is expressed as `action:resource`.

| Part | Description |
| --- | --- |
| action | What is being done (create, read, update, delete, deploy, promote, train) |
| resource | What it is done to (dataset, model, deployment, workspace, etc.) |

## Standard Permissions

| Permission | Description |
| --- | --- |
| read:dataset | View a dataset |
| create:dataset | Upload a dataset |
| update:dataset | Modify dataset metadata |
| delete:dataset | Delete a dataset |
| read:model | View a model |
| train:model | Trigger training |
| promote:model | Promote a model version |
| deploy:model | Deploy a model |
| rollback:deployment | Roll back a deployment |
| read:experiment | View experiments |
| manage:workspace | Manage workspace settings and members |
| manage:organization | Manage organization settings and members |
| admin:platform | Platform-wide administration |

## Permission Categories

| Category | Examples |
| --- | --- |
| Read | read:dataset, read:model, read:experiment |
| Create | create:dataset, create:workspace |
| Update | update:dataset, update:deployment |
| Delete | delete:dataset, delete:workspace |
| Operational | train:model, deploy:model, promote:model, rollback:deployment |
| Administrative | manage:workspace, manage:organization, admin:platform |

## Permission Rules

* Permissions are never granted directly to users; they come through roles
* A permission applies only within its scope
* A permission may be conditional (e.g. promote:model only on capabilities the user owns)

---

# Roles

Roles are named bundles of permissions that map to real responsibilities.

## Platform Roles

| Role | Scope | Purpose |
| --- | --- | --- |
| Platform Administrator | Platform | Operate the entire platform |

## Organization Roles

| Role | Scope | Purpose |
| --- | --- | --- |
| Organization Owner | Organization | Accountable for the organization |
| Organization Administrator | Organization | Manage members, workspaces, configuration |
| Organization Auditor | Organization | Read-only access to all resources and audit logs |

## Workspace Roles

| Role | Scope | Purpose |
| --- | --- | --- |
| Workspace Owner | Workspace | Full control of the workspace |
| Workspace Contributor | Workspace | Build and operate AI Solutions |
| Workspace Reviewer | Workspace | Review and approve models for promotion |
| Workspace Viewer | Workspace | Read-only access |

## Consumer Roles

| Role | Scope | Purpose |
| --- | --- | --- |
| Consumer | Workspace | Invoke prediction APIs only |

The Consumer role is intended for applications and users who only need to call predictions, not build models.

## Role Definitions

Each role is defined by the set of permissions it grants.

```text
Role: Workspace Contributor

Permissions:
  read:dataset, create:dataset, update:dataset
  read:feature_set, create:feature_set
  read:model, train:model
  read:experiment
  read:deployment
  invoke:prediction
```

## Custom Roles

Organizations may define custom roles by selecting a subset of standard permissions, subject to platform limits.

| Field | Description |
| --- | --- |
| role_id | Unique identifier |
| name | Role name |
| scope | Organization or workspace |
| permissions | Set of granted permissions |
| description | Purpose of the role |

Custom roles cannot grant permissions the creating user does not have.

---

# Authorization

Authorization is the runtime process of deciding whether an action is allowed.

## Authorization Flow

```text
Request
    │
    ▼
Authenticate (API Gateway)
    │
    ▼
Resolve Scope (organization, workspace)
    │
    ▼
Resolve Roles (in scope)
    │
    ▼
Resolve Permissions
    │
    ▼
Check required permission for the action
    │
    ├── Allowed ──► Proceed
    │
    └── Denied ──► Reject + Audit
```

## Required Permission

Every API operation declares a required permission. The platform checks that the caller's roles grant that permission within the relevant scope.

| Action | Required Permission |
| --- | --- |
| Upload a dataset | create:dataset |
| Trigger training | train:model |
| Promote a model | promote:model |
| Deploy a model | deploy:model |
| Invoke a prediction | invoke:prediction |
| Invite a member | manage:workspace or manage:organization |

## Defense in Depth

Authorization is enforced at multiple layers, not only at the API Gateway.

| Layer | Check |
| --- | --- |
| API Gateway | Token valid; tenant resolved |
| Service | Caller has permission for the action |
| Resource | Caller has access to the specific resource within scope |

This prevents a service from acting on a resource the caller should not reach, even if the gateway was bypassed.

## Owner-Based Authorization

Some actions require not only a permission but also ownership of the resource.

| Action | Rule |
| --- | --- |
| Promote a model | Caller must be the capability owner or a reviewer |
| Manage a workspace | Caller must be a workspace owner or administrator |
| Delete an organization | Caller must be the organization owner |

## Denied Actions

When authorization fails:

* The request is rejected with a `FORBIDDEN` error
* The denial is recorded in the audit log
* No resource is modified

---

# Role & Permission in the Platform

## Responsibilities

* Define and manage roles
* Assign roles to users at scopes
* Resolve effective permissions for a user
* Check required permissions for actions
* Audit authorization decisions

## Interactions

```text
User Service ──► Role & Permission Service
    │
    ▼
Authorization Decision
    │
    ├──► All Services (enforce required permissions)
    ├──► Administration Service (audit decisions)
    └──>> API Gateway (reject forbidden requests)
```

---

# Best Practices

## Use Roles, Not Direct Permissions

Never grant permissions to users one by one. Assign roles so that access is understandable and auditable.

## Apply Least Privilege

Give each user the smallest role that lets them do their job. Reviewer is enough for someone who approves models; they do not need Contributor.

## Use Consumer for Applications

Applications that only call predictions should use the Consumer role (or a service account with it), not a Contributor role.

## Prefer Scope Narrowest

When a user needs access to one workspace, grant a workspace role, not an organization role. Organization roles grant broad reach.

## Review Roles Periodically

Members change roles and teams. Periodic reviews prevent stale over-permissioned accounts.

## Separate Build and Approve

The person who builds a model should not be the only person who can promote it. Separation of duties prevents unilateral production changes.

## Audit Denials Too

Authorization denials are as informative as approvals. A spike in denials often indicates either a misconfigured role or a probing attacker.

---

# Related Documents

| Topic | Document |
| --- | --- |
| Core concepts | 03-core-concepts.md |
| System architecture | 04-system-architecture.md |
| Organization | 18-organization.md |
| Workspace | 19-workspace.md |
| User Management | 20-user-management.md |
| Security | 25-security.md |
| API Design | 22-api-design.md |