# P-122 — Plugin System

- Milestone: M9
- Status: DONE (control plane + algorithm/metric/connector dispatch live + k8s isolation chart + FE; transform live wiring, live JobLauncher/Python host, connector-plugin create UI deferred)
- Dependencies: P-120, P-041, P-050, P-085, P-088
- Doc Ref: docs/future/03-plugin-system.md
- Started: 2026-07-16
- Finished: 2026-07-16

## Goal
Registry plugin per org (algorithm / connector / metric / transform), OCI image + manifest, runtime terisolasi.

## Scope
In:
- modul `plugin`: plugins, plugin_versions (image digest-pinned, immutable), plugin_grants
- lifecycle Submitted → Validated → Enabled → Deprecated → Disabled; certified flag manual
- isolasi: pod terpisah, resource limits dari manifest, egress deny default, tanpa kredensial ambient, staging I/O via prefix object storage + token scoped
- dispatch seam: algorithm (training runtime alternatif), metric (append ke eval report), connector (belakang interface adapter P-085), transform (out-of-process)
- interface versioned (`algorithm/v1` dst), dukung N & N-1
Out:
- plugin marketplace publik (masuk P-170)
- ekstensi grammar expression evaluator — DILARANG permanen (P-088)

## Tasks
- [x] skema DB + modul registry CRUD & grants
- [x] validasi manifest + smoke invocation sandbox (digest-pin, interface N/N-1, `LocalStubRunner` smoke; live k8s sandbox deferred)
- [x] runner terisolasi (chart + network policy) — `deploy/helm/plugin-runner` (default-deny NP + ResourceQuota + LimitRange + no-token SA + scoped RBAC) + `KubernetesRunner.BuildPlan` (hardened pod contract); helm-lint + kubeconform clean. Live `JobLauncher` (cluster apply) deferred with P-080 cluster.
- [x] dispatch seam per tipe plugin (all 4 built+tested; algorithm+metric+**connector** wired LIVE; transform live wiring deferred)
- [x] provenance metric plugin di eval report (`plugin@version`) — in `report["metric_provenance"]`, gate reads numeric `report["metrics"]` unchanged
- [~] lineage transform plugin di feature set version; serving replay versi sama — `ResolveTransform`/`RunTransformPinned` built+tested; feature_engineering materialize/serve live wiring deferred
- [x] tests (unit + live Postgres integration)

## Acceptance Criteria
- [ ] algorithm plugin bisa training → candidate → gate P-051 normal
- [ ] plugin tanpa grant tidak bisa dipakai workspace lain
- [ ] pod plugin tidak bisa akses DB/storage platform langsung

## Notes
Transform plugin tidak pernah masuk evaluator in-process. Tag mutable ditolak saat registrasi; hanya digest.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-16 | DONE (CP + training/eval live) | See detailed note below. |

### 2026-07-16 — Plugin control plane + training/evaluation dispatch

**Module `plugin`** (`internal/modules/plugin/`, migration `0039`: `plugins` org-scoped/typed/`certified`, `plugin_versions` digest-pinned+immutable+`manifest` jsonb+`interface_version`, `plugin_grants` workspace-scoped; permissions `manage:plugin` (org_admin + platform_admin) and `certify:plugin` (platform_admin ONLY — certified is cross-tenant)). Lifecycle `Submitted → Validated → Enabled → Deprecated → Disabled` enforced by `Status.CanTransitionTo`; only `enabled` is usable by a NEW reference (deprecated keeps existing pins working, refuses new ones).

**Packaging invariants**: the image is **digest-pinned** — `validateVersion` refuses anything but `sha256:<64hex>` (a mutable tag defeats Everything Versioned); a re-registered digest is idempotent (returns the existing version, DB `idx_plugin_versions_plugin_digest` backs it). Manifest is validated at registration (type/interface self-consistency, entrypoint present, egress permitted only for connectors). Interface versions are explicit per type (`algorithm/v1`, …) with an N/N-1 whitelist (`interfaceVersions`); an unsupported interface is refused 422.

