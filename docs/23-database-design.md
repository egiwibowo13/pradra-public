# 23-database-design.md

# Database Design

## Purpose

This document describes the logical and physical database design of Pradra Studio.

The database stores the platform's metadata: organizations, workspaces, solutions, capabilities, datasets, models, experiments, deployments, users, and roles. Bulk data (dataset files, model binaries) is stored in object storage and described in `24-storage-design.md`.

This document covers the entity-relationship diagram, tables, relationships, indexes, and constraints.

---

# Database Overview

Pradra Studio uses a relational database as the system of record for metadata.

* **Transactional metadata** lives in the relational database
* **Bulk artifacts** live in object storage and are referenced by URI
* **Time-series metrics** (monitoring, prediction history) live in a time-series store

This document focuses on the relational database.

## Design Principles

* **Tenant-scoped** — every table carries organization (and where relevant workspace) isolation
* **Immutable versions** — dataset, feature set, and model version rows are never updated in place
* **Lineage-friendly** — every versioned row links to its source versions
* **Append-mostly** — audit, experiment, and prediction history tables are append-only

---

# ERD

High-level entity relationships.

```text
organization 1──* workspace
workspace     1──* ai_solution
ai_solution   1──* ai_capability
ai_capability 1──* ai_model_family
ai_model_family 1──* model_version
ai_capability 1──* experiment
workspace     1──* dataset_family
dataset_family 1──* dataset_version
dataset_version 1──* feature_set_version
model_version *──1 experiment
experiment    *──1 dataset_version
experiment    *──1 feature_set_version
ai_capability 1──* deployment
deployment    *──1 model_version
organization 1──* user_membership *──1 user
workspace     1──* user_membership
organization 1──* role_assignment *──1 role
workspace     1──* role_assignment
model_version 1──* release_event
deployment    1──* prediction_history (in time-series store)
```

---

# Tables

## Tenant & Identity

### organizations

| Column | Type | Description |
| --- | --- | --- |
| id | string | Primary key |
| name | string | Display name |
| status | enum | provisioned, active, suspended, deleted |
| owner_id | string | FK → users.id |
| config | jsonb | Organization configuration |
| created_at | timestamp | |
| updated_at | timestamp | |

### workspaces

| Column | Type | Description |
| --- | --- | --- |
| id | string | Primary key |
| organization_id | string | FK → organizations.id |
| name | string | Display name |
| status | enum | active, archived, deleted |
| config | jsonb | Workspace overrides |
| created_at | timestamp | |
| updated_at | timestamp | |

### users

| Column | Type | Description |
| --- | --- | --- |
| id | string | Primary key |
| email | string | Unique |
| display_name | string | |
| type | enum | standard, service, admin |
| status | enum | active, suspended, deactivated |
| created_at | timestamp | |
| last_login_at | timestamp | |

### memberships

| Column | Type | Description |
| --- | --- | --- |
| id | string | Primary key |
| user_id | string | FK → users.id |
| scope_type | enum | organization, workspace |
| scope_id | string | Organization or workspace id |
| role_id | string | FK → roles.id |
| status | enum | active, suspended |
| created_at | timestamp | |

### roles

| Column | Type | Description |
| --- | --- | --- |
| id | string | Primary key |
| name | string | Role name |
| scope | enum | platform, organization, workspace |
| permissions | jsonb | List of `action:resource` strings |
| is_custom | boolean | Whether organization-defined |
| organization_id | string | Null for platform roles |

## AI Solution Layer

### ai_solutions

| Column | Type | Description |
| --- | --- | --- |
| id | string | Primary key |
| workspace_id | string | FK → workspaces.id |
| name | string | |
| description | text | |
| business_domain | string | |
| owner_id | string | FK → users.id |
| status | enum | draft, active, deprecated, archived |
| version | int | Solution definition version |
| created_at | timestamp | |
| updated_at | timestamp | |

### ai_capabilities

| Column | Type | Description |
| --- | --- | --- |
| id | string | Primary key |
| solution_id | string | FK → ai_solutions.id |
| name | string | |
| type | enum | classification, regression, forecasting, ... |
| input_contract | jsonb | |
| output_contract | jsonb | |
| active_model_version_id | string | FK → model_versions.id (nullable) |
| status | enum | draft, configured, trained, deployed, monitored, retired |
| version | int | Capability version |

### model_families

| Column | Type | Description |
| --- | --- | --- |
| id | string | Primary key |
| capability_id | string | FK → ai_capabilities.id |
| name | string | |

### model_versions

| Column | Type | Description |
| --- | --- | --- |
| id | string | Primary key |
| model_family_id | string | FK → model_families.id |
| version | int | Version number |
| experiment_id | string | FK → experiments.id |
| algorithm | string | |
| stage | enum | registered, staging, production, archived |
| is_active | boolean | Active production version for the capability |
| artifact_uri | string | Object storage URI |
| metrics | jsonb | Evaluation metrics snapshot |
| created_at | timestamp | |

