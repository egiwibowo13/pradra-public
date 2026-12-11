// Package retraining implements retraining (P-083): manual, scheduled, and
// drift-triggered production of a new model version for an existing capability.
//
// Retraining has no pipeline of its own. A run submits the same training job,
// registers the same candidate model, and passes through the same P-050/P-052
// evaluation and acceptance gate as a hand-driven training — retraining adds
// triggers, safety controls and orchestration, nothing else (docs/17). That is
// what makes an automatically promoted model indistinguishable from one a human
// shipped, and what stops automation from becoming a way around the gate.
//
// The safety controls are the point of the module, not decoration:
//
//   - min_interval — a cooldown between runs of any trigger. A flapping drift
//     score would otherwise retrain in a loop.
//   - acceptance criteria — the P-051 gate. A failing candidate is never
//     promoted, and Publish enforces this again underneath, so a bug here
//     cannot ship a model the gate rejects.
//   - comparison against the active model — a candidate must beat the version
//     it replaces on the primary acceptance metric, not merely clear an
//     absolute threshold, or quality erodes one passing candidate at a time.
//   - max_auto_promotions — a rolling 24h budget on promotions no human
//     approved.
//   - approval_mode — the default parks a passing candidate for an owner
//     instead of changing production silently.
//
// A candidate that loses any of these is `rejected`, not `failed`: the active
// version is untouched and the safety controls did their job. Runs are retained
// either way, because a failed run is evidence (docs/17).
package retraining
