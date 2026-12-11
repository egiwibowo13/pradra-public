# Future Enhancement — Generative AI Operating Model (SaaS & On-Prem)

**Stage:** 3 (v3.0) · **Extends:** [`05-generative-ai.md`](05-generative-ai.md) · **Status:** Direction + decision record, not committed

## Tujuan dokumen

`05-generative-ai.md` menetapkan *arsitektur* generative (capability types, adapter, prompt, RAG, evaluation, cost). Dokumen ini mematangkan **operating model / proses bisnis** di baliknya — keputusan yang bukan tentang kode, tapi tentang cara platform dijual dan dijalankan: model apa yang dipakai, di mana komputasi jalan, di mana data berada, dan bagaimana fine-tuning masuk tanpa memaksa kita memiliki GPU.

Semua keputusan di sini memetakan ke modul yang **sudah dibangun sebagai control plane** — `modeladapter` (P-140), `generative` (P-141/142), `knowledge` (P-143), `finetune` (P-144), `budget` (P-145), `secretstore` (P-148). Dokumen ini mengunci arah + urutan, dan mendefinisikan apa yang **dinyalakan sekarang** vs **didormankan** (bukan dihapus).

---

## 1. Keputusan inti: dua mode, satu codebase

Platform berjalan dalam **dua mode deployment**, bukan dua produk. Modul, governance, dan lifecycle **identik**. Yang berbeda hanya tiga hal: adapter menunjuk ke mana, training runtime jalan di mana, dan siapa yang mengoperasikan. **Mode adalah pilihan deployment/config — bukan fork kode.**

| | **SaaS** | **On-Prem (BYO-GPU)** |
| --- | --- | --- |
| Deployment | Pradra host control plane | User deploy di infra sendiri |
| GPU | Provider (LLM API + fine-tune GPU sewaan) | **GPU user** |
| Data | Keluar org (ke provider) | **Tetap di premises user — aman penuh** |
| Peran Pradra | **Manage / kelola** | Kirim software + support |
| Fine-tune | Provider API / GPU sewaan | GPU user on-prem |
| Serving open-weight | Opsional (endpoint sewaan/user) | **vLLM di GPU user** |
| Segmen | Umum, onboard cepat | Regulated / sensitif, deal lambat |

**Prinsip yang menyatukan keduanya: Pradra tidak pernah memiliki GPU.** Di SaaS, komputasi generatif ada di provider. Di on-prem, GPU milik user. Pradra menjual **software + governance + lifecycle**, bukan compute. Ini menghindari CAPEX GPU dan kompetisi langsung dengan NVIDIA/AWS/hyperscaler — yang bukan medan kita.

### Kenapa satu codebase, bukan dua

"GPU siapa" dan "jalan di mana" adalah **config**, bukan logika. Seam-nya sudah ada:

- `modeladapter` (P-140) — adapter `anthropic`/`openai`/`selfhosted`, `BaseURL` bisa di-override. SaaS → API provider publik. On-prem → endpoint vLLM user.
- `finetune.Runner` (P-144) — `SelfHostedRunner` (HTTP ke training runtime) + `ProviderRunner` (submit+poll backend eksternal). SaaS → GPU sewaan/provider. On-prem → GPU user. Bedanya cuma `AIFORGE_TRAINING_RUNTIME_URL` / backend yang di-inject.

Mem-fork kode per mode = utang teknis. Arsitektur **sekarang** harus sadar dua mode agar tidak fork belakangan.

---

## 2. Sourcing model — semua dari luar, kita tidak menyediakan model

Di kedua mode, Pradra **tidak menyediakan model sendiri**. Model berasal dari:

| Kelas | SaaS | On-Prem | Cara masuk |
| --- | --- | --- | --- |
| Provider tertutup (Claude, GPT, Gemini, DeepSeek) | ✅ | ✅ (jika boleh keluar) | Adapter `anthropic`/`openai`; DeepSeek via `openai`+`BaseURL` |
| Open-weight self-hosted (Llama/Qwen/Mistral) | opsional (endpoint sewaan) | ✅ (vLLM GPU user) | Adapter `openai`+`BaseURL` ke endpoint vLLM/Ollama |

**Catatan implementasi (`internal/modules/modeladapter/providers.go`):** ada dua kontrak berbeda. Provider `selfhosted` memanggil `/generate`+`/embed` (kontrak runtime Pradra sendiri); provider `openai` memanggil `/v1/chat/completions` dengan `BaseURL` override. **vLLM dan Ollama sama-sama OpenAI-compatible → keduanya masuk lewat provider `openai` + `BaseURL`, tanpa adapter baru.** vLLM untuk produksi (throughput, multi-LoRA), Ollama untuk dev/demo.

