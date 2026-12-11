# Glossary

Core domain terms, one or two sentences each. These are the exact words used
across the UI, the concept docs, and these guides — if the wording here and a
screen ever disagree, this glossary is the intended source of truth. Follow a
link for the full treatment.

### Organization
The top-level tenant. Owns workspaces, users, quotas, and governance.
→ [Organization](18-organization.md)

### Workspace
The collaboration and isolation boundary inside an organization; hosts AI
Solutions, datasets, and members. → [Workspace](19-workspace.md)

### AI Solution
A business problem represented in the platform; groups related AI Capabilities
that share data, infra, and governance. → [AI Solution](05-ai-solution.md)

### AI Capability
One reusable, outcome-oriented, contract-bound unit of intelligence inside a
Solution — one of seven types (classification, regression, forecasting,
clustering, recommendation, anomaly_detection, time_series_anomaly).
→ [AI Capability](06-ai-capability.md)

### Contract
A capability's declared input fields (and their types) and its output. Validated
when the capability is saved; every prediction request is checked against it.
→ [AI Capability](06-ai-capability.md)

### AI Model
A trained, versioned artifact backing exactly one capability at a time. Version
auto-increments per (workspace, name); any config or data change makes a new
version. → [AI Model](07-ai-model.md)

### Dataset
A versioned, validated collection of training/eval data. Immutable once
versioned; never silently mutated. → [Dataset](08-dataset-management.md)

### Feature Set
A versioned, derived set of model-ready features (plus the target, if supervised)
built from a Dataset version. The same definition must be used at train and serve
time to avoid training-serving skew. → [Feature Set](09-feature-engineering.md)

### Training-serving skew
The bug where features are computed differently during training than during
serving, so the model sees inputs it was never trained on. Versioned feature sets
exist to prevent it. → [Feature Set](09-feature-engineering.md)

### Experiment
One training-job execution; an immutable record of params, metrics, logs,
artifacts, and lineage. Produces one candidate model.
→ [Experiment](11-experiment-tracking.md)

### Evaluation
Measuring a candidate model on held-out data to produce the report the promotion
gate reads. → [Evaluation](12-model-evaluation.md)

### Acceptance criteria
The explicit rules (e.g. `accuracy >= 0.9`) a model's evaluation must satisfy to
be promoted. Any failing rule blocks promotion, even if the primary metric
improved. → [Model Registry](13-model-registry.md)

### Model Registry
Governs promotion of models across stages (Registered → Staging → Production →
Archived). One active Production version per capability; rollback is a pointer
switch, never a retrain. → [Model Registry](13-model-registry.md)

### Deployment
A running instance of a Production model exposed as a stable inference endpoint.
→ [Deployment](14-model-deployment.md)

### Prediction Service
Serves real-time and batch predictions through a deployment's endpoint; logs
every call to Prediction History. → [Prediction](15-prediction-service.md)

### Connector
An adapter (Postgres / MySQL / S3) that pulls external data into the Dataset
service as versioned dataset versions. Credentials are stored write-only and never
appear in audit logs. → [Dataset](08-dataset-management.md)

### Monitoring
Observation of a deployment: operational metrics (latency/error/throughput),
quality, and data/model drift; feeds retraining. → [Monitoring](16-monitoring.md)

### Drift
A measured shift between the data (or predictions) a model sees in production and
what it was trained on. Reported per feature (PSI); a run with too little traffic
is `skipped`, never scored as "no drift". → [Monitoring](16-monitoring.md)

### Retraining
A manual, scheduled, or drift-triggered re-run of the same
train → evaluate → promote pipeline on fresh data — gated the same way as the
initial model. → [Retraining](17-retraining.md)

### Rollback
Reverting a capability to a previous Production model. A metadata pointer switch —
instant and safe, never a retrain. → [Model Registry](13-model-registry.md)

---

Back to the [Business Overview](guide-01-business-overview.md) or the
[Solution Lifecycle](guide-02-solution-lifecycle.md).
