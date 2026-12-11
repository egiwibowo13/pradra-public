# ARCHITECTURE.md — Pradra Studio, As-Built & Planned

## 0. Purpose

`docs/04`, `docs/26`, `docs/28` describe the *target* architecture written before
implementation started. This document is the complement: it maps that target
onto **what is actually in the repo today** (grounded in `internal/modules/`,
`migrations/`, `deploy/`, `cmd/aiforge/main.go`) and lays out **what is still
planned**, organized the same way — infra first, then application, then data,
then the roadmap. Read `CLAUDE.md` §2 for the authoritative done/not-done
table this document summarizes; read the individual `plans/P-0xx-*.md` files
for build-log detail on any one module.

Scope order, per the request this document answers: **infrastructure → application
architecture → data architecture → domain model → cross-cutting concerns →
data flows → what's planned next**.

---

## 1. Product framing (recap)

Pradra Studio is an **AI Solution Lifecycle Platform** — organized around
business solutions (`Organization → Workspace → AI Solution → AI Capability`),
not individual model training runs. Five long-term stages are planned
(v1.x Enterprise ML → v2.0 AutoML → v3.0 Generative AI → v4.0 Agentic AI →
v5.0 Marketplace/Federated); **only v1.x is committed and being built**. See
`docs/01`–`docs/03` for the full framing.

---

## 2. Infrastructure — as built

### 2.1 Local development stack

`docker-compose.yml` (+ optional `docker-compose.observability.yml`) runs the
stateful dependencies for local dev — the app itself runs on the host (or in
its own container, see the WSL2 caveat in `CLAUDE.md` §8):

| Dependency | Version | Role |
| --- | --- | --- |
| PostgreSQL | 16 (`pgvector/pgvector:pg16` image since P-143) | System of record — every module's tables, plus vector search for RAG |
| Redis | 7.2 | Session cache, rate limiting |
| MinIO | latest S3-compatible | Object storage — datasets, model artifacts, batch prediction results |
| NATS JetStream | 2.10 | Durable queue — training jobs, batch predictions (separate subject, same queue) |

Optional observability stack (`make up-obs`): Prometheus + Grafana 11.4 +
Tempo + Loki, Grafana at `localhost:3000`.

### 2.2 Kubernetes / Helm / Argo CD (staging environment, P-080)

`deploy/` implements the promotion pipeline described in `docs/26`, scoped to
what the repo actually builds (not the aspirational `docs/26` image table —
there is no separate `inference-server` image; the training-runtime FastAPI
process serves train/evaluate/predict/predict-batch from one process):

```
deploy/
  bootstrap/          namespaces + Argo CD AppProject (apply once, out of band)
  helm/
    aiforge/           control plane chart (Go monolith)
    training-runtime/  Python train/eval/predict/batch-predict chart
    web/               React SPA (nginx) chart
  environments/
    dev/staging/production/values-{aiforge,training-runtime,web}.yaml
  argocd/
    applicationset-nonprod.yaml   dev+staging, automated sync
    application-production.yaml   production, manual sync gate
  smoke-tests/smoke.sh
```

Images actually built (`aiforge/aiforge`, `aiforge/migrations`,
`aiforge/training-runtime`, `aiforge/web`) map to charts 1:1. Stateful deps
(Postgres/Redis/MinIO/NATS) are **external per environment**, never deployed
in-cluster, per the `docs/26` environment-isolation rule. Migrations run as a
Helm hook Job before the app rolls out.

**Status: not yet applied to a real cluster.** Lint/template-validated plus a
local `kind` dry-run only — no cloud/registry/Argo CD credentials
provisioned. `deploy/README.md` has the full bootstrap checklist (Argo CD
install, namespace/project apply, secrets, ingress DNS/TLS, GitHub
Environment approval gate) required before this is live.

### 2.3 CI/CD

GitHub Actions (`.github/workflows/*.yml`):

- **CI**: `golangci-lint`, `go test -race`, Docker multi-stage build →
  `scratch` image, Trivy scan (fails on HIGH/CRITICAL).
