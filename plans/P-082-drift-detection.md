# P-082 — Drift Detection

- Milestone: M8
- Status: DONE
- Dependencies: P-070
- Doc Ref: docs/16-monitoring.md
- Started: 2026-07-10
- Finished: 2026-07-10

## Goal
Deteksi data & model drift untuk model yang sudah ter-deploy.

## Scope
In:
- drift detection job (compare distribusi input prediksi live vs baseline training)
- PSI/KL untuk features
- model performance drift via periodic eval
- alerts
Out:
- auto-retraining (di P-083)

## Tasks
- [x] baseline store (distribusi training)
- [x] drift job scheduler
- [x] metrics PSI/KL + performance drift
- [x] alert integration dengan P-072
- [x] tests

## Acceptance Criteria
- [x] drift job berjalan
- [x] PSI terhitung
- [x] alert terpicu saat threshold breach

## Notes
Baseline disimpan saat training selesai; drift dievaluasi per deployment.

**Deviation from that note, deliberate:** the baseline is built lazily on the
first drift run for a model, not at training completion. A model's feature set
version pins exactly one dataset version; dataset versions are immutable and are
never hard-deleted, so a baseline built later is identical to one built at
training time — and a model that is never deployed never pays to build one. It
is then cached in `drift_baselines` (unique on `model_id`), so only the first
run reads the training CSV.

Implementation:

- **Module.** Lives in `monitoring` (docs/16 makes drift a Monitoring Service
  responsibility), files `drift_model.go`, `psi.go`, `baseline.go`,
  `drift_repository.go`, `drift_service.go`, `drift_http.go`. The module owned
  no DB before this; it does now.
- **Migration `0023_drift`.** `drift_baselines` (one per model, FK to the
  dataset version with `ON DELETE RESTRICT`) and `drift_runs` (append-only
  evidence behind an alert, so like `prediction_history` it carries
  `deployment_id`/`model_id` as plain indexed columns without FKs).
- **Baseline source is the raw dataset version CSV, not the materialized feature
  set CSV.** The materialized CSV holds label-encoded, scaled values whose
  encoding is chosen per materialization; live prediction inputs arrive as raw
  contract values. Binning the two together would compare integers against
  strings and report encoding as drift. Columns binned = the capability
  contract's declared input fields ∩ the CSV header, plus the target column.
- **PSI/KL.** Numeric columns bin into ≤10 quantile buckets with unbounded outer
  edges (an out-of-range serving value lands in a tail bin rather than being
  dropped); categorical columns keep the top 20 labels and fold the tail into
  `__other__`. Both kinds carry an explicit `__missing__` bin, so a caller that
  stops sending a field, or starts sending nulls, registers as drift.
  Proportions are floored at 1e-6 before the log: without it an empty bin makes
  PSI `+Inf` for any distribution that simply never hit one bucket.
  Severity bands are the conventional PSI reading: low < 0.1 ≤ medium < 0.2 ≤ high.
- **`dataset_drift_score` is the MAX per-feature PSI, not the mean.** Averaging
  across many stable features hides the single feature that collapsed, which is
  the case the alert exists to catch.
- **Model drift** compares the live prediction distribution against the training
  *target column* distribution. The prediction is read out of history under the
  capability contract's primary output field — the serving path stores it there
  alongside a `probabilities` key, so the field name has to come from the
  contract, not be guessed from the shape of the outputs map.
  `ai_capability.PrimaryOutputField` is now the single definition of that name;
  `prediction.primaryOutputField` delegates to it. Model drift can raise a run's
  severity on its own: inputs can look perfectly normal while the outputs
  collapse.
- **Skipped ≠ no drift.** A window holding fewer than `AIFORGE_DRIFT_MIN_SAMPLES`
  (100) succeeded predictions records a run with status `skipped` and no scores.
  A PSI from a handful of rows is noise, and alerting on noise is how a drift
  alert gets muted forever. A failed run is persisted too, on a detached context
  (the common cause of a failed run is a cancelled/timed-out one, and reusing
  that context would drop exactly the record explaining the timeout).
- **Alerting reuses P-072 rather than inventing a channel.** The job publishes
  `drift_dataset_score`, `drift_prediction_score`, `drift_feature_score`,
  `drift_last_run_timestamp_seconds` and `drift_runs_total` on the existing
  registry; `observability/alert-rules.yml` gains `DataDriftHigh` (>0.2,
  warning), `ModelDriftHigh` (>0.2, critical) and `DriftEvaluationStale` (no run
  in 6h). Alertmanager routing, silencing and the webhook receiver apply
  unchanged. **A skipped or failed run deletes its score gauges rather than
  writing 0** — publishing 0 would assert "no drift" on no evidence and resolve
  a real alert the moment a deployment goes quiet. `DriftEvaluationStale` is what
  catches that silence. `for: 2h` exceeds the 1h job interval so a single run
  cannot fire an alert on its own.
