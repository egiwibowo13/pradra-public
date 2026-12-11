#!/usr/bin/env bash
# Generates the CONTENT of .env.vps and prints it to stdout (P-090). It does not
# write a file and does not touch the box.
#
# The output goes into ONE GitHub secret named ENV_VPS, under the `vps`
# environment. The deploy workflow is the only writer of /opt/aiforge/.env.vps;
# it installs this on every deploy.
#
#   # straight into the secret, never touching disk:
#   ./deploy/vps/make-env.sh | gh secret set ENV_VPS --env vps
#
#   # or, to read it first:
#   ./deploy/vps/make-env.sh > /tmp/env.vps
#   gh secret set ENV_VPS --env vps < /tmp/env.vps && shred -u /tmp/env.vps
#
# Prompts go to stderr, the env content to stdout, so the pipe above stays clean.
#
# DO NOT hand-edit /opt/aiforge/.env.vps on the box — the next deploy overwrites
# it. Change ENV_VPS, then re-run the deploy. One source of truth, on purpose.
#
# Re-running this generates NEW secrets. That is a rotation, not a repair: it
# invalidates every live session and makes existing sealed connector credentials
# and model-adapter keys undecryptable. Generate once; keep the value in ENV_VPS.
set -euo pipefail

say() { echo "$@" >&2; }

command -v openssl >/dev/null || { say "error: openssl not found"; exit 1; }

say "Generating .env.vps content. Two questions; the secrets are generated locally."
say

# ── Postgres ──────────────────────────────────────────────────────────────
say "1) Managed Postgres DSN."
say "   Must be: same region as the VPS, sslmode=require, and have the \`vector\`"
say "   extension (pgvector — RAG needs CREATE EXTENSION vector; confirm your"
say "   provider has it BEFORE paying). Use the provider's pooler host if offered."
say "   Format: postgres://USER:PASSWORD@host:5432/aiforge?sslmode=require"
printf 'DSN: ' >&2
read -r DB_DSN
[ -n "$DB_DSN" ] || { say "error: DSN is required"; exit 1; }
case "$DB_DSN" in
  postgres://*|postgresql://*) ;;
  *) say "error: DSN must start with postgres:// or postgresql://"; exit 1 ;;
esac
case "$DB_DSN" in
  *sslmode=require*|*sslmode=verify-full*) ;;
  *) say "warning: DSN has no sslmode=require — traffic to a managed DB crosses the public network." ;;
esac