**Gap yang tercatat:** belum ada adapter native `gemini` (hanya `anthropic`/`openai`/`selfhosted`). Gemini bisa masuk sementara via endpoint OpenAI-compatible-nya, atau butuh adapter kecil — putuskan saat step 1 dibangun.

Setiap capability **pin exact model identifier** per versi (P-140) — provider diam-diam upgrade model = pelanggaran lineage, sudah ditegakkan.

---

## 3. Fine-tuning — satu abstraksi, tiga backend

Fine-tuning **tidak memaksa Pradra punya GPU.** Satu abstraksi `Runner`, tiga backend, dipilih per-capability berdasar kebijakan data org:

| Backend | GPU milik | Data aman? | Untuk siapa | Mode |
| --- | --- | --- | --- | --- |
| **GPU user on-prem** | user | ✅ penuh — data tak keluar | data sensitif / regulated | On-prem |
| **GPU sewaan** (Together / Modal / Replicate / RunPod) | pihak ketiga | ⚠️ data naik ke penyedia GPU | non-sensitif, tak mau ops | SaaS |
| **Provider API** (OpenAI / Gemini) | provider | ⚠️ data naik ke provider | non-sensitif, termudah | SaaS |

**Koreksi premis penting:** OpenAI & Gemini **menyediakan** fine-tuning API (jalan di infra mereka, hasil = model ID). Anthropic praktis **tidak** (kecuali Haiku via Bedrock, terbatas — anggap tidak tersedia). Jadi jalur provider dipakai bila tersedia; jalur GPU (user/sewaan) adalah fallback universal yang selalu ada.

**Metode:** LoRA / QLoRA. Default **QLoRA-first** agar muat GPU sederhana — satu kartu 24GB bisa tune model 7–13B, menurunkan bar GPU user on-prem (jangan paksa punya cluster).

**Output:**
- GPU (user/sewaan) → **file adapter LoRA** (MB, bukan model chat mandiri) + experiment record. Disajikan via **vLLM multi-LoRA** (base dimuat sekali, adapter ditempel). Bukan Ollama untuk serving produksi.
- Provider API → **model ID** provider; tak ada bobot yang dipegang.

**Data fine-tune** diambil dari lineage yang sudah ada — dataset version (P-030) / prediction history yang dikurasi. Tidak membangun pipeline data baru.

**Governance tidak berubah:** hasil fine-tune (jalur mana pun) → golden-set eval (P-142) → acceptance gate (P-051) → registry → served. Fine-tune yang gagal golden-set **tidak bisa publish**. Rollback = re-pin (`capability_model_pins`), bukan re-fine-tune. **Tidak ada pipeline promosi kedua.**

**Kapan fine-tune benar-benar dibutuhkan:** jarang. Prompt bagus + RAG mengalahkan fine-tune di ~90% kasus. Fine-tune menang hanya untuk format/gaya output sangat spesifik, domain sempit, atau menekan biaya di volume besar. Fine-tune **≠ menambah pengetahuan** — itu RAG. Karena itu fine-tune diletakkan paling belakang: bukan karena sulit, tapi karena paling jarang benar-benar perlu.

---

## 4. RAG — pembeda strategis, bukan sekadar step tambahan

RAG (P-143) kompatibel dengan kedua mode: embedding via provider (SaaS) atau vLLM user (on-prem); pgvector jalan di Postgres platform (extension DB, bukan "host model"). RAG adalah cara **menambah pengetahuan** org ke jawaban — dan alasan utama customer tak cukup pakai ChatGPT langsung. Diletakkan setelah dasar prompt terbukti (step 3), tapi bernilai tinggi.

---

## 5. Pembeda bisnis — kenapa kita bukan router biasa

Sebagai **router generative murni**, Pradra tidak berbeda dari OpenRouter/Portkey/LangChain/Dify. Pembeda **bukan** di generative-nya, dan **bukan** di host-model/fine-tune (itu compute, medan hyperscaler). Pembeda ada di posisi generative **di dalam** platform:

1. **Satu lifecycle, dua jenis model.** Generative = satu tipe capability di samping ML klasik (LightGBM/XGBoost). Konsumen panggil `POST /predict/{capability}` — tak tahu di baliknya LLM atau classifier. Prompt & LightGBM lewat gate, registry, monitoring, contract yang **sama**. Router LLM tak punya ML terlatih; platform ML (SageMaker/Vertex) governance generatifnya lemah. Yang menyatukan keduanya di bawah satu governance: hampir tak ada.

2. **Hybrid LLM×ML** (`09-llm-ml-hybrid.md`) — extraction LLM → feed model ML; embedding jadi fitur; LLM narasikan prediksi ML (grounded); agent pakai ML sebagai tool. Hanya mungkin kalau punya **kedua sisi**.

3. **Disiplin kontrak & lineage** — prompt wajib lolos golden-set sebelum deploy, budget hard-stop, tiap jawaban tercatat (prompt version + model id + chunk RAG). Jualan ke enterprise/regulated.