- **CD** (`cd.yml`) — the Kubernetes path, **`workflow_dispatch`-only since
  P-090** and dormant: there is no cluster to deploy to, and it must not be
  re-armed until one exists (`CLAUDE.md` §5). When triggered it would build +
  Trivy-scan + push all 4 images tagged by commit SHA → bump `dev` values →
  Argo CD auto-syncs dev → smoke tests → bump `staging` → auto-sync →
  validation → **manual-approval gate** (GitHub Environment `production`) →
  bump `production` → Argo CD syncs (no auto-sync) production.

### 2.3b The live deploy path — single VPS (P-090)

**This is what actually deploys today**, and it does not involve Kubernetes.
`docker-compose.vps.yml` + `.env.vps` + `deploy/vps/{deploy.sh,bootstrap.md}`
+ `.github/workflows/deploy-vps.yml`. Deploys are **git-tag-triggered**
(`v*`): build + Trivy + push 4 images to GHCR → SSH to the box → it checks
the tag out, pins the image refs, rolls over → smoke test. **Rollback =
re-dispatch an older tag**; nothing floats on `:latest`, deliberately.

Postgres is managed/external; MinIO runs **on the box** until the S3/R2 move
(`docs/DEPLOY_VPS.md`). `AIFORGE_STORAGE_ENDPOINT` must be the public
`https://s3.<domain>` — presigned URLs reach the browser and SigV4 binds the
host. Every application secret lives in the single `ENV_VPS` GitHub secret,
which the workflow installs on every deploy and is the only writer of.

The two paths do not interact. `deploy/` (§2.2) is the future; this is the
present.

### 2.4 Secrets & key management — as built

No external secret manager (Vault/cloud KMS) is wired yet — that stays a
`docs/28` future-stack item, with `ExternalSecret` support already present
in the `aiforge` Helm chart for whenever it lands. What **is** built today is
an in-app central secret store (`internal/modules/secretstore`, P-148,
`docs/31`): AES-256-GCM sealed, org-scoped, referenced by id from
`model_adapters`/`connectors` via `secret_id`, decrypt-on-resolve only,
delete blocked while any consumer still references it. Distinct top-level
encryption keys exist per subsystem (`AIFORGE_SECRET_KEY`,
`AIFORGE_CONNECTOR_SECRET_KEY`, `AIFORGE_MODEL_ADAPTER_SECRET_KEY`) —
consolidating onto one KMS-backed key is future work, not done.

---

## 3. Application architecture — as built

### 3.1 The three-plane model, reality-checked

`docs/04`/`docs/26` describe Control / Training / Inference planes scaling
independently. As built: **Control Plane** = the Go monolith (`cmd/aiforge`)
+ Postgres + Redis + NATS. **Training Plane** and **Inference Plane** are
currently **one Python process** (`services/training-runtime`, FastAPI) that
serves `/train`, `/evaluate`, `/predict`, `/predict-batch`, `/fine-tune` —
they have not yet been split into independently-scaled deployments; the Helm
chart deploys `training-runtime` as a single Deployment, not separate
Training-Job and Inference-Deployment workload types. Splitting that when
training and serving load diverge enough to justify it is open, not planned
work with a plan ID.

### 3.2 Go modular monolith — module inventory

`cmd/aiforge/main.go` wires every module below via direct route registration
(chi v5) — **not** shared-prefix `r.Route()` blocks, a project-wide rule
after two prefix-collision incidents (`CLAUDE.md` §6.3). Each module is
`internal/modules/<name>/{model,repository,service,http}.go`, independently
testable against real Postgres, and is scoped to become a standalone service
later without a rewrite.

**Tenant & platform (M1)**

| Module | Plan(s) | Concept doc |
| --- | --- | --- |
| `organization` | P-010 | `docs/18` |
| `workspace` | P-011 | `docs/19` |
| `user` | P-012, P-013 (`api_token`), P-017 (reset), social login P-016 in progress | `docs/20`, `docs/25`, `docs/33` |
| `rbac` | P-014 | `docs/21` |
| `audit` | P-015 | `docs/25` |

