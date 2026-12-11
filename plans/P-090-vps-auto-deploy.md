# P-090 — VPS auto-deploy (GitHub Actions) + on-box MinIO

- Milestone: M8
- Status: Done (not yet run against a real box)
- Dependencies: P-006 (containerized dev stack), P-080 (image build targets, smoke script), P-081 (presigned batch results)
- Doc Ref: docs/DEPLOY_VPS.md, docs/26-deployment-architecture.md, docs/24-storage-design.md
- Started: 2026-07-16
- Finished: 2026-07-16

## Goal

Tag a release → GitHub Actions builds, scans, pushes 4 images to GHCR → SSHes to
the VPS → the box pulls that exact tag and rolls over. Plus: object storage runs
**on the box** (MinIO) for now, and moving to a dedicated S3 next month is an
**env-var change, not a code change or a plan**.

## Locked decisions

| Decision | Choice | Why |
|---|---|---|
| Registry | **GHCR** (`ghcr.io/<owner>/aiforge-{aiforge,migrations,training-runtime,web}`) | free with repo, `GITHUB_TOKEN` push, read-only PAT pull on the box, no extra infra on a 4 GB VPS |
| Trigger | **git tag `v*`** (`on: push: tags`), plus `workflow_dispatch` with a tag input | deterministic artifact = the tag; **rollback is re-dispatching the previous tag**, no rebuild |
| Existing `cd.yml` (k8s/Argo) | **trigger → `workflow_dispatch` only** | it fires on every CI-green master push today and fails (no Argo/registry secrets). Keep the k8s path for later, stop the red X. Do NOT delete. |
| Object storage | **MinIO on the box**, behind `https://s3.<domain>` via the existing TLS proxy | presigned URLs (P-081 batch results) are signed against a host — the browser must reach that same host |
| Application secrets | **one GitHub secret `ENV_VPS`** = the whole `.env.vps`; the workflow installs it every deploy and is its only writer | REVERSED mid-build on request — see the Status Log. The box holds no authoritative state, so a rebuild is a non-event and no human has to remember a backup |
| Compose on the box | **git checkout of the tag** | `docker-compose.vps.yml` bind-mounts `./observability/*`; the box needs the repo tree, not just the file |
| Build platform | `linux/amd64` only | the 2-core box never builds; CI builds |

## Scope

In:
- MinIO + `minio-init` in `docker-compose.vps.yml` (+ volume, + healthcheck, + RAM/disk budget)
- `.env.vps.example` split: on-box-MinIO block now, managed-S3 block commented as the next-month swap
- `.github/workflows/deploy-vps.yml` — build → Trivy → push GHCR → SSH deploy → smoke
- `deploy/vps/deploy.sh` — the script that actually runs **on the box**
- `deploy/vps/bootstrap.md` — one-time box setup (deploy user, SSH key, GHCR login, repo clone, `.env.vps`)
- `cd.yml` trigger change
- `docs/DEPLOY_VPS.md` rewrite: on-box S3 today, GH Actions flow, the R2 migration runbook

Out (deliberately):
- multi-env (dev/staging) on the VPS — one box, one env
- zero-downtime rollover — `up -d` recreates; a few seconds of 502 is accepted at this size
- Terraform/Ansible box provisioning — bootstrap is a documented manual one-time
- the actual R2 migration — that's the runbook this plan writes, executed next month

---

## Design

### 1. MinIO on the box

New services in `docker-compose.vps.yml`, mirroring the dev stack (same images,
same `minio-init` bucket-create) but with **no host port on 9001** and RAM in mind:

```yaml
  minio:
    image: minio/minio:RELEASE.2025-07-23T15-54-02Z
    command: ["server", "/data"]          # no --console-address: console off, saves RAM
    environment:
      MINIO_ROOT_USER: ${MINIO_ROOT_USER}
      MINIO_ROOT_PASSWORD: ${MINIO_ROOT_PASSWORD}
    volumes: [minio_data:/data]
    ports: ["${MINIO_API_PORT:-9000}:9000"]   # TLS proxy → this, as s3.<domain>
```

`minio-init` copied from `docker-compose.yml` verbatim (`mc mb --ignore-existing`,
`mc anonymous set none`) — idempotent, safe every deploy.

**Presign is the whole reason for the subdomain.** `internal/pkg/storage`
already sets `UsePathStyle = true` whenever `Endpoint` is non-empty, so
path-style + SigV4 works. The proxy must **preserve the `Host` header**
(`proxy_set_header Host $host` / Caddy default) or every presigned URL 403s on
signature mismatch. `client_max_body_size` must be raised (dataset upload) —
0 (unlimited) on the s3 vhost.

