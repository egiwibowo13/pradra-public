# 08-dataset-management.md

# Dataset Management

## Purpose

This document describes how datasets are uploaded, validated, versioned, and managed in Pradra Studio.

Datasets are the raw material for AI development. Managing them well is essential for reproducibility, governance, and model quality.

This document covers dataset sources, the upload process, validation, versioning, statistics, and metadata.

---

# Dataset Definition

A Dataset is a versioned collection of data used to train and evaluate AI Models.

A dataset is:

* **Versioned** — every change produces a new version
* **Validated** — schema and quality are checked before use
* **Profiled** — statistics are computed automatically
* **Traceable** — lineage from source to model is preserved
* **Scoped** — belongs to a workspace and can be shared across capabilities

---

# Dataset Sources

Datasets enter Pradra Studio through several sources.

| Source | Description |
| --- | --- |
| File Upload | CSV, JSON, Parquet, or Excel files uploaded by users |
| Database Connector | Pulled from external relational databases |
| Object Storage Connector | Pulled from S3-compatible stores |
| Message Stream Connector | Ingested from streaming sources for continuous datasets |
| Generated Dataset | Produced by a platform pipeline or feature engineering output |

## Source Connectors

Connectors allow datasets to be refreshed from external systems on demand or on a schedule.

```text
External Source
    │
    ▼
Connector
    │
    ▼
Ingestion
    │
    ▼
Dataset Version
```

Each connector stores:

* Connection configuration (without secrets)
* Pull schedule
* Schema mapping
* Last sync timestamp

Secrets for external connections are stored in the secrets store, never in the dataset record.

---

# Upload Process

The upload process moves a file from the user into a validated, versioned dataset.

```text
User
  │
  ▼
Upload Request
  │
  ▼
File Stored in Object Storage (staging)
  │
  ▼
Schema Detection
  │
  ▼
Validation
  │
  ▼ passes
Statistics Computation
  │
  ▼
Dataset Version Created
  │
  ▼
Available for Feature Engineering
```

## Upload Steps

1. **Submit** — user uploads a file through the API or UI.
2. **Stage** — file is stored in a staging area of object storage.
3. **Detect** — schema is inferred (column names, types).
4. **Validate** — schema and quality checks run.
5. **Profile** — statistics are computed.
6. **Commit** — a new dataset version is created and becomes immutable.
7. **Publish** — the version is available for feature engineering and training.

If validation fails, the upload is rejected with a report and no version is created.

## Large Datasets

Large uploads are handled with multipart upload and background processing. The user receives a job identifier and can poll for completion.

---

# Validation

Validation runs before a dataset version is committed. A dataset that fails validation is not versioned.

## Schema Validation

| Check | Description |
| --- | --- |
| Column presence | Required columns are present |
| Type compatibility | Column types match the expected schema |
| No duplicate columns | Column names are unique |
| Non-empty | Dataset contains at least one row |

## Quality Validation

| Check | Description |
| --- | --- |
| Missing values | Ratio of nulls per column |
| Distinct values | Cardinality per column |
| Out-of-range values | Numeric columns outside expected bounds |
| Duplicate rows | Percentage of duplicate records |
| Row count | Within expected minimum/maximum |

## Validation Result

```text
Validation
    │
    ├── Passed ──► Commit Version
    │
    └── Failed ──► Rejected + Report
```

The validation report is stored even for rejected uploads so users can inspect and fix issues before retrying.

---

# Versioning

Every change to a dataset produces a new version. Versions are immutable once committed.

## Version Identity

| Field | Description |
| --- | --- |
| dataset_id | Identifier of the dataset family |
| version | Version number within the family |
| source | How this version was produced |
| source_reference | File name, connector, or parent version |
| created_at | Commit timestamp |
| created_by | User or system that produced it |
| row_count | Number of rows |
| schema | Column names and types |

## Version Lineage

```text
Dataset Family
    │
    ├── v1 ── upload (initial.csv)
    ├── v2 ── upload (cleaned.csv)
    ├── v3 ── connector sync (db_export)
    └── v4 ── derived (feature engineering output)
```

## Immutability

Once committed, a dataset version cannot be modified. This guarantees that experiments referencing a version remain reproducible.

## Deprecation

Versions can be deprecated to discourage new use, but they are never deleted unless explicitly purged by an administrator.

```text
Active → Deprecated → Purged
```

---

# Statistics

Statistics are computed automatically when a version is committed.

## Per-Column Statistics

| Statistic | Applicable To |
| --- | --- |
| count | All columns |
| missing_count / missing_ratio | All columns |
| distinct_count | All columns |
| min / max | Numeric columns |
| mean / std | Numeric columns |
| quartiles | Numeric columns |
| top_values | Categorical columns |

## Dataset-Level Statistics

| Statistic | Description |
| --- | --- |
| row_count | Total rows |
| column_count | Total columns |
| size_bytes | Storage size |
| duplicate_row_ratio | Duplicate rows ratio |

## Use of Statistics

Statistics are used for:

* Validating data quality
* Detecting drift between dataset versions
* Informing feature engineering decisions
* Providing visibility in the UI

---

# Metadata

Dataset metadata captures context beyond the data itself.

## Core Metadata

| Field | Description |
| --- | --- |
| name | Human-readable name |
| description | Purpose and content description |
| owner | Accountable user |
| tags | Free-form labels |
| domain | Business domain |
| visibility | Workspace or organization scope |

## Operational Metadata

| Field | Description |
| --- | --- |
| workspace_id | Owning workspace |
| current_version | Latest active version |
| source_type | upload, connector, generated |
| status | active, deprecated, purged |
| created_at | First version timestamp |
| updated_at | Latest version timestamp |

## Lineage Metadata

| Field | Description |
| --- | --- |
| parent_version | Version this was derived from (if any) |
| derived_datasets | Datasets produced from this one |
| used_by_experiments | Experiments that referenced this version |
| used_by_feature_sets | Feature sets derived from this version |

---

# Dataset in the Platform

The Dataset Service is responsible for managing datasets.

## Responsibilities

* Ingest from uploads and connectors
* Run validation and profiling
* Maintain versions and lineage
* Provide dataset access to feature engineering and training
* Track usage across experiments and feature sets

## Interactions

```text
Dataset Service
    │
    ├──► Storage Service (store files)
    ├──► Feature Engineering Service (provide data)
    ├──► Experiment Tracking (record usage)
    └──► Monitoring Service (drift detection)
```

---

# Best Practices

## Always Version

Never modify a committed dataset. Create a new version so that history and reproducibility are preserved.

## Validate Before Use

Do not bypass validation. A dataset that skips validation can corrupt downstream models silently.

## Document the Source

Record where a dataset came from and what it represents. Undocumented datasets become opaque over time.

## Profile Every Version

Statistics are not optional. They are the basis for drift detection and quality monitoring.

## Share Datasets Across Capabilities

Where multiple capabilities need the same data, share one dataset rather than uploading duplicates.

## Purge Deliberately

Purging a dataset version removes reproducibility. Treat purge as an exceptional administrative action, not a routine cleanup.

---

# Related Documents

| Topic | Document |
| --- | --- |
| Core concepts | 03-core-concepts.md |
| System architecture | 04-system-architecture.md |
| Feature Engineering | 09-feature-engineering.md |
| Training Engine | 10-training-engine.md |
| Experiment Tracking | 11-experiment-tracking.md |
| Storage Design | 24-storage-design.md |