**AI lifecycle (M2–M7)**

| Module | Plan(s) | Concept doc |
| --- | --- | --- |
| `ai_solution` | P-020 | `docs/05` |
| `ai_capability` | P-021, contract hardening P-089 | `docs/06` |
| `capability_binding` | P-022 | `docs/06`, `docs/07` |
| `dataset` | P-030, P-031, P-032, connector-fed ingestion P-085 | `docs/08` |
| `feature_engineering` | P-033, P-034, derived-feature expressions P-088 | `docs/09` |
| `training` | P-040 (orchestration only — dispatches to Python) | `docs/10` |
| `experiment` | P-043 | `docs/11` |
| `evaluation` | P-050, acceptance gate P-051 | `docs/12` |
| `model_registry` | P-052 | `docs/13` |
| `deployment` | P-060, staging infra P-080 | `docs/14`, `docs/26` |
| `prediction` | P-061 (API-from-contract), P-062 (realtime), P-063 (history), batch P-081, input-type/transform cross-check P-089 | `docs/15` |
| `monitoring` | P-070, P-071, P-072, drift P-082 | `docs/16` |
| `retraining` | P-083 — reuses the P-051/P-052 promotion gate, adds no second promotion path | `docs/17` |
| `connector` | P-085 — Postgres/MySQL/S3 → Dataset Service | `docs/08` |

**Generative AI extension (M9/M11, built ahead of its "Deferred" bucket)**

| Module | Plan(s) | Concept doc |
| --- | --- | --- |
| `featureflag` | P-120 — per-org flags, prerequisite for every M9+ enhancement | `docs/future/` |
| `workflow` | P-121 — DAG capability composition, resumable executor | `docs/future/02-ai-workflow.md` |
| `modeladapter` | P-140 — Anthropic/OpenAI/self-hosted LLM adapter registry, per-capability model pin | `docs/future/05-generative-ai.md` |
| `generative` | P-141 (capability types + versioned prompts), P-142 (golden-set eval + safety filter) | `docs/future/05-generative-ai.md` |
| `knowledge` | P-143 — pgvector chunk store + RAG retrieval, workspace-scoped & versioned like a dataset | `docs/future/05-generative-ai.md` |
| `finetune` | P-144 — LoRA/QLoRA + provider fine-tune control plane, feeds back into the same promotion gate | `docs/future/10-generative-ai-operating-model.md` |
| `budget` | P-145 (token/cost accounting + hard-stop guard), P-149 (budget UI) | `docs/future/` |

**Platform entitlements (M16 group)**

| Module | Plan(s) | Concept doc |
| --- | --- | --- |
| `secretstore` | P-148 — central AES-256-GCM secret store, referenced by id | `docs/31` |
| `subscription` | P-190 — plan catalog + resource-count entitlement gate (`PLAN_LIMIT_EXCEEDED` 403), sibling of `budget` not a replacement | `docs/32` |

**Agent runtime (M13, built ahead of its "Deferred" bucket)**

| Module | Plan(s) | Concept doc |
| --- | --- | --- |
| `agenttool` | P-160 — org-scoped tool registry + per-capability allowlist, side-effect gate (`read_only`/`reversible_write`/`consequential`) | `docs/future/` |
| `agent` | P-161 — the loop runtime (`ai_capabilities.type = agent`), mandatory step trace persisted before the loop proceeds, guardrails in a fixed tested order; P-162 — golden-goal eval through the real loop, scored by the unchanged P-051 gate | `docs/future/` |

Not yet a module (planned, see §8): SSO (P-084).

### 3.3 Python training-runtime

`services/training-runtime` — FastAPI, scikit-learn/XGBoost/LightGBM
(LightGBM is the default algorithm) for classic ML; the generative path
(`generative` module) calls out to the `modeladapter` HTTP seam instead of
this process. `transforms.py` mirrors the Go feature-transform evaluator
(`feature_engineering/expr.go`) constant-for-constant — a deliberate
duplication across the process boundary, not code the Go monolith imports.