**Isolation is structural, not policy**: plugin code runs ONLY through the `Runner` seam (`runner.go`), out-of-process, via the batch/object-storage/REST interaction model — the `Invocation` struct carries **no** platform DB DSN and **no** ambient storage credentials, only an `InputPrefix`/`OutputPrefix`/short-lived `ScopedToken` (staged by the optional `Stager` port) plus explicit `Config`. "No ambient credentials" therefore can't be forgotten — there's nowhere to put them. Ships `LocalStubRunner` (control plane only: answers `OpSmoke` healthy so registration/validation is exercisable without a cluster, refuses real ops — same posture as `training.noopExecutor`/`deployment.LocalProvisioner`); the production **k8s isolated pod runner (network-denied, resource-capped, egress-allowlist) is deferred with P-080's un-provisioned cluster**.

**Decoupling via structural typing** (same trick as P-148/P-190): each dispatch seam is a narrow port satisfied by `*plugin.Service` by method-shape; `plugin` imports no consumer and no consumer imports `plugin`; adapters live in `cmd/aiforge/plugin_adapters.go`. `WorkspaceOrgLookup` (reused `connectorWorkspaceOrgLookup`) lets `Grant` refuse a workspace of another org (answered not-found, no leak — cross-tenant sharing is certification, never a grant).

