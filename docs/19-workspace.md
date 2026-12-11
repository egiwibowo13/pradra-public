# 19-workspace.md

# Workspace

## Purpose

This document describes how workspaces organize AI Solutions in Pradra Studio.

A Workspace is a logical boundary within an Organization used to group related AI Solutions, members, and resources.

This document covers the workspace structure, membership, isolation, and collaboration.

---

# Workspace Definition

A Workspace is the primary collaboration and isolation boundary below the organization.

A workspace is:

* **Organization-scoped** — belongs to exactly one organization
* **Collaborative** — has members with assigned roles
* **Isolated** — resources are not visible outside the workspace by default
* **Reusable** — can host multiple AI Solutions
* **Configurable** — has its own settings within organization limits

```text
Organization
    │
    ├── Workspace: Asset Intelligence Team
    │       ├── Members
    │       ├── AI Solutions
    │       └── Datasets
    │
    └── Workspace: Customer Intelligence Team
            ├── Members
            ├── AI Solutions
            └── Datasets
```

Workspaces let an organization separate teams, domains, or projects without creating separate organizations.

---

# Workspace Structure

## Contents

| Element | Description |
| --- | --- |
| Members | Users invited to the workspace with assigned roles |
| AI Solutions | Business solutions hosted in the workspace |
| Datasets | Data owned at the workspace level |
| Feature Sets | Derived features owned at the workspace level |
| Models | Model families produced in the workspace |
| Deployments | Deployments created in the workspace |
| Configuration | Workspace-level settings |

## Hierarchy

```text
Workspace
    │
    ├── AI Solution
    │       └── AI Capability
    │               ├── Dataset
    │               ├── Feature Set
    │               ├── AI Model
    │               └── Deployment
    │
    └── Shared Datasets
```

Datasets can be owned at the workspace level and referenced by multiple AI Solutions within the same workspace.

## Resource Ownership

Every resource in a workspace belongs to that workspace. A resource cannot be silently moved between workspaces; cross-workspace sharing is explicit and permissioned.

---

# Membership

Membership controls who can access a workspace and what they can do.

## Member Roles

| Role | Permissions |
| --- | --- |
| Workspace Owner | Full control of the workspace and its members |
| Workspace Contributor | Create and manage resources |
| Workspace Viewer | Read-only access to resources |
| Workspace Guest | Limited access to specific resources |

## Membership Operations

| Operation | Description |
| --- | --- |
| Invite | Send an invitation to a user |
| Accept | User accepts the invitation and joins |
| Assign Role | Change a member's role |
| Remove | Remove a member from the workspace |

## Invitation Flow

```text
Workspace Owner
    │
    ▼
Invite User (email, role)
    │
    ▼
Invitation Sent
    │
    ▼ user accepts
Member Added to Workspace
```

## Member Profile

| Field | Description |
| --- | --- |
| user_id | User identifier |
| workspace_id | Workspace identifier |
| role | Role in the workspace |
| invited_at | When the invitation was sent |
| joined_at | When the user joined |
| status | active, suspended |

---

# Isolation

Isolation ensures that workspaces do not interfere with each other.

## Isolation Dimensions

| Dimension | Description |
| --- | --- |
| Data isolation | Resources in one workspace are not visible in another |
| Permission isolation | Membership in one workspace does not grant access to another |
| Resource isolation | Quotas and resources are tracked per workspace |
| Naming isolation | Resource names are scoped within the workspace |

## Visibility Default

By default, a user can only see workspaces they are a member of. A user may be a member of multiple workspaces within an organization.

## Cross-Workspace Sharing

Where reuse is needed, resources can be shared explicitly across workspaces.

```text
Workspace A ── shares dataset ──► Workspace B
```

| Sharable Resource | Sharing Model |
| --- | --- |
| Dataset | Read-only reference |
| Feature Set | Read-only reference |
| AI Capability | Capability endpoint consumption |

Sharing is one-directional and revocable. The owning workspace retains control.

## Quota Isolation

Each workspace can have quotas allocated from the organization's total quota. This prevents one workspace from consuming the organization's entire budget.

