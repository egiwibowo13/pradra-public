# Local Development

This guide covers running Pradra Studio's dependency stack locally for development.

## Prerequisites

- Go 1.22+
- Docker Desktop (with WSL2 integration enabled) or Docker Engine + Compose v2

## One-command stack

```bash
make up          # start PostgreSQL, Redis, MinIO, NATS (detached)
make ps          # show status
make logs        # tail logs
make down        # stop and remove containers (volumes kept)
```

All services are pinned to specific versions in `docker-compose.yml` (per
`docs/28` → Lock Versions). Bump versions deliberately.

## Services

| Service  | Host port             | Credentials                              | Notes |
| ---      | ---                   | ---                                      | --- |
| PostgreSQL | `5432`              | user `aiforge` / pass `aiforge` / db `aiforge` | image `pgvector/pgvector:pg16`. `scripts/postgres-init.sql` enables `pg_trgm` + `vector` on first init — **a dev convenience, not a prod guarantee**: managed prod Postgres has only `vector`. Migrations must create any extension they need (see CLAUDE.md §5) |
| Redis    | `6379`                | none                                     | AOF persistence on |
| MinIO    | `9000` (S3), `9001` (console) | root `aiforge` / pass `aiforge123`  | bucket `aiforge` created by `minio-init` |
| NATS     | `4222` (client), `8222` (monitor) | none                          | JetStream enabled |

Defaults live in `.env.example`. Copy to `.env` to override:

```bash
cp .env.example .env
```

The app reads `AIFORGE_*` env vars (see `internal/pkg/config`); the defaults
in `.env.example` point at the compose stack on `localhost`.

## Handy commands

```bash
make psql        # open psql against the dev database
make redis-cli   # open redis-cli against the dev redis
make mc          # list objects in the aiforge MinIO bucket
make seed        # reachability check (no-op until P-003 lands schema)
```

## Run the app

The application runs on the host (not in compose) for fast iteration:

```bash
make run         # builds and runs ./bin/aiforge serve
curl http://localhost:8080/healthz
```

Stop with `Ctrl+C` (graceful shutdown).

## Password reset (P-017)

`POST /api/v1/auth/forgot-password` always returns `202` with the same
generic body whether or not the email belongs to an active account (no user
enumeration, docs/25) — a token is only generated and emailed when it does.
`POST /api/v1/auth/reset-password` consumes that single-use token and sets a
new password; a missing/used/expired token all fail the same way (`401`), and
success revokes every refresh token the user holds (all other sessions end).

The default mailer just logs the email (subject/body, including the reset
link) instead of delivering it — same posture as the retraining notifier
(P-083): functional in dev/CI without a provider, swap `mailer.NewLogSender`
in `cmd/aiforge/main.go` for a real `mailer.Sender` when one is chosen.

| Var | Default | Purpose |
| --- | --- | --- |
| `AIFORGE_FRONTEND_URL` | `http://localhost:5173` | Base URL used to build the reset link: `{FRONTEND_URL}/reset-password?token=...` |
| `AIFORGE_PASSWORD_RESET_TOKEN_TTL` | `30m` | How long a forgot-password token stays valid before it must be re-requested |
| `AIFORGE_EMAIL_VERIFICATION_TOKEN_TTL` | `24h` | How long an email-verification token (P-019) stays valid; link is `{FRONTEND_URL}/verify-email?token=...` |
| `AIFORGE_SMTP_HOST` | _(empty)_ | SMTP relay host for real email delivery (P-017/P-019). **Empty → log-only sender** (links logged, not sent). Set to enable delivery. |
| `AIFORGE_SMTP_PORT` | `587` | SMTP submission port (STARTTLS). Implicit-TLS 465 is not supported. |
| `AIFORGE_SMTP_USERNAME` | _(empty)_ | SMTP auth username. When set with the password, PLAIN auth runs after STARTTLS. |
| `AIFORGE_SMTP_PASSWORD` | _(empty)_ | SMTP auth password. |
| `AIFORGE_SMTP_FROM` | _(empty)_ | Envelope + header From address (e.g. `noreply@your-domain`). Falls back to the username when empty. Must be a sender/domain authorized at the relay (verify + SPF/DKIM) or delivery is rejected (`553 Sender not authorized`). |
| `AIFORGE_SMTP_ALLOW_INSECURE` | `false` | Permit PLAIN auth over a plaintext connection for relays with no TLS (e.g. RuangMail transactional port 2525). Sends credentials un-encrypted — leave `false` for any relay with STARTTLS/implicit TLS. |