Env on the box:

```
AIFORGE_STORAGE_ENDPOINT=https://s3.<domain>   # public host — NOT http://minio:9000
AIFORGE_STORAGE_USE_SSL=true
AIFORGE_STORAGE_REGION=us-east-1               # MinIO's default; any value, must just be stable
```

> The app both **uploads server-side** and **presigns for the browser** through
> this one endpoint. Using the internal `http://minio:9000` would make uploads
> work and every presigned link unreachable — a bug that only shows up on the
> first batch-prediction download. Point it at the public host and let the app
> egress through the proxy (localhost hairpin, negligible).

### 2. Budget impact (updates the table in `docs/DEPLOY_VPS.md`)

| | Idle |
|---|---|
| previous always-on total | ~1.7 GB |
| **+ minio** | ~250 MB |
| **new total** | **~1.95 GB**, ~1.6 GB headroom (training spike still fits under `mem_limit: 1500m` + 4 GB swap) |

Disk is the new pressure point: **datasets + model artifacts now live on the
60 GB box**, not on someone else's durable storage. Actions:
- new Prometheus alert on host disk free < 15% (node metrics via the existing scrape config, or a `df` textfile — pick whichever `prometheus.vps.yml` already supports)
- `docker image prune -f` at the end of every deploy (old tags accumulate fast with 4 images/tag)
- **MinIO on this box is NOT durable** — single disk, no replication. Say it plainly in the docs. It is a bridge to next month, and it is the only thing on the box whose loss IS data loss (Redis disposable, NATS recoverable, PG managed). Weekly `mc mirror` to a cheap off-box bucket is the cushion — document as recommended, not as scope here.

### 3. Env file layout (this is what makes the R2 swap one line)

`.env.vps` stays **hand-written on the box, never in git, never touched by CI.**
CI writes only `.env.vps.images`:

```
AIFORGE_IMAGE=ghcr.io/<owner>/aiforge-aiforge:v1.2.3
MIGRATIONS_IMAGE=ghcr.io/<owner>/aiforge-migrations:v1.2.3
RUNTIME_IMAGE=ghcr.io/<owner>/aiforge-training-runtime:v1.2.3
WEB_IMAGE=ghcr.io/<owner>/aiforge-web:v1.2.3
```

Compose reads both: `--env-file .env.vps --env-file .env.vps.images` (later wins).
No `sed` on a secrets file, ever — that is how a deploy script eventually
corrupts a JWT secret. The app container's `env_file: [.env.vps]` is unchanged;
image tags are substitution-only vars and don't belong in the app's env anyway.

`.env.vps.example` gains a clearly-marked block:

```
# ── Object storage ───────────────────────────────────────────────────────
# TODAY: MinIO on this box. Public host must match what the TLS proxy serves,
# because presigned URLs are signed against it.
AIFORGE_STORAGE_ENDPOINT=https://s3.your-domain.example
AIFORGE_STORAGE_REGION=us-east-1
MINIO_ROOT_USER=aiforge
MINIO_ROOT_PASSWORD=CHANGE_ME_openssl_rand_hex_32
AIFORGE_STORAGE_ACCESS_KEY=${MINIO_ROOT_USER}      # same creds; MinIO root == S3 keys
AIFORGE_STORAGE_SECRET_KEY=${MINIO_ROOT_PASSWORD}
#
# NEXT MONTH (dedicated S3 / R2): flip these 4, `docker compose up -d aiforge`,
# and stop the minio service. Object keys are bucket-relative → unchanged.
# AIFORGE_STORAGE_ENDPOINT=https://ACCOUNT.r2.cloudflarestorage.com
# AIFORGE_STORAGE_REGION=auto
# AIFORGE_STORAGE_ACCESS_KEY=...
# AIFORGE_STORAGE_SECRET_KEY=...
```

### 4. `.github/workflows/deploy-vps.yml`

```
on:
  push: { tags: ['v*'] }
  workflow_dispatch: { inputs: { tag: {required: true} } }   # ← rollback path
```

Jobs:

