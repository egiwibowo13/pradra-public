#!/usr/bin/env bash
# AIForge seed script stub.
#
# Concrete seeding (sample organization, workspace, dataset) arrives once the
# core schema exists in P-003. This stub verifies the dependency stack is
# reachable from the host and prints connection details.
#
# Usage: make seed

set -euo pipefail

cd "$(dirname "$0")/.."

: "${POSTGRES_USER:=aiforge}"
: "${POSTGRES_DB:=aiforge}"
: "${POSTGRES_PORT:=5432}"
: "${REDIS_PORT:=6379}"
: "${MINIO_API_PORT:=9000}"
: "${MINIO_BUCKET:=aiforge}"
: "${NATS_MONITOR_PORT:=8222}"

echo "aiforge seed stub"
echo "-----------------"
echo "schema not present yet (arrives in P-003); verifying reachability:"

if command -v pg_isready >/dev/null 2>&1; then
  pg_isready -h localhost -p "$POSTGRES_PORT" -U "$POSTGRES_USER" -d "$POSTGRES_DB" \
    && echo "  postgres: reachable" || echo "  postgres: NOT reachable"
else
  echo "  postgres: pg_isready not installed on host (use: make psql)"
fi

if command -v redis-cli >/dev/null 2>&1; then
  redis-cli -h localhost -p "$REDIS_PORT" ping \
    && echo "  redis: reachable" || echo "  redis: NOT reachable"
else
  echo "  redis: redis-cli not installed on host (use: make redis-cli)"
fi

if curl -fsS "http://localhost:$NATS_MONITOR_PORT/healthz" >/dev/null 2>&1; then
  echo "  nats: reachable"
else
  echo "  nats: NOT reachable"
fi

if curl -fsS "http://localhost:$MINIO_API_PORT/minio/health/live" >/dev/null 2>&1; then
  echo "  minio: reachable (bucket: $MINIO_BUCKET)"
else
  echo "  minio: NOT reachable"
fi

echo
echo "Nothing to seed yet. Re-run after P-003 lands the core schema."
