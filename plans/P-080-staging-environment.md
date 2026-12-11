# P-080 — Staging Environment

- Milestone: M8
- Status: DONE
- Dependencies: M7 done
- Doc Ref: docs/26-deployment-architecture.md
- Started: 2026-07-09
- Finished: 2026-07-09

## Goal
Promotion dev → staging → production dengan gate otomatis dan manual approval.

## Scope
In:
- staging k8s namespace/env
- promotion pipeline (Argo CD/Helm)
- smoke tests otomatis pada staging
- manual approval gate ke prod
- env config separation
Out:
- canary / blue-green production rollout lanjutan

## Tasks
- [x] staging manifests (k8s namespace, Helm values)
- [x] promotion pipeline (Argo CD/Helm)
- [x] smoke tests auto on staging
- [x] manual approval gate ke prod
- [x] env config separation

## Acceptance Criteria
- [x] build → dev auto → staging setelah smoke pass → prod pada manual approval

## Notes
Pemisahan env config via Helm values per environment; secret via external secret store.

Keputusan implementasi:
- Repo sebelumnya nol k8s (cuma docker-compose + 1 Dockerfile) — scope diperluas dari task list literal: 3 Helm chart (aiforge control plane, training-runtime Python, web nginx SPA) bukan cuma "staging manifests", karena promotion pipeline butuh image+chart utk ketiganya, bukan cuma control plane. `aiforge/migrations` image baru (`Dockerfile.migrations`, wraps golang-migrate + migrations/) dijalankan sebagai Helm pre-install/pre-upgrade hook Job (docs/26: migration Job sebelum rollout) — tidak ada image ke-5 "inference-server" karena training-runtime sudah serve train/eval/predict dalam satu proses (P-041/050/062).
- Stateful deps (Postgres/Redis/MinIO/NATS) tetap **external** ke cluster per environment (docs/26 Environment Isolation + docs/28 "stateful dependencies scale separately") — bukan in-cluster StatefulSet. Chart aiforge expect Secret `aiforge-secrets` pre-provisioned (manual atau ExternalSecret ke Vault/cloud secret manager, guarded `externalSecret.enabled`).
- GitOps promotion: CI (`.github/workflows/cd.yml`, trigger `workflow_run` setelah CI hijau di main/master) build+scan+push 4 image → bump `image.tag` di `deploy/environments/<env>/values-*.yaml` via yq → commit `[skip ci]` (cegah loop CI→CD→CI) → Argo CD (watch path itu) auto-sync dev+staging (ApplicationSet `aiforge-nonprod`, `syncPolicy.automated`). Smoke test (`deploy/smoke-tests/smoke.sh`: healthz/readyz/root/authenticated-me dengan retry) gate tiap promosi — gagal stop pipeline.
- Production: 3 Application terpisah (`deploy/argocd/application-production.yaml`) **tanpa** `syncPolicy.automated` — itu gate-nya. CI job `deploy-production` pakai GitHub Environment `production` (required reviewer) → baru bump tag + commit + `argocd app sync` eksplisit.
- Service/Deployment control-plane dipin nama "aiforge" (`fullnameOverride`) karena `web/nginx.conf` hardcode `proxy_pass http://aiforge:8080`; namespace yang isolate env, bukan release name — satu release per namespace.
- Validasi statis: `helm lint` + `helm template` ketiga chart × 3 environment (9 kombinasi) green via dockerized `alpine/helm:3.16.3`.
- Validasi live (dry-run lokal, 2026-07-09): kind cluster (`aiforge-dryrun`) + registry lokal (`localhost:5050`) + docker-compose dev stack (postgres/redis/minio/nats, connected ke kind's docker network) + `helm install` ketiga chart ke namespace `aiforge-dev` — bukan lewat Argo CD (butuh git remote nyata, di luar scope dry-run lokal), langsung `helm install` manual. Migration Job jalan sukses vs Postgres real, ketiga Deployment Ready, `deploy/smoke-tests/smoke.sh` 4/4 pass termasuk authenticated `/me` (register→login→JWT→/me end-to-end lewat nginx→control-plane→Postgres beneran, bukan mock).
- 2 bug nyata ketemu & fix saat dry-run (bukan cuma template render, baru kelihatan pas container jalan beneran):
  1. `web/Dockerfile`: `corepack enable` tanpa pin versi pnpm → resolve pnpm 11.x terbaru saat build, yang berhenti membaca field `pnpm.onlyBuiltDependencies` di package.json (pindah lokasi upstream) → esbuild postinstall diblokir → `pnpm install` exit 1, image gagal build. Fix: `corepack prepare pnpm@10.17.0 --activate` (pin, match versi dev host) + `ENV CI=true` (hindari prompt interaktif pnpm 10 soal reinstall). Ini juga nutup gap: image web sebelumnya emang belum pernah dibuild di CI sama sekali.
  2. `web/nginx.conf` + `deploy/helm/web`: nginx listen di port 80, tapi pod jalan non-root (`runAsUser: 101`, `capabilities: drop ALL`) → `bind() to 0.0.0.0:80 failed (13: Permission denied)`, CrashLoopBackOff. Fix: nginx listen 8080 (containerPort ikut), bukan nambah `CAP_NET_BIND_SERVICE` (least privilege, docs/25).
- Kluster dry-run dibiarkan hidup (`kind-aiforge-dryrun`) buat inspeksi manual; teardown: `kind delete cluster --name aiforge-dryrun && docker rm -f kind-registry`.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-09 | DOING | Mulai P-080. Cek M7 (P-070/071/072) sudah DONE (PLAN.md dashboard stale, belum reconcile) — dependency terpenuhi. |
| 2026-07-09 | DONE | deploy/bootstrap (namespaces + AppProject), 3 Helm chart (aiforge/training-runtime/web) + Dockerfile.migrations, 9 file environment overlay (dev/staging/production × 3 komponen), Argo CD ApplicationSet (dev+staging automated) + 3 Application production (manual sync), smoke.sh, .github/workflows/cd.yml (build→dev→smoke→staging→smoke→production manual-approval), Makefile image-build-{migrations,runtime,web,all}/image-push-all, ci.yml image-push-stub dihapus (digantikan cd.yml). helm lint+template 9 kombinasi green. |
| 2026-07-09 | VERIFIED | Dry-run lokal (kind + registry lokal + compose stack, tanpa Argo CD/git remote): helm install 3 chart ke aiforge-dev, migration Job sukses vs Postgres real, smoke.sh 4/4 pass termasuk register→login→/me end-to-end. 2 bug produksi ketemu+fix: pnpm unpinned di web/Dockerfile (pnpm 11 stop baca `pnpm.onlyBuiltDependencies`) dan nginx bind port 80 gagal di non-root pod (pindah ke 8080). |