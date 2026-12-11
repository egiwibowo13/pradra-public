# 24-storage-design.md

# Storage Design

## Purpose

This document describes how datasets and model artifacts are stored in Pradra Studio.

Pradra Studio uses a relational database for metadata and object storage for bulk data. This document covers the object storage layer that holds datasets, model artifacts, experiment outputs, and prediction batch results.

This document covers object storage, dataset storage, model artifacts, file organization, and backup strategy.

---

# Storage Overview

Pradra Studio separates metadata from bulk data.

| Layer | Store | Contents |
| --- | --- | --- |
| Metadata | Relational database | Entities, relationships, configuration, audit |
| Bulk data | Object storage | Dataset files, model binaries, artifacts, batch outputs |
| Time-series | Time-series store | Metrics, prediction history |

```text
Services
    │
    ├──► Relational DB (metadata, references by URI)
    │
    └──► Object Storage (bulk data, addressed by URI)
```

The database references object storage by URI. The object storage never references the database; the database is the source of truth for what exists and who owns it.

## Object Storage Properties

* **S3-compatible** — uses the S3 API for portability across providers
* **Bucket-scoped** — organized by bucket and prefix
* **Immutable artifacts** — dataset versions and model binaries are write-once
* **Tenant-aware layout** — paths include organization and workspace ids
* **Access-controlled** — accessed via platform credentials, not exposed publicly

---

# Object Storage

## Storage Abstraction

The Storage Service abstracts the underlying object storage so services never handle S3 clients directly.

```text
Service
    │
    ▼
Storage Service
    │
    ▼
Object Storage (S3-compatible)
```

## Storage Operations

| Operation | Description |
| --- | --- |
| Put | Upload an object |
| Get | Download an object |
| Head | Check existence and metadata |
| Delete | Remove an object |
| List | List objects under a prefix |
| Copy | Copy an object |
| Multipart Upload | Upload large objects in parts |

## URI Scheme

Every object is addressed by a URI understood by the Storage Service.

```
s3://{bucket}/{prefix}/{object}
```

Example:

```
s3://aiforge-datasets/org_01HZ/ws_01HZ/ds_01HZK/v1/telemetry.csv
```

## Access Model

* Services authenticate to object storage with platform-managed credentials
* End users never receive direct object storage credentials
* Pre-signed URLs are issued for time-limited upload or download where needed

## Server-Side Encryption

Objects are encrypted at rest using server-side encryption (SSE-S3 or SSE-KMS).

---

# Dataset Storage

Datasets are stored as files in object storage, one set of objects per dataset version.

## Dataset Layout

```
s3://aiforge-datasets/{org_id}/{workspace_id}/{dataset_family_id}/
    v1/
        source.csv
        _manifest.json
        _statistics.json
        _validation_report.json
    v2/
        source.parquet
        _manifest.json
        _statistics.json
        _validation_report.json
```

## Manifest

Each dataset version has a manifest describing its contents.

```json
{
  "dataset_family_id": "ds_01HZK",
  "version": 1,
  "source": "upload",
  "source_reference": "telemetry.csv",
  "format": "csv",
  "row_count": 120000,
  "size_bytes": 18432000,
  "schema": [
    { "name": "asset_id", "type": "string" },
    { "name": "operating_hours", "type": "number" }
  ],
  "created_at": "2026-07-07T10:00:00Z"
}
```

## Supported Formats

| Format | Extension | Use |
| --- | --- | --- |
| CSV | .csv | Small to medium tabular data |
| JSON | .json | Nested or semi-structured data |
| Parquet | .parquet | Large tabular data, columnar, efficient |
| Excel | .xlsx | User-supplied spreadsheets |

Parquet is preferred for large datasets because of compression and columnar reads.

## Large Datasets

Large datasets are uploaded with multipart upload and may be partitioned.

```
v3/
    part-00000.parquet
    part-00001.parquet
    part-00002.parquet
    _manifest.json
```

## Immutability

Once a dataset version is committed, its objects are immutable. They are not modified or overwritten. A new version produces a new set of objects.

---

# Model Artifacts

Model artifacts are stored per model version.

## Model Layout

```
s3://aiforge-models/{org_id}/{workspace_id}/{model_family_id}/
    v1/
        model.bin
        preprocessors/
            encoders.json
            scalers.json
        contract.json
        evaluation_report.json
        lineage.json
        _manifest.json
    v2/
        ...
```

## Artifact Contents

| File | Description |
| --- | --- |
| model.bin | Serialized model binary |
| preprocessors/encoders.json | Fitted encoders |
| preprocessors/scalers.json | Fitted scalers |
| contract.json | Input/output contract snapshot |
| evaluation_report.json | Metrics and acceptance result |
| lineage.json | Dataset, feature set, experiment references |
| _manifest.json | File list and hashes |

## Manifest

The manifest verifies artifact integrity.

```json
{
  "model_family_id": "mod_01HZ",
  "version": 2,
  "algorithm": "gradient_boosting",
  "files": [
    { "path": "model.bin", "size_bytes": 2400000, "sha256": "..." },
    { "path": "preprocessors/encoders.json", "size_bytes": 1200, "sha256": "..." },
    { "path": "preprocessors/scalers.json", "size_bytes": 800, "sha256": "..." }
  ],
  "created_at": "2026-07-07T10:30:00Z"
}
```

