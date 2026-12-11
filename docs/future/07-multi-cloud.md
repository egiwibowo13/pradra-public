# Future Enhancement — Multi-Cloud Deployment

**Stage:** Cross-cutting · **Summary:** `docs/30-future-enhancement.md` · **Status:** Direction only, not committed

## Purpose

Run Pradra Studio on any major cloud or on-premises without changing the platform. Multi-cloud is an **operational** concern: it does not change the application architecture, it hardens the portability choices already made (`docs/28-technology-stack.md`) and extends the deployment infrastructure P-080 built.

---

# What Already Exists (P-080 baseline)

`deploy/` contains three Helm charts and an Argo CD GitOps promotion pipeline (dev → staging → production), lint/template-validated with a local `kind` dry-run. Stateful dependencies (Postgres, Redis, MinIO/S3, NATS) stay **external per environment, never in-cluster** — that decision is exactly what makes multi-cloud tractable, because the portable unit is "the charts + any Kubernetes," and each provider supplies its own managed stateful services.

Multi-cloud work is therefore mostly: certify the charts per provider, abstract the stateful-service differences, and add data-residency controls.

---

# Provider Matrix (target)

| Layer | AWS | GCP | Azure | On-prem |
| --- | --- | --- | --- | --- |
| Kubernetes | EKS | GKE | AKS | Self-hosted / k3s |
| Postgres 16 | RDS/Aurora | Cloud SQL | Flexible Server | Self-hosted |
| Redis 7.2 | ElastiCache | Memorystore | Azure Cache | Self-hosted |
| Object storage | S3 | GCS (S3-compat or native) | Blob (adapter) | MinIO |
| NATS JetStream | Self-run in-VPC (no managed equivalent — same everywhere) | same | same | same |
| Secrets | Secrets Manager | Secret Manager | Key Vault | Vault |
| DNS/LB/Ingress | per-provider ingress values | same | same | same |

Notes:

* **Object storage** is the only layer needing real code attention. The platform speaks the S3 API (`internal/pkg/storage`); GCS interoperability mode covers GCP, but Azure Blob needs either an S3 gateway (MinIO gateway) or a storage adapter interface. Presigned-URL semantics differ per provider and are load-bearing (batch prediction results, P-081) — the conformance suite below must cover them.
* **Secrets:** the aiforge chart already supports `ExternalSecret`; each provider slots its secret manager behind External Secrets Operator, Vault being the provider-neutral option.
* **NATS** has no managed offering anywhere, so it is deliberately identical on every provider: run it from the chart's dependency or a small dedicated deployment.

---

# Design Rules

## No provider-specific code in core

Core Go/Python code may depend only on open interfaces: SQL (pgx), S3 API, NATS, OTLP. Provider differences live exclusively in **Helm values files and Terraform/infra layers** (`values-aws.yaml`, `values-gcp.yaml`, …). A `grep` for provider SDK imports in `internal/` should always come back empty — that is the enforceable version of "portable."

## Conformance suite over certification claims

"Supported on X" means the **conformance suite passes on X**, not that someone tried it once. The suite is the existing integration test bar (`CLAUDE.md` §6.5) plus provider-sensitive additions: presigned URL upload/download round-trips, large-object multipart behavior, Postgres extension availability (`pg_trgm`, `uuid-ossp`, later `pgvector`), NATS reconnect behavior behind provider LBs. Run per provider in CI (scheduled, not per-PR — cost).

## One deployment model

The GitOps promotion pipeline (Argo CD ApplicationSet) is the same on every provider. No provider gets a bespoke deploy path; only values differ.

---

# Data Residency

Residency is an **organization-level** control, consistent with the tenancy model (`docs/18`):

* An organization is pinned to a **region** (and implicitly a provider) at provisioning; all its object-storage keys resolve to a bucket in that region and its data rows live in that region's database.
* First implementation: **cell-based** — a full platform stack per region/provider, orgs homed to exactly one cell, a thin global directory routing logins to the right cell. This avoids the far harder problem of one control plane spanning regions with per-row residency.
* Cross-region features (marketplace listings, certified plugins) exchange only the already-cross-tenant-safe artifacts (`04-ai-marketplace.md`) via explicit replication, never by reaching into another cell's storage.

---

# Operational Tooling

* **Observability** is already portable (Prometheus/Grafana/Tempo/Loki, OTLP) — ship the same observability stack chart per cell; provider-managed alternatives are allowed but not required.
* **Backups/DR** per cell using provider-native database/object-storage tooling, with restore drills part of certification.
* **Cost visibility** per cell feeds the future cost-management idea (`08-other-ideas.md`).

---

# Risks

| Risk | Mitigation |
| --- | --- |
| Provider-specific features creep into core | Grep-enforceable import rule; differences confined to values/infra layers |
| S3-compatibility edge cases (esp. Azure, presigned URLs) | Storage adapter seam + conformance suite covering presign round-trips |
| Support burden grows per certified platform | Certification = conformance suite green + restore drill; start with one cloud + on-prem/MinIO (already exercised), add others by demand |
| Residency claims without enforcement | Cell-based isolation makes residency structural, not a query filter |
| Config drift across cells | Single chart source of truth, GitOps everywhere, values diffs reviewable |

---

# Related Documents

| Topic | Document |
| --- | --- |
| Deployment Architecture | `docs/26-deployment-architecture.md` |
| Technology Stack (portability principles) | `docs/28-technology-stack.md` |
| Storage Design | `docs/24-storage-design.md` |
| Staging environment build-out | `plans/P-080-staging-environment.md`, `deploy/README.md` |
| Summary | `docs/30-future-enhancement.md` |