| Resource | Scope |
| --- | --- |
| Concurrent training jobs | Per workspace |
| Storage | Per workspace |
| Deployments | Per workspace |

---

# Collaboration

Collaboration is how members work together inside a workspace.

## Collaboration Features

| Feature | Description |
| --- | --- |
| Shared resources | Datasets, feature sets, and solutions visible to members |
| Roles | Permissions tailored to each member's responsibility |
| Activity feed | Recent changes and events in the workspace |
| Comments and tags | Lightweight context on resources |
| Audit trail | Who changed what, retained for governance |

## Collaboration Patterns

| Pattern | Description |
| --- | --- |
| Single team | One workspace per team, all members collaborate |
| Domain split | One workspace per business domain (Asset, Customer, Finance) |
| Project split | One workspace per project, archived when the project ends |
| Shared services | A workspace that hosts reusable capabilities for other workspaces |

## Activity Feed

The activity feed surfaces recent events to keep members aligned.

| Event | Description |
| --- | --- |
| Member joined | A new member was added |
| Resource created | A dataset, solution, or model was created |
| Model published | A model version was promoted |
| Deployment updated | A deployment changed version |
| Alert raised | A monitoring alert fired |

## Audit in Workspaces

Workspace-level actions are recorded in the organization audit log and are also visible to workspace owners.

---

# Workspace Configuration

Workspaces inherit organization configuration as defaults and may override selected settings.

## Workspace Settings

| Setting | Description |
| --- | --- |
| Profile | Name, description, display color |
| Default roles | Default role assigned to new members |
| Resource defaults | Default compute profile, deployment replicas |
| Quota overrides | Workspace-specific quotas within organization limits |
| Tags | Workspace-level tags for organization-wide discovery |

## Configuration Limits

Workspaces cannot exceed organization-level limits. A workspace quota override cannot grant more than the organization's total quota.

---

# Workspace Lifecycle

```text
Active → Archived → Deleted
```

| State | Description |
| --- | --- |
| Active | Operational; members can use it |
| Archived | Read-only; no new resources can be created |
| Deleted | Removed; data retained per policy then purged |

## Lifecycle Events

| Event | Trigger |
| --- | --- |
| Create | Organization owner or administrator creates the workspace |
| Archive | Workspace no longer needed but retained for audit |
| Restore | Archived workspace reactivated |
| Delete | Workspace and its resources purged after retention |

Archiving a workspace pauses cost while preserving history. Deletion is permanent and should be a deliberate administrative action.

---

# Workspace in the Platform

## Responsibilities

* Create and manage workspaces
* Manage membership and roles
* Enforce isolation between workspaces
* Apply workspace-level quotas
* Support cross-workspace sharing
* Provide workspace activity and audit

## Interactions

```text
Workspace Service
    │
    ├──► Organization Service (parent organization)
    ├──► User Service (resolve members)
    ├──► Role & Permission Service (enforce access)
    ├──► AI Solution Service (host solutions)
    └──► Dataset Service (scoped data ownership)
```

---

# Best Practices

## Use Workspaces to Isolate Teams

Give each team or domain its own workspace. Mixing unrelated initiatives in one workspace creates noise and permission confusion.

## Keep Membership Intentional

Invite only the members who need access. Large memberships broaden the attack surface and dilute accountability.

## Assign Roles by Responsibility

Match roles to what members actually do. A consumer of predictions does not need contributor rights.

## Share Instead of Duplicate

If two workspaces need the same dataset, share it explicitly rather than uploading a copy. Sharing preserves lineage and saves storage.

## Archive Unused Workspaces

Workspaces that are no longer active should be archived. This pauses cost and reduces clutter without losing history.

## Set Workspace Quotas

Allocate organization quota across workspaces so one team cannot consume the entire budget.

## Tag Workspaces for Discovery

Use consistent tags (team, domain, cost center) so workspaces can be found and reported on across the organization.

---

# Related Documents

| Topic | Document |
| --- | --- |
| Core concepts | 03-core-concepts.md |
| System architecture | 04-system-architecture.md |
| Organization | 18-organization.md |
| User Management | 20-user-management.md |
| Role & Permission | 21-role-permission.md |