### 3.4 Web SPA

Vite 7 + React 19 + TypeScript 5.8, Tailwind v4 + Radix UI (Notion-style
design system, see the `web-notion-shadcn` memory), TanStack Query (server
state) + Zustand (UI state → `sessionStorage`, deliberate XSS mitigation),
React Hook Form + Zod, vitest. API types generated from
`openapi/aiforge.yaml` via `pnpm api:gen` — never hand-edited. Full frontend
track (P-100–P-115) is done, including a self-contained `/docs` portal that
mirrors `docs/*.md` in-app. FE for the generative-AI modules above
(P-146/147/149/151/152 etc.) is partially done — `budget` and `subscription`
have shipped FE (`/budgets`, `/plans`, `/subscription`); most of the rest
(P-146 GenAI UI, P-150 authoring copilot, P-151 grounded explanations,
P-152 extraction frontend) is still open.

### 3.5 CLI & SDKs

SDKs (`sdks/{python,typescript,go}`, P-087) are **done** — thin hand-written
clients (not openapi-generator, which needs a JVM and CLAUDE.md §5 fixes
codegen per-language), zero runtime deps, offline-tested, publish workflow
inert until credentialed. The CLI (P-086, Go + cobra wrapping the same REST
API, released via goreleaser) is **not built**.

---

## 4. Data architecture — as built

### 4.1 PostgreSQL

Single Postgres 16 instance, 43 sequential `golang-migrate` migrations as of
this writing (`0001_init` through `0043_agent_eval`), verified applying clean
end-to-end against the managed production Postgres. Every table: UUID PK
defaulting to `gen_random_uuid()`, `created_at`/`updated_at` (+`updated_by`
where relevant), soft delete via `deleted_at`, tenant scoping via `org_id`
and/or `workspace_id`. `ON DELETE RESTRICT` preferred over `CASCADE` for
tenant-critical FKs; partial unique indexes enforce "only one active X"
invariants (one active model version per capability, one default plan, one
active subscription per org, etc.) instead of application-only checks.
Extensions: the schema requires only `vector` (pgvector, since migration
`0033`, for the RAG chunk store). `pg_trgm` and `uuid-ossp` are created by
`scripts/postgres-init.sql` in the **local dev stack only** — production's
managed Postgres has neither, and every migration applies without them. A
migration that needs one must create it itself; both are `trusted`, so a
non-superuser holding `CREATE` on the database can. Planned `pg_trgm` search
(P-170, P-193) has to carry its own `CREATE EXTENSION`.

### 4.2 Redis, MinIO, NATS

- **Redis** — auth session bits, rate-limit counters, short-lived caches
  (e.g. 30s budget-limit cache in `budget.Service`).
- **MinIO / S3-compatible storage** — dataset files, model artifacts, batch
  prediction result CSVs (object keys are always server-generated under a
  tenant-scoped prefix — accepting a caller-chosen key was a real
  cross-tenant read bug caught in review during P-081, not hypothetical).
- **NATS JetStream** — durable queue for training jobs and batch prediction
  jobs (separate subject on the same queue, per the "separate real-time and
  batch capacity" principle in `docs/15`).

### 4.3 Time-series / metrics

No dedicated TimescaleDB/ClickHouse store yet — operational metrics
(latency, error rate, throughput) and drift scores are exported as
Prometheus gauges/counters and scraped by the observability stack; drift and
budget history live in plain Postgres tables (`drift_runs`,
`generative_spend`). The `docs/28` time-series-store line item is still
aspirational.

---

## 5. Domain model

Unchanged from `CLAUDE.md` §3 — this is the vocabulary every module and API
surface uses:

```
Organization
    └── Workspace
            └── AI Solution
                    └── AI Capability
                            ├── Dataset
                            │       └── Feature Set
                            ├── AI Model
                            │       └── Experiment
                            └── Deployment
                                    └── Monitoring
```

The generative-AI extension does not add a new tree — a generative
`AI Capability` (types `text_generation`/`summarization`/`extraction`/
`embedding`) reuses this same hierarchy; it swaps a trained `AI Model` for a
pinned `(adapter, model_identifier)` and a versioned prompt, and reuses the
same acceptance-gate → registry → deployment path (`generative.Activate`
calls the P-051 gate, never a parallel one).

---

## 6. Cross-cutting concerns — as built

- **Multi-tenancy**: every table carries `org_id`/`workspace_id`; cross-tenant
  lookups answer 404, never leak existence of another org's row (established
  convention, reused by every new module including `secretstore`,
  `subscription`, `connector`).
