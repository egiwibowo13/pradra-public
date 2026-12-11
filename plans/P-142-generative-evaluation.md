# P-142 — Generative Evaluation & Safety

- Milestone: M11
- Status: Done (backend; OpenAPI/FE open)
- Dependencies: P-141, P-050, P-051
- Doc Ref: docs/future/05-generative-ai.md
- Started: 2026-07-12
- Finished: 2026-07-12

## Goal
Strategi evaluasi generatif (golden set, structural check, LLM-judge, safety metric) yang tetap menghasilkan metrik numerik untuk gate P-051, plus filter konten serving-path.

## Scope
In:
- golden set: input + referensi; exact/fuzzy match (extraction), similarity (generation)
- structural check: % output valid terhadap output contract
- LLM-judge: judge model + rubric versioned
- safety: filter input/output configurable per capability; hit = metrik + log prediction history
- pemisahan template/data (anti prompt-injection): retrieved docs & user input = data, bukan instruksi
- capability tanpa evaluasi tidak bisa publish (rule existing)
Out:
- monitoring drift generatif (ikut P-145/monitoring)
- human labeling loop (P-181)

## Tasks
- [x] golden set storage + runner di evaluation pipeline
- [x] structural & similarity scorers
- [x] LLM-judge runner (judge+rubric versioned)
- [x] content filter serving-path + metrik
- [x] gate P-051 menerima metrik generatif tanpa perubahan bentuk rule
- [x] tests

## Acceptance Criteria
- [x] publish capability generatif diblok gate bila metrik golden set gagal
- [x] judge version tercatat di eval report (anti sirkularitas: golden set = anchor non-LLM)
- [x] filter hit terukur & teraudit, output tersaring tidak sampai konsumen

## Notes
Bentuk gate tidak berubah: rules atas metrik bernama. Mesin promosi P-051/052 untouched.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-12 | Done (backend) | Built inside the `generative` module (not the classic `evaluation` module — that one is bound to `model_registry.Model` + a materialized feature-set CSV, neither of which a prompt-backed capability has). Migration `0030`: `capability_golden_sets` (versioned, one active) + `generative_golden_examples` + `generative_eval_configs` (judge adapter + versioned rubric + content filter, one row/capability) + `generative_eval_runs` (report + judge/rubric snapshot), all scoped by `capability_id` like `capability_prompts`. **Runner** (`eval_service.go` `score`) loops the active golden set through the pinned adapter (P-140, exact model id) and produces NAMED numeric metrics per type: extraction → `structural_valid_rate`/`field_match_rate`/`exact_match_rate`; generation/summarization → `similarity_score` (token-set Jaccard, deterministic non-LLM); embedding → `structural_valid_rate`; all → `safety_flag_rate` + optional `judge_score`; headline `golden_set_score`. Report shape is `{"metrics":{…}}` so the **P-051 gate is literally unchanged** (`ai_capability.AcceptanceCriteria.Check` reads `report["metrics"]`). **Gate hook** in `generative.Service.Activate`: empty criteria pass; criteria + no succeeded run for THAT prompt version → every rule fails (blocked); a low golden-set score → blocked with the failing reason. `AddVersion(activate:true)` is refused when a gate applies (create inactive → evaluate → activate) because a brand-new version has no eval yet. **Anti-circularity:** golden set is the non-LLM anchor; the judge is auxiliary (a judge outage/garbled reply is *skipped*, never scored 0), and the judge model + `rubric_version` are recorded in `report["judge"]`; `rubric_version` bumps only on real rubric text change. **Content filter** (`filter.go`, deterministic case-insensitive regex, validated at save): serving-path input check runs BEFORE the model (blocks + saves an inference), output check withholds flagged text — the consumer gets a fixed `[response withheld by content filter]` + `content_filtered:true`, the prediction service records that safe response to history (audited), and `generative_filter_hits_total{capability_id,stage}` meters it. Filter load failure fails-open (log + serve unfiltered) rather than 500-ing every request. Same compiled filter produces `safety_flag_rate` at eval time. HTTP: golden-set CRUD/activate, eval-config GET/PUT, `POST /evaluations` (synchronous run), list/get runs, `GET /eval-gate`. Wired in `main.go` (`genEvalSvc` + `judgeResolver` wrapper over `modeladapter.Resolve`). Tests: scorers, filter, runner (extraction match/model-error-fails/empty-set-refused/judge/safety), gate (blocks-without-eval/empty-passes/run-then-passes/low-score-blocks), serving filter (withhold output / block input before model / passthrough). **Open:** OpenAPI + FE; `evaluations` run is synchronous (no queue); token/cost accounting still P-141 follow-up; not driven against a live provider or a real Postgres (Docker unavailable in this env — migration validated statically). |