## Experiment Artifacts

Experiments store their own artifacts alongside model artifacts.

```
s3://aiforge-experiments/{org_id}/{experiment_id}/
    logs.txt
    metrics.json
    plots/
        learning_curve.png
        feature_importance.png
    config_snapshot.json
```

## Immutability

Model and experiment artifacts are immutable. They are never modified after the experiment or version is committed.

---

# File Organization

## Bucket Layout

Pradra Studio uses separate buckets per artifact class to simplify retention and access policies.

| Bucket | Contents |
| --- | --- |
| `aiforge-datasets` | Dataset versions |
| `aiforge-models` | Model versions and preprocessors |
| `aiforge-experiments` | Experiment logs, metrics, and plots |
| `aiforge-batch-results` | Batch prediction outputs |
| `aiforge-uploads-staging` | Temporary staging for uploads |

## Path Convention

Paths follow a consistent hierarchy:

```
{bucket}/{org_id}/{workspace_id}/{resource_family_id}/{version}/...
```

This layout makes per-tenant queries, retention, and cleanup straightforward.

## Tenant Isolation in Storage

* Every path includes the organization id
* Access policies can be scoped by path prefix
* Cross-tenant access is impossible without an explicit reference in the database

## Staging Bucket

The staging bucket holds in-progress uploads before validation. Objects in staging are short-lived and cleaned up automatically.

```text
Upload
    │
    ▼
staging bucket
    │
    ▼ validation passes
datasets bucket (committed version)
```

## Lifecycle Rules

| Bucket | Rule |
| --- | --- |
| uploads-staging | Delete after 1 day |
| batch-results | Transition to cheaper storage after 7 days, delete after 30 |
| experiments | Transition to cheaper storage after 90 days |
| datasets | Keep until purged by admin |
| models | Keep until purged by admin |

---

# Backup Strategy

## What to Back Up

| Store | Backed Up? | Strategy |
| --- | --- | --- |
| Relational database | Yes | Continuous WAL archiving + daily snapshots |
| Object storage (datasets, models) | Yes | Cross-region replication |
| Object storage (experiments, batch) | Yes | Cross-region replication with lifecycle |
| Time-series store | Yes | Periodic snapshots |

## Database Backups

* Continuous WAL archiving enables point-in-time recovery
* Daily full snapshots are retained for 30 days
* Weekly snapshots are retained for 12 months
* Backups are encrypted and stored in a separate region

## Object Storage Replication

* Datasets and models are replicated to a second region
* Replication is asynchronous but monitored
* Replication lag alerts are raised if it exceeds the threshold

## Restore

| Scenario | Recovery Method |
| --- | --- |
| Accidental metadata deletion | Point-in-time database recovery |
| Accidental object deletion | Restore from replicated copy |
| Regional outage | Fail over to replicated region |
| Corrupted dataset | Restore the version from replication |

## Recovery Objectives

| Objective | Target |
| --- | --- |
| Recovery Point Objective (RPO) | ≤ 15 minutes for metadata; ≤ 1 hour for objects |
| Recovery Time Objective (RTO) | ≤ 4 hours for metadata; ≤ 8 hours for objects |

## Backup Testing

Backups are tested by periodic restore drills. An untested backup is not a backup.

---

# Storage Design in the Platform

## Responsibilities

* Provide an S3-compatible abstraction to all services
* Manage bucket layout and prefixes
* Enforce tenant isolation in paths
* Handle server-side encryption
* Coordinate replication and lifecycle rules
* Issue pre-signed URLs for time-limited access

## Interactions

```text
Dataset Service ─┐
Training Engine ─┤
Prediction Service ─┤
    │            │
    ▼            │
Storage Service ◄┘
    │
    ▼
Object Storage
    │
    ▼
Replication (cross-region)
```

---

# Best Practices

## Never Store Bulk Data in the Database

Datasets and model binaries belong in object storage. The database stores metadata and a URI, never the bytes.

## Keep Versions Immutable

Once a dataset or model version is committed, its objects must not change. In-place edits break reproducibility.

## Use Parquet for Large Data

For large tabular datasets, Parquet is cheaper to store and faster to scan than CSV.

## Include a Manifest

Every artifact bundle should have a manifest with file hashes. Manifests verify integrity after replication or restore.

## Isolate by Tenant in Paths

Always include organization and workspace ids in storage paths. Path-based isolation is the cheapest layer of tenant safety.

## Replicate Critical Buckets

Datasets and models are expensive to reproduce. Replicate them to a second region.

## Test Restores

Run restore drills regularly. A backup that has never been restored is an assumption, not a safeguard.

## Clean Up Staging

Staging buckets grow silently. Apply lifecycle rules to delete staged uploads that never committed.

---

# Related Documents

| Topic | Document |
| --- | --- |
| Core concepts | 03-core-concepts.md |
| System architecture | 04-system-architecture.md |
| Dataset Management | 08-dataset-management.md |
| AI Model | 07-ai-model.md |
| Experiment Tracking | 11-experiment-tracking.md |
| Database Design | 23-database-design.md |
| Security | 25-security.md |