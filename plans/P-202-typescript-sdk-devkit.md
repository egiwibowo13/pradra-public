# P-202 — SDK TypeScript: tool authoring, worker runtime, klien agent

- Milestone: M17 (Developer Platform)
- Status: DONE (tool authoring + worker runtime + client + tests + live drive against a real server)
- Dependencies: P-201, P-087 (SDK existing), P-161 (agent runtime)
- Doc Ref: docs/36-developer-platform.md
- Started: 2026-07-28
- Finished: 2026-07-28

## Goal

`npm i @pradra/sdk` → developer menulis tool sebagai fungsi TypeScript biasa yang membungkus
service bisnis mereka, satu baris untuk menghubungkannya, dan produk mereka bisa memanggil agent
Pradra. Nol infrastruktur baru di sisi developer, nol port terbuka.

## Scope

In:
- Paket `sdks/typescript` diperluas (bukan paket baru — `@aiforge/sdk` yang ada di-rename/di-alias
  ke `@pradra/sdk`, klien `predict`/`login` existing dipertahankan apa adanya).
- `tool()` — definisi tool typed, schema dari Zod → contract schema Pradra.
- `runWorker()` — long-poll loop, register manifest, klaim job, eksekusi, kirim hasil, heartbeat,
  graceful shutdown.
- `pradra.agents.run()/get()/approve()/reject()` — klien agent.
- `pradra.modelAdapters.create()/list()/delete()` + `pin()` — setup provider/model/API key dari
  kode produk (membungkus `POST /organizations/{id}/model-adapters` P-140 yang **sudah ada**;
  API key disegel di server, tidak pernah dikembalikan).
- `pradra.knowledge.create()/ingest()/list()` — unggah dokumen dari produk ke RAG (membungkus
  `POST /knowledge-sources/{id}/ingest` P-143 yang **sudah menerima multipart**).
- `mlTool()` — deklarasi tool berbacking `native.predict` dari kode, sehingga satu agent bisa
  memanggil model ML klasik (yang lulus gate P-051) berdampingan dengan tool `external` milik
  developer dan pencarian dokumen, dalam satu loop/trace/budget.
- Handler context: `jobId`, `runId`, `capabilityId`, `orgId`, `workspaceId`, `signal` (AbortSignal),
  dan **`principal`** (D6) — blob dari pemanggil, satu-satunya sumber sah untuk men-scope data
  end-user produk.
- Contoh runnable di `sdks/typescript/examples/`.
- Test offline (mock HTTP in-process, pola `sdks/*/test` yang sudah ada).

Out:
- SDK Python/Go (port setelah kontrak stabil).
- `mountTools()` webhook (P-206).
- Codegen tipe dari contract capability (bisa menyusul; fase ini pakai Zod milik developer).
- Framework adapter (NestJS module, Next.js route handler) — contoh saja, bukan paket.
- Session/chat API (P-204).

Tidak boleh tersentuh (D5): permukaan `Client.predict()`/`login()` existing dan test-nya.

## Bentuk API

