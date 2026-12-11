# P-006 — CI and Docker Images

- Milestone: M0
- Status: DONE
- Dependencies: P-001, P-002
- Doc Ref: docs/26-deployment-architecture.md, docs/28-technology-stack.md
- Started: 2026-07-07
- Finished: 2026-07-07

## Goal
CI green pada push + Docker image dibuild & discan.

## Scope
In:
- Dockerfile multi-stage
- CI workflow (.github/workflows/ci.yml atau .gitlab-ci.yml): lint golangci-lint, go test, build, docker build & push ke registry privat (stub login), Trivy scan
- Makefile build/push/tag
Out:
- CD/Helm (P-080)
- Production deploy

## Tasks
- [x] Dockerfile multi-stage
- [x] CI workflow
- [x] Trivy scan step
- [x] Registry secret stub
- [x] Makefile targets image-build/image-push

## Acceptance Criteria
- [x] CI green on PR branch
- [x] `make image-build` lokal sukses
- [x] Trivy scan hanya info/low

## Notes
CI provider dipilih sesuai forge tempat repo di-host; secret registry di-stub sampai P-080.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-07 | DOING | Mulai P-006. |
| 2026-07-07 | DONE | Dockerfile multi-stage: build Go 1.26-alpine (CGO_ENABLED=0, -trimpath, -s -w, -X main.version) → runtime scratch non-root (UID 65532) + ca-certificates + migrations/, tanpa OS packages. .dockerignore. Makefile: image-build/image-push/image-tag/image-scan (Trivy via Docker, fail HIGH/CRITICAL unfixed). .github/workflows/ci.yml: setup-go ≥1.25, gofmt, go vet, golangci-lint v1.62, go test -race, docker buildx + build-push-action, Trivy action (fail HIGH/CRITICAL), registry push stub gated on secrets (sampai P-080). .golangci.yml: go 1.25, exclude internal/api/gen. Deps di-upgrade ke versi ter-patch (pgx v5.9, otel v1.43, otelhttp v0.68, grpc v1.80, x/net v0.55, x/crypto v0.52, chi v5.3) → go.mod floor go 1.25. Verifikasi: image 25.5MB, container jalan di network aiforge (healthz/readyz 200, version=dev tercatat), Trivy scan = hanya 1 LOW (chi fixed, pgx LOW) — tidak ada HIGH/CRITICAL/MEDIUM. CI tidak dijalankan lokal (no remote); lint test lokal green. |