```bash
curl -X POST http://localhost:8080/api/v1/auth/forgot-password \
  -H 'Content-Type: application/json' -d '{"email":"you@example.com"}'
# 202 regardless of whether the account exists; check the app's stdout logs
# (log-only mailer) for the reset link/token in dev.

curl -X POST http://localhost:8080/api/v1/auth/reset-password \
  -H 'Content-Type: application/json' \
  -d '{"token":"<from the log>","new_password":"newpassword1"}'
# 204; all refresh tokens for that user are revoked.
```

## Social login — Sign in with Google (P-016)

Off by default. When enabled, the SPA shows a "Continue with Google" button on
login/register; a successful sign-in lands the user with an org + default
workspace + default plan, identical to password registration.

| Var | Default | Purpose |
| --- | --- | --- |
| `AIFORGE_SOCIAL_LOGIN_ENABLED` | `false` | Master toggle. Off → `/auth/google/*` routes 404, button hidden, password auth untouched. |
| `AIFORGE_GOOGLE_OAUTH_CLIENT_ID` | `""` | OAuth client id from the Google Cloud Console. |
| `AIFORGE_GOOGLE_OAUTH_CLIENT_SECRET` | `""` | OAuth client secret. Never logged. |
| `AIFORGE_GOOGLE_OAUTH_REDIRECT_URL` | `""` | SPA callback route, e.g. `http://localhost:5173/auth/google/callback`. Must match the Console-registered redirect URI **verbatim**. |

With the toggle on, all three credential vars are required — the process
fails fast at boot otherwise (never a 500 at runtime).

**Create a Google OAuth client (dev):**

1. Google Cloud Console → APIs & Services → **Credentials** → *Create
   credentials* → **OAuth client ID** → application type **Web application**.
2. Under *Authorized redirect URIs* add exactly
   `http://localhost:5173/auth/google/callback` (the SPA route, not a backend
   URL). Add your deployed SPA callback for other environments.
3. Copy the client id/secret into the env vars above and set
   `AIFORGE_SOCIAL_LOGIN_ENABLED=true`.

```bash
# The FE drives this; the raw flow is:
curl -s -X POST http://localhost:8080/api/v1/auth/google/start   # → {authorize_url, state}
# browser visits authorize_url, Google redirects to the SPA callback with ?code&state
curl -s -X POST http://localhost:8080/api/v1/auth/google/callback \
  -H 'Content-Type: application/json' -d '{"code":"<code>","state":"<state>"}'
# → 200 TokenPair (same shape as /auth/login)

curl -s http://localhost:8080/api/v1/auth/providers   # → {"data":{"google":{"enabled":true}}}
```

## Verify the stack

After `make up`, every service should report `healthy`:

```bash
docker compose ps
```

Quick checks:

```bash
# PostgreSQL
docker compose exec postgres pg_isready -U aiforge -d aiforge

# Redis
docker compose exec redis redis-cli ping

# MinIO bucket
docker compose run --rm minio-init sh -c \
  'mc alias set local http://minio:9000 aiforge aiforge123 && mc ls local/aiforge'

# NATS
curl http://localhost:8222/healthz
```

## What's intentionally not here

- **Observability stack** (Grafana, Loki, Tempo, Prometheus): see the
  "Observability (P-005)" section below — it's an optional override file.
- **Schema and migrations**: applied via `make migrate-up` (see below). The core
  schema is created by `0001_init`; domain modules add their own migrations
  (`0006`–`0012` for organizations, workspaces, RBAC, audit, AI solutions,
  capabilities, bindings, datasets, dataset versions, feature sets, and
  feature set versions).

## Database migrations

Migrations live in `migrations/` and are applied with the golang-migrate CLI
(via Docker, on the `aiforge` network — no local install needed).