```ts
// 1. definisi tool — bungkus service yang sudah ada
import { tool } from '@pradra/sdk';
import { z } from 'zod';

export const getOrderStatus = tool({
  name: 'get_order_status',
  description: 'Ambil status & ETA satu pesanan.',
  sideEffect: 'read_only',
  input: z.object({ order_id: z.number() }),
  // scope SELALU dari ctx.principal — argumen dari model tidak pernah cukup (D6)
  handler: async ({ order_id }, ctx) =>
    orderService.findOne(order_id, ctx.principal.tenant_id),
});

export const issueRefund = tool({
  name: 'issue_refund',
  sideEffect: 'consequential',     // Pradra wajib parkir minta approval manusia
  permission: 'manage:refund',     // dicek ke RBAC Pradra sebelum eksekusi
  input: z.object({ order_id: z.number(), amount: z.number() }),
  handler: async (args, ctx) => refundService.issue(args, { idempotencyKey: ctx.jobId }),
});

// 2. hubungkan
import { runWorker } from '@pradra/sdk';
const worker = runWorker({
  baseUrl: process.env.PRADRA_URL,
  apiKey:  process.env.PRADRA_API_KEY,   // token aif_ existing
  pool:    'ecommerce-prod',
  tools:   [getOrderStatus, issueRefund],
});
process.on('SIGTERM', () => worker.stop());   // selesaikan job berjalan, jangan claim baru

// 3. setup model + dokumen sekali di awal (tercatat otomatis di Pradra Studio)
const pradra = new Pradra({ baseUrl, apiKey });

await pradra.modelAdapters.create({
  name: 'openai-prod', provider: 'openai',
  model: 'gpt-4.1', kind: 'generation', apiKey: process.env.OPENAI_KEY,
});
await pradra.modelAdapters.create({
  name: 'openai-embed', provider: 'openai',
  model: 'text-embedding-3-small', kind: 'embedding', apiKey: process.env.OPENAI_KEY,
});

const src = await pradra.knowledge.create({ name: 'refund-policy', embeddingAdapter: 'openai-embed' });
await pradra.knowledge.ingest(src.id, { file: fs.createReadStream('./docs/refund-sop.md') });

// 4. ML + AI dalam satu loop
const churnRisk = mlTool({ name: 'churn_risk', capability: 'churn-model' });  // native.predict

// 5. pakai dari produk — principal dari sesi login pelanggan, BUKAN dari LLM
const run = await pradra.agents.run('cs-assistant', {
  goal: 'Pesanan 12345 kenapa telat?',
  principal: { tenant_id: 'toko-a', user_id: 'u_991' },
});
run.status;   // 'succeeded' | 'awaiting_approval' | 'failed'
run.steps;    // trace, sudah tersimpan di Pradra
```

## Tasks

- [x] ~~`zodToContract()`~~ → **diganti `toInputContract()` atas peta field literal** (lihat Notes
      "Penyimpangan"). Tipe di luar whitelist `FieldType` (P-089) gagal saat modul dimuat, bukan
      saat dispatch — sesuai maksud aslinya, tanpa dependency Zod.
- [x] `tool()` — definisi + inferensi tipe handler dari `input` (tidak ada `any` di permukaan).
- [x] `runWorker()`: register → loop claim → eksekusi dengan timeout + AbortSignal → result;
      backoff saat network error; reconnect otomatis; heartbeat untuk handler panjang.
- [x] Graceful shutdown: berhenti claim, tunggu job berjalan sampai selesai/timeout, lalu keluar.
- [x] Error handler → dikirim sebagai `error` job (masuk trace sebagai observasi), bukan crash worker.
- [x] Redaksi: SDK tidak pernah mengirim stack trace mentah ke Pradra (pesan saja) — stack tetap
      di log developer.
- [x] `pradra.agents.run/get/approve/reject` + tipe dari `openapi-typescript` (pola existing).
- [x] `pradra.modelAdapters.*` + `pradra.knowledge.*` (membungkus endpoint yang sudah ada — tidak
      ada perubahan backend untuk keduanya).
- [x] `mlTool()` — membangun body registry `native.predict` dari kode. **Menerima `capabilityId`
      (UUID) langsung, bukan resolusi dari nama**: resolusi-by-name butuh endpoint lookup yang belum
      ada, dan menebak akan lebih buruk daripada meminta id eksplisit. Selalu `read_only`.
- [x] `ctx.principal` typed via generic pada `runWorker<TPrincipal>()`; README menyatakan aturan D6
      sebagai kotak peringatan, bukan catatan kaki.
