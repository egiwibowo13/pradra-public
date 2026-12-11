# P-117 — AI Workflow UI

- Milestone: FE
- Status: DONE (belum di-browser) — backend P-121 DONE; this is the frontend for it
- Dependencies: P-121, P-100, P-104, P-060/061 (deployments/prediction), P-085 (connectors)
- Doc Ref: docs/future/02-ai-workflow.md, docs/27-ui-ux-guidelines.md

## Goal
UI untuk workflow engine (P-121): menyusun capability jadi DAG bisnis (capability
→ condition → external action → approval → transform), menyimpan definisi
versioned yang divalidasi saat save, menjalankan run (manual/jadwal), memantau
run per-step, dan meng-approve/reject langkah human-in-the-loop. Tanpa layar ini
workflow hanya bisa dibuat lewat `curl` dengan JSON DAG mentah — tak ada cara
melihat kenapa validasi gagal per step, melacak run yang parkir menunggu
approval, atau menyetujuinya.

Editor DAG untuk MVP berbentuk **form terstruktur** (daftar step + field per
tipe + baris mapping), **bukan** kanvas drag-drop grafis. Kanvas visual adalah
peningkatan berikutnya, bukan syarat rilis (docs/27 "Progressive Disclosure").

## Scope
In:
- **Prasyarat kontrak API**: tambah endpoint workflow ke `openapi/aiforge.yaml`
  lalu `pnpm api:gen` — tipe FE digenerate, bukan ditulis tangan (§6.8). Backend
  P-121 belum menambah path ke spec; ini task pertama.
- `WorkflowsPage` (`/workflows`) — daftar workflow per workspace: nama, status
  (`active`/`disabled`/`archived`), jadwal, validasi versi terkini, run terakhir
- `WorkflowDetailPage` (`/workflows/:id`) — ringkasan definisi (langkah + edge),
  status validasi versi terkini + daftar error per step/field bila `invalid`,
  daftar run (paginated), konfigurasi jadwal, tombol "Run now" + "Edit"
- `WorkflowEditorPage`/dialog — editor form: tambah/hapus step, pilih tipe, field
  per tipe (capability picker, connector picker, condition builder, mapping rows,
  approval TTL + guard), tetapkan `start` + successor (`next`/`on_true`/`on_false`)
- `WorkflowRunDetailPage` (`/workflow-runs/:id`) — timeline step: status, attempt,
  input/output per step, error, tombol Approve/Reject pada step `awaiting_approval`
- dialog "Run now" — form input dari `trigger_inputs` definisi (payload)
- toggle jadwal (interval dalam jam/hari), disable/archive workflow, hapus lewat
  `ConfirmDialog`
- status badge baru: run (`queued`/`running`/`awaiting_approval`/`succeeded`/
  `failed`/`expired`/`cancelled`) + step (+`skipped`)
- item nav "Workflows" (grup baru "Automation" atau dekat Monitoring)
Out:
- kanvas DAG drag-drop grafis (form editor cukup untuk MVP)
- join multi-parent / fan-out paralel (backend = walk single-successor + branch)
- cron/calendar schedule (backend fixed-interval saja)
- editor trigger event lengkap (cukup daftar pilihan event yang didukung)
- workflow lintas workspace

## Tasks
- [x] `openapi/aiforge.yaml`: dokumentasikan `POST/GET /workflows`,
      `GET/PUT/DELETE /workflows/{id}`, `POST /workflows/{id}/runs`,
      `GET /workflows/{id}/runs`, `GET /workflow-runs/{id}`,
      `POST /workflow-step-runs/{id}/approve|reject` + skema DAG; `make openapi-lint`
- [x] `pnpm api:gen` → tipe workflow di `schema.d.ts`
- [x] `src/features/workflows/workflow.ts` — konversi detik⇄jam/hari (interval +
      TTL), builder referensi (`$trigger.x` / `$steps.key.field` / literal),
      guard status run terminal + interval poll, pemetaan error validasi → step/field
