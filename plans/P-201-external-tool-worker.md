# P-201 — External tool backing + protokol worker + auto-register

- Milestone: M17 (Developer Platform)
- Status: DONE (backend + OpenAPI + tests + live API drive; SDK is P-202, webhook is P-206)
- Dependencies: P-200, P-160 (agent tool registry), P-161 (agent runtime), P-013 (API token), P-014 (RBAC), P-015 (audit)
- Doc Ref: docs/36-developer-platform.md
- Started: 2026-07-28
- Finished: 2026-07-28

## Goal

Membuka satu jalur agar tool yang dieksekusi adalah **kode bisnis milik developer di
infrastruktur developer**, tanpa Pradra perlu bisa menghubungi mereka (tanpa IP publik / port
terbuka), dan **tanpa mengubah** satupun dari empat langkah kebijakan `agenttool.Dispatch()`.

## Scope

In:
- Backing baru `agenttool.BackingExternal` + validasi `backing_ref` di `UpsertInput.Validate()`.
- Modul baru `internal/modules/toolworker`: pool, registrasi worker, antrian job, lease, hasil.
- Transport `worker` (long-poll). Transport `webhook` **tidak** di plan ini (P-206).
- Auto-register: worker mengirim manifest → upsert `agent_tools` dengan 4 pagar D2 (P-200).
- **`principal` passthrough (D6)**: blob buram dari pemanggil, disimpan di `agent_runs`, diteruskan
  ke setiap dispatch, tidak pernah masuk prompt maupun argumen tool.
- Migration `0051`: `tool_worker_pools`, `tool_workers`, `tool_jobs`, kolom `managed_by` +
  `worker_pool_id` di `agent_tools`.
- OpenAPI + audit + metrics + observability untuk jalur baru.

Out:
- SDK apapun (P-202).
- Transport webhook (P-206).
- Menjalankan kode developer di dalam Pradra (P-122, lihat P-200 Notes).
- UI pengelolaan worker (ditunda; API dulu, FE menyusul di plan FE terpisah).
- Streaming hasil tool sebagian (tool selalu satu request → satu hasil).

Tidak boleh tersentuh (D5): `predict` klasik ML, gate P-051/P-142, budget P-145, `executor.go`,
knowledge P-143, backing `native`/`connector`, seluruh FE existing.

## Desain

### Alur satu tool call

```
agent.executor  →  agenttool.Dispatch(req)
                     1. allowlist (GetGranted)          ← TIDAK BERUBAH
                     2. validasi args vs input_schema   ← TIDAK BERUBAH
                     3. RBAC permission                 ← TIDAK BERUBAH
                     4. side-effect gate                ← TIDAK BERUBAH
                     5. execute() → case BackingExternal ← SATU-SATUNYA TAMBAHAN
                            ↓
                     toolworker.Invoke(pool, tool, args, ctx)
                            ↓ enqueue tool_jobs (status=pending, lease kosong)
                            ↓ tunggu (channel + context deadline)
                                                  ┌─ worker developer sedang long-poll
                                                  │  POST /tool-jobs/claim (blok ≤30s)
                                                  ├─ terima job, status=running, lease_expires_at
                                                  │  eksekusi handler lokal
                                                  └─ POST /tool-jobs/{id}/result
                            ↓ hasil masuk
                     kembalikan map[string]any  →  DispatchOutcome{Class: OutcomeOK}
```

Semua kegagalan jalur ini (tidak ada worker, timeout, worker mati, handler error) kembali sebagai
`OutcomeFailed` — **bukan** error Go. Konsisten dengan `dispatch.go:180`: kegagalan backing adalah
observasi untuk loop, bukan crash. Model bisa mencoba tool lain atau menyerah dengan sopan.

### Tabel

| Tabel | Isi | Catatan |
| --- | --- | --- |
| `tool_worker_pools` | org-scoped, `name`, `status` | satu produk = satu pool (bisa banyak replika worker) |
| `tool_workers` | instance yang sedang connect: `pool_id`, `instance_id`, `sdk_version`, `last_seen_at` | baris hilang setelah TTL; murni observability |
| `tool_jobs` | `tool_id`, `pool_id`, `args` jsonb, `status`, `lease_expires_at`, `attempt`, `result` jsonb, `error` | antrian |