- **AuthN**: Argon2id password hashing; hand-rolled HS256 JWT (access +
  refresh, family-based rotation with reuse/theft detection); API tokens
  (`aif_<8hex>.<32hex>`, stored hashed, shown once). Google social login
  (P-016, OAuth2/OIDC + PKCE) is in progress on this branch, not yet merged.
- **AuthZ**: RBAC (`rbac` module) — role→permission checks per resource/action.
  Two permissions are intentionally platform-admin-only, not org-admin:
  `manage:subscription_plan` (the plan catalog is platform-level) and
  budget/secret management are org-scoped but gated behind their own
  permission grants.
- **Two independent spend/limit guards, deliberately not merged**:
  `budget` (P-145) meters **usage** (LLM tokens/cost, hard-stops per period)
  vs. `subscription` (P-190) caps **resource counts** (how many solutions/
  capabilities/workspaces an org may create). Both use the same structural-
  typing decoupling trick (a tiny consumer-side `Guard` interface satisfied
  by method-shape, so `subscription`/`budget` never get imported by their
  consumers and never import them back) — this pattern is now the standard
  way to wire a new cross-cutting guard into an existing module without a
  circular import.
- **Secrets**: `secretstore` (P-148) is the newer, optional, higher-priority
  credential source; each resource's older inline-sealed-secret path
  (P-085 connectors, P-140 model adapters) still works unchanged —
  additive/backward-compatible by design, not a migration that was forced.
- **Audit log**: buffered channel + drain goroutine, non-blocking `Record()`,
  flush on shutdown, drop-with-warning on buffer-full — the same pattern is
  reused for prediction-history writes (`CLAUDE.md` §6.6), and is the
  template for any future "log without slowing the request" need.
- **Observability**: Prometheus + Grafana 11.4 + OpenTelemetry (OTLP/HTTP) +
  Tempo + Loki, per `docs/28`. Alert rules live in
  `observability/alert-rules.yml`; drift/budget/generative-cost alert groups
  were added alongside their features (P-072 base + P-082/P-145 extensions),
  not as a separate alerting project.

---

## 7. Data & request flows

Base flows (training / prediction / retraining) are unchanged from `docs/04`
— see that document for the diagrams. Two flows added since:

**Generative predict dispatch** — `POST /predict/{capability}` (same
endpoint, same envelope as classic ML) routes through
`prediction.DispatchPredictor`: classic capabilities hit the training-runtime
ML path; generative capabilities hit the LLM adapter + pinned prompt. A REST
consumer cannot tell which kind of capability it called. For a generative
capability with a bound retrieval config, `knowledge.Service.Retrieve` runs
**after** budget check and **before** the content filter (retrieved text is
input-filtered too, and framed as DATA — not instructions — to keep prompt
injection separated from the system prompt).

**RAG ingest** — a `knowledge_source` ingest is async (202, background
goroutine): chunk → PII scan → embed (source's own pinned embedding model,
64/call) → store. A capability binds `(source_id, source_version)` exactly,
so a later re-ingest never silently shifts what an already-deployed
capability retrieves.

---

## 8. What's planned — gap map

### 8.1 M8 remainder (v1.x maturity)