## Data Layer

### dataset_families

| Column | Type | Description |
| --- | --- | --- |
| id | string | Primary key |
| workspace_id | string | FK → workspaces.id |
| name | string | |
| owner_id | string | FK → users.id |
| status | enum | active, deprecated, purged |

### dataset_versions

| Column | Type | Description |
| --- | --- | --- |
| id | string | Primary key |
| dataset_family_id | string | FK → dataset_families.id |
| version | int | |
| source | enum | upload, connector, generated |
| source_reference | string | |
| storage_uri | string | Object storage URI |
| schema | jsonb | Column names and types |
| row_count | bigint | |
| size_bytes | bigint | |
| statistics | jsonb | Profiling snapshot |
| parent_version_id | string | FK → dataset_versions.id (nullable) |
| status | enum | active, deprecated, purged |
| created_at | timestamp | |

### feature_set_versions

| Column | Type | Description |
| --- | --- | --- |
| id | string | Primary key |
| dataset_version_id | string | FK → dataset_versions.id |
| version | int | |
| features | jsonb | Feature mappings |
| target | jsonb | Target definition (nullable) |
| encoders | jsonb | Fitted encoder params |
| scalers | jsonb | Fitted scaler params |
| storage_uri | string | Materialized feature set URI |
| status | enum | active, deprecated |
| created_at | timestamp | |

## Training Layer

### experiments

| Column | Type | Description |
| --- | --- | --- |
| id | string | Primary key |
| capability_id | string | FK → ai_capabilities.id |
| job_id | string | FK → jobs.id |
| dataset_version_id | string | FK → dataset_versions.id |
| feature_set_version_id | string | FK → feature_set_versions.id |
| algorithm | string | |
| parameters | jsonb | |
| metrics | jsonb | |
| status | enum | running, succeeded, failed, cancelled |
| started_at | timestamp | |
| ended_at | timestamp | |
| created_by | string | FK → users.id |

### jobs

| Column | Type | Description |
| --- | --- | --- |
| id | string | Primary key |
| type | enum | training, batch_prediction, retraining, upload |
| organization_id | string | FK → organizations.id |
| status | enum | queued, running, succeeded, failed, cancelled, timed_out |
| payload | jsonb | Job input |
| result | jsonb | Job result summary |
| created_at | timestamp | |
| started_at | timestamp | |
| ended_at | timestamp | |

## Serving Layer

### deployments

| Column | Type | Description |
| --- | --- | --- |
| id | string | Primary key |
| capability_id | string | FK → ai_capabilities.id |
| model_version_id | string | FK → model_versions.id |
| environment | enum | dev, staging, production |
| endpoint_url | string | |
| min_replicas | int | |
| max_replicas | int | |
| status | enum | created, starting, running, updating, stopped, deleted |
| created_at | timestamp | |
| updated_at | timestamp | |

### release_events

| Column | Type | Description |
| --- | --- | --- |
| id | string | Primary key |
| model_version_id | string | FK → model_versions.id |
| from_stage | enum | |
| to_stage | enum | |
| approved_by | string | FK → users.id |
| reason | text | |
| created_at | timestamp | |

## Governance

### audit_logs

| Column | Type | Description |
| --- | --- | --- |
| id | string | Primary key |
| organization_id | string | FK → organizations.id |
| actor_id | string | FK → users.id |
| action | string | |
| resource_type | string | |
| resource_id | string | |
| details | jsonb | |
| created_at | timestamp | |

### invitations

| Column | Type | Description |
| --- | --- | --- |
| id | string | Primary key |
| email | string | |
| scope_type | enum | organization, workspace |
| scope_id | string | |
| role_id | string | FK → roles.id |
| status | enum | pending, accepted, expired, revoked |
| invited_by | string | FK → users.id |
| invited_at | timestamp | |
| expires_at | timestamp | |

---

# Relationships

## Cardinality

| Relationship | Cardinality |
| --- | --- |
| organization → workspace | 1 : many |
| workspace → ai_solution | 1 : many |
| ai_solution → ai_capability | 1 : many |
| ai_capability → model_family | 1 : many |
| model_family → model_version | 1 : many |
| ai_capability → experiment | 1 : many |
| experiment → model_version | 1 : 1 (on success) |
| dataset_family → dataset_version | 1 : many |
| dataset_version → feature_set_version | 1 : many |
| model_version → deployment | 1 : many (one per environment) |
| user → membership → scope | many : many |

## Foreign Key Direction

Foreign keys always point from child to parent:

* `workspaces.organization_id` → `organizations.id`
* `ai_solutions.workspace_id` → `workspaces.id`
* `ai_capabilities.solution_id` → `ai_solutions.id`
* `model_versions.model_family_id` → `model_families.id`
* `experiments.dataset_version_id` → `dataset_versions.id`

Soft references (URIs) point to object storage and are not enforced by the database.

