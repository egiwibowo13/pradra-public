#!/usr/bin/env bash
# Post-deploy smoke test (P-080). Run against a freshly-synced environment
# before promoting to the next one:
#
#   BASE_URL=https://dev.aiforge.example.com deploy/smoke-tests/smoke.sh
#
# Exit 0 = smoke pass (promotion pipeline may continue). Non-zero = fail
# (promotion pipeline stops, environment is not promoted further).
set -euo pipefail

BASE_URL="${BASE_URL:?BASE_URL is required, e.g. https://dev.aiforge.example.com}"
TOKEN="${TOKEN:-}"
RETRIES="${SMOKE_RETRIES:-10}"
RETRY_DELAY_SECS="${SMOKE_RETRY_DELAY_SECS:-6}"

pass=0
fail=0

log() { echo "[smoke] $*"; }

# Retries a curl check a few times — a rollout may still be settling
# (readiness probe passing but behind the ingress LB not yet propagated).
check() {
  local name="$1" url="$2" expect_code="$3"
  shift 3
  local attempt=1
  while [ "$attempt" -le "$RETRIES" ]; do
    code=$(curl -s -o /dev/null -w '%{http_code}' --max-time 5 "$@" "$url" || echo "000")
    if [ "$code" = "$expect_code" ]; then
      log "PASS $name ($url -> $code)"
      pass=$((pass + 1))
      return 0
    fi
    attempt=$((attempt + 1))
    sleep "$RETRY_DELAY_SECS"
  done
  log "FAIL $name ($url -> $code, expected $expect_code, after $RETRIES attempts)"
  fail=$((fail + 1))
  return 1
}

check "control plane healthz" "$BASE_URL/healthz" 200
check "control plane readyz" "$BASE_URL/readyz" 200
check "web UI root" "$BASE_URL/" 200

if [ -n "$TOKEN" ]; then
  check "authenticated /me" "$BASE_URL/api/v1/me" 200 -H "Authorization: Bearer $TOKEN"
else
  log "SKIP authenticated /me (no TOKEN provided)"
fi

log "summary: $pass passed, $fail failed"
if [ "$fail" -gt 0 ]; then
  exit 1
fi