```bash
make migrate-up            # apply all pending migrations
make migrate-down          # roll back the last migration
make migrate-down-all      # roll back all migrations (destructive)
make migrate-version       # print current migration version
make migrate-create NAME=add_users_table  # scaffold a new migration pair
```

The default `MIGRATE_DSN` points at the compose Postgres service
(`postgres:5432`). The core schema (organizations, workspaces, users, roles,
permissions, api_tokens, audit_logs, ...) is created by `0001_init`. Later
migrations add the tenant/identity, AI solution, and dataset/feature layers:
refresh tokens (`0002`), API token scopes (`0003`), RBAC seed (`0004`), audit
extensions (`0005`), AI solutions (`0006`), AI capabilities (`0007`), capability
bindings (`0008`), datasets (`0009`), dataset versions (`0010`), feature sets
(`0011`), and feature set versions (`0012`). The Go `internal/pkg/db` package
wraps a pgx pool; run its integration tests against the compose stack with:

```bash
export AIFORGE_DB_DSN=postgres://aiforge:aiforge@localhost:5432/aiforge?sslmode=disable
go test ./internal/pkg/db/
```

## Observability (P-005)

Pradra Studio emits structured JSON logs (slog) with a `request_id` field, exposes
Prometheus metrics at `/metrics`, and exports OpenTelemetry traces via OTLP/HTTP
when an endpoint is configured.

App env vars (all optional):

| Env | Default | Description |
| --- | --- | --- |
| `AIFORGE_OTEL_EXPORTER_OTLP_ENDPOINT` | _empty_ | OTLP/HTTP collector (host:port); empty = no-op tracer |
| `AIFORGE_OTEL_SAMPLE_RATIO` | `1.0` | Trace sampling ratio in [0,1] |

Quick checks against a running app:

```bash
curl http://localhost:8080/metrics   # http_requests_total, http_request_duration_seconds, http_inflight_requests
```

Optional observability stack (Prometheus + Tempo + Loki + Grafana):

```bash
make up-obs     # base stack + observability containers
make down-obs   # stop observability containers
```

Grafana: http://localhost:3000 (admin/admin), with Prometheus, Tempo, and Loki
provisioned as datasources. Tempo listens for OTLP/HTTP on `localhost:4318` —
set `AIFORGE_OTEL_EXPORTER_OTLP_ENDPOINT=localhost:4318` to send traces there.

> WSL2 / Docker Desktop caveat: containers cannot reach an app running in the
> WSL2 distro via `host.docker.internal`, so Prometheus scraping the host app
> may show the target as `down`. This resolves once the app runs on the
> `aiforge` network (P-006 containerization), or when the app is scraped from a
> network that can reach the WSL2 VM. The `/metrics` endpoint, JSON logs with
> request_id, and span recording are verified by unit tests regardless.

## Monitoring UI (P-108)

The Monitoring UI (deployment detail page + `/monitoring`) reads live metrics
and alerts through the control plane, not directly from Prometheus/Alertmanager
— the app proxies fixed PromQL/Alertmanager queries so the browser never talks
to those services or runs arbitrary queries.

App env vars (all optional — each feature 503s with `MONITORING_UNAVAILABLE`
until its URL is set, rather than failing to start):

| Env | Default | Description |
| --- | --- | --- |
| `AIFORGE_PROMETHEUS_URL` | _empty_ | Prometheus HTTP API base URL, e.g. `http://localhost:9090` |
| `AIFORGE_ALERTMANAGER_URL` | _empty_ | Alertmanager v2 API base URL, e.g. `http://localhost:9093` |
| `AIFORGE_GRAFANA_URL` | _empty_ | Grafana base URL for the "Open in Grafana" deep link, e.g. `http://localhost:3000` |
| `AIFORGE_GRAFANA_DASHBOARD_UID` | `aiforge-prediction-ops` | Dashboard the deep link points at (P-071) |

With `make up-obs` running, set all three to the ports in the Observability
section above (`9090`, `9093`, `3000`) to see live data end-to-end.

### Drift detection (P-082)