- [x] `src/features/workflows/workflow.test.ts`
- [x] `WorkflowsPage` — `DataTable` + `PaginationBar`
- [x] `WorkflowDetailPage` — definisi + validasi + daftar run + jadwal
- [x] `WorkflowEditorPage` — form editor per tipe step, surface error validasi save
- [x] `WorkflowRunDetailPage` — timeline step + approve/reject
- [x] `RunNowDialog` — form dari `trigger_inputs`
- [x] tambah status run + step ke `StatusBadge`
- [x] item nav + route di `App.tsx`
- [x] tests: vitest per halaman/komponen/feature

## Acceptance Criteria
- [x] buat workflow 2-step (capability → external action) lewat editor → tersimpan
      `valid`, muncul di daftar
- [x] definisi tak valid (input kontrak wajib tak dimap / cycle / ref ke step hilir)
      → save **gagal 422**, error tampil per step/field, tidak tersimpan sebagai baru
- [x] "Run now" dari payload trigger → 202 → detail run dipoll sampai terminal;
      timeline step tampil urut dengan status masing-masing
- [x] run yang parkir tampil `awaiting_approval`; Approve me-resume run; Reject
      menggagalkannya
- [x] Approve saat guard sudah tak berlaku → 409 ditampilkan (bukan telan diam)
- [x] step approval yang lewat TTL tampil `expired`, run `expired`
- [x] interval jadwal "7 hari" terkirim `604800` detik; TTL approval sama
- [x] polling berhenti di status run terminal
- [x] external action step **tidak** punya field kredensial — hanya pemilih
      connector (kredensial milik connector, P-085)
- [x] workflow dengan versi terkini `invalid` (contract drift) → "Run now"
      dinonaktifkan / 409 dengan ajakan re-save

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-11 | DONE (belum di-browser) | Kontrak API workflow ditambah ke `openapi/aiforge.yaml` (paths + skema DAG, tag `Workflows`), `make openapi-lint` hijau, `pnpm api:gen` regen `schema.d.ts`. Feature `src/features/workflows/workflow.ts` (+16 test): konversi detik⇄jam/hari (7 hari→604800 utk interval & TTL), builder referensi `$trigger`/`$steps`, guard status run terminal + interval poll (parked=15s), pemetaan `details[]` `steps.<key>.<field>`→step/field, `isRunnable`, form⇄Definition (emit hanya field per tipe step). Halaman: `WorkflowsPage`, `WorkflowDetailPage` (banner invalid + Run now dinonaktifkan/di-hide utk archived), `WorkflowEditorPage` (form terstruktur per tipe step + surface error 422 per step/field), `WorkflowRunDetailPage` (timeline step + Approve/Reject, 409 guard di-toast), `RunNowDialog` (form dari `trigger_inputs`). Nav grup **Automation** + route di `App.tsx`. `StatusBadge` +`valid`/`invalid`. Tes: 23 tes workflow (feature+4 halaman) hijau, full suite 241 hijau, `tsc`/`eslint`/`vite build` bersih. **Catatan**: backend P-121 tak punya endpoint ubah status (disable/archive) — status dipertahankan saat update (`service.go:150`); UI hanya menggating aksi per status (Run now hidup utk disabled manual, hilang utk archived) + toggle jadwal via editor (`schedule_enabled`). Belum di-drive di browser terhadap backend hidup (pola sama FE P-110–115). External action = pemilih connector saja, tanpa field kredensial (P-085; executor backend masih logging placeholder). |

## Notes

### Penempatan
Workflow adalah resource **workspace-scoped** yang mengorkestrasi capability lintas
solution, jadi ia dapat halaman daftar sendiri (`/workflows`), bukan section di
dalam satu Solution/Capability. Nav sebaiknya grup baru **Automation** (bersama
Retraining bila kelak dipindah) atau dekat Monitoring — hilir workflow adalah
observasi run, bukan konfigurasi model.

### Yang sudah/belum disediakan backend
Backend P-121 **sudah** menyediakan semua endpoint + logika (validasi save,
executor, approval, jadwal, event). Yang **belum**: path-nya belum ada di
`openapi/aiforge.yaml`, jadi `schema.d.ts` belum punya tipe workflow — task
pertama plan ini menutup itu sebelum halaman apa pun ditulis.

### Jebakan yang sudah diketahui (cerminkan semantik backend P-121)