1. **build-push** (matrix ×4, same contexts/dockerfiles as `cd.yml`)
   - `docker/build-push-action@v6`, `platforms: linux/amd64`, `cache-from/to: type=gha,scope=<component>`
   - Trivy `HIGH,CRITICAL`, `ignore-unfixed: true`, `exit-code: 1` — **before** push, same bar as `cd.yml`
   - login GHCR with `GITHUB_TOKEN` (`permissions: packages: write`), push `ghcr.io/${{ github.repository_owner }}/aiforge-<component>:<tag>` **and** `:latest`-less (no floating tag — a floating tag defeats "rollback = redeploy old tag")
2. **deploy** — `needs: build-push`, `environment: production` (no reviewer required, but it scopes the secrets and gives a deploy audit trail)
   - `appleboy/ssh-action` → runs `deploy/vps/deploy.sh <tag>` on the box
3. **smoke** — reuse `deploy/smoke-tests/smoke.sh` against `${{ secrets.VPS_BASE_URL }}` (it already exists from P-080; do not write a second one)

Secrets needed (all new): `VPS_HOST`, `VPS_USER`, `VPS_SSH_KEY`, `VPS_BASE_URL`.
GHCR pull on the box uses a **read-only PAT** (`GHCR_PULL_TOKEN`, `read:packages`)
set up once at bootstrap — not a repo secret, it lives in the box's docker config.

### 5. `deploy/vps/deploy.sh` (runs on the box)

```
set -euo pipefail
TAG="$1"
cd /opt/aiforge
git fetch --tags --prune
git checkout --detach "$TAG"          # compose file + observability/ come from the tag
write .env.vps.images (4 ghcr refs at $TAG)
cp .env.vps.images .env.vps.images.prev  ← BEFORE overwrite, only if deploy succeeds
docker compose --env-file .env.vps --env-file .env.vps.images -f docker-compose.vps.yml pull
docker compose ... up -d --remove-orphans
  → migrate runs first (service_completed_successfully), app waits on it
wait for aiforge healthcheck (poll /healthz, 120s budget)
docker image prune -f
```

Failure semantics:
- **migrate fails** → compose refuses to start the app (existing `depends_on: service_completed_successfully`). Old containers are already gone though — this is a real outage window, not a no-op. Documented, accepted at this size; the mitigation is that migrations are additive by convention (§6.1).
- **health poll fails** → script exits non-zero, workflow goes red, `.env.vps.images.prev` still holds the last good tag → rollback = `workflow_dispatch` with that tag.
- Do **not** auto-rollback in the script. A half-applied migration + an automatic revert to the old binary is worse than a red build and a human. Explicit.

### 6. `docs/DEPLOY_VPS.md` rewrite

- "Prerequisites" §2 flips: managed S3 → **on-box MinIO**, with the durability warning and the R2 date
- new "Deploy" section: tag → Actions → box. The manual `make image-build-all` path stays as the break-glass
- new **"Migrating to dedicated S3 (next month)"** runbook:
  1. create bucket + keys at the provider
  2. `mc alias set r2 ...` ; `mc mirror --preserve local/aiforge r2/aiforge` (run it live — MinIO keeps serving)
  3. re-run `mc mirror` to catch the delta, then stop writes (brief maintenance) and mirror once more
  4. flip the 4 env vars in `.env.vps`
  5. `docker compose ... up -d aiforge training-runtime` (endpoint is read at boot)
  6. verify: upload a dataset, run a batch prediction, **click the presigned result link** — that's the check that proves both the write and the presign host
  7. `docker compose ... stop minio` — keep the volume for a week before `docker volume rm`
- Gotcha added: presign host must equal `AIFORGE_STORAGE_ENDPOINT`; `Host` header must survive the proxy

---

## Tasks

- [x] `docker-compose.vps.yml`: + `minio`, + `minio-init`, + `minio_data` volume, + `depends_on: minio` on `aiforge`/`training-runtime`
- [x] `.env.vps.example`: storage block rewrite (MinIO now / R2 commented), `MINIO_ROOT_*`, `MINIO_API_PORT`
- [x] `deploy/vps/deploy.sh` + `chmod +x`
- [x] `deploy/vps/bootstrap.md`: deploy user, `authorized_keys`, GHCR PAT login, `git clone /opt/aiforge`, `.env.vps` creation, TLS proxy vhosts (`<domain>` → web:80, `s3.<domain>` → minio:9000 with Host preserved + `client_max_body_size 0`)
- [x] `.github/workflows/deploy-vps.yml`
- [x] `.github/workflows/cd.yml`: trigger → `workflow_dispatch` only + a comment saying why
- [x] Prometheus: host-disk-free alert rule (< 15%)
- [x] `docs/DEPLOY_VPS.md`: RAM table, MinIO durability warning, deploy flow, R2 migration runbook
- [x] `CLAUDE.md` §8/§5: note the VPS deploy path exists and where it lives
- [x] Verify: `docker compose -f docker-compose.vps.yml config` parses with a filled `.env.vps`
- [x] Verify: `actionlint` clean on both workflows
- [ ] Verify (live, the one that matters): tag `v0.0.1-rc1` → Actions green → box serves `/healthz` → upload a dataset → run a batch prediction → **presigned result link downloads in a browser**