A background sweep compares each running deployment's recent prediction inputs
against the distribution of the model's training dataset version, and its recent
predictions against that dataset's target column. Scores are published as
`drift_*` Prometheus gauges and evaluated by the `prediction-drift` rules in
`observability/alert-rules.yml`.

The sweep needs object storage (it reads the training CSV). Without
`AIFORGE_STORAGE_*` configured the scheduler stays off and the drift endpoints
answer `503 MONITORING_UNAVAILABLE` rather than the app failing to start.

| Env | Default | Description |
| --- | --- | --- |
| `AIFORGE_DRIFT_INTERVAL` | `1h` | How often every running deployment is evaluated. `0` disables the sweep; the manual trigger still works |
| `AIFORGE_DRIFT_WINDOW` | `24h` | Trailing span of prediction history compared against the baseline |
| `AIFORGE_DRIFT_MIN_SAMPLES` | `100` | Fewest succeeded predictions a window must hold before scoring. Below it the run is recorded as `skipped` |

Trigger a run by hand instead of waiting for the sweep:

```bash
curl -X POST http://localhost:8080/api/v1/deployments/{id}/drift-runs \
  -H "Authorization: Bearer $TOKEN"
```

The baseline is built from the training CSV on the first run for a model and
cached in `drift_baselines` thereafter, so only the first run pays for reading
the dataset.

### Retraining (P-083)

A retraining run produces a new model version for a capability through the
*existing* pipeline: training job → candidate model → evaluation → acceptance
gate → promotion. Retraining adds triggers and safety controls, not a second
pipeline, so an automatically promoted model is indistinguishable from one a
human shipped.

