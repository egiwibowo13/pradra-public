# 18-organization.md

# Organization

## Purpose

This document describes how organizations are managed in Pradra Studio.

An Organization is the top-level tenant in the platform. It represents the enterprise that uses Pradra Studio and owns all workspaces, AI solutions, and resources within it.

This document covers the organization structure, ownership, configuration, and governance.

---

# Organization Definition

An Organization is the highest-level entity in Pradra Studio's tenant hierarchy.

An organization is:

* **Tenant-isolated** — its data and resources are isolated from other organizations
* **Self-contained** — owns its workspaces, users, datasets, and models
* **Configurable** — has its own settings, quotas, and policies
* **Governed** — has owners and administrators responsible for it

```text
Organization (Tenant)
    │
    ├── Workspaces
    ├── Users (members)
    ├── Datasets
    ├── Models
    └── Configuration
```

Everything in Pradra Studio belongs to an organization. There is no shared cross-organization data at the application level.

---

# Organization Structure

## Hierarchy

```text
Organization
    │
    └── Workspace
            │
            └── AI Solution
                    │
                    └── AI Capability
```

The organization is the root. Within it, workspaces group related AI initiatives. Within workspaces, AI solutions group capabilities.

## Structural Elements

| Element | Description |
| --- | --- |
| Workspaces | Logical containers for AI Solutions |
| Members | Users who belong to the organization |
| Roles | Permissions assigned to members |
| Resources | Datasets, models, deployments owned by the organization |

## Organization Visibility

Resources within an organization are visible only to members of that organization. A user cannot see or access another organization's resources unless explicitly granted cross-organization access.

---

# Ownership

Every organization has accountable owners who manage its lifecycle and policies.

## Owner Roles

| Role | Scope | Responsibilities |
| --- | --- | --- |
| Owner | Organization | Accountable for the organization; cannot be removed without transfer |
| Administrator | Organization | Manages members, workspaces, and configuration |
| Member | Workspace | Participates in workspaces they are invited to |

## Owner Responsibilities

* Manage organization-level configuration
* Create and manage workspaces
* Invite and remove members
* Assign roles
* Monitor resource usage and quotas
* Handle billing and subscription concerns

## Ownership Transfer

An organization must always have at least one owner. Ownership can be transferred, but the platform prevents removing the last owner.

---

# Configuration

Each organization has its own configuration that shapes how the platform behaves for its members.

## Configuration Areas

| Area | Description |
| --- | --- |
| Profile | Name, display name, description, logo |
| Quotas | Compute, storage, and deployment limits |
| Feature flags | Enabled platform features per organization |
| Retention | Data and prediction history retention periods |
| Integrations | External identity providers, connectors |
| Security | Password policy, MFA requirement, IP allowlist |

## Example Configuration

```text
Organization: Acme Manufacturing

Quotas:
  max_concurrent_training_jobs: 10
  max_total_gpu: 8
  max_deployments: 50
  storage_quota_tb: 5

Retention:
  prediction_history_days: 365
  experiment_log_days: 730

Security:
  mfa_required: true
  ip_allowlist: [10.0.0.0/8]
```

## Configuration Scope

Organization configuration applies as defaults to all workspaces within the organization. Workspaces may override some settings where allowed.

## Secrets

Secrets used by organization resources (connector credentials, API keys) are stored in the secrets store and never appear in configuration records or logs.

---

# Governance

Governance is the set of policies and controls that keep the organization's AI initiatives accountable and compliant.

## Governance Pillars

| Pillar | Description |
| --- | --- |
| Access control | Who can do what, enforced by RBAC |
| Audit | What changed, by whom, and when |
| Compliance | Retention, privacy, and regulatory controls |
| Resource control | Quotas and limits to prevent runaway cost |
| Lifecycle control | Deprecation and archival of unused resources |

## Audit Log

Every mutating operation in the organization is recorded in an audit log.

| Field | Description |
| --- | --- |
| event_id | Unique identifier |
| actor | User or system that performed the action |
| action | What was done (create, update, delete, promote) |
| resource_type | Type of resource affected |
| resource_id | Identifier of the affected resource |
| timestamp | When the event occurred |
| details | Additional context |

Audit logs are immutable and retained per the organization's retention policy.

## Compliance Controls

| Control | Description |
| --- | --- |
| Data retention | How long datasets and history are kept |
| Sensitive data masking | How sensitive fields are handled |
| Export controls | Who can export data and models |
| Deletion controls | Who can purge resources |

## Resource Governance

The organization enforces quotas to prevent a single team or runaway job from consuming the entire budget.

| Resource | Quota |
| --- | --- |
| Concurrent training jobs | Per organization |
| Total GPU | Per organization |
| Deployments | Per organization |
| Storage | Per organization |
| API rate limits | Per organization and per consumer |

---

# Organization Lifecycle

```text
Provisioned → Active → Suspended → Deleted
```

| State | Description |
| --- | --- |
| Provisioned | Created but not yet active |
| Active | Operational |
| Suspended | Temporarily disabled (billing, security, manual) |
| Deleted | Removed; data retained per policy then purged |

## Lifecycle Events

| Event | Trigger |
| --- | --- |
| Provision | Platform administrator creates the organization |
| Activate | Organization is ready for use |
| Suspend | Billing failure, security incident, or manual action |
| Reactivate | Issue resolved or manual reactivation |
| Delete | Contract ended; data purged after retention period |

---

# Organization in the Platform

## Responsibilities

* Manage organization lifecycle
* Enforce tenant isolation
* Apply configuration and quotas
* Maintain ownership and administration
* Provide audit and governance

## Interactions

```text
Organization Service
    │
    ├──► Workspace Service (create and manage workspaces)
    ├──► User Service (manage members)
    ├──► Role & Permission Service (enforce access)
    ├──► Administration Service (quotas, audit)
    └──>> Authentication Service (tenant resolution)
```

---

# Best Practices

## Assign Clear Ownership

Every organization must have a named owner. Without ownership, governance and lifecycle decisions stall.

## Apply Least Privilege

Give members the minimum role they need. Broad administrator access creates security and audit risk.

## Set Realistic Quotas

Quotas protect the organization from runaway cost. Set them based on planned usage, not maximum theoretical capacity.

## Enable MFA

For any organization handling real data or production models, require MFA for all members.

## Review Audit Logs

Periodically review audit logs for unexpected changes. Audit logs are only valuable if someone reads them.

## Plan for Suspension

Know what happens if the organization is suspended. Make sure consumers of prediction APIs have a graceful degradation path.

## Use Workspaces for Isolation

Do not put all initiatives in one workspace. Use workspaces to isolate teams, domains, or projects.

---

# Related Documents

| Topic | Document |
| --- | --- |
| Core concepts | 03-core-concepts.md |
| System architecture | 04-system-architecture.md |
| Workspace | 19-workspace.md |
| User Management | 20-user-management.md |
| Role & Permission | 21-role-permission.md |
| Security | 25-security.md |