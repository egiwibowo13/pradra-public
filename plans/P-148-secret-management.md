# P-148 — Secret Management (central secret store)

- Milestone: M11
- Status: Done (phases 1–4, 6; phase 5 backfill migration deliberately not built — see Status Log)
- Dependencies: P-085 (connectors), P-140 (model adapters), P-146/P-147 (AI Studio)
- Doc Ref: docs/31-secret-management.md (concept), docs/25-security.md, docs/future/05-generative-ai.md
- Started: 2026-07-13
- Finished: 2026-07-13

## Goal
Satu **secret management** terpusat: user menyimpan kredensial (LLM API key, DB user/pass, S3 access/secret key) sekali sebagai *named secret*, lalu **memilihnya saat membuat resource** (model adapter di AI Studio, connector DB/S3) daripada mengetik ulang key mentah tiap kali. Menghapus praktik "secret nempel di tiap tabel resource" (sekarang `model_adapters.secret_ciphertext` + `connectors.secret_ciphertext` masing-masing sendiri) menjadi satu store yang bisa dipakai ulang, diaudit, dirotasi.

## Kondisi sekarang (recon)
- **`internal/pkg/secret`** — AES-256-GCM (`Seal`/`Open`, nonce||ciphertext), key 32-byte base64. Sudah solid, dipakai apa adanya.
- **Model adapter (P-140)** — API key disegel inline di `model_adapters.secret_ciphertext`, key `AIFORGE_MODEL_ADAPTER_SECRET_KEY`. Org-scoped. FE: field `api_key` write-only (blank = keep).
- **Connector (P-085)** — credential (SQL `username/password`, S3 `access_key/secret_key`) disegel inline di `connectors.secret_ciphertext`, key `AIFORGE_CONNECTOR_SECRET_KEY`. Workspace-scoped.
- Dua store terpisah, dua key, tak bisa dipakai ulang, tak ada daftar "secret apa saja yang saya punya".

## Konsep target
Module baru **`secret`** (nama modul di kode: `secretstore` agar tak bentrok dg `internal/pkg/secret`). Menyimpan *named secret* bertipe, org-scoped, disegel terpusat. Resource lain **mereferensi `secret_id`**, bukan menyimpan key sendiri; nilai plaintext di-resolve hanya di titik pakai (call provider / sync connector).

```
Organization
  └── Secret            (named, typed, sealed once, reusable)
         ├── referenced by → Model Adapter   (llm_api_key)
         └── referenced by → Connector       (db_credential / s3_credential)
```

### Tipe secret (payload terstruktur, disegel sebagai JSON)
- `llm_api_key`   → `{ api_key }`
- `db_credential` → `{ username, password }`
- `s3_credential` → `{ access_key, secret_key }`
- `opaque`        → `{ value }` (generik, untuk masa depan / header kustom)

Tipe menentukan bentuk form FE dan validasi; consumer tahu field apa yang tersedia dari tipe.

### Scoping
Secret **org-scoped** (sejajar model adapter). Connector yang workspace-scoped tetap boleh mereferensi secret di org-nya (user harus anggota org). Alasan: hindari secret duplikat per-workspace; satu tempat kelola. (Alternatif workspace-scoped dibahas di "Keputusan".)

## Scope
In:
- migration: tabel `secrets` (org-scoped, tipe, `value_ciphertext`, metadata non-rahasia/hint, rotated_at); kolom `secret_id` nullable di `model_adapters` dan `connectors`.
- module `secretstore`: CRUD + rotate + resolve; nilai **write-only** (tak pernah dikembalikan), hanya metadata + hint (mis. `api_key` last-4, `username` untuk db). Sealed via `internal/pkg/secret` dengan key baru `AIFORGE_SECRET_KEY`.
- **guard hapus**: secret yang masih direferensi tak bisa dihapus (422 "in use by N resources"); rotate boleh kapan saja.
- integrasi **model adapter**: `secret_id` jadi jalur utama; saat create/edit adapter → pilih dari secret store (tipe `llm_api_key`) atau buat baru inline; resolve key via secretstore di call-time.
- integrasi **connector**: `secret_id` (tipe `db_credential`/`s3_credential`); form pilih dari store atau buat baru inline.
- FE: halaman **Secrets** (di Administration) — list, create (form per tipe), rotate, delete-with-in-use-guard; secret picker di ModelPinTab (AI Studio) dan connector form.
- OpenAPI + `api:gen`; tests (Go + vitest); dok env baru di `docs/LOCAL_DEV.md`.

Out (follow-up):
- backend eksternal (Vault / cloud secret manager) — `internal/pkg/secret` tetap AES lokal; abstraksi provider disiapkan tapi implementasi Vault ditunda (sudah ada `ExternalSecret` di Helm chart P-080 untuk fase itu).
- key rotation / multi-key (key-id prefix) — desain disiapkan, implementasi ditunda.
- versioning penuh riwayat nilai secret — MVP: rotate mengganti nilai (audit mencatat event), bukan simpan semua versi lama.
- per-secret RBAC granular / sharing lintas org.