**Konsekuensi:** generative harus diposisikan sebagai **perluasan lifecycle ML**, bukan chatbot bolt-on. Kalau diperlakukan sebagai fitur chat berdiri sendiri → jadi komoditas → kalah.

---

## 6. Roadmap step — bangun bertahap

Fokus satu step, selesai, baru lanjut. Mode SaaS dibangun duluan; arsitektur sejak awal sadar dua mode agar tak fork.

| Step | Isi | Mode |
| --- | --- | --- |
| **1** | Generative capability + prompt versioning + provider tertutup (Anthropic/GPT/DeepSeek) + eval golden-set gate + budget + secret (API key) | SaaS |
| **2** | Ollama/vLLM user-hosted (endpoint URL user via adapter `openai`+`BaseURL`) | SaaS/On-prem |
| **3** | RAG (knowledge + pgvector, embedding via provider) | Keduanya |
| **4** | Mode on-prem penuh (Helm P-080 di infra user) + fine-tune GPU user (QLoRA) + serving vLLM multi-LoRA | On-prem |
| **(opsional)** | Fine-tune GPU sewaan (Together/Modal) + provider fine-tune (OpenAI/Gemini) | SaaS |

### Step 1 — yang dinyalakan (paling sederhana)

Per-org feature flag `generative` mengaktifkan **hanya**:
- Generative capability types (`text_generation`/`summarization`/`extraction`/`embedding`) — P-141
- Prompt versioning — P-141
- Adapter provider tertutup: `anthropic`, `openai` (+ DeepSeek via `BaseURL`) — P-140
- Evaluation golden-set + acceptance gate — P-142
- Token/cost + budget — P-145
- Secret (API key) — P-148

Tanpa: fine-tune, RAG, self-hosted serving, Ollama. Step 1 = **prompt + model provider → jawaban terkelola**. Titik.

---

## 7. Strategi hide-not-delete

Yang sudah dibangun (P-140–149) **tidak dihapus** — didormankan lewat feature flag (fasilitas P-120 sudah ada). Alasan: kode teruji + tested, dan migrasi 0028–0036 sudah apply; menghapus tabel = down-migration berisiko. Hide = reversible, murah.

| Sudah dibangun | Step 1 |
| --- | --- |
| Generative capability, prompt (P-141) | **ON** |
| Eval gate (P-142), budget (P-145), secret (P-148) | **ON** |
| Adapter `anthropic`/`openai` (P-140) | **ON** |
| Adapter `selfhosted` (P-140) | dorman — tak muncul di dropdown buat-adapter |
| Fine-tune (P-144) | dorman — route tak di-mount / flag off, nav `/finetune` disembunyikan |
| RAG / knowledge (P-143) | dorman — nav `/knowledge` disembunyikan, route flag off |

Nyalakan bertahap sesuai roadmap; tak ada kode yang dibuang.

---

## 8. Ringkasan keputusan terkunci

| # | Keputusan |
| --- | --- |
| 1 | Dua mode (SaaS + on-prem), **satu codebase**; mode = config, bukan fork |
| 2 | Pradra **tidak pernah punya GPU** — SaaS pakai provider, on-prem pakai GPU user |
| 3 | Model semua dari luar; kita tidak menyediakan/host model sendiri |
| 4 | Ollama/vLLM masuk via adapter `openai`+`BaseURL`, bukan adapter baru |
| 5 | Fine-tune = satu `Runner`, tiga backend (GPU user / GPU sewaan / provider API); data aman hanya di GPU user on-prem |
| 6 | Serving open-weight produksi = **vLLM** (multi-LoRA), bukan Ollama |
| 7 | Governance identik dua mode & semua jalur (gate P-051, budget, lineage) |
| 8 | Pembeda = generative di dalam lifecycle ML + hybrid, **bukan** router / host-model |
| 9 | Bangun bertahap: SaaS provider (step 1) → Ollama/vLLM → RAG → on-prem+fine-tune |
| 10 | Yang sudah dibangun **di-hide, tidak dihapus** |

---

## Related Documents

| Topik | Dokumen |
| --- | --- |
| Arsitektur generative (induk) | `docs/future/05-generative-ai.md` |
| Hybrid LLM × ML | `docs/future/09-llm-ml-hybrid.md` |
| Multi-cloud / on-prem plane | `docs/future/07-multi-cloud.md` |
| Model adapter registry | `plans/P-140-model-adapters.md` |
| Fine-tuning control plane | `plans/P-144-llm-fine-tuning.md` |
| Token/cost & budget | `plans/P-145-token-cost-accounting.md` |
| Secret management | `docs/31-secret-management.md`, `plans/P-148-secret-management.md` |
| Feature flags (mekanisme hide) | `plans/P-120-org-feature-flags.md` |
| Summary | `docs/30-future-enhancement.md` |