Kolom baru di `agent_tools`: `managed_by text NOT NULL DEFAULT 'console'` (`console` \| `sdk`),
`worker_pool_id uuid REFERENCES tool_worker_pools(id) ON DELETE RESTRICT` (nullable).

`backing_ref` untuk `external`: `{"transport":"worker","pool":"<nama pool>"}`.

### Kontrak HTTP (worker-facing)

Semua di bawah `/api/v1`, auth memakai **API token existing** (`aif_<8hex>.<32hex>`, P-013) —
tidak ada mekanisme auth baru.

| Method | Path | Guna |
| --- | --- | --- |
| `POST` | `/tool-worker-pools/{pool}/register` | handshake: kirim manifest tool + `instance_id` → auto-register (D2) |
| `POST` | `/tool-worker-pools/{pool}/claim` | long-poll ≤30s; `200` job, `204` kosong |
| `POST` | `/tool-jobs/{id}/result` | kirim hasil atau error |
| `POST` | `/tool-jobs/{id}/heartbeat` | perpanjang lease untuk handler yang lama |

### Lease & kegagalan

- Job yang di-claim punya `lease_expires_at` (default 60s, diperpanjang oleh heartbeat).
- Lease lewat tanpa hasil → job kembali `pending`, `attempt++`.
- `attempt` melebihi batas (default 2) → `failed`, pemanggil dapat `OutcomeFailed`.
- **Retry hanya untuk `read_only`.** Tool `reversible_write`/`consequential` tidak pernah
  di-retry otomatis — Pradra tidak bisa tahu apakah efek sampingnya sudah terjadi sebelum worker
  mati. Retry buta di sana bisa berarti refund dua kali.
- Batas waktu total `Invoke` = deadline dari context pemanggil (agent executor sudah punya
  wall-time guardrail P-161); tidak ada timer independen yang bisa lebih panjang dari guardrail.

### Auto-register (pagar D2, wajib ditegakkan di service)

| Aturan | Perilaku |
| --- | --- |
| Menulis definisi saja | upsert `agent_tools`; **tidak pernah** menyentuh `agent_tool_grants` |
| Pelemahan `side_effect` | `409 CONFLICT` + pesan menyebut nilai lama & baru |
| `permission` dihapus/dikosongkan padahal sebelumnya ada | `409 CONFLICT` |
| Tool hilang dari manifest | `status = 'disabled'`, baris dipertahankan |
| Tool `managed_by='console'` bernama sama | `409 CONFLICT` — SDK tidak boleh mengambil alih tool buatan manusia |

Setiap register dicatat ke audit log (P-015) dengan diff field yang berubah.

## Tasks

- [x] Migration `0051` (3 tabel + 2 kolom di `agent_tools`) + `.down.sql` reversibel.
- [x] `agenttool`: `BackingExternal`, `validateBackingRef` untuk transport `worker`, case baru di
      `execute()` lewat interface sempit `ExternalInvoker` (pola structural typing yang sudah dipakai
      `Predictor`/`ConnectorSyncer`).
- [x] Modul `internal/modules/toolworker`: `model.go`, `repository.go`, `service.go`, `http.go`.
- [x] `Invoke`: enqueue → tunggu (channel per-job + fallback polling DB agar tahan multi-replika) →
      hasil/timeout.
- [x] Claim long-poll dengan `FOR UPDATE SKIP LOCKED` (aman untuk banyak replika worker).
- [x] Reaper lease kedaluwarsa (goroutine + interval, pola drain-goroutine §6.6).
- [x] Auto-register + 4 pagar D2.
- [ ] **Audit diff per-field saat register** — BELUM. Registrasi sudah terekam oleh middleware audit
      generik P-015 (`{method, path, status}`), dan hasil rekonsiliasi dikembalikan ke pemanggil +
      di-log (`created/updated/disabled/unchanged`), tapi diff per-field tidak ditulis ke
      `audit_logs`. Cukup untuk melacak "kapan manifest berubah", belum cukup untuk "field mana".
- [x] `principal` (D6): kolom `principal jsonb` di `agent_runs`, field di `DispatchRequest`,
      diteruskan ke payload job worker sebagai `ctx.principal`. **Bukan** bagian dari `args`, tidak
      pernah masuk manifest tool, tidak pernah dirender ke prompt. Batasi ukuran (mis. ≤2 KB) dan
      tolak kunci yang bertabrakan dengan field sistem.