## Desain teknis (rencana)
- **Tabel `secrets`**: `id`, `org_id` (FK, ON DELETE RESTRICT), `name` (unik per org, `lower(name)`), `type` (CHECK enum), `value_ciphertext bytea NOT NULL`, `hint jsonb` (non-rahasia: mis. `{"last4":"...","username":"..."}`), `created_at/updated_at/rotated_at`, `created_by/updated_by`, `deleted_at`. Tak ada plaintext, tak pernah di audit payload (pola P-085).
- **`secretstore.Service`**: `Create/List/Get(metadata only)/Rotate/Delete`, plus `Resolve(ctx, secretID, expectedType) (payload, error)` internal untuk consumer. `Delete` menolak bila `InUse(secretID)` > 0 (dihitung dari consumer via interface `ReferenceCounter`, di-inject dari adapter+connector — hindari import silang, adapter/connector daftar sebagai counter).
- **Central key** `AIFORGE_SECRET_KEY` (base64 32-byte). Kosong → operasi tulis secret ditolak dg config error jelas (pola nil-safe existing).
- **Model adapter**: tambah `secret_id uuid` nullable (FK RESTRICT). `UpsertInput` terima `SecretID` **atau** inline `Secret` (BC). Prioritas: `secret_id` → resolve dari store; kalau tak ada, fallback ke `secret_ciphertext` inline (BC). `ResolveForCapability`/call-time ambil key dari store bila di-set. Deprecate inline path di dok, jangan hapus.
- **Connector**: tambah `secret_id uuid` nullable (FK RESTRICT). Analog: resolve credential dari store; inline BC.
- **Migrasi data (opsional, satu arah)**: script backfill memindah `secret_ciphertext` inline yang ada ke `secrets` (re-encrypt: buka dg key lama, segel dg `AIFORGE_SECRET_KEY`, set `secret_id`). Butuh key lama + baru saat run. Ditandai idempotent. **Keputusan**: jalankan sekarang atau biarkan BC (lihat bawah).
- **Anti-kebocoran (invariant, wajib)**: plaintext tak pernah masuk response JSON, audit event, log, atau OpenAPI example. GET secret hanya kembalikan metadata + hint. FE secret picker tampil nama+tipe+hint saja.

## Fase kerja (rencana)
1. Module `secretstore` + migration `secrets` + CRUD/rotate/resolve + guard hapus + tests. (nilai bisa dipakai, belum ada consumer)
2. Integrasi **model adapter**: kolom `secret_id`, resolve dari store, FE ModelPinTab pakai picker. (BC inline tetap)
3. Integrasi **connector**: kolom `secret_id`, resolve, FE picker.
4. FE halaman **Secrets** (Administration) + rotate/delete guard.
5. (opsional) migrasi backfill data lama → store.
6. OpenAPI + `api:gen` + `docs/LOCAL_DEV.md` env + Status Log.

## Keputusan (TERKUNCI 2026-07-12)
1. **Scoping** → **org-scoped**. Secret milik organization; semua workspace di org boleh pakai; connector workspace-scoped mereferensi secret org (user harus anggota org). Unik `(org_id, lower(name))`.
2. **Migrasi** → **additive / BC**. Resource baru pakai `secret_id`; `secret_ciphertext` inline lama tetap ada & jalan. Tak drop kolom inline; tak butuh key lama saat deploy. Backfill = fase 5 opsional, tak wajib.
3. **Inline create** → **boleh inline + pilih**. Form adapter/connector bisa pilih secret existing ATAU buat baru (POST ke secretstore lalu pakai `secret_id`-nya). Halaman Secrets tetap ada untuk kelola terpusat.
4. **Enkripsi key** → **`AIFORGE_SECRET_KEY` tunggal baru**. Semua secret di store disegel dengan satu key ini. Key lama (`AIFORGE_MODEL_ADAPTER_SECRET_KEY`/`AIFORGE_CONNECTOR_SECRET_KEY`) hanya dipakai membuka inline BC + saat backfill opsional.

Implikasi desain dari keputusan:
- Karena **additive**, `Resolve` di adapter/connector: kalau `secret_id` di-set → resolve dari store (key baru); else fallback `secret_ciphertext` inline (key lama). Dua jalur hidup berdampingan; inline dideprecate di dok, tak dihapus.
- Karena **org-scoped**, connector (workspace) menyimpan `secret_id` yang menunjuk secret org dari workspace-nya; validasi: secret.org == workspace.org saat set.
- Karena **inline + pilih**, FE punya komponen `SecretPicker` reusable (list by type + tombol "New secret") dipakai di ModelPinTab & connector form.