## Acceptance criteria

1. Pushing tag `vX.Y.Z` deploys that exact SHA to the VPS with no manual step.
2. `workflow_dispatch` with an older tag rolls back without a rebuild.
3. A Trivy HIGH/CRITICAL blocks the deploy (push never happens).
4. `.env.vps` on the box is never read or written by CI.
5. Dataset upload and a presigned batch-prediction download both work against on-box MinIO through `s3.<domain>`.
6. Swapping to R2 is: edit 4 env vars + `up -d` + `mc mirror`. No image rebuild, no code change, no migration.

## Risks

| Risk | Mitigation |
|---|---|
| MinIO on one disk = the only real data-loss surface on the box | documented loudly; weekly off-box `mc mirror` recommended; it's a ≤1-month bridge |
| Presign host mismatch → silent 403 on downloads only | acceptance criterion #5 forces a browser click before "done" |
| 60 GB fills with datasets + artifacts + images | disk alert + `image prune` each deploy + `AIFORGE_PREDICTION_HISTORY_RETENTION` lever |
| migrate fails → app doesn't come back up | additive-migration convention (§6.1); red build + human, never auto-rollback |
| SSH key in a repo secret = box access from CI | dedicated non-root `deploy` user, key restricted to it, `environment: production` scopes the secret |

---

## Status Log

**2026-07-16 — built.** All of the above except the live-box run (no box
provisioned yet). What was actually built, and what changed from the plan:

### Delivered
- `docker-compose.vps.yml`: + `minio` (console off, bound to `127.0.0.1` — the TLS proxy is the only way in), + `minio-init` (bucket create, idempotent), + `minio_data` volume, + `node-exporter`; `aiforge`/`training-runtime` gained `depends_on: minio-init: service_completed_successfully`. Header rewritten for the two-`--env-file` invocation.
- `.env.vps.example`: image tags REMOVED (the deploy script owns them now); storage block rewritten to on-box MinIO with the R2 block commented directly beneath it; `MINIO_ROOT_*`, `MINIO_API_PORT` added.
- `deploy/vps/deploy.sh` (shellcheck-clean) + `deploy/vps/bootstrap.md`.
- `deploy/vps/make-env.sh` (added after the fact, on request): generates `.env.vps` **on the box** — prompts for the DSN + domain, generates the 5 secrets with `openssl`, writes mode 600 under `umask 077`, derives `s3.<domain>`/`https://<domain>`, and keeps the MinIO password/secret-key pair in sync by construction. Refuses to overwrite an existing file, refuses to run outside the repo root, rejects a DSN that isn't `postgres://` and a domain with a scheme or path; warns on a DSN without `sslmode=require`. Exists so the secrets are born on the box and never transit a chat log, paste buffer or another machine's history. Verified end-to-end in a simulated box dir: 5 distinct 64-hex secrets, MinIO pair matched, no `CHANGE_ME` left, `compose config` accepts the output, all four guards fire.
- `.github/workflows/deploy-vps.yml`: `v*` tag → resolve → build×4 (`linux/amd64`) → Trivy → GHCR → SSH → smoke.
- `.github/workflows/cd.yml`: trigger → `workflow_dispatch` only.
- `observability/alert-rules.yml`: new `host-resources` group; `prometheus.vps.yml`: `node` scrape job.
- `internal/pkg/storage/storage_test.go` — **new, and the most load-bearing thing here** (see below).
- `docs/DEPLOY_VPS.md` rewritten; `CLAUDE.md` §5/§8 updated.

