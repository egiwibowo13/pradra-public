# P-002 — Docker Compose Dev Stack

- Milestone: M0
- Status: DONE
- Dependencies: P-001
- Doc Ref: docs/26-deployment-architecture.md, docs/28-technology-stack.md
- Started: 2026-07-07
- Finished: 2026-07-07

## Goal
Satu perintah `make up` menjalankan dependensi lokal.

## Scope
In:
- docker-compose.yml (Postgres, Redis, MinIO, NATS)
- Volumes
- Healthchecks
- .env.example
- Seed script stub
- Makefile targets (up/down/logs/psql/redis-cli/mc)
Out:
- App container (P-006)
- K8s manifests

## Tasks
- [x] Tulis docker-compose.yml
- [x] .env.example
- [x] Seed stub bash
- [x] Makefile targets
- [x] docs/LOCAL_DEV.md singkat

## Acceptance Criteria
- [x] `make up` → semua service healthy
- [x] psql & redis-cli connect
- [x] MinIO bucket `aiforge` terbentuk via mc

## Notes
Stack observability tambahan (Tempo/Grafana/Loki) ditangani di P-005 sebagai compose opsional.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-07 | DOING | Mulai P-002. |
| 2026-07-07 | DONE | docker-compose.yml (postgres 16.4, redis 7.2.5, minio RELEASE.2025-07-23, nats 2.10.20 + JetStream) + healthchecks + minio-init bucket creator. .env.example, scripts/postgres-init.sql (pg_trgm, uuid-ossp), scripts/seed.sh stub, Makefile targets (up/down/logs/ps/psql/redis-cli/mc/seed), docs/LOCAL_DEV.md. `make up` → semua healthy; psql PONG redis, nats healthz ok, bucket aiforge verified. |