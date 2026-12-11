# P-144 — LLM Fine-Tuning (Open & Provider)

- Milestone: M11
- Status: Done (control plane; Python fine-tune runtime + live provider backend deferred)
- Dependencies: P-140, P-141, P-142, P-040, P-051
- Doc Ref: docs/future/05-generative-ai.md
- Started: 2026-07-13
- Finished: 2026-07-13

## Goal
Fine-tuning dua jalur — self-hosted (LoRA/QLoRA, bobot milik sendiri) dan provider API (model ID di provider) — lewat lifecycle training existing.

## Scope
In:
- jalur self-hosted: job fine-tune di Training Plane (GPU), artifact adapter weights ke object storage
- jalur provider: submit ke fine-tuning API provider via adapter; artifact = model ID provider
- consent gate per org untuk upload data ke provider: refused by default, persetujuan eksplisit tercatat (seperti license acceptance)
- experiment record kedua jalur (dataset version, hyperparams, provider job ID, cost) → candidate → eval P-142 → gate P-051 → registry
- budget wajib per fine-tune job (pola P-130)
- embedding fine-tuning (open) lewat jalur sama
Out:
- pre-training / continued pre-training
- GPU autoscaling (ops menyusul)

## Tasks
- [x] runtime fine-tune self-hosted — `SelfHostedRunner` posts to the Python training runtime `/fine-tune` and records the returned `artifact_key` + served model id; the Python endpoint itself (transformers/PEFT GPU job) is deferred (contract proven offline)
- [x] adapter fine-tune provider + polling job — `ProviderRunner` submits then polls a `ProviderFineTuner` backend to a terminal status; the modeladapter-backed backend bridge + live provider calls are deferred (poll loop proven offline)
- [x] consent gate + record persetujuan + audit — per-org/provider `finetune_consents`, refused by default, `403` without consent; grant/revoke audited via the standard HTTP middleware
- [x] wiring experiment → candidate → gate (tanpa jalur promosi baru) — the job row IS the experiment record; on success a candidate model adapter is materialized (`CandidateFactory`), then pinned + evaluated + activated through the EXISTING generative flow; no new promotion path
- [x] budget enforcement — a fine-tune draws down the same per-org monthly budget generative inference does (`budget.CheckOrgSpend`/`RecordOrgCost`, P-145)
- [x] tests — offline service + runner unit tests; migration 0034 up/down/up on live Postgres

## Acceptance Criteria
- [x] fine-tune gagal golden set → tidak bisa publish (gate sama dengan LightGBM) — inherited unchanged: the candidate activates through `generative.Service.Activate`, whose P-142 gate reads the golden-set metrics through the unchanged P-051 machinery; fine-tune adds no bypass
- [x] upload data ke provider tanpa consent org → ditolak — `403` at submit, before any runner dispatch (unit-tested)
- [x] rollback = pointer switch registry, bukan re-fine-tune — a fine-tuned model is a model adapter; rollback is a re-pin (capability_model_pins), the existing pointer switch

## Notes
Dua jalur, satu lifecycle. Portabilitas jalur provider terbatas — dinyatakan di experiment record, bukan disembunyikan.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-13 | OpenAPI + FE | `openapi/aiforge.yaml`: `Fine-tuning` tag + 4 paths (`/organizations/{id}/finetune/consents` list/grant, `/consents/{provider}` revoke, `/finetune/jobs` list/submit + `/{jobID}` get) + `FineTune*` schemas, redocly lint-clean, TS types regenerated (`pnpm api:gen`). FE: `web/src/features/finetune/finetune.ts` (API + poll helpers + tests) + `web/src/pages/finetune/FineTuningPage.tsx` — a consents card (grant closed-provider consent / revoke) and a per-capability jobs section (capability picker → jobs table polling to terminal + a submit dialog: path, provider when provider-path, base model, dataset version id, optional JSON hyperparams). Nav entry under Generative AI (`/finetune`, Wand2 icon), route in `App.tsx`. web typecheck + lint (0 errors) + build + full 261-test vitest suite green; not driven in a browser. |
| 2026-07-13 | Done (control plane) | New module `finetune` (migration `0034`: `finetune_consents` + `finetune_jobs`). **Two paths, one lifecycle, no new promotion path.** `Submit` gates in order: validate → tenant boundary (`CapabilitySource.WorkspaceOf`) → **consent** (provider path only, `403` by default) → **budget** (`CostGuard`, shared per-org monthly budget with generative inference via new `budget.CheckOrgSpend`/`RecordOrgCost`) → runner-configured → create job → dispatch in background. `Execute` (exported, sync-testable) resolves the training data ref, runs the path's `Runner`, **books the cost even on failure** (a provider job that failed partway still spent money), records the result model + artifact, and materializes a candidate model adapter (`CandidateFactory`). The job row is the experiment record (dataset version, hyperparams, provider job id, cost, result model). Runners: `SelfHostedRunner` (HTTP→training runtime `/fine-tune`, offline-tested with a fake doer) and `ProviderRunner` (submit + poll a `ProviderFineTuner` to terminal, offline-tested). Consent gate is the data-egress control: uploading to a provider without a recorded org grant is refused (grant recorded like a license acceptance, who/when). The acceptance gate is **inherited, not rebuilt** — the candidate adapter is pinned + evaluated + activated through `generative.Service.Activate`, whose P-142/P-051 gate blocks a model that fails its golden set; rollback = re-pin (`capability_model_pins`), the existing pointer switch. Wired in `main.go`: self-hosted runner (when `AIFORGE_TRAINING_RUNTIME_URL` set) + org budget bridge; routes under `/organizations/{id}/finetune/{consents,jobs}` gated on new `manage:finetune` permission. **Verified:** `go build ./...` + full `go test ./internal/...` green; migration 0034 up/down/up on live Postgres (tables + `manage:finetune` seed). **Deferred** (sibling-consistent): the Python `/fine-tune` GPU endpoint (transformers/PEFT), the modeladapter-backed provider `ProviderFineTuner` bridge + live provider calls (needs a FineTuner-capable adapter impl + creds — provider submits pass consent/budget then `500` "no runner" until wired), the auto `CandidateFactory` wiring in main (result model recorded; operator creates the adapter — factory proven by test), and OpenAPI/FE. Not driven against a live provider or GPU. |
