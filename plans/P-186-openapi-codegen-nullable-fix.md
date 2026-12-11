# P-186 — Fix Go OpenAPI codegen breakage (nullable array types)

- Milestone: M11
- Status: Planned
- Dependencies: none
- Doc Ref: -
- Started: -
- Finished: -

## Goal
`make openapi-codegen` (Go `oapi-codegen`, `internal/api/gen`) gagal generate dari `openapi/aiforge.yaml` yang sudah ada di repo — ketemu waktu kerja P-149, bukan disebabkan P-149. Bikin itu hijau lagi, atau putuskan buang `internal/api/gen` kalau memang gak dipakai.

## Kondisi sekarang (recon 2026-07-13, dari P-149)
- Error: `error converting Schema Connector to Go type: error generating Go schema for property 'created_by': error resolving primitive type: unhandled Schema type: &[string null]`.
- Root cause: `Connector.created_by`/`updated_by` (openapi/aiforge.yaml, ditambah sekitar P-148) pakai `type: [string, "null"]` — bentuk nullable OpenAPI 3.1 yang gak dihandle `oapi-codegen@v2.4.1` saat dikombinasikan dengan `format: uuid`.
- Dikonfirmasi PRE-EXISTING: `git stash` ke commit sebelum P-149 lalu `make openapi-codegen` tetap gagal identik. Bukan regresi dari P-149.
- `internal/api/gen/gen.go` (hasil generate terakhir, tanggal 2026-07-10) **gak diimport modul manapun** — semua handler HTTP di repo ini hand-written (`internal/modules/*/http.go`), bukan pakai stub generated server. Jadi kegagalan ini gak break build/test apapun sekarang — murni gap di "done" checklist §6.5 (spec regenerated+lint sebagai bagian dari selesai).
- `openapi-lint` (redocly) tetap hijau untuk spec yang sama — masalahnya spesifik ke `oapi-codegen`, bukan validitas OpenAPI 3.1 spec-nya.
- Field nullable serupa lain (`target_dataset_id`, `schedule_interval_seconds`, dst di schema `Connector` dan lainnya) belum ketauan kena juga atau gak — perlu dicek semua sekali beres.

## Scope
In:
- Cek semua schema di `openapi/aiforge.yaml` yang pakai `type: [X, "null"]` + `format`, ganti ke bentuk yang oapi-codegen v2.4.1 bisa handle (opsi: `nullable: true` classic-style kalau versi ini masih dukung itu dicombine sama format; atau pisahkan `format` dari union type; cek issue upstream https://github.com/oapi-codegen/oapi-codegen/issues/373 dulu buat tau workaround yang direkomendasikan).
- `make openapi-codegen` harus exit 0 dan `internal/api/gen/gen.go` ter-generate ulang bersih.
- ATAU, kalau setelah investigasi ternyata `internal/api/gen` memang dead code yang gak ada rencana dipakai (semua handler udah hand-written dan itu pola yang locked di §6.2 CLAUDE.md) — putuskan buang generator target ini dari Makefile + hapus `internal/api/gen/` daripada maintain kode generated yang gak pernah diimport. Locked decision perlu dari user, jangan diputuskan sepihak.

Out:
- Migrasi ke openapi-generator (Java) — CLAUDE.md §5 udah fix pilihan `oapi-codegen`+`openapi-typescript` per alasan spesifik.
- Downgrade spec ke OpenAPI 3.0 (opsi yang disaranin warning oapi-codegen sendiri) — spec ini sengaja 3.1 (CLAUDE.md §5), jangan mundur tanpa keputusan eksplisit.

## Tasks
- [ ] Audit semua `type: [_, "null"]` + `format` combo di `openapi/aiforge.yaml`, list yang kena
- [ ] Riset workaround oapi-codegen v2.4.1 (issue #373 + changelog versi lebih baru — apa upgrade versi oapi-codegen aja udah cukup?)
- [ ] Putuskan sama user: fix schema vs upgrade tool version vs buang target generated-server kalau emang gak dipakai
- [ ] Terapkan, `make openapi-codegen` hijau
- [ ] `go build ./...` tetap hijau (gen.go regenerated gak boleh break apapun yang mengimport-nya — saat ini nothing does)

## Acceptance Criteria
- [ ] `make openapi-codegen` exit 0 dari spec yang sama yang lolos `make openapi-lint`
- [ ] Keputusan didokumentasikan: kalau `internal/api/gen` dibuang, CLAUDE.md §5/§6.5 diupdate biar gak nyebut generator itu lagi

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-13 | Proposed → Planned | Ditemukan sebagai side-finding pas kerja P-149 (budget UI) — openapi-lint dicek hijau, tapi Go codegen ternyata udah gagal dari sebelum P-149 (dikonfirmasi via git stash), gak related ke perubahan P-149. Dicatat di sini instead of diperbaiki langsung karena di luar scope P-149 dan butuh keputusan (fix vs buang generator yang gak dipakai). |