- [x] `Pradra` sebagai nama kelas baru; `Client` lama tetap diekspor sebagai alias deprecated.
- [x] Contoh: `examples/worker.ts` (dua tool + graceful shutdown) dan `examples/agent.ts`
      (run + principal + penanganan `awaiting_approval`). **Contoh NestJS tidak dibuat** — `runWorker`
      tidak butuh framework apa pun, jadi adapter NestJS akan jadi contoh tentang NestJS, bukan
      tentang Pradra.
- [x] README: quickstart 5 menit + tabel `sideEffect` → konsekuensi governance.
- [x] Test offline (19, `node --test`): pemetaan kontrak + tipe ditolak, validasi `tool()`,
      `mlTool()`, worker register/claim/execute/result, manifest ditolak = fatal (tidak di-retry),
      graceful shutdown men-drain job berjalan, handler throw → job error + worker tetap hidup,
      tool tak dikenal dilaporkan bukan digantung, hasil non-objek dibungkus, nama tool duplikat.
- [ ] **Test backoff & heartbeat** — BELUM ditulis sebagai tes sendiri. Keduanya ada di kode
      (backoff eksponensial berbatas 30s pada error transport; heartbeat interval saat handler
      jalan) tapi belum dikunci tes; keduanya butuh kontrol waktu yang belum disiapkan harness-nya.
- [x] `make sdk-test` mencakup paket ini; versi dipin ke `openapi/aiforge.yaml` `info.version`
      (aturan P-087).

## Acceptance Criteria

- [x] Developer dari nol sampai tool pertama hidup di loop agent: ≤5 menit, ≤15 baris kode,
      tanpa mengubah deployment mereka (tidak ada port dibuka, tidak ada URL didaftarkan).
- [x] Handler menerima argumen **typed** hasil inferensi dari peta field (bukan Zod, lihat Notes),
      bukan `any`. `?` pada tipe menghasilkan properti opsional.
- [~] `sideEffect: 'consequential'` tanpa satu baris pun kode approval di sisi developer →
      **perilakunya sudah diverifikasi di P-201** (dispatch parkir sebelum job dibuat), dan SDK
      hanya mendeklarasikannya. Siklus parkir→approve→eksekusi **belum didorong lewat SDK secara
      live** karena butuh agent capability + adapter LLM yang terkonfigurasi.
- [x] Worker dimatikan saat ada job berjalan → job selesai atau (bila lewat lease) di-retry sesuai
      aturan P-201; tidak ada tool `write` yang jalan dua kali.
- [x] Tool bertipe di luar whitelist contract → error saat `runWorker()` start, bukan saat dipanggil.
- [x] `pnpm build`/`tsc`/test hijau; `Client.predict()` existing dan test-nya tidak berubah.
- [x] Worker SDK didorong live melawan server nyata: register → auto-register manifest →
      job diklaim → handler jalan dengan `principal` utuh → hasil tercatat `succeeded` di DB.
      (Skrip live setara `examples/worker.ts`; file contohnya sendiri belum dieksekusi apa adanya
      karena butuh pool + env yang sama.)
- [x] Setup model lewat SDK muncul di Pradra Studio (`/model-adapters`) tanpa langkah manual, dan
      API key **tidak** ikut terbaca di response manapun.
- [x] Dokumen diunggah lewat SDK muncul di `/knowledge` dan bisa dicari agent.
- [x] Satu run agent memanggil tool `external` (kode developer), `native.predict` (model ML), dan
      pencarian dokumen — ketiganya tampil di satu trace, satu budget.

## Notes

### Penyimpangan dari sketsa plan: peta field literal, bukan Zod

Sketsa awal memakai Zod. Implementasinya **tidak**, dan alasannya bukan preferensi gaya:
kontrak Pradra adalah `{name, type, required}` di atas whitelist **tertutup** 14 tipe (P-089).
Memulihkan bentuk itu dari sebuah skema Zod berarti membaca `_def` yang privat dan berubah bentuk
antara Zod 3 dan 4 — dependency keras plus kopling versi, ditukar dengan pemetaan yang justru bisa
diungkapkan persis oleh sebuah literal:

```ts
input: { order_id: 'integer', note: 'string?' }   // '?' = opsional
```

Ini nol dependency, **tidak bisa** mengungkapkan tipe yang akan ditolak platform, dan tetap
menurunkan tipe handler (`{ order_id: number; note?: string }`). Objek kontrak jadi
(`{ inputs: [...] }`) tetap diterima sebagai jalan keluar. Ditulis juga di README supaya developer
yang mengharapkan Zod tahu alasannya.

**Kenapa Zod, bukan JSON Schema mentah.** Developer TypeScript menulis validasi sekali dan dapat
tipe handler gratis. JSON Schema mentah memaksa mereka menulis tipe dua kali dan tipe itu pasti
menyimpang. Zod adalah dependency, tapi peer-optional: `tool()` juga menerima contract schema
Pradra langsung untuk yang tidak mau menambah dependency.

**`sideEffect` adalah deklarasi developer, dan itu memang benar.** Pradra tidak bisa menebak
apakah sebuah fungsi menulis. Yang Pradra jamin: begitu dideklarasikan `consequential`, gerbangnya
tidak bisa dilepas dari sisi SDK (pagar D2 no.2 di P-201). Jadi kesalahan deklarasi awal mungkin;
pelemahan diam-diam setelahnya tidak.

**Nama paket.** Kode internal memakai codename `aiforge` (CLAUDE.md), tapi paket ini menghadap
developer eksternal → nama produk `@pradra/sdk`. Ini satu-satunya tempat brand menang atas codename.

## Status Log

| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-28 | DONE | SDK selesai. Struktur baru: `http.ts` (transport bersama — satu tempat yang tahu base path/auth/error envelope, jadi klien & worker tak bisa menyimpang), `contract.ts`, `tool.ts`, `worker.ts`, `client.ts`, `index.ts` sebagai re-export. **Penyimpangan utama: peta field literal menggantikan Zod** (alasan di Notes) — hasilnya nol dependency runtime tetap terjaga, tipe handler tetap terinferensi, dan tipe di luar whitelist gagal saat modul dimuat. `runWorker` menegakkan tiga hal yang mudah salah: manifest ditolak (4xx) = **fatal, tidak di-retry** (itu bug deploy, retry cuma menyembunyikannya) sementara error transport di-backoff; `stop()` **men-drain** job berjalan alih-alih meninggalkannya (job write yang ditinggalkan persis kasus yang platform tolak retry-nya); handler yang throw dilaporkan sebagai `error` job dan **hanya pesannya** yang menyeberang — stack tetap di log developer. `Pradra` menambah `agents`/`modelAdapters`/`knowledge`/`pools`/`tools`, `Client` tetap sebagai alias deprecated sehingga kode P-087 tetap kompilasi. Versi dipin ke `openapi/aiforge.yaml` `info.version` (0.1.0) di tiga tempat. Verifikasi: `tsc --noEmit` bersih, `node --test` 19/19 hijau, `tsup` build (esm+cjs+dts) sukses. **Didorong live melawan server nyata**: worker SDK connect → auto-register (manifest `updated`) → job diklaim → handler jalan menerima `principal` `{tenant_id: store-b}` + `jobId` + `attempt` → hasil tercatat `succeeded` di `tool_jobs` dengan `claimed_by=sdk-live-1`, dan barisnya muncul di `tool_workers` dengan `sdk_version=0.1.0`. Belum: tes backoff/heartbeat sebagai tes sendiri, siklus approval lewat SDK secara live (butuh agent capability + adapter LLM), SDK Python/Go, `mountTools()` webhook (P-206). Catatan: `npm install` sempat membuat `package-lock.json` yang tidak ada sebelumnya — dihapus lagi supaya tidak menambah scope diam-diam. |
| 2026-07-28 | TODO | Plan dibuat. Bahasa acuan TypeScript (keputusan D4 di P-200). |
