# P-085 — Connectors

- Milestone: M8
- Status: Done
- Dependencies: P-030
- Doc Ref: docs/08-dataset-management.md
- Started: 2026-07-10
- Finished: 2026-07-10

## Goal
Ingest data dari database & object storage ke dataset.

## Scope
In:
- connector registry (postgres, mysql, s3)
- connection config + secret
- scheduled ingest to dataset
- schema mapping
Out:
- connector SDK pihak ketiga

## Tasks
- [x] connector service + registry
- [x] adapter postgres
- [x] adapter mysql
- [x] adapter s3
- [x] secret handling
- [x] scheduler ingest
- [x] schema mapping
- [x] tests

## Acceptance Criteria
- [x] postgres connector pull tabel → dataset version
- [x] s3 connector import csv → dataset version

## Notes
Secret connection disimpan encrypted; jangan ekspos di audit log payload.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-10 | Done | Built the `connector` module (`internal/modules/connector`): registry CRUD, adapters, per-connector sync + scheduler. Migration `0025_connectors` adds `connectors` + `connector_syncs`. |
| | | **Doc Ref fixed**: the header pointed at `docs/08-data-ingestion.md`, which doesn't exist — the connector spec lives in `docs/08-dataset-management.md` ("Source Connectors"). |
| | | **Owns no ingestion pipeline.** An adapter yields a CSV; the new `dataset.Service.Ingest` stages → validates → freezes it into a version via the *same* P-031/P-032 path an interactive upload takes, so a connector-produced version is validated and governed identically. First sync creates the family and the connector adopts it (`target_dataset_id`); every later sync appends a version — one dataset, growing history (docs/08 lineage). |
| | | **Secrets encrypted at rest.** New `internal/pkg/secret` (AES-256-GCM, nonce‖ct) seals the credential blob; the ciphertext lives in `connectors.secret_ciphertext` and is the *only* read path to it (`GetSecret`) — ordinary connector reads select `secret_ciphertext IS NOT NULL AS has_secret`, never the bytes. The API request `secret` field is write-only and never echoed. The audit middleware only records method/path/status (not bodies), so the secret never reaches the audit log. Key via `AIFORGE_CONNECTOR_SECRET_KEY` (base64 32B); **no key ⇒ a connector needing a credential is refused at create time**, never stored in the clear (the storage-nil posture). |
| | | **Three adapters, all present-deps only.** Postgres over pgx stdlib, MySQL over `go-sql-driver/mysql` (added), S3 over the same aws-sdk-go-v2 the platform storage client uses but built per-connector from the connector's own endpoint/creds (an arbitrary external bucket, not platform storage). SQL adapters buffer the result as CSV (matches the profiler, which loads fully anyway); the S3 adapter streams the object body straight through. `table`/`schema` are validated to `[A-Za-z0-9_]` at save time **and** quoted at query time — a caller-supplied `query` bypasses the identifier check (it's raw SQL run with the connector's own credentials, which the operator already holds). |
| | | **Schema mapping** rewrites only the CSV header (source col → dataset col), streaming the body, so the S3 path stays streaming when no rename is configured. |
| | | **Safety controls** mirror retraining: one sync in flight per connector (409), a background sweep firing only `enabled` schedules whose `next_sync_at` passed, and a failed sync that records its error **and advances the schedule** so a broken source retries next interval instead of hammering every sweep. Sync returns 202 and runs the pull in a background goroutine bounded by `syncTimeout`. |
| | | Tests: `secret` (round-trip, tamper, nondeterministic nonce), connector model/validation, SQL adapter DSN+query (offline), schema-mapping, service behaviour with fakes (seal round-trip, refusal without cipher, new-vs-existing family, credential reaches adapter, mapping applied, failure recorded, conflict, sweep), HTTP routes, and a DB-integration repo test (skips without `AIFORGE_DB_DSN`). `go build ./...` + `go vet` clean; OpenAPI updated and `make openapi-lint` passes; FE `schema.d.ts` regenerated. (`make openapi-codegen` for Go types still fails on OpenAPI-3.1 nullables — a pre-existing limitation that already left `internal/api/gen/gen.go` stale since P-081; modules hand-write their types.) |
| | | Not yet driven end-to-end against a live external Postgres/MySQL/S3 — adapters are unit-tested at the DSN/query layer and the sync orchestration is covered with fakes. |