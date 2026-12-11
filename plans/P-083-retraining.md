# P-083 — Retraining

- Milestone: M8
- Status: DONE
- Dependencies: P-082, P-040
- Doc Ref: docs/17-retraining.md
- Started: 2026-07-10
- Finished: 2026-07-10

## Goal
Retraining manual & scheduled, termasuk drift-triggered.

## Scope
In:
- retraining policies (manual trigger, scheduled cron, drift-triggered)
- reuse training pipeline (P-040)
- auto-evaluate + acceptance gate
- promote jika pass
Out:
- multi-armed bandit model selection

## Tasks
- [x] policy table (manual/schedule/drift)
- [x] scheduler retraining
- [x] trigger integration (drift event dari P-082)
- [x] auto-evaluate + acceptance gate
- [x] auto-promote on pass
- [x] tests

## Acceptance Criteria
- [x] manual retrain works
- [x] scheduled runs
- [x] drift-triggered berfungsi
- [x] auto-promote saat pass gate

## Notes
Acceptance gate reuse dari P-050/P-052.

Implementation:

- **Module.** `internal/modules/retraining/` (the P-001 skeleton is now real):
  `model.go`, `validate.go`, `ports.go`, `repository.go`, `service.go`,
  `http.go`. Cross-module adapters live in `cmd/aiforge/retraining_adapters.go`
  rather than bloating `main.go`.
- **Migration `0024_retraining`.** `retraining_policies` (one per capability,
  unique on `capability_id`, soft-deleted) and `retraining_runs` (append-only
  history; a run is the audit trail of an automatic production change, so failed
  and rejected runs are kept — docs/17 "Retain Failed Runs"). `finished_at` is
  stamped by the UPDATE itself exactly when the status becomes terminal, so the
  invariant lives in the DB rather than in every caller.
- **No second pipeline.** A run submits the same `training.Submit`, registers the
  same `model_registry.RegisterCandidate`, runs the same `evaluation.Submit`, and
  promotes via `model_registry.Publish` → `Activate`. Publish re-runs the P-051
  acceptance gate underneath, so even if this module's own gate were wrong,
  automation still cannot ship a model the gate rejects. That is the whole reason
  promotion was not reimplemented here.
- **Retraining changes the data, not the configuration.** A run reproduces the
  active model's algorithm and hyperparameters (read from its experiment) and
  pins the *newest version of the same feature set*, so a dataset refreshed since
  the last training is actually used while the candidate stays comparable to what
  it would replace.

Safety controls (docs/17), all enforced in `Service.gate`/`Trigger`:

- **`min_interval` cooldown** between runs of *any* trigger. `force` skips it and
  is refused for anything but a manual trigger — an automatic trigger that can
  wave away its own cooldown does not have one. A capability with no policy uses
  the 24h default: unconfigured is not unprotected.
- **One run at a time** per capability. Two concurrent runs would race to
  register candidates off the same feature set version and could both promote.
  `awaiting_approval` deliberately does *not* count as in-flight, or a candidate
  parked for a human would wedge the capability's automation forever.
- **Acceptance criteria** — the P-051 gate. A failing candidate is `rejected`.
- **Comparison against the active model** on the first acceptance rule's metric,
  whose operator gives the direction (`>=`/`>` → higher is better, `<=`/`<` →
  lower). Without it, quality erodes one merely-passing candidate at a time
  (docs/17 "Compare Against the Active Version"). Skipped when there are no
  criteria (no defined notion of "better") or when the active model was never
  evaluated (the first retrain of an old model must not be blocked by a
  comparison it cannot make).
- **`max_auto_promotions`** — a rolling 24h budget on promotions no human
  approved. Checked *last*, so a candidate that would have been rejected anyway
  cannot consume it. Exceeding it parks the candidate rather than discarding it:
  the work is done and a human can still ship it. A human-approved promotion
  carries `approved_by` and is excluded — the budget bounds automation, not
  owners.
- **`approval_mode`** defaults to `approval_required`, which parks a passing
  candidate instead of changing production silently (docs/17: start manual,
  automate gradually).

Deliberate distinctions the statuses encode:

- `rejected` ≠ `failed`. A candidate that lost a gate left the active version
  untouched; the safety controls worked. `failed` means a pipeline stage errored.
