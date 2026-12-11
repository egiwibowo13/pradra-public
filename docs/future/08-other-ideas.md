# Future Enhancement — Other Tracked Ideas

**Stage:** Unstaged · **Summary:** `docs/30-future-enhancement.md` · **Status:** Tracked for consideration; less mature than the staged enhancements

These ideas are not yet assigned to a product stage. Each section records enough design intent that a future plan can start from something, plus what already exists on the platform that it would build on.

---

# Feature Store

**Idea:** online and offline feature serving with consistency guarantees — features computed once, served identically to training jobs (offline) and live predictions (online).

**Builds on:** the platform already has the hard half of the philosophy: feature set versions with a `transform_program` replayed identically at train and serve time (P-088), and the frozen-vs-live `reference_time` asymmetry. A feature store generalizes this from "recompute per request" to "precompute and look up."

**Design intent:**

* Offline store = the existing materialized feature set CSVs in object storage, formalized with point-in-time-correct retrieval.
* Online store = Redis (already in the stack) keyed by entity ID, populated by materialization jobs.
* The consistency guarantee is the product: one feature definition, two serving paths, provably identical values. Any design that lets online and offline definitions diverge recreates training-serving skew with extra steps.

**Open question:** entity modeling — the platform currently has no first-class "entity" (customer, asset) concept; a feature store needs one.

---

# Data Labeling

**Idea:** built-in labeling workflows so ground-truth feedback can be collected and fed back into evaluation and retraining.

**Builds on:** prediction history (P-063) already stores every prediction's inputs and outputs — that is the natural labeling queue. Quality-metric monitoring (`docs/16`) is explicitly blocked on labeled feedback today.

**Design intent:**

* Labeling task = a sample of prediction-history rows (or dataset rows) + a label schema derived from the capability's output contract.
* Assignment, progress tracking, and inter-annotator agreement per task; labels are versioned and lineage-tracked like everything else.
* Labeled sets become: (a) evaluation datasets for live-accuracy monitoring, and (b) new dataset versions for retraining — closing the loop that P-083 left open at "the notifier is a logger."

---

# Model Explainability

**Idea:** built-in explanations for predictions — global (which features drive this model) and local (why this prediction).

**Builds on:** the algorithm portfolio is tree-heavy (LightGBM default, XGBoost), where SHAP-style attribution is cheap and well-understood. Feature importance already exists per experiment.

**Design intent:**

* Global explanations computed at training time and stored with the experiment/evaluation report — approvers see them at the acceptance gate.
* Local explanations on demand: `GET /api/v1/predictions/{id}/explanation`, computed in the Python runtime against the stored inputs from prediction history.
* Explanations reference **contract input fields**, not encoded internal features — the P-082 lesson (raw contract values vs materialized encodings) applies: users think in contract fields.

---

# Bias and Fairness Monitoring

**Idea:** continuous fairness tracking alongside accuracy — per-segment performance, not just aggregates.

**Builds on:** the drift machinery (P-082) is the template: scheduled runs over prediction history vs a baseline, gauges + alert rules (P-072), and the hard-won rule that **insufficient evidence is `skipped`, never a good score**.

**Design intent:**

* The org declares sensitive/segment attributes per capability (they must be contract input fields or dataset columns).
* Fairness runs compute per-segment metrics (selection rate, error-rate parity) against labeled feedback where available, prediction distributions otherwise.
* Thresholds live in alert rules like drift; violations page a human — the platform surfaces disparity, humans judge it.
* Segment attributes are sensitive data: access-controlled, never in logs, per-segment counts suppressed below a minimum group size (small groups both destabilize metrics and risk re-identification).

---

# Cost Management

**Idea:** per-capability cost tracking and budgets across training, serving, storage, and (later) LLM/agent spend.

**Builds on:** experiments record training duration/resources; prediction history records call volume; Stage 3/4 designs (`05`, `06`) already mandate token/cost accounting. This idea unifies them.

**Design intent:**

* A cost ledger: metered events (training minutes, prediction calls, storage bytes, tokens) attributed to capability → solution → workspace → org.
* Budgets at org and capability level; soft alerts then hard `429 RATE_LIMITED` stops, same envelope as everywhere.
* Dashboards ride the existing Grafana stack; the guiding question "what business problem am I solving" gets its missing half — "and what does it cost."

---

# Real-Time Streaming Predictions

**Idea:** predictions over streaming inputs (Kafka/NATS subjects), not just REST calls.

**Builds on:** NATS JetStream is already the queue; batch prediction (P-081) already solved snapshotting, chunked runtime scoring (`/predict-batch`), and result-count assertions.

**Design intent:**

* A streaming binding = subscription (input subject) + deployed capability + output subject; effectively continuous micro-batch through the existing chunked scoring path.
* Same contract validation per message as REST; invalid messages go to a dead-letter subject with the standard error envelope, never silently dropped.
* Snapshot semantics need a decision that batch didn't face: a long-lived stream **should** pick up new model versions (unlike a batch job's frozen snapshot) — version transitions must be explicit, logged events on the output subject, and `reference_time` follows the live-serving rule (request/message time), not the batch freeze.

**Open question:** ordering/exactly-once guarantees per use case — likely at-least-once with idempotent consumers, stated plainly rather than promised away.

---

# Related Documents

| Topic | Document |
| --- | --- |
| Feature Engineering / transforms | `docs/09-feature-engineering.md`, `plans/P-088-feature-transform-expressions.md` |
| Prediction history | `plans/P-063-prediction-history.md` |
| Monitoring / drift / alerting | `docs/16-monitoring.md`, `plans/P-082-drift-detection.md`, `plans/P-072-alerting.md` |
| Batch prediction | `plans/P-081-batch-prediction.md` |
| Summary | `docs/30-future-enhancement.md` |