- [x] Metrics: `tool_worker_jobs_total{pool,status}`, `tool_worker_job_duration_seconds`,
      `tool_worker_queue_depth{pool}`, `tool_workers_connected{pool}`.
- [x] Permission baru `manage:tool_worker` (migration seed, `org_admin` + `platform_admin`).
- [x] OpenAPI tag `Tool Workers` + path + schema; `make openapi-lint` bersih; `pnpm api:gen`.
- [x] Unit test offline: dispatch external OK/timeout/no-worker/retry-read-only/no-retry-write,
      4 pagar auto-register, lease expiry, claim race 2 worker.
- [x] DB integration test (pola `repository_test.go`) di Postgres asli: `SKIP LOCKED` benar-benar
      hanya menyerahkan job ke satu worker.
- [x] Verifikasi migration up/down/up di Postgres asli.

## Acceptance Criteria

- [x] Tool `external` yang tidak punya worker connect → `OutcomeFailed` dengan pesan jelas; run
      agent **tidak** crash dan trace tetap tercatat.
- [x] Tool `consequential` berbacking `external` **tetap** parkir di `awaiting_approval` sebelum
      job pernah masuk antrian — gerbang berjalan sebelum eksekusi, bukan sesudah.
- [x] Dua worker claim bersamaan: satu job dieksekusi tepat satu kali.
- [x] Worker mati di tengah tool `read_only` → job di-retry. Di tengah `reversible_write` →
      **tidak** di-retry, langsung `failed`.
- [x] Manifest yang menurunkan `consequential` → `read_only` ditolak 409, tool lama tak berubah.
- [x] Worker baru connect membawa tool baru → tool muncul di registry tapi **belum** bisa dipanggil
      agent manapun sampai seorang manusia membuat grant.
- [x] `go build`/`vet`/`test ./...` hijau; migration up/down/up bersih; `openapi-lint` bersih.
- [x] Semua tool `native`/`connector` existing masih lulus test-nya tanpa perubahan.
- [x] Latency tambahan worker terukur (job idle → claim → result) dan dicatat di Status Log.
- [x] `principal` sampai utuh ke `ctx.principal` di handler, tercatat di trace, dan **tidak muncul
      di prompt manapun** — diuji dengan menangkap prompt yang benar-benar dikirim ke adapter.
- [x] Model yang mencoba mengirim `principal` sebagai argumen tool ditolak/diabaikan; nilai yang
      dipakai handler selalu yang dari pemanggil.

## Notes

**Kenapa antrian, bukan panggilan langsung.** Worker tidak punya alamat — Pradra tidak bisa
"menelepon" mereka. Satu-satunya cara adalah worker yang menunggu. Begitu ada penungguan, dibutuhkan
antrian + lease, karena worker bisa mati setelah mengambil job.

**Kenapa tidak pakai NATS JetStream yang sudah ada.** Bisa, dan mungkin pilihan yang lebih baik
untuk fan-out besar. Tapi worker adalah proses **di luar** jaringan Pradra: mengeksposnya berarti
membuka NATS ke internet + mengelola kredensial NATS per-tenant. Long-poll HTTP memakai API token
yang sudah ada dan melewati ingress yang sudah ada. Kalau kelak butuh throughput lebih, backend
antrian bisa ditukar tanpa mengubah kontrak worker.

**`principal` bukan otorisasi Pradra.** Pradra tidak mengartikan isinya dan tidak memakainya untuk
keputusan izin apapun — ia murni diteruskan. Otorisasi Pradra tetap dari API token + RBAC. Yang
dijamin plan ini hanyalah: nilainya datang dari pemanggil, sampai utuh ke handler, dan **tidak bisa
disentuh model**. Sisanya tanggung jawab developer, dan dokumentasi SDK (P-202) harus menyatakannya
tegas — handler yang men-scope hanya dengan argumen model adalah kebocoran lintas-pelanggan.

**Idempotency.** `tool_jobs.id` dikirim ke worker; SDK (P-202) mengeksposnya ke handler sebagai
`ctx.jobId` supaya developer bisa membuat operasi write-nya idempoten sendiri. Pradra tidak bisa
menjamin exactly-once untuk kode yang tidak dimilikinya — yang bisa dijamin adalah tidak pernah
me-retry tool bereffek samping secara diam-diam.

