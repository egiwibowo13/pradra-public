# P-124 — Plugin System: Live Invocation & Remaining Seams

- Milestone: M9
- Status: Deferred
- Dependencies: P-122, P-080, P-041, P-088
- Doc Ref: docs/future/03-plugin-system.md
- Started: -
- Finished: -

## Goal
Complete the P-122 plugin system's remaining pieces: the live invocation path
(the runtime that actually executes plugin pods and reads results back), the
Python plugin host it calls, the transform dispatch seam into feature
engineering + serving, and the connector-plugin create UI. P-122 shipped the
control plane, the isolation chart, the algorithm/metric/connector dispatch
seams wired live against the stub runner, and the plugin admin FE; this plan
turns the stub into a real, cluster-backed runtime and closes the last two
seams.

## Background (what P-122 already built — do not rebuild)
- `plugin` module: registry CRUD, lifecycle, grants, certify, digest-pin,
  interface N/N-1, `Runner`/`Invocation` seam (no ambient creds — structural),
  all four `Run*` dispatch methods, HTTP, OpenAPI, FE `/plugins`.
- `KubernetesRunner.BuildPlan` (`internal/modules/plugin/runner_k8s.go`) already
  renders the hardened `PodPlan` (digest-pinned image, no SA token,
  non-root/read-only/caps-dropped, resource limits, wall-time, egress only for
  connectors) and hands it to a `JobLauncher` seam — **the launcher is nil/stub
  today**.
- `deploy/helm/plugin-runner` chart (default-deny NP, ResourceQuota, LimitRange,
  no-token SA, scoped RBAC) + `aiforge-plugins` namespace, helm-lint +
  kubeconform validated.
- Algorithm→training, metric→evaluation, connector→dataset dispatch wired LIVE
  in `main.go` against the stub runner. `RunConnectorFetch`/`RunAlgorithmTrain`/
  `RunMetrics`/`ResolveTransform`/`RunTransformPinned` all exist and are tested.

## Scope
In:
1. **Live `JobLauncher`** — a client-go (or kubectl-exec) implementation of
   `plugin.JobLauncher` that: creates the invocation Job (+ per-invocation
   connector egress NetworkPolicy) from the `PodPlan` into `aiforge-plugins`,
   waits for terminal state within `activeDeadlineSeconds`, streams logs, reaps
   the Job (ttl), and reads the plugin's `Result` back from the output prefix.
   Wire it behind config (`AIFORGE_PLUGIN_RUNTIME=k8s`) so `main.go` swaps the
   stub for `NewKubernetesRunner(cfg, launcher)`.
2. **Object-storage `Stager`** — implement `plugin.Stager`: stage the invocation
   input under a scoped `plugin-io/{workspace}/…` prefix and mint a short-lived,
   prefix-scoped token (MinIO STS / presigned, or a scoped IAM policy). This is
   what makes "no ambient credentials" real at runtime, not just structural.
3. **Python plugin host** — the runtime contract a plugin image implements:
   `/train`, `/predict`, `/predict-batch`, `/metric`, `/fetch`, `/transform`
   reading input from `AIFORGE_PLUGIN_INPUT_PREFIX` + writing to
   `AIFORGE_PLUGIN_OUTPUT_PREFIX` with the scoped token. Ship a reference
   base image + an example plugin per type, plus the smoke-invocation contract
   the `OpSmoke` validation asserts.
4. **Transform dispatch live** — wire the already-built `ResolveTransform` /
   `RunTransformPinned` into `feature_engineering`: a feature set version may
   declare a transform-plugin step; record its `plugin@version` in the
   `transform_program` lineage at materialize; invoke the plugin out-of-process
   at materialize; **replay the exact pinned version on the serving path**
   (prediction) so train/serve never disagree (docs/09). The P-088 rule is
   absolute: the transform plugin NEVER enters `expr.go` or `transforms.py`.
5. **Connector-plugin create UI** — extend `ConnectorFormDialog` to offer the
   `plugin` type with a plugin picker (name + version) + `plugin_params` editor,
   so a plugin connector can be created without hand-writing JSON.

Out:
- Plugin marketplace (P-170).
- Expression-evaluator grammar extension — permanently forbidden (P-088).
- Multi-region plugin scheduling / GPU plugin pools (later).

## Tasks
- [ ] `JobLauncher` (client-go): create Job + egress NP, wait, logs, reap, read Result
- [ ] `Stager`: scoped prefix staging + short-lived scoped token (MinIO STS/presigned)
- [ ] wire `AIFORGE_PLUGIN_RUNTIME=k8s` in `main.go` → `NewKubernetesRunner`
- [ ] Python plugin host contract + reference base image + one example per type
- [ ] transform: feature-set-version transform-plugin step + `transform_program` lineage
- [ ] transform: materialize-time invocation (out-of-process)
- [ ] transform: serving-path replay of the pinned version (prediction) — extra care on blast radius
- [ ] connector-plugin create UI (plugin picker + params editor in `ConnectorFormDialog`)
- [ ] tests: launcher against a `kind` cluster; transform train/serve-consistency; e2e algorithm plugin → candidate → gate against the live runtime
- [ ] docs: plugin author guide (manifest, image contract, packaging)

## Acceptance Criteria
- [ ] A real algorithm plugin image trains via the live runtime → candidate → passes/does not pass the P-051 gate exactly like a built-in.
- [ ] A plugin pod cannot reach the platform DB or storage credentials at runtime (verified live: no SA token, default-deny egress, scoped I/O token only).
- [ ] A transform-plugin feature set produces identical derived features at train time and serve time (train/serve skew = 0), replaying the pinned plugin version.
- [ ] A connector plugin created from the UI runs a sync end-to-end into a dataset version.

## Notes
- The stub runner + BuildPlan invariants are already tested offline (P-122
  `runner_k8s_test.go`); this plan makes them real. Do not weaken any
  BuildPlan invariant when wiring the launcher.
- Transform is the highest-blast-radius item (touches the live prediction serving
  path) — implement and verify it in its own pass, behind the existing
  `DispatchPredictor` seam, and drive train/serve-consistency explicitly.
- Cluster access is a hard prerequisite for tasks 1–3 and the e2e acceptance
  criteria — see `deploy/README.md` bootstrap before starting.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