| Plan | What | Status |
| --- | --- | --- |
| P-084 | SSO (SAML/OIDC per org, JIT provisioning; SCIM out of scope) | Not built |
| P-086 | CLI (Go, cobra, goreleaser release) | Not built |

Everything else in M8 (P-080, P-081, P-082, P-083, P-085, P-087, P-088,
P-089) is done — see `CLAUDE.md` §2/§9 for build-log detail per item.

`subscription.ChangePlan` today is platform-admin-only (manual/comp) —
there is deliberately **no self-serve upgrade** for now; the FE
Upgrade button is disabled.

### 8.3 M9–M15 future stages — built vs. still deferred

This bucket is officially "Deferred, not committed" in the roadmap, but a
meaningful chunk of it has already shipped ahead of a formal stage
commitment (feature-flagged, extend-not-rewrite, per the shared design rules
in `docs/future/README.md`). Status as of this writing:

| Stage | Theme | Built | Still deferred |
| --- | --- | --- | --- |
| M9 cross-cutting | Feature flags, AI workflow | P-120, P-121 (backend) | Workflow FE (P-117), real outbound-connector workflow actions |
| M10 (v2.0) | AutoML | — | P-130 search, P-131 feature selection, P-132 leaderboard |
| M11 (v3.0) | Generative AI | P-140, P-141, P-142, P-143, P-144, P-145 | Python self-hosted `/generate`+`/embed` runtime, live-provider wiring for fine-tune, P-146 GenAI UI, P-147 AI Studio, P-150 authoring copilot, P-151 grounded explanations, P-152 extraction FE, P-153 embedding features |
| M12 (v3.0+) | LLM × ML hybrid | (patterns partially realized inside P-141/143) | Dedicated hybrid-pattern plans (extraction front-ends beyond P-152, agent routing) |
| M13 (v4.0) | AI agents | P-160, P-161, P-162 (+ FE) | Live-LLM-provider driving; real plugin-backed tool execution |
| M14 (v5.0) | Marketplace & federated | — | P-170 listings, P-171 install, P-172 federated learning spike |
| M15 unstaged | Feature store, labeling, explainability, fairness, cost mgmt, streaming | — | P-180–P-185 |
| M16 (new) | Platform entitlements | P-148, P-149, P-190 | — |

`P-186` (a fix for a pre-existing Go `oapi-codegen` nullable-type
incompatibility, unrelated to any feature) is also done.

### 8.4 Roadmap discipline

Per `docs/29`/`docs/30`: nothing in §8.3 beyond what's already built is a
committed date or scope — it is design intent only. **Do not start a new
M9–M15 plan without an explicit stage-commitment decision.** Every
enhancement design in `docs/future/` is bound by the shared rules already
in force across the modules that *are* built: extend the existing lifecycle
rather than adding a second promotion path, reuse the P-051 acceptance gate,
stay tenant-aware, ship behind a feature flag, budget anything with
unbounded compute/third-party spend, and keep untrusted code (plugins, agent
tools) out-of-process.

---

## 9. Document map

| Topic | Document |
| --- | --- |
| Product vision / core concepts | `docs/01`–`docs/03` |
| Target system architecture (pre-implementation) | `docs/04-system-architecture.md` |
| AI lifecycle concept docs | `docs/05`–`docs/17` |
| Platform management | `docs/18`–`docs/21` |
| API / DB / storage / security design | `docs/22`–`docs/25` |
| Target deployment architecture | `docs/26-deployment-architecture.md` |
| UI/UX guidelines | `docs/27-ui-ux-guidelines.md` |
| Technology stack (target) | `docs/28-technology-stack.md` |
| Roadmap & future enhancement summary | `docs/29`, `docs/30`, `docs/future/` |
| Secret management, subscriptions, social login | `docs/31`–`docs/33` |
| Full done/not-done build ledger | `CLAUDE.md` §2, §9 |
| Per-feature build log (goal/scope/tasks/status log) | `plans/P-0xx-*.md`, indexed by `PLAN.md` |
| Deploy bootstrap checklist | `deploy/README.md` |