---

# Indexes

Indexes optimize the most common access patterns.

## Tenant-Scoped Lookups

| Table | Index | Purpose |
| --- | --- | --- |
| workspaces | (organization_id) | List workspaces in an org |
| ai_solutions | (workspace_id) | List solutions in a workspace |
| ai_capabilities | (solution_id) | List capabilities in a solution |
| dataset_families | (workspace_id) | List datasets in a workspace |
| experiments | (capability_id) | List experiments for a capability |
| deployments | (capability_id, environment) | Find active deployment |
| audit_logs | (organization_id, created_at) | Audit by time range |

## Version Lookups

| Table | Index | Purpose |
| --- | --- | --- |
| dataset_versions | (dataset_family_id, version) | Fetch a specific version |
| feature_set_versions | (dataset_version_id, version) | Fetch a specific feature set |
| model_versions | (model_family_id, version) | Fetch a specific model version |

## Status Filters

| Table | Index | Purpose |
| --- | --- | --- |
| model_versions | (capability_id, is_active) where is_active = true | Find active production version |
| jobs | (status) where status in (queued, running) | Scheduler work queue |
| invitations | (email, status) where status = pending | Resolve pending invitations |

## Composite Indexes

| Table | Index |
| --- | --- |
| experiments | (capability_id, status, started_at) |
| model_versions | (model_family_id, stage, created_at) |
| audit_logs | (organization_id, resource_type, created_at) |

## Partial Indexes

Partial indexes keep the index small for selective queries.

```sql
CREATE INDEX idx_active_model_version
  ON model_versions (capability_id)
  WHERE is_active = TRUE;

CREATE INDEX idx_queued_jobs
  ON jobs (type, created_at)
  WHERE status = 'queued';
```

---

# Constraints

## Primary Keys

Every table has a primary key on `id` (opaque string).

## Foreign Keys

Foreign keys enforce referential integrity with `ON DELETE RESTRICT` for parents that must not be deleted while children exist (e.g. deleting an organization with workspaces).

| Relationship | On Delete |
| --- | --- |
| workspace → organization | RESTRICT |
| ai_solution → workspace | RESTRICT |
| ai_capability → ai_solution | RESTRICT |
| model_version → model_family | RESTRICT |
| experiment → dataset_version | RESTRICT |

## Unique Constraints

| Table | Constraint |
| --- | --- |
| users | unique (email) |
| memberships | unique (user_id, scope_type, scope_id) |
| dataset_versions | unique (dataset_family_id, version) |
| feature_set_versions | unique (dataset_version_id, version) |
| model_versions | unique (model_family_id, version) |
| deployments | unique (capability_id, environment) where status in (created, starting, running, updating) |

## Check Constraints

| Table | Constraint |
| --- | --- |
| model_versions | check (is_active implies stage = 'production') |
| deployments | check (min_replicas <= max_replicas) |
| feature_set_versions | check (target is null or target.task_type in ('classification','regression')) |

## Not Null Constraints

All identifiers, foreign keys, status, and timestamp columns are `NOT NULL`. Optional fields (descriptions, end timestamps, parent references) are nullable.

---

# Database Design in the Platform

## Responsibilities

* Provide the system of record for metadata
* Enforce tenant isolation via organization_id on tenant-scoped tables
* Preserve immutability for versioned entities
* Maintain referential integrity
* Support efficient queries for common access patterns

## Interactions

```text
Services
    │
    ▼
Relational Database (metadata)
    │
    └── references ──► Object Storage (artifacts, datasets)
    │
    └── references ──► Time-Series Store (metrics, prediction history)
```

---

# Best Practices

## Never Share a Tenant Column

Every tenant-scoped table must carry `organization_id` (directly or via parent). Queries must always filter by it.

## Keep Versions Immutable

Never update a version row in place. Create a new version row for any change. This is the basis of reproducibility.

## Index for Access Patterns

Design indexes based on how the platform queries, not how tables are shaped. The scheduler needs a `queued` jobs index; the UI needs `(workspace_id, created_at)` lists.

## Use Partial Indexes for Selective States

States like `queued` or `is_active = true` are small subsets. Partial indexes keep them small and fast.

## Prefer RESTRICT over CASCADE

Cascade deletes can wipe large portions of the metadata in a single mistake. Use RESTRICT and delete explicitly by level.

## Store Snapshots, Not Live Links, for Metrics

Model version metrics should be stored as a JSON snapshot at promotion time. Re-deriving metrics from experiments later is fragile.

## Keep Secrets Out

Never store secrets, tokens, or credentials in the database. Reference them from the secrets store.

---

# Related Documents

| Topic | Document |
| --- | --- |
| Core concepts | 03-core-concepts.md |
| System architecture | 04-system-architecture.md |
| Storage Design | 24-storage-design.md |
| Security | 25-security.md |
| Technology Stack | 28-technology-stack.md |