### Deviations from the plan
1. **`node-exporter` added** (not in the original plan, which hand-waved "node metrics via the existing scrape config"). There was no node-exporter anywhere in the repo, so the disk alert had no metric to read. ~20MB; the plan's RAM table was already updated for MinIO and now also carries this.
2. **`cd.yml` needed rewiring, not just a trigger swap.** Flipping it to `workflow_dispatch` left 20 references to `github.event.workflow_run.head_sha`/`head_branch`, which are empty under a manual trigger — the `if:` on `build-push` would have evaluated false and the whole workflow would have **silently no-opped** when dispatched. Added a `resolve` job that turns the dispatch `sha` input into `sha`/`branch` outputs and rewired every reference + every `needs:`. A workflow that lies about running is worse than one that's red.
3. **`.gitignore` bug fixed (pre-existing, unrelated to this plan but blocking it).** `.env.*` matched `.env.vps.example`, so the example file — whose own header says "Keep only this .example in git" — was ignored and untracked (`git check-ignore` confirmed). Added `!.env.vps.example`. Without this, none of this plan's env work would have reached the repo.
4. **`internal/pkg/storage` tests added** rather than leaving the presign-host rule as prose. `TestPresignSignatureIsBoundToHost` presigns the same key against `https://s3.example.com` and `http://minio:9000` and asserts the signatures differ — that IS the reason the public host is mandatory, so it's now a test rather than a comment someone can "simplify" away. Presigning is offline computation, so it needs no network or live MinIO (§6.5 posture).
5. **No `:latest` tag pushed**, and it's called out in three places (workflow header, docs, CLAUDE.md). A floating tag would quietly destroy the "rollback = redeploy old tag, no rebuild" property that the tag trigger exists for.
6. **The design sketch in §3 above is wrong and was not implemented as written.** It has `AIFORGE_STORAGE_ACCESS_KEY=${MINIO_ROOT_USER}` inside `.env.vps.example` — **docker compose does not expand `${VARS}` referencing other vars inside an env file**, so that would have been passed through literally and broken auth. Shipped instead: the two pairs written out as literals, with a comment saying why they're duplicated and that they must move together. (Left in §3 as the record of what was planned; this log is the correction.)

### Verified
- `promtool check rules` → 13 rules OK.
- `actionlint` → clean on all 4 workflows.
- `shellcheck` → clean on `deploy/vps/deploy.sh`.
- `docker compose -f docker-compose.vps.yml config` → parses with a filled env; all 4 GHCR image refs substitute correctly; `migrate` gets the DSN.
- **`minio` + `minio-init` run live**: bucket created, exit 0; re-run with the bucket present → exit 0 (idempotent, which the `service_completed_successfully` dependency requires).
- `go test ./internal/pkg/storage/` → 4/4 pass.

### Gotcha found while testing (worth knowing, not a product bug)
The first live MinIO test failed with `The request signature we calculated does
not match` and looked like a `$$`-escaping bug in `minio-init`. It wasn't:
**`docker-compose.yml` and `docker-compose.vps.yml` both hardcode `networks:
aiforge: name: aiforge`** and several `container_name`s, so the test stack's
`minio-init` resolved `minio` to the *dev stack's* MinIO and used the wrong
password against it. `$$` → `$` expansion was correct all along. Harmless on the
VPS (one stack per host), but the two stacks cannot run side by side locally
without overriding the network and container names. Documented in
docs/DEPLOY_VPS.md gotcha #7 and CLAUDE.md §8.

