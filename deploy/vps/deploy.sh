#!/usr/bin/env bash
# AIForge VPS deploy (P-090). Runs ON THE BOX, invoked over SSH by
# .github/workflows/deploy-vps.yml, or by hand:
#
#   deploy/vps/deploy.sh v1.2.3
#
# Deploys exactly one git tag: checks the repo out at that tag (compose file and
# observability/ configs are bind-mounted from the tree, so the tree must match
# the images), pins the 4 GHCR image refs to it, and rolls the stack over.
#
# ROLLBACK = re-run with an older tag. Nothing is rebuilt; the images for every
# previously deployed tag are still in GHCR. That is the whole reason deploys
# are tag-triggered and no floating `:latest` tag exists.
#
# Env:
#   AIFORGE_DIR   — repo checkout on the box (default /opt/aiforge)
#   GHCR_OWNER    — GitHub owner/org that owns the packages, lowercase.
#                   The deploy workflow passes this inline. Running by hand?
#                   Pass it inline too — do NOT rely on an export in ~/.bashrc:
#                   `ssh host 'cmd'` is non-interactive and Ubuntu's ~/.bashrc
#                   returns early for those, so the export is silently ignored
#                   and the pull fails against the wrong owner.
#                     GHCR_OWNER=myorg ./deploy/vps/deploy.sh v1.2.3
set -euo pipefail

TAG="${1:-}"
if [ -z "$TAG" ]; then
  echo "usage: $0 <git-tag>   (e.g. $0 v1.2.3)" >&2
  exit 2
fi

AIFORGE_DIR="${AIFORGE_DIR:-/opt/aiforge}"
GHCR_OWNER="${GHCR_OWNER:-aiforge}"
REGISTRY="ghcr.io/${GHCR_OWNER}"
HEALTH_TIMEOUT_SECS="${HEALTH_TIMEOUT_SECS:-120}"

COMPOSE_FILE="docker-compose.vps.yml"
ENV_SECRETS=".env.vps"
ENV_IMAGES=".env.vps.images"
ENV_IMAGES_PREV=".env.vps.images.prev"

log() { echo "[deploy] $*"; }
die() { echo "[deploy] FATAL: $*" >&2; exit 1; }

cd "$AIFORGE_DIR" || die "$AIFORGE_DIR not found — run the bootstrap first (deploy/vps/bootstrap.md)"

# .env.vps holds every application secret and is installed by the deploy
# workflow from the ENV_VPS GitHub secret, immediately before this script runs.
# This script only ever READS it; creating a stub here would start the app with
# placeholder secrets, so fail instead.
#
# Missing means either the ENV_VPS secret isn't set, or you are running this by
# hand without CI having installed it. Do NOT hand-write it as a workaround: the
# next deploy overwrites the file from ENV_VPS, so a local edit is a silent
# revert waiting to happen. Fix ENV_VPS instead.
[ -f "$ENV_SECRETS" ] || die "$ENV_SECRETS missing — set the ENV_VPS secret (deploy/vps/make-env.sh) and deploy via CI. See deploy/vps/bootstrap.md."

compose() {
  docker compose --env-file "$ENV_SECRETS" --env-file "$ENV_IMAGES" -f "$COMPOSE_FILE" "$@"
}

# ── 1. Check the tree out at the tag ──────────────────────────────────────
# The compose file bind-mounts ./observability/*; the box needs the tree at the
# same commit as the images, not just the compose file.
log "fetching tags"
git fetch --tags --prune --force origin
git rev-parse -q --verify "refs/tags/${TAG}^{commit}" >/dev/null \
  || die "tag '$TAG' does not exist on origin"
log "checking out $TAG"
git checkout --detach --force "refs/tags/${TAG}"

# ── 2. Pin the image refs ─────────────────────────────────────────────────
# Written to a SEPARATE file from the secrets — no deploy script ever rewrites
# .env.vps. Compose reads both (later --env-file wins).
# Keep the previous file first: if this deploy fails, it names the last-good tag.
if [ -f "$ENV_IMAGES" ]; then
  cp "$ENV_IMAGES" "$ENV_IMAGES_PREV"
fi

cat > "$ENV_IMAGES" <<EOF
# Written by deploy/vps/deploy.sh — do not hand-edit, do not commit.
# Deployed tag: ${TAG}   at: $(date -u +%Y-%m-%dT%H:%M:%SZ)
AIFORGE_IMAGE=${REGISTRY}/aiforge-aiforge:${TAG}
MIGRATIONS_IMAGE=${REGISTRY}/aiforge-migrations:${TAG}
RUNTIME_IMAGE=${REGISTRY}/aiforge-training-runtime:${TAG}
WEB_IMAGE=${REGISTRY}/aiforge-web:${TAG}
EOF
log "pinned images to $TAG"

# ── 3. Pull, then roll over ───────────────────────────────────────────────
# Pull first so a registry/auth failure aborts BEFORE anything is torn down.
log "pulling images"
compose pull --quiet || die "image pull failed (GHCR login expired? tag not pushed?) — stack untouched"

log "starting stack (migrate runs first, app waits on it)"
compose up -d --remove-orphans

# ── 4. Wait for health ────────────────────────────────────────────────────
# `up -d` returns once containers are created, not once the app is serving.
log "waiting up to ${HEALTH_TIMEOUT_SECS}s for the app to report healthy"
deadline=$(( $(date +%s) + HEALTH_TIMEOUT_SECS ))
while :; do
  status=$(docker inspect -f '{{.State.Health.Status}}' aiforge-app 2>/dev/null || echo "missing")
  case "$status" in
    healthy)
      log "app healthy"
      break
      ;;
    unhealthy)
      compose logs --tail 50 aiforge migrate || true
      die "app reported unhealthy"
      ;;
  esac
  if [ "$(date +%s)" -ge "$deadline" ]; then
    compose logs --tail 50 aiforge migrate || true
    die "app did not become healthy within ${HEALTH_TIMEOUT_SECS}s (last state: $status)"
  fi
  sleep 3
done

# ── 5. Reclaim disk ───────────────────────────────────────────────────────
# 4 images per tag on a 60GB box that also holds MinIO's data. Untagged layers
# from superseded deploys go; images still referenced by a tag stay, so this
# does NOT cost us the rollback path.
log "pruning dangling images"
docker image prune -f >/dev/null || true

log "deployed $TAG"
log "  rollback: $0 <previous-tag>"
[ -f "$ENV_IMAGES_PREV" ] && log "  previous: $(grep -m1 'Deployed tag' "$ENV_IMAGES_PREV" || true)"
exit 0
