# Future Enhancement — Plugin System

**Stage:** Cross-cutting · **Summary:** `docs/30-future-enhancement.md` · **Status:** Direction only, not committed

## Purpose

Let organizations extend Pradra Studio with their own algorithms, connectors, evaluation metrics, and feature transforms without forking the platform. Plugins are the extensibility story for everything the built-in portfolio doesn't cover.

---

# Plugin Types

| Plugin type | Extends | Interface it must implement |
| --- | --- | --- |
| Algorithm plugin | Training runtime | The same train/predict REST contract the built-in `services/training-runtime` exposes (train job in → artifact + metrics out; `/predict` and `/predict-batch` for serving) |
| Connector plugin | Dataset service (P-085 adapters) | Pull-based source contract: test-connection, schema discovery, extract-to-CSV/JSONL |
| Metric plugin | Evaluation pipeline (P-050) | Receives the evaluation frame (predictions + labels), returns named numeric metrics |
| Transform plugin | Feature engineering | Batch transform over a column frame — see the hard rule below |

## The transform plugin rule (P-088 lesson, non-negotiable)

The in-process expression evaluator (`feature_engineering/expr.go`) is whitelist-only **by design** because user input reaches both a batch job and the live prediction path. Plugins do not change this:

* Transform plugins run **out-of-process in the isolated plugin runtime**, never inside the Go evaluator or `transforms.py`.
* The expression grammar never grows plugin-defined functions.
* A feature set using a transform plugin records the plugin version in its `transform_program` lineage, and serving replays the **same plugin version** — the train/serve consistency requirement (`docs/09`) applies to plugins exactly as it does to built-ins.

---

# Plugin Model

```text
Organization
    │ submits
    ▼
Plugin (versioned)
    ├── Manifest        (type, interface version, entrypoint, resource requests)
    ├── OCI image       (the code, digest-pinned)
    └── Permissions     (which workspaces may use it)
    │
    ▼ validate → enable
Plugin Registry
    ├── Org-scoped plugins (default)
    └── Certified plugins  (shared globally after security review)
```

## Packaging

A plugin is an **OCI image plus a manifest**:

* Image is digest-pinned at registration; a tag alone is not accepted (mutable tags defeat versioning).
* Manifest declares plugin type, the interface version it implements, resource requests/limits, and required configuration keys.
* Plugin versions are immutable once enabled — a change is a new version, matching the platform's Everything Versioned principle.

## Lifecycle

`Submitted → Validated → Enabled → Deprecated → Disabled`

* **Validated:** platform runs the manifest checks and a smoke invocation in the sandbox (interface conformance, starts within resource limits).
* **Enabled:** usable in the granting org's workspaces.
* **Certified (optional, separate flag):** after human security review, a plugin may be shared globally — this is the only cross-tenant path and it is manual by design.
* **Deprecated:** existing references keep working; new references are refused with a clear reason.

---

# Isolation (mandatory launch scope)

Plugins run code the platform did not write. Baseline controls, none optional:

| Control | Detail |
| --- | --- |
| Separate runtime | Plugin invocations run in dedicated pods/containers in the Training Plane, never inside the Go control plane process |
| Resource quotas | CPU/memory limits from the manifest, capped by org quota; wall-time limit per invocation |
| No ambient credentials | The plugin pod gets no platform DB/storage credentials. Inputs are staged to a scoped object-storage prefix with a short-lived scoped token; outputs are read back from the same prefix |
| Network policy | Egress denied by default; connector plugins declare the destinations they need and get only those |
| Secrets | Delivered via the platform secret facility (see `internal/pkg/secret`, introduced for P-085), injected at invocation, never logged, never in audit payloads |

The interaction model is deliberately **batch/request-response through object storage and REST**, not shared memory or in-process hooks — the same seam that already exists between the Go control plane and the Python training runtime.

---

# Architecture Fit

* A `plugin` Go module owns registry CRUD, validation, and permissions.
* Each extension point gains a dispatch seam: the training module can dispatch a job to a plugin runtime instead of the built-in runtime when the experiment's algorithm is a plugin; the evaluation pipeline appends plugin metrics to the report; the dataset service treats connector plugins as additional adapter implementations behind the P-085 adapter interface.
* Interface versions are explicit (`algorithm/v1`, `connector/v1`, …). The platform supports N and N-1 of each interface; anything older must re-certify. Plugin APIs must be stable or versioned — silent breaking changes to the interface are how a plugin ecosystem dies.

## Data model sketch

```text
plugins:          id, org_id, type, name, status, certified (bool), created_at/…/deleted_at
plugin_versions:  id, plugin_id, version, image_digest, manifest (jsonb),
                  interface_version, status
plugin_grants:    plugin_id, workspace_id   (which workspaces may use it)
```

---

# Risks

| Risk | Mitigation |
| --- | --- |
| Malicious/compromised plugin code | Isolation table above; digest pinning; certification review for shared plugins |
| Plugin breaks train/serve consistency | Version recorded in feature-set/model lineage; serving replays the pinned version |
| Interface churn strands plugins | Versioned interfaces, N/N-1 support policy |
| Resource abuse | Manifest limits capped by org quotas; wall-time kills |
| Metric plugins gaming the acceptance gate | Acceptance criteria referencing plugin metrics are allowed, but the evaluation report labels metric provenance (built-in vs plugin@version) so approvers can see what the gate is standing on |

---

# Related Documents

| Topic | Document |
| --- | --- |
| Feature Engineering (transform consistency) | `docs/09-feature-engineering.md`, `plans/P-088-feature-transform-expressions.md` |
| Connectors | `plans/P-085-connectors.md` |
| Evaluation | `docs/12-model-evaluation.md` |
| Security | `docs/25-security.md` |
| Summary | `docs/30-future-enhancement.md` |