- **Scheduler.** In-process ticker (`AIFORGE_DRIFT_INTERVAL`, default 1h) sweeping
  every *running* deployment, one at a time, each under a 5m timeout; one
  deployment's failure is logged and does not abort the sweep. Stopped before the
  DB pool closes at shutdown. Manual trigger: `POST /deployments/{id}/drift-runs`,
  synchronous (bounded work: one cached baseline read + one history window), so
  it returns the run rather than a 202 + job id.
- **New cross-module reads**, both unpaginated and deliberately not exposed over
  HTTP because they cross tenant scoping: `deployment.Service.ListRunning` and
  `prediction.HistoryService.ListSucceededInWindow`. The latter excludes failed
  predictions: a request rejected by contract validation never reached the model,
  so counting it would report drift every time a caller shipped a bad client.
- **Endpoints.** `POST /deployments/{id}/drift-runs` (201),
  `GET /deployments/{id}/drift-runs` (paginated history),
  `GET /deployments/{id}/drift` (latest run; 404 when never evaluated — different
  from "evaluated, no drift"). OpenAPI spec regenerated and `make openapi-lint`
  passes (note: OpenAPI 3.1 dropped `nullable:`; `prediction_drift_score` uses
  `type: [number, "null"]`).

Bugs hit and fixed while building:

- `math.Inf` outer bin edges cannot be marshalled by `encoding/json`, and the
  baseline is stored as jsonb. Bin bounds are `*float64` (nil = unbounded)
  instead. The jsonb round trip is covered by both a unit test and the DB
  integration test.
- First cut of the promtool tests sampled the drift gauges every 10m. Prometheus'
  staleness window is 5m, so the series went stale between samples and every
  `for:` timer reset — the alerts never fired. The test series are 1m apart; the
  real gauges are held in-process and scraped continuously, so this was a test
  artifact, not a rule bug.
- A test asserting PSI > 0 for a "shifted" sample was wrong, not the code: rows
  0..899 against a 0..999 baseline fill exactly nine of ten deciles, so the live
  distribution was identical to the baseline and PSI 0 was correct. Replaced with
  a monotonicity test (bigger shift ⇒ bigger PSI) plus band assertions.

Verification (beyond unit tests):

- `make test-alerts` — `promtool check rules` + `test rules`, 5 rules. The drift
  alerts are asserted to *not* fire inside `for: 2h`, to fire after it, and to
  resolve when the score falls back under the threshold.
- DB integration tests against real Postgres (`AIFORGE_DB_DSN` set): baseline
  jsonb round trip incl. unbounded edges, `ON CONFLICT` idempotency of
  `CreateBaseline` (two runs can race to build the same baseline), run
  list/latest/get, and `prediction_drift_score` storing NULL rather than 0 when
  model drift was not measured. Migration verified `up`, `down 1`, `up`.
- End-to-end against the live stack (Postgres + MinIO + the control plane), with
  the seeded data torn down afterwards:
  - A deployment whose live inputs are out-of-range (`age=99999`) and carry an
    unseen category (`city=medan`) → `201`, `status=succeeded`, `severity=high`,
    `dataset_drift_score=26.53` = the max feature PSI (city), age PSI 12.43.
  - A deployment with **healthy inputs but collapsed outputs** (model answers
    "yes" every time; training target was 25% yes) → input PSI ~7e-05 (low),
    `prediction_drift_score=11.19`, run `severity=high` driven purely by model
    drift. This is the case data drift alone cannot see.
  - A deployment with 5 predictions in the window → `status=skipped`, no scores,
    and **no** `drift_dataset_score` gauge published — only `drift_runs_total{status="skipped"}`
    and `drift_last_run_timestamp_seconds`.
  - `drift_baselines` held exactly one row per model after repeated runs
    (baseline caching), and `/metrics` exposed all five gauge families.

Pre-existing bug found while verifying this plan end-to-end, fixed in its own
commit landed *ahead* of the drift work (`fix: collapse HTTP route metric label
to the chi pattern`): the Prometheus HTTP middleware in
`internal/pkg/observability/metrics.go` computed its `route` label *before*
`next.ServeHTTP`. chi only fills the RouteContext's pattern while it routes, so
the pattern was always empty there and the label fell back to the raw URL path —
every parameterized route emitted one time series per UUID, unbounded in both
the Go registry and Prometheus. It predates this plan (P-005/P-070) and affected
every module; the drift endpoints would have added three more parameterized
routes to it. The label is now read after the inner handler runs, and an
unmatched request reports `route="unmatched"` rather than minting a label value
from an arbitrary path (a 404 scan could otherwise grow the registry at will).
Both behaviours are pinned by tests in `metrics_test.go` that were confirmed to
fail against the old code.

No UI. The drift scores are only reachable via the API or Postgres; the screen
is **P-111 (Drift Monitoring UI)**.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-10 | DONE | PSI/KL drift vs training baseline (raw dataset version CSV), model drift vs target distribution, lazy cached baselines, hourly in-process sweep + manual trigger, Prometheus gauges wired into the P-072 alert rules (fire/resolve verified by promtool). DB integration tests + end-to-end run against the live stack: data drift, model-drift-with-clean-inputs, and the skipped-run path all confirmed. |