- `awaiting_approval` is not terminal, so `finished_at` stays NULL for it.
- Approval **re-runs** the acceptance check rather than trusting the one stored
  when the run finished: the evaluation report or the capability's criteria may
  have changed while the candidate waited. A candidate that no longer passes is
  rejected at approval time, not promoted.

Drift integration (P-082): the sweep reads `drift_runs` through
`monitoring.DriftService.LatestRun`, resolved from the capability's production
deployment (drift is scored per deployment, a policy is attached to a
capability). Only a **succeeded** drift run carries a score — a `skipped` run
means too little traffic to compare and must never be read as a 0. A drift score
older than the policy's `last_run_at` is stale evidence (it already fired that
run) and does not refire once the cooldown lapses.

Other things worth knowing:

- `ai_capability.NumericMetric` is now exported. The acceptance gate is no longer
  the only reader of an evaluation report — retraining compares candidate against
  active on the same metric, and both must agree on what counts as a number.
- Durations cross the API as seconds and the DB as `interval`
  (`make_interval(secs => …)` / `EXTRACT(EPOCH …)`). A `time.Duration` field
  would marshal as nanoseconds, and no Go code parses a Postgres interval string.
- `AIFORGE_RETRAINING_SWEEP_INTERVAL` (default 5m) drives the sweep; `0` disables
  it while leaving the manual trigger and the approval endpoints working.

Bugs hit and fixed while building:

- `max_auto_promotions: 0` — "never auto-promote" — was silently rebuilt into the
  default of 2, because `Normalize()` read a plain `0` as "unset". Fixed at the
  source by making the field a `*int` on the upsert input, not by special-casing
  it in the HTTP layer. A zero budget then needs no special case anywhere: the
  gate parks the candidate because `used(0) >= max(0)`. Both the HTTP and the
  service test for this were confirmed to fail against the old behaviour.
- `approved_by` has an FK to `users(id)`; the first integration test approved with
  a random UUID and hit the constraint. The test now seeds a real user — which is
  the point of the FK.

Verification:

- Unit tests (`service_test.go`) cover every safety control, plus the pipeline
  happy path, both failure paths, and the scheduler/drift sweeps. **Mutation-checked:**
  disabling the compare-to-active gate, ignoring the promotion budget, letting
  approval trust the stored acceptance check, and treating `max_auto_promotions:0`
  as unset each make the corresponding test fail. A test that cannot fail is not
  a test.
- HTTP tests: 202 on trigger, 409 for the cooldown, 422 with `details[]` for a
  zero cooldown and for an armed schedule with no interval, principal recorded on
  approve, 400 on malformed UUIDs, 503 when unwired.
- DB integration tests against real Postgres: policy upsert idempotency per
  capability, interval↔seconds round trip (and NULL for an absent schedule),
  `ListDuePolicies` arming/time/soft-delete semantics, `finished_at` stamped once
  and only on terminal statuses, `awaiting_approval` not blocking new runs, and
  the budget excluding human-approved promotions. Migration verified `up`,
  `down 1`, `up`.
- `make openapi-lint` passes; `go build`, `go vet`, `gofmt` clean.

Not done here (deliberate, out of scope):

- The notifier is a logger. docs/17 wants the capability owner notified on every
  automatic action; the interface (`retraining.Notifier`) exists and a real
  channel (email/chat) is post-MVP.
- Schedules are fixed-interval only. Cron and calendar expressions widen the
  `schedule_interval` column, they do not need a new table.
- Rollback on regression (docs/17 "Automate Safe Responses") stays with P-082's
  alerting and the existing `model_registry.Rollback`; nothing here auto-rolls-back.
- No end-to-end run against a live training runtime: the pipeline was exercised
  against fakes at the port boundaries, not against Python. The adapters that
  bind those ports to the real services are thin, but they are unproven in a
  live process — drive one before trusting `approval_mode: automatic` in anger.

No UI. `approval_mode` defaults to `approval_required`, and nothing in the
product can approve a parked candidate — retraining is `curl`-only until
**P-112 (Retraining UI)** ships.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-10 | DONE | Manual/scheduled/drift triggers, per-capability policy with cooldown + promotion budget + approval mode, orchestration over the existing training→evaluation→acceptance→promotion pipeline, auto-promote on pass. Safety controls mutation-tested; DB integration tests against real Postgres. Not yet driven end-to-end against a live Python training runtime. |