Triggers are manual, scheduled (fixed interval), or drift (the P-082
`dataset_drift_score` crossing the policy's threshold). A background sweep checks
the armed schedules and drift signals.

| Env | Default | Description |
| --- | --- | --- |
| `AIFORGE_RETRAINING_SWEEP_INTERVAL` | `5m` | How often armed schedules and drift triggers are checked. `0` disables the sweep; the manual trigger and the approval endpoints keep working |

The safety controls live on a per-capability policy, not in config:

```bash
# Arm a weekly schedule + drift trigger, promote automatically, at most twice a day.
curl -X PUT http://localhost:8080/api/v1/capabilities/{id}/retraining-policy \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"workspace_id":"...","enabled":true,
       "schedule_enabled":true,"schedule_interval_seconds":604800,
       "drift_enabled":true,"drift_threshold":0.25,
       "min_interval_seconds":86400,"max_auto_promotions":2,
       "approval_mode":"automatic"}'

# Retrain now (409 while the cooldown is active; add {"force":true} to skip it).
curl -X POST http://localhost:8080/api/v1/capabilities/{id}/retraining-runs \
  -H "Authorization: Bearer $TOKEN"
```

`approval_mode` defaults to `approval_required`, which parks a passing candidate
in `awaiting_approval` instead of changing production silently. Approve or
discard it with `POST /api/v1/retraining-runs/{id}/approve` or `/reject` — the
acceptance gate is re-run at approval time, not taken from the stored check.

A run whose candidate loses a gate ends `rejected`, not `failed`: the active
version is untouched and the safety controls did their job. Both are retained.

### Connectors (P-085)

A connector pulls data from an external Postgres/MySQL table or an S3-compatible
CSV object into a **dataset version**, on demand or on a fixed-interval schedule.
It owns no ingestion past the source pull: an adapter yields a CSV and the
dataset module stages, validates, and freezes it — the same gate an interactive
upload passes. The first sync creates a dataset family; every later sync appends
a new version to it, so one connector produces one dataset with a growing
version history.

Connection **secrets** (a database password, an S3 secret key) are encrypted at
rest with AES-256-GCM and never returned by the API or written to the audit log.
Storing a secret requires a key:

| Env | Default | Description |
| --- | --- | --- |
| `AIFORGE_CONNECTOR_SECRET_KEY` | *(empty)* | Base64-encoded 32-byte AES key for connection secrets. Empty → a connector that needs a credential is refused at create time. Generate with `openssl rand -base64 32` |
| `AIFORGE_MODEL_ADAPTER_SECRET_KEY` | *(empty)* | Base64-encoded 32-byte AES key for LLM provider API keys (P-140). Empty → a closed-provider (anthropic/openai) adapter is refused at create time. Generate with `openssl rand -base64 32` |
| `AIFORGE_SECRET_KEY` | *(empty)* | Base64-encoded 32-byte AES key for the central secret store (P-148) — named, org-scoped secrets a model adapter or connector can reference by `secret_id` instead of carrying its own inline credential. Empty → creating a secret is refused. Additive: unrelated to `AIFORGE_CONNECTOR_SECRET_KEY`/`AIFORGE_MODEL_ADAPTER_SECRET_KEY`, which keep sealing each module's own inline (backward-compatible) path. Generate with `openssl rand -base64 32` |
| `AIFORGE_CONNECTOR_SYNC_INTERVAL` | `5m` | How often armed schedules are checked. `0` disables the sweep; the manual `POST /connectors/{id}/sync` trigger keeps working |

The sweep and syncs need object storage (the dataset sink); without it the
endpoints return 503 and the scheduler stays off.

### Knowledge retrieval / RAG (P-203)

These tune how MUCH of a document reaches the model. They never widen WHICH
document: that is fixed by the pinned `(source_id, source_version)` and the
workspace scope, and neighbour expansion reads with the identical filter.

| Env | Default | Description |
| --- | --- | --- |
| `AIFORGE_RAG_SEARCH_LIMIT` | `8` | Seed chunks fetched per retrieval pass (vector, and lexical when hybrid is on) before the merge |
| `AIFORGE_RAG_CONTEXT_WINDOW` | `1` | Neighbour chunks pulled either side of each seed, so a multi-step procedure comes back whole instead of as its middle step. A capability binding may override this; `0` there means "matches only", which is the pre-P-203 behaviour |
| `AIFORGE_RAG_MAX_CONTEXT_CHUNKS` | `12` | Cap on chunks reaching the model after expansion. The cut is by score, then the survivors are re-sorted into reading order |
| `AIFORGE_RAG_COMPREHENSIVE_WINDOW` | `3` | Window used when a search asks for `mode: comprehensive` (a whole procedure rather than a single fact) |
| `AIFORGE_RAG_COMPREHENSIVE_MAX_CHUNKS` | `30` | Chunk cap in `comprehensive` mode |

File ingest needs `AIFORGE_STORAGE_*`: the original upload is kept so a source
can be re-ingested without a re-upload and so citations can link to it. Without
storage configured, file ingest still works — extraction is in-memory — and
simply keeps no original and emits no citation links.

### Workflow engine (P-121)

| Env | Default | Description |
| --- | --- | --- |
| `AIFORGE_WORKFLOW_WORKER_ENABLED` | `true` | Subscribe the run executor to the queue (subject `workflow-runs`). Off → runs are recorded but not dispatched; with no broker they run inline in-process |
| `AIFORGE_WORKFLOW_SWEEP_INTERVAL` | `1m` | How often armed workflow schedules fire and parked approvals past their TTL are expired. `0` disables the sweep; the manual `POST /workflows/{id}/runs` trigger and the approval endpoints keep working |

### Conversation sessions (P-204)

Replay budget. The two context limits apply **together** because either one alone
fails in the opposite direction: a message cap alone lets cost explode once turns
carry large tool digests, and a character cap alone can truncate a long
conversation to nothing.

| Env | Default | Description |
| --- | --- | --- |
| `AIFORGE_SESSION_MAX_CONTEXT_MESSAGES` | `40` | Replay ceiling. Oldest messages are dropped first; what falls out is what the rolling summary covers |
| `AIFORGE_SESSION_MAX_CONTEXT_CHARS` | `60000` | Character budget for the replayed transcript — this is what actually bounds token cost per turn |
| `AIFORGE_SESSION_MIN_CONTEXT_MESSAGES` | `2` | Replayed regardless of the character budget. Without this floor one oversized turn would replay nothing and the conversation would silently become stateless again |

Retention. Chat history is the fastest-growing and most PII-dense data on the
platform, so these windows exist from day one rather than being retrofitted. Each
sweep statement is `LIMIT`-bounded and loops until the backlog drains, so it never
holds a long lock on the table the serving path reads. Setting any one TTL to `0`
disables that window only.

| Env | Default | Description |
| --- | --- | --- |
| `AIFORGE_SESSION_DIGEST_RETENTION` | `168h` (7d) | How long a turn's tool digest stays replayable. Shortest window on purpose: the digest is the bulkiest and most PII-dense part of a transcript and is useless once the topic has moved on. Clearing it leaves the readable transcript intact |
| `AIFORGE_SESSION_IDLE_RETENTION` | `2160h` (90d) | How long a session with no new turns survives before it is **soft**-deleted (recoverable) |
| `AIFORGE_SESSION_PURGE_AFTER` | `720h` (30d) | How long a soft-deleted session survives before it is hard-deleted. Purging a conversation never deletes an agent run's trace — `agent_runs.session_id` is `ON DELETE SET NULL` |
| `AIFORGE_SESSION_RETENTION_INTERVAL` | `1h` | How often the sweep runs. `0` disables all three windows |
| `AIFORGE_SESSION_RETENTION_BATCH` | `500` | Rows one retention statement touches |

```bash
# Open a conversation. `principal` is stamped ONCE here and is immutable —
# every agent run and tool dispatch born from this session inherits it.
# `external_ref` is YOUR end user, who is deliberately not a Pradra user.
curl -X POST http://localhost:8080/api/v1/sessions \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"capability_id":"...","external_ref":"shopper_991",
       "principal":{"tenant_id":"store-a","user_id":"u_991"}}'

# Send turns. A generative capability answers 200 with outputs; an agent
# capability answers 202 with a run to poll.
curl -X POST http://localhost:8080/api/v1/sessions/$SESSION/messages \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"inputs":{"message":"Where is order 12345?"}}'

# Or opt an existing /predict call into the conversation — omit session_id and
# the call is stateless and byte-identical to before P-204.
curl -X POST http://localhost:8080/api/v1/predict/$CAPABILITY \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"inputs":{"message":"And the second one?"},"session_id":"'$SESSION'"}'
```

```bash
# Register a Postgres connector that pulls public.sales hourly.
curl -X POST http://localhost:8080/api/v1/connectors \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"workspace_id":"...","name":"sales-pg","type":"postgres",
       "dataset_name":"sales",
       "config":{"host":"db","port":5432,"database":"app",
                 "schema":"public","table":"sales","sslmode":"disable"},
       "secret":{"username":"reader","password":"..."},
       "enabled":true,"schedule_interval_seconds":3600}'

# Import an S3 CSV once (no secret for a public bucket).
curl -X POST http://localhost:8080/api/v1/connectors \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"workspace_id":"...","name":"orders-s3","type":"s3","dataset_name":"orders",
       "config":{"endpoint":"http://minio:9000","region":"us-east-1",
                 "bucket":"exports","object_key":"orders/2026-07.csv"},
       "secret":{"access_key":"...","secret_key":"..."}}'

# Sync now (202; poll the returned sync for status). Produces a dataset version.
curl -X POST http://localhost:8080/api/v1/connectors/{id}/sync \
  -H "Authorization: Bearer $TOKEN"
```

A failed sync is kept with its error and advances the schedule to the next
interval rather than re-firing on every sweep. One sync runs at a time per
connector (409 otherwise).

## Container image (P-006)

A multi-stage Dockerfile builds a static Go binary and ships it on `scratch`
(non-root, ca-certificates only — no OS-package attack surface). Migrations are
run by the dedicated `migrate` container, so the app image stays minimal.

```bash
make image-build                 # build aiforge/aiforge:dev
make image-scan                  # Trivy scan, fail on HIGH/CRITICAL (unfixed)
make image-push DOCKER_REGISTRY=registry.example.org   # stub push
```

Run the image against the local stack (this also lets Prometheus/Tempo reach
it by service name, resolving the WSL2 caveat above):

```bash
docker run --rm --network aiforge -p 8080:8080 \
  -e AIFORGE_DB_DSN=postgres://aiforge:aiforge@postgres:5432/aiforge?sslmode=disable \
  -e AIFORGE_STORAGE_ENDPOINT=http://minio:9000 \
  -e AIFORGE_STORAGE_ACCESS_KEY=aiforge \
  -e AIFORGE_STORAGE_SECRET_KEY=aiforge123 \
  aiforge/aiforge:dev serve
```

Caveat for browser downloads: presigned URLs are generated against
`AIFORGE_STORAGE_ENDPOINT` verbatim, so the container config above produces
`http://minio:9000/...` — a service name the browser cannot resolve. Batch
prediction result downloads (P-081) and dataset downloads will 200 from the API
and then fail to open. Point the endpoint at a host the browser can reach
(`http://localhost:9000`, published by the compose MinIO) when driving the app
from a browser against a containerized control plane.

CI (`.github/workflows/ci.yml`) runs gofmt, go vet, golangci-lint, `go test
-race`, builds the image, and Trivy-scans it (failing on HIGH/CRITICAL).
Registry push is gated on repo secrets until P-080.

## Storage & dataset uploads (P-030)

Dataset upload, validation, versioning, and feature engineering store bulk
data in the MinIO bucket provisioned by `minio-init`. The app talks to MinIO
through an S3-compatible client (`internal/pkg/storage`); it is only wired
when both `AIFORGE_STORAGE_ENDPOINT` and `AIFORGE_STORAGE_ACCESS_KEY` are
set. With storage unset, the dataset service still starts but upload/download
return a clear configuration error.

App env vars (all optional; defaults point at the compose MinIO):

| Env | Default | Description |
| --- | --- | --- |
| `AIFORGE_STORAGE_ENDPOINT` | _empty_ | S3 endpoint, e.g. `http://localhost:9000` for MinIO; empty disables storage |
| `AIFORGE_STORAGE_ACCESS_KEY` | _empty_ | Access key (MinIO root user). Storage is wired only when this is set |
| `AIFORGE_STORAGE_SECRET_KEY` | _empty_ | Secret key (MinIO root password) |
| `AIFORGE_STORAGE_BUCKET` | `aiforge` | Bucket name (created by `minio-init`) |
| `AIFORGE_STORAGE_REGION` | `us-east-1` | Region (arbitrary for MinIO) |
| `AIFORGE_STORAGE_USE_SSL` | `false` | Use TLS when talking to the endpoint |
| `AIFORGE_DATASET_UPLOAD_MAX_MB` | `512` | Maximum accepted CSV upload size in MiB |

Run the app against the local MinIO:

```bash
export AIFORGE_DB_DSN=postgres://aiforge:aiforge@localhost:5432/aiforge?sslmode=disable
export AIFORGE_STORAGE_ENDPOINT=http://localhost:9000
export AIFORGE_STORAGE_ACCESS_KEY=aiforge
export AIFORGE_STORAGE_SECRET_KEY=aiforge123
make run
```

Smoke-test a CSV upload (requires an authenticated session — register/login
first to obtain a bearer token, then create an org + workspace):

```bash
curl -X POST http://localhost:8080/api/v1/datasets \
  -H "Authorization: Bearer $TOKEN" \
  -F workspace_id=$WS_ID -F name=telemetry -F "file=@telemetry.csv"
# upload triggers validation automatically; the response includes
# schema_snapshot, statistics, and validation report. Freeze a version:
curl -X POST http://localhost:8080/api/v1/datasets/$DATASET_ID/versions \
  -H "Authorization: Bearer $TOKEN"
curl -X GET http://localhost:8080/api/v1/datasets/$DATASET_ID/versions/$VERSION_ID \
  -H "Authorization: Bearer $TOKEN"
```

Feature sets and their materialized versions are nested under a dataset
version; the materialized CSV is downloadable via the `.../versions/{id}/download`
endpoint. Stored objects live under `staging/` (uploaded files) and
`versions/` / `feature-sets/` (frozen, immutable copies) in the bucket.

## Onboarding sample templates (P-018)

A newly registered user's default workspace is seeded, in a detached
goroutine after registration commits, with 3 sample solutions + datasets +
capabilities + materialized feature sets (Customer / Asset / Retail
Intelligence). The seed **requires object storage** (MinIO) — it ingests and
materializes CSVs — so run the app with `AIFORGE_STORAGE_*` set. Without
storage the seed logs a warning and registration is unaffected (the workspace
just lands empty). Seeding is idempotent: it skips a workspace that already
holds a sample solution, so re-registering the same user never double-seeds.

Sample resources carry `is_sample=true`: they are excluded from the
subscription plan's `max_solutions` quota and badged "Sample" in the UI. The
public create/upload paths cannot set the flag (it is response-only).

The sample data is deterministic and committed at `assets/sample-data/*.csv`,
embedded into the binary via `go:embed` (`assets/embed.go`). Regenerate it
with the seeded generator (stdlib + numpy):

```bash
python3 scripts/generate-sample-data.py   # rewrites the 3 CSVs byte-identically
```

Onboarding first-run state (WelcomeDialog + Getting Started checklist) is
stored server-side per user at `GET`/`PUT /api/v1/me/onboarding` (a jsonb
column on `users`), so progress is consistent across devices.

## Batch prediction (P-081)

Batch jobs score many records asynchronously against the deployment that is live
when the job is submitted, and write a result CSV to object storage. They share
the NATS/in-process queue with training but subscribe to their own subject
(`batch-predictions`), so batch throughput never contends with real-time
serving latency.

Both object storage and the Python runtime must be configured — without either,
`POST /api/v1/predict/{capability}/batch` rejects the submission rather than
accepting a job that could never produce results.

App env vars:

| Env | Default | Description |
| --- | --- | --- |
| `AIFORGE_BATCH_PREDICTION_WORKER_ENABLED` | `true` | Run the in-process batch worker. Disable to score batches on a pool separate from real-time capacity |
| `AIFORGE_BATCH_INPUT_MAX_MB` | `1024` | Maximum accepted batch input upload in MiB |
| `AIFORGE_TRAINING_RUNTIME_URL` | _empty_ | Python runtime base URL; also serves `/predict-batch`. Empty means batch submissions return 503 |
| `AIFORGE_TRAINING_WORKER_ENABLED` | `true` | Run the in-process training worker (P-040) |
| `AIFORGE_NATS_URL` | _empty_ | NATS JetStream URL; empty uses the in-process queue |

Submit a batch (inline inputs), poll it, then fetch the results:

```bash
JOB=$(curl -sX POST http://localhost:8080/api/v1/predict/$CAP_ID/batch \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d "{\"workspace_id\":\"$WS_ID\",\"inputs\":[{\"age\":30},{\"age\":41}]}" \
  | jq -r .job_id)

curl -s http://localhost:8080/api/v1/batch-predictions/$JOB \
  -H "Authorization: Bearer $TOKEN" | jq '.data | {status, processed_rows, failed_rows}'

# Presigned, time-limited link to the result CSV.
curl -s http://localhost:8080/api/v1/batch-predictions/$JOB/download \
  -H "Authorization: Bearer $TOKEN" | jq -r .data.url | xargs curl -s
```

Larger inputs are uploaded with the same endpoint as multipart form data:

```bash
curl -X POST http://localhost:8080/api/v1/predict/$CAP_ID/batch \
  -H "Authorization: Bearer $TOKEN" \
  -F workspace_id=$WS_ID -F "file=@scores.csv"
```

A `.csv` input's cells are typed using the capability's input contract, and a
`.jsonl` input carries its own JSON types. A row that fails contract validation
gets an `error` cell in the result file instead of failing the whole job.

The object key is generated server-side under
`batch-predictions/{workspace_id}/uploads/`, and there is no way to submit a job
against a key of your own choosing — the bucket is shared across tenants, and
the result file echoes each row's source columns back to the caller, so a
caller-chosen key would read out another workspace's data. A JSON body carrying
`input_key` is rejected with a 422.

## Database integration tests

Most domain module tests have an integration variant (repository tests) that
runs against the compose Postgres. They skip automatically when no DSN is
set. To run them, export the DSN before `go test`:

```bash
export AIFORGE_DB_DSN=postgres://aiforge:aiforge@localhost:5432/aiforge?sslmode=disable
make migrate-up        # ensure schema is current

go test ./internal/modules/dataset/...
go test ./internal/modules/feature_engineering/...
```