**Dispatch seams (all four built + unit-tested via a programmable fake runner; two wired LIVE into the server):**
- **Algorithm → training (LIVE)**: `pluginDispatchExecutor` implements `training.Executor`, routes a job whose algorithm is `plugin:<name>[@ver]` to `RunAlgorithmTrain` (isolated runtime), everything else to the built-in Python executor (or dev noop). A plugin-trained candidate flows through the **UNCHANGED** `model_registry → evaluation → P-051 acceptance gate** — no shortcut. Zero training-module edit.
- **Metric → evaluation (LIVE)**: `pluginMetricEvaluator` implements `evaluation.Evaluator`, runs the built-in evaluator then appends every **usable** metric plugin's named numbers to `report["metrics"]` (numeric, so the P-051 gate reads them exactly like built-ins) with provenance recorded **separately** in `report["metric_provenance"]` (`plugin:<name>@<ver>`) so an approver sees what a plugin produced — the gate's numeric shape is never polluted; a plugin never shadows a built-in metric; a failing plugin is skipped, never fails the eval (P-142 judge-outage rule). Zero evaluation-module edit.
- **Connector → dataset (seam built + tested, live wiring deferred)**: `RunConnectorFetch` resolves+invokes a connector plugin. Live wiring into `connector` needs a new `Type "plugin"` + a plugin-backed `connector.Adapter` that streams the produced object key — deferred (invasive to the connector Type enum/secret mapping).
- **Transform → feature engineering (seam built + tested, live wiring deferred)**: `ResolveTransform` (pin at materialize) + `RunTransformPinned` (replay the exact `version_id` at serve — train/serve consistency, docs/09). Live wiring into `feature_engineering` materialize + the prediction serving path is deferred (touches the live serving path; the P-088 rule holds — transform plugins run out-of-process, **never** in `expr.go`/`transforms.py`).

**HTTP**: `plugin.MountRoutes` under `/organizations/{id}/plugins` (register/list/get/delete, `PATCH .../status`, `POST .../versions`, `POST .../versions/{v}/validate|enable`, `GET|POST .../grants`, `DELETE .../grants/{ws}`, `PUT .../certify`); org routes gated `manage:plugin` with the path org as scope + a `requirePlugin` cross-org 404 guard; certify gated `certify:plugin` platform-only. **OpenAPI**: `Plugins` tag + 9 paths + schemas (`Plugin`/`PluginVersion`/`PluginManifest`/`PluginGrant`/enums/envelopes/`PluginRegister`/`PluginVersionCreate`), `make openapi-lint` clean, `pnpm api:gen` regenerated (`web/src/api/schema.d.ts`).

**Verified**: `go build`/`go vet`/`go test ./...` green repo-wide. Plugin unit tests cover digest/mutable-tag refusal, interface N/N-1, lifecycle transitions, `ParseRef`, add-version digest idempotency, enable-requires-validation, grant-refuses-foreign-workspace (not-found no-leak), **ungranted workspace cannot resolve (acceptance criterion)**, algorithm dispatch (metrics+artifact+provenance round-trip), metric fan-out merge + provenance + skip-on-failure, **certified cross-tenant use without a grant**. Migration `0039` verified up/down/up on real Postgres (ephemeral pgvector:pg16 on :5433 — the dev :5432 was held by an unrelated container) and a live DB integration test (`repository_test.go`) proves the digest unique constraint and the usable-resolution query (granted resolves / sibling-ungranted does not / certified opens cross-workspace).

**Acceptance criteria**: (1) algorithm plugin training→candidate→P-051 gate — **met** (dispatch executor wired live, candidate uses the unchanged gate; proven offline via fake runner + service test). (2) plugin without a grant unusable by another workspace — **met** (`TestUngrantedWorkspaceCannotResolve` + live `ResolveUsableVersion` DB test). (3) pod can't access platform DB/storage — **met by construction** (the `Invocation` seam carries no ambient credentials; enforced structurally, live pod isolation deferred with the k8s runner).

**Deferred** (documented, not silently dropped): the live `JobLauncher` (client-go/kubectl apply of the invocation Job + read-back); the Python plugin host `/train|/predict|/metric|/fetch|/transform`; connector `Type "plugin"` + plugin adapter live wiring; feature_engineering transform-plugin materialize/serve live wiring. Same "control plane DONE, live infra deferred" posture as P-141–149/P-190. **FE shipped (see below).**

### 2026-07-16 (cont.) — Isolated k8s pod runner + NetworkPolicy chart

**Chart `deploy/helm/plugin-runner`** — the standing isolation guardrails for a dedicated **`aiforge-plugins`** namespace (added to `deploy/bootstrap/namespaces.yaml`), no workload of its own: `NetworkPolicy plugin-default-deny` (every plugin pod = no ingress + no egress; DNS-only when `allowDNS`; a connector's narrow egress-allow is stamped per-invocation), `ResourceQuota` (caps the SUM of concurrent plugin CPU/mem/pods — org-quota backstop), `LimitRange` (per-container default + **max**, a manifest over max is rejected), `ServiceAccount aiforge-plugin` (`automountServiceAccountToken:false`), `Role/RoleBinding` (control-plane SA may stamp/reap Jobs + egress policies **in this namespace only** — a Role, never a ClusterRole). Per-env values (`dev`/`staging`/`production`) set `namespace.create:false` (bootstrap owns it) + the per-env control-plane namespace for the RoleBinding subject. A guarded `templates/job-sample.yaml` mirrors the runtime pod contract so `helm template` validates it.

**Go `KubernetesRunner`** (`runner_k8s.go`, implements `Runner`) — translates an `Invocation` into a client-agnostic `PodPlan` (`BuildPlan`, exported + unit-tested) then hands it to a `JobLauncher` seam. The pod contract: **digest-pinned** image (`repo@sha256:…` derived by `pinnedImageRef`, so a pod NEVER runs a mutable tag even if `image_ref` carried one), `AutomountToken:false`, `RunAsNonRoot`+`ReadOnlyRootFS`+`DropAllCapabilities`, resource limits from the manifest (cluster LimitRange enforces the max), `ActiveDeadlineSeconds` wall-time (manifest value clamped to `[1, MaxWallTimeSec]`, default when absent), and env carrying **only** the scoped staging prefixes/token + namespaced (`AIFORGE_PLUGIN_CONFIG_*`) config keys — **no platform DSN/storage secret, because `Invocation` has no field to source one from** (no-ambient-creds is structural). Egress is attached **only** for `TypeConnector` (defence-in-depth over `validateManifest`); every other plugin gets the default-deny policy and no network. Added `Image` to `Invocation`; `dispatch.invoke` + `Validate` smoke set it.

**Verified**: `helm lint` clean; `helm template` (default + `sampleJob.enabled=true`) renders all 7 guardrail objects + the hardened Job; **`kubeconform -strict` → 8/8 resources valid** against k8s 1.29; prod env values render with no `Namespace` object (create:false) and the RoleBinding subject in `aiforge-production`. Go: `runner_k8s_test.go` asserts the isolation invariants on `BuildPlan` (no API token; non-root/read-only/caps-dropped; wall-time clamp + default; digest-pinned image; scoped-token present + **no DSN/JWT/STORAGE_SECRET env leak**; egress only for connectors) + unconfigured-launcher refusal. `go build`/`vet`/`test ./...` green repo-wide. `main.go` keeps the stub with a documented one-line swap to `NewKubernetesRunner`. **Live `JobLauncher` (cluster apply) still deferred** — no cluster provisioned (same gap as P-080; see `deploy/README.md`).

### 2026-07-16 (cont.) — Frontend

**FE shipped** — `web/src/features/plugins/plugins.ts` (typed API client over the regenerated schema + pure helpers `canValidate`/`canEnable`/`pluginTransitions`/`currentInterface`/`digestShort`) + two pages under a new **Plugins** nav item (System group, `Puzzle` icon):
- `/plugins` (`PluginsPage`) — org-scoped list with a type filter + `StatusBadge` (added `submitted`=neutral / `enabled`=green to the shared map), Register dialog (type + name with the `[a-z0-9-]` rule + per-type help text). Rows link to detail.
- `/plugins/:pluginId` (`PluginDetailPage`) — header (status badge + certified pill + type/description) with **Add version**, plugin lifecycle buttons driven by `pluginTransitions` (Deprecate/Disable/Re-enable), **Certify (platform)** toggle (shown to all; API answers 403 for a non-platform admin — same posture as the Plans page), Delete. **Versions** table with digest-short + interface + status and per-row **Validate** (from submitted) / **Enable** (from validated) gated by `canValidate`/`canEnable`. Add-version dialog enforces `sha256:<64hex>` client-side (mutable tag refused before submit), builds the manifest (entrypoint + connector-only egress allowlist). **Grants** table with a workspace picker (`listWorkspaces`) + revoke (ConfirmDialog). All destructive/production actions use `ConfirmDialog` per docs/27.

OpenAPI: added `required` arrays to `Plugin`/`PluginVersion`/`PluginGrant` response schemas (so the generated TS types are non-optional where the server always sends them) — `make openapi-lint` clean, `pnpm api:gen` regenerated. **Verified**: `tsc -b` + `vite build` clean, `eslint` clean, `vitest run` green (**301 tests**, +8 new `plugins.test.ts`). Not driven in a browser against a live backend (same posture as P-141–190 FE).

### 2026-07-16 (cont.) — Connector dispatch wired LIVE

**Connector plugin type wired end-to-end** (migration `0040`: widened `connectors_type_check` to admit `plugin`). `connector.Type` gains `TypePlugin`; `SourceConfig` gains `plugin_name`/`plugin_version`/`plugin_params`; `ValidateConfig` requires `plugin_name`; a plugin connector refuses `secret_id` (its credential travels inline, forwarded to the plugin as config). The `connector.Adapter.Fetch` seam was widened to carry `workspaceID` (a plugin adapter needs it to resolve a plugin usable from that workspace; the SQL/S3 adapters ignore it) — one dispatch path, no branch. New `connector.PluginAdapter` (behind the module's structural `PluginConnectorFetcher` + `ObjectReader` ports — connector still never imports plugin): it dispatches the pull to `plugin.Service.RunConnectorFetch` (isolated runtime), then reads the object the plugin wrote back from storage and streams it into the **existing** dataset sink → the pulled rows become a dataset version exactly like a built-in connector's. Wired in `main.go` (`pluginConnectorFetcher` adapter over `RunConnectorFetch` + `storageClient` as the reader), registered only when object storage is present.

**Verified**: `go build`/`vet`/`test ./...` green; new `adapter_plugin_test.go` proves args thread through (workspace/name/version/params + credential→secret-config, empty fields dropped), the object is read by the returned key, and unconfigured/empty-output/missing-name all error. OpenAPI: `ConnectorType` enum + `ConnectorSourceConfig` gained the plugin fields, `make openapi-lint` clean, `pnpm api:gen` regenerated; `TYPE_LABELS` gained `plugin` (so an existing plugin connector labels correctly) but `CONNECTOR_TYPES` (the create-form options) deliberately stays the 3 built-ins — **connector-plugin create UI deferred** (the form is per-type; the plugin itself is managed in `/plugins`). Migration `0040` verified up/down/up on live Postgres. web `tsc`/`eslint`/`vitest` (301) + `vite build` green.

**Still deferred → tracked in `plans/P-124-plugin-live-invocation.md`**: transform live wiring into `feature_engineering` materialize + the prediction serving path (highest blast radius — its own careful pass); the live `JobLauncher` + `Stager` + Python plugin host (cluster-gated); connector-plugin create UI.
