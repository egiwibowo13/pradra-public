# deploy/ — Staging Environment (P-080)

Kubernetes + Helm + Argo CD promotion pipeline: `dev` (auto) → `staging`
(auto after dev smoke) → `production` (manual approval). See
`docs/26-deployment-architecture.md` for the architecture this implements.

## Layout

```
deploy/
  bootstrap/          namespaces + Argo CD AppProject — apply once, out of band
  helm/
    aiforge/           control plane chart (Go monolith)
    training-runtime/  Python train/eval/predict runtime chart
    web/                React SPA (nginx) chart
    plugin-runner/     plugin isolation scaffolding (P-122) — standing guardrails only
  environments/
    dev/staging/production/values-{aiforge,training-runtime,web}.yaml
  argocd/
    applicationset-nonprod.yaml   dev+staging, automated sync
    application-production.yaml   production, no automated sync (manual gate)
  smoke-tests/smoke.sh
```

Three deployable images match what the repo actually builds today (not the
full `docs/26` Image Organization table — there's no separate
`inference-server` image; training-runtime serves train/evaluate/predict
from one FastAPI process per P-041/050/062):

| Image | Dockerfile | Chart |
| --- | --- | --- |
| `aiforge/aiforge` | `Dockerfile` | `deploy/helm/aiforge` |
| `aiforge/migrations` | `Dockerfile.migrations` | run as a Helm hook Job by the `aiforge` chart |
| `aiforge/training-runtime` | `services/training-runtime/Dockerfile` | `deploy/helm/training-runtime` |
| `aiforge/web` | `web/Dockerfile` | `deploy/helm/web` |

## One-time cluster bootstrap

1. Install Argo CD in the target cluster (not covered here — follow Argo CD's
   own install docs for your cluster).
2. `kubectl apply -f deploy/bootstrap/namespaces.yaml`
3. Replace `REPLACE_ME` in `deploy/bootstrap/argocd-project.yaml`,
   `deploy/argocd/applicationset-nonprod.yaml`, and
   `deploy/argocd/application-production.yaml` — actually just the
   `repoURL` in the two `argocd/*.yaml` files needs your real git remote.
   `kubectl apply -f deploy/bootstrap/argocd-project.yaml`
4. Generate an Argo CD token for the `proj:aiforge:promoter` role
   (`argocd proj role create-token aiforge promoter`) → store as the
   `ARGOCD_AUTH_TOKEN` repo secret; `ARGOCD_SERVER` too.
5. Create the `aiforge-secrets` Secret in each namespace (`aiforge-dev`,
   `aiforge-staging`, `aiforge-production`) with keys `AIFORGE_DB_DSN`,
   `AIFORGE_JWT_SECRET`, `AIFORGE_REDIS_ADDR`, `AIFORGE_STORAGE_ENDPOINT`,
   `AIFORGE_STORAGE_ACCESS_KEY`, `AIFORGE_STORAGE_SECRET_KEY` (and
   `AIFORGE_NATS_URL` if using the queue-backed executor) — either
   `kubectl create secret generic` directly, or flip
   `externalSecret.enabled: true` in the relevant
   `environments/<env>/values-aiforge.yaml` and point `secretStoreRef` /
   `remoteKeys` at your secret store (Vault, cloud secret manager — docs/25).
   Stateful dependencies (Postgres, Redis, object storage, NATS) are
   **external** to the cluster per environment, per docs/26 Environment
   Isolation — this repo does not deploy them in-cluster.
6. Set the ingress host in each `environments/<env>/values-{aiforge,web}.yaml`
   to your real DNS, and DNS/TLS accordingly (`ingress.tls.secretName`
   expects a pre-existing TLS secret, e.g. from cert-manager).
7. `kubectl apply -f deploy/argocd/applicationset-nonprod.yaml`
   `kubectl apply -f deploy/argocd/application-production.yaml`
8. Configure the GitHub Environment `production` (repo Settings →
   Environments) with a required reviewer — that's the manual-approval gate
   `.github/workflows/cd.yml`'s `deploy-production` job pauses on.
9. Set repo secrets: `AIFORGE_REGISTRY`, `AIFORGE_REGISTRY_USER`,
   `AIFORGE_REGISTRY_PASSWORD`, `ARGOCD_SERVER`, `ARGOCD_AUTH_TOKEN`,
   `DEV_BASE_URL`, `STAGING_BASE_URL`, `PRODUCTION_BASE_URL`, optionally
   `SMOKE_TOKEN`.

