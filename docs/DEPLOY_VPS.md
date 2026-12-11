# Deploying AIForge to a small VPS

Target box: **2 vCPU · 4 GB RAM · 60 GB disk**, with **Postgres as an
external/managed service** and **object storage (MinIO) on the box for now** —
it moves to a dedicated S3/R2 bucket next month (see
[Migrating to dedicated S3](#migrating-to-dedicated-s3)).

What runs on the box (`docker-compose.vps.yml`): the Go control plane, the
Python training/inference runtime, MinIO (object storage), NATS (durable job
queue), Redis (cache), the web SPA + reverse proxy, and a trimmed
**Prometheus + Alertmanager + node-exporter** for alerting.
**Not** on the box: Postgres, Tempo, Loki, Grafana.

- **One-time box setup:** [`deploy/vps/bootstrap.md`](../deploy/vps/bootstrap.md)
- **Deploying:** tag a release. See [Deploying](#deploying).

## RAM budget (rough)

| Component | Idle |
|---|---|
| OS + docker daemon | ~500 MB |
| aiforge (Go app) | ~300 MB |
| training-runtime (idle) | ~400 MB |
| minio | ~250 MB |
| redis | ~60 MB |
| nats | ~60 MB |
| web (nginx) | ~15 MB |
| prometheus + alertmanager | ~330 MB |
| node-exporter | ~20 MB |
| **Total always-on** | **~1.95 GB**, ~1.6 GB headroom |

A training job spikes 1–2 GB; the runtime is capped (`mem_limit: 1500m`) so a
runaway job is OOM-killed in isolation instead of taking the box down. Add swap
(see bootstrap) as a cushion, and **keep torch/tensorflow out of the runtime
image** (LightGBM is the default algorithm).

## Disk is the pressure point, not RAM

On-box MinIO means datasets, model artifacts and batch-prediction results all
land on the same 60 GB disk. Levers, in the order you should reach for them:

- `docker image prune -f` — the deploy script already does this every deploy (4
  images per tag adds up fast)
- lower `AIFORGE_PREDICTION_HISTORY_RETENTION` (30d default) — this shrinks the
  **managed Postgres**, not the box
- deprecate + purge old dataset versions
- `df -h`, `docker system df`

`HostDiskFillingUp` (<15% free) and `HostDiskAlmostFull` (<5%) fire via
node-exporter → Alertmanager → Telegram. Both are new with the on-box-MinIO
move; before it, a full disk was an annoyance, now it is a data-path outage.

## ⚠️ On-box MinIO is not durable

Until the S3 move, **`minio_data` is the only volume on this box whose loss is
real data loss.** Redis is a cache, NATS holds recoverable in-flight jobs, and
Postgres is managed with its own PITR. MinIO here is a single disk with no
replication — a disk failure loses every dataset and model artifact.

This is an accepted, time-boxed trade for the next month. Mitigate it now:

```bash
# Weekly off-box mirror. Cheap insurance; also a dry run of the real migration.
mc alias set local  http://127.0.0.1:9000 "$MINIO_ROOT_USER" "$MINIO_ROOT_PASSWORD"
mc alias set backup https://ACCOUNT.r2.cloudflarestorage.com "$R2_KEY" "$R2_SECRET"
mc mirror --overwrite --remove local/aiforge backup/aiforge-backup
```

## Prerequisites

1. **Managed Postgres**, same region as the VPS, with the `vector` extension
   (P-143 RAG needs `CREATE EXTENSION vector`). Neon / Supabase / RDS all
   support it — confirm before you pay. Use the provider's **pooler** endpoint
   if offered, and `sslmode=require`.
2. Docker + Docker Compose v2 on the VPS.
3. A TLS terminator in front of the box (Caddy recommended) serving **two**
   hostnames — see [Object storage and presigned URLs](#object-storage-and-presigned-urls).

Full walkthrough: [`deploy/vps/bootstrap.md`](../deploy/vps/bootstrap.md).

## Object storage and presigned URLs

**The single most important configuration detail on this box.**

```
AIFORGE_STORAGE_ENDPOINT=https://s3.your-domain.example   # ✅ public host
AIFORGE_STORAGE_ENDPOINT=http://minio:9000                # ❌ silently broken
```

The app doesn't only read and write objects server-side — it also hands the
**browser** presigned URLs (batch-prediction result downloads, P-081). A SigV4
presignature is computed over the host it was signed for, so:

- point the endpoint at the internal `minio:9000` and **server-side uploads keep
  working while every browser download breaks** — the failure surfaces on a
  user's first result download, not at deploy time
- the TLS proxy **must pass the original `Host` header through**, or the
  signature the app computed won't match the one MinIO verifies → `403`.
  Caddy's `reverse_proxy` does this by default; **nginx does not** — it needs
  `proxy_set_header Host $host;` explicitly.

This is pinned by `TestPresignGetUsesConfiguredEndpointHost` and
`TestPresignSignatureIsBoundToHost` in `internal/pkg/storage`.

Addressing is **path-style** (`s3.<domain>/aiforge/<key>`), not virtual-host
style — no wildcard DNS or wildcard cert needed.

## Deploying

Deploys are **triggered by a git tag** and run through
`.github/workflows/deploy-vps.yml`:

```bash
git tag v1.2.3 && git push origin v1.2.3
```

```
tag ──► build 4 images (linux/amd64) ──► Trivy HIGH/CRITICAL ──► push GHCR
    ──► ssh box ──► deploy/vps/deploy.sh v1.2.3 ──► smoke
```

On the box, `deploy/vps/deploy.sh`:

1. checks the repo out at the tag (the compose file bind-mounts
   `observability/*`, so the tree must match the images)
2. writes the 4 GHCR image refs to `.env.vps.images`
3. `compose pull` (fails **before** anything is torn down if the registry is
   unreachable), then `up -d`
4. `migrate` runs first and the app waits on it (`service_completed_successfully`)
5. polls the app's healthcheck for up to 120s
6. prunes dangling images

### Two env files, on purpose

```bash
docker compose --env-file .env.vps --env-file .env.vps.images \
  -f docker-compose.vps.yml up -d
```

| File | Written by | Holds |
|---|---|---|
| `.env.vps` | **the deploy workflow**, from the `ENV_VPS` GitHub secret, every deploy | every application secret |
| `.env.vps.images` | the deploy script, every deploy | the 4 image refs |

The split exists because they change on completely different clocks: image refs
move every deploy, secrets essentially never.

**`ENV_VPS` is the single source of truth for `.env.vps`.** Don't hand-edit the
file on the box — the next deploy overwrites it and your fix vanishes, which is
a genuinely nasty thing to debug. To change a secret: edit `ENV_VPS`, re-run the
deploy.

Generate the content with `deploy/vps/make-env.sh` (prints to stdout, writes
nothing):

```bash
./deploy/vps/make-env.sh | gh secret set ENV_VPS --env vps
```

### Why GitHub holds the secrets

The box holds no authoritative state: it dies, you rebuild it, deploy, done. The
alternative — secrets written by hand on the box — needs a human to remember to
back them up, and that always eventually fails.

The security cost is smaller than it looks: anyone who can push a workflow can
exfiltrate `ENV_VPS`, but that was **already** true of `VPS_SSH_KEY`, because the
`deploy` user is in the `docker` group (root-equivalent) and can read
`/opt/aiforge/.env.vps` anyway. SSH key → box → secrets. It does still widen
exposure, so: restrict repo write access, and keep a required reviewer on the
`vps` environment if that set is large.

The workflow keeps `ENV_VPS` out of third-party actions and pipes it over stdin
— never an argv (readable via `ps` on the box), never a remote env var, never a
file on the runner.

### Rollback

Actions → **Deploy VPS** → Run workflow → enter the previous tag.

Nothing is rebuilt: every deployed tag is still in GHCR and no floating
`:latest` tag exists. **Don't add one** — that property is the rollback path.

Deploys do **not** auto-roll-back on failure. A failed deploy may have already
applied migrations, and reverting the binary under a migrated schema is worse
than a red build and a human deciding. Migrations are additive by convention
(CLAUDE.md §6.1), which is what makes rolling back to the previous image safe in
practice.

### Break-glass (no CI)

```bash
make image-build-all IMAGE_TAG=v1
make image-push-all  IMAGE_TAG=v1 DOCKER_REGISTRY=ghcr.io/<owner>
# on the box, with the 4 *_IMAGE vars set in .env.vps:
docker compose --env-file .env.vps -f docker-compose.vps.yml up -d
```

Don't build on the 2-core box.

## Migrating to dedicated S3

The move is **4 env vars + a mirror**. No rebuild, no code change, no migration
— object keys are bucket-relative, so they carry over untouched. That is the
entire payoff of routing storage through `AIFORGE_STORAGE_*` from day one.

1. Create the bucket + access keys at the provider (R2 has no egress fee).
2. Mirror while MinIO keeps serving — no downtime yet:
   ```bash
   mc alias set local http://127.0.0.1:9000 "$MINIO_ROOT_USER" "$MINIO_ROOT_PASSWORD"
   mc alias set r2 https://ACCOUNT.r2.cloudflarestorage.com "$KEY" "$SECRET"
   mc mb r2/aiforge
   mc mirror --overwrite local/aiforge r2/aiforge      # the long one
   ```
3. Brief maintenance window: stop writes, then re-run `mc mirror` to catch the
   delta.
   ```bash
   docker compose --env-file .env.vps --env-file .env.vps.images \
     -f docker-compose.vps.yml stop aiforge training-runtime
   mc mirror --overwrite local/aiforge r2/aiforge      # the short one
   ```
4. Edit `.env.vps`: swap the 4 storage vars to the R2 block already commented in
   `.env.vps.example`. **`AIFORGE_STORAGE_ENDPOINT` becomes the provider's
   host** — the presign rule still applies, it's just their host now, and the
   `s3.<domain>` proxy vhost is no longer needed.
5. Bring the app back (the endpoint is read at boot):
   ```bash
   docker compose --env-file .env.vps --env-file .env.vps.images \
     -f docker-compose.vps.yml up -d aiforge training-runtime
   ```
6. **Verify before you celebrate:** upload a dataset (server-side write), run a
   batch prediction, and **click the result download link in a browser**
   (presign host). A green `/healthz` proves none of this.
7. Stop MinIO, but keep the volume for a week:
   ```bash
   docker compose ... stop minio
   # after a week of clean operation:
   docker volume rm aiforge_minio_data
   ```
8. Remove the `minio`/`minio-init` services + volume from
   `docker-compose.vps.yml`, drop the `s3.` vhost from the proxy, and reclaim
   ~250 MB RAM.

## Operating it

- **See errors:** `docker compose -f docker-compose.vps.yml logs aiforge | grep ERROR`,
  or grep by the `request_id` a user reports.
- **Get alerted:** Prometheus fires the P-072 rules + the host-resource rules →
  Alertmanager → Telegram. Add an **external** uptime monitor (UptimeRobot /
  BetterStack) hitting `/healthz` — internal monitoring runs on the box, so it
  can't tell you the box is down.
- **Backups:** managed Postgres = enable PITR/automated backups. **MinIO on the
  box is the gap** — see the warning above.

## Gotchas

1. **Presign host** — covered above. It is the failure this box is most likely
   to hit, and the only one that looks fine until a user clicks a link.
2. **DB latency** — every query crosses the network. Postgres must be in the
   **same region** as the VPS (aim <2 ms), or the app feels slow.
3. **Connection limits** — use the managed pooler; don't open a large
   `max_connections` from the app.
4. **pgvector** — required; verify the managed provider has it before committing.
5. **Disk** — see above. On-box MinIO changed the risk profile.
6. **Single box** — no HA. That's the trade for the price; backups + an external
   uptime monitor cover the failure mode.
7. **`docker-compose.yml` and `docker-compose.vps.yml` both hardcode the network
   name `aiforge`** and several container names. Only one stack can run per host
   — fine on the VPS, but don't run the VPS stack next to the dev stack locally
   without overriding both.