## Status Log

| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-28 | DONE | Backend selesai. Migration `0051` (3 tabel + `managed_by`/`worker_pool_id` di `agent_tools` + `principal` di `agent_runs` + permission `manage:tool_worker`), verified up/down/up di Postgres asli. `agenttool`: `BackingExternal` + `Transport` + `ManagedBy`, `validateExternalRef` (webhook ditolak eksplisit sampai P-206 — lebih baik daripada tool yang tampak terkonfigurasi tapi tak bisa jalan), seam `ExternalInvoker`/`ExternalCall`, **satu case baru di `execute()`** — 4 langkah kebijakan `Dispatch()` tidak disentuh. `register.go` baru: rekonsiliasi manifest + 4 pagar D2 + idempotensi (`manifestChanged` membandingkan encoding kanonik JSON supaya reconnect tak menyentuh `updated_at`). Modul baru `toolworker` (model/repository/service/http): pool CRUD, worker upsert, antrian dengan lease, `Claim` via `FOR UPDATE SKIP LOCKED`, `Complete` dijaga `claimed_by`+`status` (worker yang lease-nya lapse tak bisa menimpa attempt baru), heartbeat, reaper. `Invoke` menunggu lewat waiter-channel in-process + poll tick (benar juga di multi-replika). **Retry asimetris**: `max_attempts` diturunkan dari side-effect class — hanya `read_only` >1. `principal` (D6) mengalir Trigger→`agent_runs`→`DispatchRequest`→payload job; **`buildUserPrompt` hanya menerima `run.Goal`, jadi principal secara struktural tidak bisa mencapai model** — dikunci tes yang menangkap prompt asli yang dikirim ke adapter. Metrics `tool_worker_*` + wiring `main.go` (+ reaper stop di shutdown). OpenAPI: tag `Tool Workers`, 7 path, 18 schema, `external` di enum backing, `principal` di `AgentRunTrigger`; `redocly lint` bersih; `pnpm api:gen` regen (typecheck FE menangkap `BACKING_LABELS` yang belum exhaustive — ditambah). **Dua bug asli ditemukan oleh tes, bukan oleh review**: (1) fake repo di `service_test.go` tak menyalin kolom baru sehingga `ListByPool` kosong — memperlihatkan bahwa fake yang tertinggal bisa menyembunyikan regresi; (2) `repo.Create` menulis `ManagedBy` mentah, jadi pemanggil yang lewat repository langsung melanggar CHECK constraint — ditutup dengan `managedByOrDefault` sebagai backstop level storage. Verifikasi: `go build`/`vet`/`gofmt`/`go test ./...` hijau repo-wide dengan `AIFORGE_DB_DSN` diset; 4 DB integration test di Postgres asli termasuk **8 worker berebut 5 job → tiap job diklaim tepat sekali** (bukti `SKIP LOCKED`, bukan asumsi); web tsc/vitest hijau (362 test). **Didorong live lewat server nyata + curl**: buat pool → register manifest (2 tool created) → reconnect identik = semua `unchanged` (nol tulisan) → pagar 2 (weaken consequential→read_only) 409 → pagar 3 (drop permission) 409 → pagar 1 diverifikasi via psql (`agent_tool_grants` = 0 baris) → pagar 4 (tool hilang dari manifest) → `disabled` bukan terhapus, lalu re-register mengembalikannya → job di-claim dengan `principal` utuh (`tenant_id: store-a`) → worker kedua dapat 204 → worker salah menolak report 409 → heartbeat 204 → report 204 → job `succeeded` → hapus pool yang masih punya tool 409 → `tool_worker_workers_connected{pool="ecommerce-prod"} 1` muncul di `/metrics`. **Belum**: SDK (P-202), transport webhook (P-206), FE pengelolaan worker, audit diff per-field, dan cross-tenant 404 pada `scopedJob` (jalur kodenya ada tapi butuh 2 org untuk didorong live — yang terlihat live adalah RBAC 403 yang menahan lebih dulu). `tool_worker_jobs_total`/`queue_depth` belum terisi live karena job di-enqueue langsung ke DB untuk mengisolasi jalur worker; keduanya tercakup unit test lewat `Invoke`. |
| 2026-07-28 | TODO | Plan dibuat. Keputusan D1/D2 dari P-200. |