# ── Domain ────────────────────────────────────────────────────────────────
say
say "2) Your domain, WITHOUT scheme (e.g. app.example.com)."
say "   Two DNS A records must point at the VPS:"
say "     <domain>       -> the SPA + API"
say "     s3.<domain>    -> object storage (presigned download links)"
say "   The s3. one is not optional: the browser fetches presigned URLs from it"
say "   and the SigV4 signature is bound to that hostname."
printf 'Domain: ' >&2
read -r DOMAIN
[ -n "$DOMAIN" ] || { say "error: domain is required"; exit 1; }
case "$DOMAIN" in
  http://*|https://*) say "error: omit the scheme — just app.example.com"; exit 1 ;;
  */*) say "error: omit the path — just app.example.com"; exit 1 ;;
esac

# ── Social login (Google, P-016) — OPTIONAL ────────────────────────────────
# Leave the client id blank to ship with social login OFF (password auth only).
# When provided, both id and secret are required; the redirect URL is derived
# from the domain and MUST be registered verbatim in the Google Console
# (Authorized redirect URIs): https://<domain>/auth/google/callback
say
say "3) Sign in with Google (P-016). OPTIONAL — press Enter to skip (social"
say "   login stays off; password auth is unaffected). To enable, register"
say "   https://${DOMAIN}/auth/google/callback in the Google Console first."
printf 'Google OAuth client id (blank to skip): ' >&2
read -r GOOGLE_CLIENT_ID
SOCIAL_ENABLED=false
GOOGLE_CLIENT_SECRET=""
if [ -n "$GOOGLE_CLIENT_ID" ]; then
  printf 'Google OAuth client secret: ' >&2
  read -r GOOGLE_CLIENT_SECRET
  [ -n "$GOOGLE_CLIENT_SECRET" ] || { say "error: client secret is required when a client id is given"; exit 1; }
  SOCIAL_ENABLED=true
fi

# ── Email / SMTP (P-017/P-019) — OPTIONAL ──────────────────────────────────
# Leave the host blank to ship with the log-only sender: verification and
# password-reset links are written to the server log and NEVER emailed. Provide
# a host to send real mail via an SMTP relay; the FROM address must be on a
# domain with SPF/DKIM/DMARC configured or the mail lands in spam.
say
say "4) Transactional email / SMTP (P-017/P-019). OPTIONAL — press Enter to skip"
say "   (links are logged, not emailed). Provide your SMTP relay to send real mail."
printf 'SMTP host (blank to skip): ' >&2
read -r SMTP_HOST
SMTP_PORT=587
SMTP_USERNAME=""
SMTP_PASSWORD=""
SMTP_ALLOW_INSECURE=false
SMTP_FROM="noreply@${DOMAIN}"
if [ -n "$SMTP_HOST" ]; then
  printf 'SMTP port [587]: ' >&2
  read -r SMTP_PORT_IN
  [ -n "$SMTP_PORT_IN" ] && SMTP_PORT="$SMTP_PORT_IN"
  printf 'SMTP username: ' >&2
  read -r SMTP_USERNAME
  printf 'SMTP password: ' >&2
  read -r SMTP_PASSWORD
  printf "SMTP from [noreply@${DOMAIN}]: " >&2
  read -r SMTP_FROM_IN
  [ -n "$SMTP_FROM_IN" ] && SMTP_FROM="$SMTP_FROM_IN"
  say "   Allow plaintext auth? Only for a no-TLS relay like RuangMail:2525."
  printf 'SMTP allow insecure (plaintext auth) [y/N]: ' >&2
  read -r SMTP_INSECURE_IN
  case "$SMTP_INSECURE_IN" in [yY]*) SMTP_ALLOW_INSECURE=true ;; esac
fi

# ── Secrets ───────────────────────────────────────────────────────────────
# Each generated independently. Reusing one value across two vars means one leak
# compromises several subsystems at once.
gen() { openssl rand -hex 32; }
# The three AES keys are decoded with base64.StdEncoding and must yield exactly
# 32 bytes (secret.NewBoxFromBase64; config.go documents each as base64). Hex is
# NOT interchangeable here: 64 hex chars are themselves valid base64, so they
# decode "successfully" to 48 bytes instead of erroring, and the app then
# crash-loops at boot with "key must be 32 bytes, got 48". -base64 32 yields the
# 44-char, 32-byte key the code wants.
genkey() { openssl rand -base64 32; }
JWT_SECRET="$(gen)"                     # raw HMAC secret — any bytes, hex fine
SECRET_KEY="$(genkey)"
CONNECTOR_SECRET_KEY="$(genkey)"
MODEL_ADAPTER_SECRET_KEY="$(genkey)"
MINIO_PASSWORD="$(gen)"                 # goes into URLs/S3 auth — keep it hex

cat <<EOF
# ─────────────────────────────────────────────────────────────────────────
# AIForge VPS env — generated by deploy/vps/make-env.sh
#
# THIS IS THE CONTENT OF THE GitHub SECRET \`ENV_VPS\` (environment: vps).
# .github/workflows/deploy-vps.yml installs it at /opt/aiforge/.env.vps on
# every deploy and is its ONLY writer.
#
# To change a value: edit the ENV_VPS secret, then re-run the deploy workflow.
# Hand-editing the file on the box is reverted by the next deploy.
# ─────────────────────────────────────────────────────────────────────────

# Loopback-only host port the TLS proxy forwards <domain> to. NOT 80: Caddy
# owns :80 (HTTP->HTTPS redirect + ACME challenge) and :443, so binding web
# there collides with it. Must match the Caddyfile (bootstrap.md §9).
WEB_PORT=8080

# ── Managed Postgres (EXTERNAL) ──────────────────────────────────────────
AIFORGE_DB_DSN=${DB_DSN}

# ── Object storage — TODAY: MinIO ON THE BOX ─────────────────────────────
# Moves to a dedicated S3/R2 bucket next month: swap the 4 vars, mc mirror, done.
# Runbook: docs/DEPLOY_VPS.md § Migrating to dedicated S3.
#
# ENDPOINT IS THE PUBLIC HOST, never http://minio:9000 — presigned URLs go to
# the browser and SigV4 binds the host. The TLS proxy must pass Host through.
AIFORGE_STORAGE_ENDPOINT=https://s3.${DOMAIN}
AIFORGE_STORAGE_BUCKET=aiforge
AIFORGE_STORAGE_REGION=us-east-1
AIFORGE_STORAGE_USE_SSL=true

# MinIO root creds ARE the S3 keys. Two matching pairs — compose does not expand
# \${VARS} inside an env file, so they are written twice on purpose. Change one
# without the other and auth breaks immediately.
MINIO_ROOT_USER=aiforge
MINIO_ROOT_PASSWORD=${MINIO_PASSWORD}
AIFORGE_STORAGE_ACCESS_KEY=aiforge
AIFORGE_STORAGE_SECRET_KEY=${MINIO_PASSWORD}
# Loopback-only host port the TLS proxy forwards s3.${DOMAIN} to.
MINIO_API_PORT=9000

# ── Internal service wiring (compose network — do not change) ────────────
AIFORGE_REDIS_ADDR=redis:6379
AIFORGE_NATS_URL=nats://nats:4222
AIFORGE_TRAINING_RUNTIME_URL=http://training-runtime:9002
AIFORGE_PROMETHEUS_URL=http://prometheus:9090
AIFORGE_ALERTMANAGER_URL=http://alertmanager:9093
# No Tempo on this box — empty disables OTLP trace export.
AIFORGE_OTEL_EXPORTER_OTLP_ENDPOINT=

# ── Secrets (generated independently) ────────────────────────────────────
AIFORGE_JWT_SECRET=${JWT_SECRET}
AIFORGE_SECRET_KEY=${SECRET_KEY}
AIFORGE_CONNECTOR_SECRET_KEY=${CONNECTOR_SECRET_KEY}
AIFORGE_MODEL_ADAPTER_SECRET_KEY=${MODEL_ADAPTER_SECRET_KEY}

# ── Public URL (password-reset links, CORS) ──────────────────────────────
AIFORGE_FRONTEND_URL=https://${DOMAIN}

# ── Email / SMTP (verification + password-reset delivery, P-017/P-019) ────
# Leave HOST blank to keep the log-only sender (links appear in the log, never
# delivered). Fill all five to send real mail. FROM must be on a domain with
# SPF/DKIM/DMARC set or the mail lands in spam.
AIFORGE_SMTP_HOST=${SMTP_HOST}
AIFORGE_SMTP_PORT=${SMTP_PORT}
AIFORGE_SMTP_USERNAME=${SMTP_USERNAME}
AIFORGE_SMTP_PASSWORD=${SMTP_PASSWORD}
AIFORGE_SMTP_ALLOW_INSECURE=${SMTP_ALLOW_INSECURE}
AIFORGE_SMTP_FROM=${SMTP_FROM}

# ── Social login — Sign in with Google (P-016) ───────────────────────────
# Enabled only when a client id was supplied. The redirect URL is an SPA route
# on the public domain and must match the Google Console entry byte-for-byte.
AIFORGE_SOCIAL_LOGIN_ENABLED=${SOCIAL_ENABLED}
AIFORGE_GOOGLE_OAUTH_CLIENT_ID=${GOOGLE_CLIENT_ID}
AIFORGE_GOOGLE_OAUTH_CLIENT_SECRET=${GOOGLE_CLIENT_SECRET}
AIFORGE_GOOGLE_OAUTH_REDIRECT_URL=https://${DOMAIN}/auth/google/callback

# ── Workers (single box — keep training serial; see mem_limit in compose) ─
AIFORGE_TRAINING_WORKER_ENABLED=true
AIFORGE_BATCH_PREDICTION_WORKER_ENABLED=true
AIFORGE_WORKFLOW_WORKER_ENABLED=true

# ── Retention / logging ──────────────────────────────────────────────────
AIFORGE_PREDICTION_HISTORY_RETENTION=30d
AIFORGE_LOG_LEVEL=info
EOF

say
say "Done. 5 distinct secrets generated; MinIO password/secret-key pair kept in sync."
say "Set it as the ENV_VPS secret (Settings -> Environments -> vps), then:"
say "  git tag v0.1.0 && git push origin v0.1.0"