## Acceptance Criteria (draft)
- [x] user simpan LLM API key sekali di Secrets, lalu create model adapter dg **memilih** secret itu (tanpa ketik key lagi).
- [x] secret yang sama bisa dipakai >1 adapter/connector.
- [x] connector DB & S3 mengambil kredensial dari secret store.
- [x] nilai plaintext tak pernah muncul di response/audit/log; hanya hint (last4/username).
- [x] secret yang sedang dipakai tak bisa dihapus (422 dg jumlah pemakai); rotate memperbarui nilai tanpa perlu re-pin adapter.
- [x] semua verifikasi (tsc/lint/vitest/go test/openapi) hijau.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-12 | Proposed | Recon selesai: `internal/pkg/secret` (AES-256-GCM) dipakai ulang; sekarang 2 store inline terpisah (model_adapters/connectors) dg 2 key. Plan mengusulkan module `secretstore` org-scoped + referensi `secret_id` dari consumer. |
| 2026-07-12 | Planned | Keputusan #1–#4 terkunci: org-scoped, additive/BC, inline+pilih, key baru tunggal `AIFORGE_SECRET_KEY`. Siap dieksekusi fase 1→6. Belum ada kode ditulis. |
| 2026-07-13 | Done | **Fase 1–4 + 6 selesai** (fase 5 backfill dilewati — additive/BC berarti tak wajib, lihat Keputusan #2). Migration `0035_secrets` (tabel `secrets` + kolom `secret_id` nullable FK RESTRICT di `model_adapters`/`connectors` + permission `manage:secrets`, verified up/down/up on real Postgres). Module baru `internal/modules/secretstore` (model/repository/service/http): `Create/Get/List/Rename/Rotate/Delete`, `Lookup`(metadata, no decrypt)/`Resolve`(decrypt+type-check) untuk consumer, `ReferenceCounter` interface untuk delete guard. **Decoupling total via structural typing** — sama seperti pola `Cipher` yang sudah ada: `secretstore.ReferenceCounter` dan interface lokal `SecretStore`/`WorkspaceOrgLookup` di `modeladapter`/`connector` cuma pakai tipe primitif (`uuid.UUID`/`string`/`map[string]string`), jadi **tak ada satu pun cross-module import** antara `secretstore` dan `modeladapter`/`connector` — `*secretstore.Service` memenuhi interface consumer secara struktural, consumer memenuhi `ReferenceCounter` secara struktural juga. Integrasi `modeladapter`: `secret_id` prioritas di atas inline `secret_ciphertext` (inline diabaikan kalau `secret_id` di-set, bukan ditumpuk); `checkSecretRef` menolak referensi lintas-org (404, tak bocor) dan tipe salah (422, harus `llm_api_key`) saat save; `Resolve` pakai `secretstore.Resolve` saat `secret_id` ada, else fallback ke path inline lama. Integrasi `connector`: sama, plus `WorkspaceOrgLookup` (adapter baru di `main.go` membungkus `workspace.Service.Get`) karena connector workspace-scoped tapi secret org-scoped — validasi `secret.org == workspace.org`. Kedua modul dapat `CountBySecretID` (repo) + `CountBySecret` (service) yang didaftar sebagai `ReferenceCounter` ke `secretSvc` di `main.go`. Key baru `AIFORGE_SECRET_KEY` (config `SecretStoreKey`), didok di `docs/LOCAL_DEV.md`. OpenAPI: tag `Secrets` + schema `Secret*`/`SecretType` (tanpa field payload sama sekali di response) + 3 path (`/organizations/{id}/secrets`, `/{secretID}`, `/{secretID}/rotate`) + `secret_id` ditambah ke `ModelAdapter(Upsert)`/`Connector(Request)`; `make openapi-lint` + `pnpm api:gen` hijau. FE: `features/secrets/secrets.ts` + `components/secrets/SecretPicker.tsx` (reusable: pilih existing ATAU "New secret" inline) dipakai di `ModelPinTab`'s `CreateAdapterDialog` (ganti input API key mentah) dan `ConnectorFormDialog` (ganti field username/password/access_key/secret_key mentah — form sekarang cuma bawa `secret_id`, `ConnectorCredential` inline tak dipakai lagi dari FE tapi tetap ada di backend utk BC). Halaman baru `/secrets` (Administration group) — list/create/rotate/delete dg guard "in use". Verifikasi: `go build/vet/test ./...` hijau (termasuk integration test baru `secretstore/repository_test.go` jalan against real Postgres via `AIFORGE_DB_DSN`, migrasi verified up/down/up); `pnpm build/lint/test` hijau (269 vitest test, +7 baru utk `secrets.ts` +2 update di `connector.test.ts`). Dua kegagalan `go test ./...` yg sempat muncul (`dataset.TestVersionRepoImmutability`, `prediction.TestHistoryRepo_TimeRangeAndRetention`) terbukti pre-existing flakiness lintas-paket saat DB dipakai bareng (lolos saat dijalankan terisolasi) — bukan regresi dari perubahan ini. |