Also noted, deliberately left alone: `storage.New` sets `UsePathStyle = true`
unconditionally, not just when `Endpoint != ""` (the comment says "for
S3-compatible providers like MinIO"). It's correct for MinIO now and for R2
next month, so it isn't in this plan's way.

### Still open
- The live run (acceptance criteria 1, 2, 5 and the last task). Needs a box: work `deploy/vps/bootstrap.md` top to bottom, then tag. Criterion 5 (**click the presigned batch-result link in a browser**) is the one that can't be faked from CI — everything else stays green while it's broken.
- Rotating `MINIO_ROOT_PASSWORD` currently means editing `.env.vps` by hand and restarting; the P-148 secret store isn't wired to infra credentials. Out of scope.

---

## Status Log — amendment: secrets moved to GitHub (`ENV_VPS`)

**2026-07-16, same day.** The original design had `.env.vps` hand-written on the
box, with CI never touching it. **Reversed on request.** The user asked why not
just use GitHub secrets, and the honest answer was that my stated reason didn't
hold up:

> I had argued the blast radius was much smaller with secrets on the box — an
> SSH key leak means "revoke one line in `authorized_keys`", versus a GitHub
> leak dropping every secret at once. **That was wrong.** The `deploy` user is
> in the `docker` group, which is root-equivalent, so anyone holding
> `VPS_SSH_KEY` can SSH in and `cat /opt/aiforge/.env.vps`. SSH key → box →
> secrets. The two designs have nearly the same exposure, and I was selling a
> distinction that doesn't exist.

What actually decided it: the on-box design had **no disaster recovery story**.
It required a human to remember to back `.env.vps` up to a password manager —
i.e. it patched a design gap with human discipline, which always eventually
fails. Lose the box and every session, every sealed connector credential and
every sealed model-adapter key is gone. With `ENV_VPS`, the box holds no
authoritative state: it dies → rebuild → deploy → done.

### What changed
- **`.github/workflows/deploy-vps.yml`**: new `ENV_VPS` secret, installed to `/opt/aiforge/.env.vps` **before** the deploy step. **`appleboy/ssh-action` dropped in favour of raw `ssh`** — `ENV_VPS` carries every application secret and the one real argument against GitHub-held secrets was third-party supply chain, so the secret is deliberately not handed to a marketplace action. It's piped over **stdin**: never an argv (readable via `ps` on the box), never a remote env var, never a runner file. Written to `.tmp` + `mv` (atomic) so a dropped connection can't leave a half-written env for `up -d` to read. Remaining marketplace actions are all on the build path, which sees no application secrets.
- **Host key verification**: new optional `VPS_SSH_KNOWN_HOSTS`. Without it, `ssh-keyscan` runs every deploy and trusts whatever it gets (TOFU, never detects a MITM) — the workflow now emits a `::warning::` in that case rather than being silently insecure. `StrictHostKeyChecking=yes` + `BatchMode=yes` on both connections.
- **Tag validation added to `resolve`** — and this was a real hole, not hygiene. `TAG` reaches a remote shell, and on `workflow_dispatch` it's free-form human input. Now whitelisted to `^v[A-Za-z0-9._-]{1,64}$` (refuse, don't escape). Verified: `v1.2.3`/`v0.1.0-rc1`/`v1.2.3_build5` accepted; `'; rm -rf /opt/aiforge; '`, `v1.2.3'; cat /opt/aiforge/.env.vps; '`, `v1.2.3$(whoami)`, `v1.2.3 && curl evil.com`, and a 70-char tag all rejected. Secrets are referenced via `env:` rather than inline `${{ }}` in `run:` blocks for the same reason.
- **`deploy/vps/make-env.sh` repurposed**: no longer writes a file on the box. Prompts → stderr, env content → stdout, so `./deploy/vps/make-env.sh | gh secret set ENV_VPS --env vps` works as one line. This keeps it a one-time authoring aid rather than a second source of truth — the thing that would otherwise cause "why is prod using the old JWT secret?".
- **`deploy.sh`**: the missing-`.env.vps` guard stays (a stub would boot the app on placeholder secrets) but its message now says to fix `ENV_VPS`, explicitly warning that hand-writing the file is a silent revert.
- Docs realigned: `docs/DEPLOY_VPS.md` (env table + a "Why GitHub holds the secrets" section carrying the honest trade-off, not a sales pitch), `deploy/vps/bootstrap.md` §7 rewritten + §8 secret table now includes `ENV_VPS`/`VPS_SSH_KNOWN_HOSTS` and moves everything to the `vps` **environment** rather than repo-wide, `.env.vps.example` demoted to reference-only, `docker-compose.vps.yml` header, `CLAUDE.md`.

### The trade-off, recorded honestly
Anyone who can push a workflow to this repo can exfiltrate `ENV_VPS`. That was
already true of `VPS_SSH_KEY` (→ box → same secrets), so this widens exposure
less than it appears — but it does widen it. Mitigations: restrict repo write
access; keep a required reviewer on the `vps` environment if that set is large;
secrets live on the environment, not repo-wide, so build jobs never see them.

### Verified (re-run after the change)
- `actionlint` clean on all 4 workflows; `shellcheck` clean on both scripts.
- Tag whitelist tested against 7 injection payloads + 3 valid tags (above).
- `make-env.sh` stdout is pure env: 0 prompt/warning lines leak into it, 27 var lines, 5 distinct 64-hex secrets, MinIO password/secret-key pair matched, and `docker compose config` accepts the output verbatim — i.e. what lands in `ENV_VPS` is what compose can read.
- No `.env.vps` leaked into the repo working tree; dev stack untouched.

### Still open (unchanged)
The live run. `VPS_SSH_KNOWN_HOSTS` should be set during bootstrap rather than
left to TOFU.