**1. Validasi di save, bukan di run.** Definisi divalidasi saat `POST`/`PUT`;
gagal → 422 dengan `details[]` beralamat `steps.<key>.<field>`. Render error di
sebelah step/field yang salah, jangan cuma toast global. Definisi invalid **tidak**
jadi versi runnable.

**2. Contract drift → versi bisa berubah `invalid` saat trigger.** Kontrak
capability bisa berubah setelah workflow disimpan. `Trigger` me-revalidasi; kalau
tak lolos, versi ditandai `invalid` dan run ditolak **409**. UI: bila versi
terkini `invalid`, nonaktifkan "Run now" dan ajak "edit & simpan ulang untuk
re-validasi". Jangan tampilkan tombol run seolah sehat.

**3. Run = 202 + poll.** `POST /workflows/{id}/runs` balas 202 + run. Poll
`GET /workflow-runs/{id}` sampai status terminal
(`succeeded`/`failed`/`expired`/`cancelled`), lalu stop — pola identik batch
(P-110), retraining (P-112), connector (P-113). `queued`/`running`/
`awaiting_approval` = lanjut poll (approval bisa lama; beri jeda poll lebih panjang
atau berhenti poll saat parkir dan andalkan refresh).

**4. Approval: park → approve/reject, guard di-recheck.** Step `awaiting_approval`
memarkir run. Approve me-resume (jalan di latar → poll lagi). Approve **me-recheck
guard**; bila guard tak lagi berlaku → 409 "guard no longer holds" — tampilkan,
jangan telan (preseden re-check acceptance P-083/P-112). Reject menggagalkan run.

**5. TTL approval → `expired`.** Step approval punya `ttl_seconds`; lewat itu →
step `expired`, run `expired` (disapu scheduler). Render `expired` netral/abu,
bukan merah seperti error. TTL dikonversi jam/hari di FE seperti interval.

**6. Retry per-step + idempotency = jangan sediakan "retry step" manual.**
Executor sudah retry capability (retryable) & external (bila `idempotent`) dengan
idempotency key stabil. UI hanya **menampilkan** `attempt`; jangan tawarkan tombol
"jalankan ulang step ini" yang bisa memicu side effect kedua. Re-run = run baru.

**7. Snapshot: run mengunci versi + deployment.** Tampilkan nomor versi yang
dipakai run (bukan selalu versi terkini). Capability tanpa deployment aktif saat
trigger → 409 "deploy dulu"; deployment berubah saat step jalan → step gagal.
Surface pesan ini apa adanya.

**8. Referensi mapping, bukan kode.** Nilai mapping = `$trigger.<field>`,
`$steps.<key>.<field>`, atau literal (tak diawali `$`). Editor harus membantu
menyusunnya (dropdown field trigger + output step upstream) dan hanya mengizinkan
referensi ke step yang pasti jalan sebelumnya (backend menolak forward-ref). Ini
**bukan** expression editor — condition = satu perbandingan (left/op/right).

**9. Semua durasi detik.** `schedule_interval_seconds` + `ttl_seconds` API dalam
detik; manusia pikir jam/hari. Konversi di FE, tampilkan balik satuan manusia
(sama seperti P-112/P-113).

**10. External action tak pernah simpan kredensial.** Step external action hanya
menunjuk `connector_id`; kredensial milik connector (P-085) dan tak pernah masuk
definisi/step record. Editor **tidak** boleh punya field password/token pada step
external — hanya pemilih connector. (Catatan: connector P-085 kini inbound-only;
executor backend memakai logging executor placeholder untuk external action sampai
tipe connector outbound ada — UI cukup menunjuk connector, jangan janjikan side
effect nyata di copy.)

**11. Status baru untuk `StatusBadge`.** Run: `queued`/`running`(biru/amber),
`awaiting_approval`(amber), `succeeded`(hijau), `failed`(merah), `expired`(abu),
`cancelled`(abu). Step tambah `skipped`(abu, mis. approval yang guard-nya tak
berlaku lalu dilewati). Warna konsisten docs/27; warna bukan satu-satunya sinyal.

**12. disabled ≠ archived.** Workflow `disabled` tetap terima "Run now" manual
(tombol tetap ada), hanya trigger otomatis mati. `archived` tolak semua trigger.
Bedakan di UI (aksi mana yang tersedia), jangan samakan.