## How promotion works

`.github/workflows/cd.yml` triggers on CI going green on `main`/`master`:

1. Build + Trivy-scan + push all 4 images, tagged with the commit SHA.
2. Bump `deploy/environments/dev/values-*.yaml` `image.tag` → commit
   `[skip ci]` → Argo CD (automated sync) deploys dev.
3. `deploy/smoke-tests/smoke.sh` against `DEV_BASE_URL`. Fail stops the
   pipeline here — nothing is promoted further.
4. Same bump+sync+smoke cycle for staging.
5. `deploy-production` job waits for the `production` GitHub Environment
   approval, then bumps `deploy/environments/production/values-*.yaml`,
   commits, and explicitly runs `argocd app sync` (production Applications
   have no automated sync policy — the approval + explicit sync is the gate).

Manual promotion (no CI) works the same way by hand:
`yq -i '.image.tag = "<sha>"' deploy/environments/<env>/values-*.yaml`,
commit, and either wait for Argo CD's automated sync (dev/staging) or run
`argocd app sync aiforge-production-*` (production).

## Local validation (no cluster required)

```
docker run --rm -v "$PWD:/work" -w /work alpine/helm:3.16.3 lint deploy/helm/<chart> --set image.tag=test
docker run --rm -v "$PWD:/work" -w /work alpine/helm:3.16.3 template test deploy/helm/<chart> \
  -f deploy/helm/<chart>/values.yaml -f deploy/environments/<env>/values-<chart>.yaml
```

## Plugin isolation (`plugin-runner`, P-122)

Plugins run code the platform did not write, so their pods are boxed into a
dedicated **`aiforge-plugins`** namespace (added to `bootstrap/namespaces.yaml`).
The `plugin-runner` chart lays down only the *standing* guardrails — it deploys
no workload:

| Object | Guarantee |
| --- | --- |
| `NetworkPolicy plugin-default-deny` | every plugin pod gets **no ingress, no egress** (DNS-only when `networkPolicy.allowDNS`); a connector plugin's narrow egress allow-policy is stamped **per invocation** by the runner |
| `ResourceQuota plugin-quota` | caps the **sum** of concurrent plugin CPU/mem/pods (org-quota backstop) |
| `LimitRange plugin-limits` | per-container default + **max** — a manifest over the max is rejected |
| `ServiceAccount aiforge-plugin` | `automountServiceAccountToken: false` — no Kubernetes API token reaches plugin code |
| `Role/RoleBinding plugin-runner-controller` | the control-plane SA may stamp/reap Jobs + egress policies **in this namespace only** (never a ClusterRole) |

The **per-invocation Job** is created dynamically by the Go `KubernetesRunner`
(`internal/modules/plugin/runner_k8s.go`), not by Helm. `KubernetesRunner.BuildPlan`
renders the pod contract — digest-pinned image, `automountServiceAccountToken:false`,
`runAsNonRoot` + `readOnlyRootFilesystem` + `drop:[ALL]`, resource limits from the
manifest, `activeDeadlineSeconds` wall-time kill, and env carrying **only** the
scoped staging token + declared config keys (never a platform DSN/storage secret —
`Invocation` has no field to source those from). The `templates/job-sample.yaml`
(rendered with `--set sampleJob.enabled=true`) mirrors that contract so
`helm template` and `kubeconform` validate the security fields.

**Deferred:** the `JobLauncher` that actually applies Jobs to a cluster
(client-go/kubectl) and reads results back — wired when a cluster exists. Until
then `main.go` keeps `plugin.NewLocalStubRunner` (control plane only); swapping to
`plugin.NewKubernetesRunner(cfg, launcher)` is the one-line change.

Validate this chart the same way as the others (`plugin-runner` has no
`image.tag`, so drop that flag):

```
docker run --rm -v "$PWD/deploy/helm/plugin-runner:/chart" alpine/helm:3.16.3 lint /chart
docker run --rm -v "$PWD/deploy/helm/plugin-runner:/chart" alpine/helm:3.16.3 \
  template plug /chart --set sampleJob.enabled=true | \
  docker run --rm -i ghcr.io/yannh/kubeconform:latest -strict -summary
```

## Known gap

This was implemented and lint/template-validated locally; it has not been
applied to a live cluster (none is provisioned in this environment / no
registry or Argo CD credentials available here). Before relying on it,
walk the bootstrap steps above against a real cluster once.
