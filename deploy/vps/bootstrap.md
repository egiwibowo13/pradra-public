# VPS bootstrap (one-time)

Prepares a fresh box so `.github/workflows/deploy-vps.yml` can deploy to it.
Do this **once**, by hand. After it, every deploy is
`git tag vX.Y.Z && git push --tags`.

Target: **2 vCPU · 4 GB RAM · 60 GB disk**, Ubuntu 22.04/24.04.

**§1–4 need root.** They are written with `sudo` so they work whether you log in
as a sudo user or as root (where `sudo` is a no-op). §5 onwards runs as the
`deploy` user.

> Note the `| sudo tee -a` in §2: `sudo echo x >> /etc/fstab` does **not** work.
> The `>>` redirect is performed by your shell, as your user, before sudo ever
> runs — so it fails with "Permission denied" on a root-owned file.

Everything here is deliberately manual and documented rather than automated:
it happens once, and a bad automated box-provisioning script is harder to debug
than a checklist.

---

## 1. Docker

```bash
curl -fsSL https://get.docker.com | sh
docker compose version   # must be v2
```

## 2. Swap (cushions training spikes on 4 GB)

```bash
sudo fallocate -l 4G /swapfile
sudo chmod 600 /swapfile
sudo mkswap /swapfile
sudo swapon /swapfile
echo '/swapfile none swap sw 0 0' | sudo tee -a /etc/fstab

free -h | grep -i swap    # verify: should show 4.0Gi
```

Some providers use a filesystem where `fallocate` fails with "operation not
supported". Fall back to `dd`:

```bash
sudo dd if=/dev/zero of=/swapfile bs=1M count=4096 status=progress
sudo chmod 600 /swapfile && sudo mkswap /swapfile && sudo swapon /swapfile
```

## 3. Host-wide docker log rotation

Covers every container, including ones the compose file doesn't set logging on.

```bash
sudo tee /etc/docker/daemon.json >/dev/null <<'JSON'
{ "log-driver": "json-file", "log-opts": { "max-size": "20m", "max-file": "5" } }
JSON
sudo systemctl restart docker
```

## 4. Deploy user

CI gets SSH access to this box. Give it its own non-root user — **never deploy
as root over SSH from CI.** The user needs docker group membership and nothing
else.

```bash
sudo adduser --disabled-password --gecos "" deploy
sudo usermod -aG docker deploy     # docker group == root-equivalent; that is the
                                   # cost of this design, and why the key below
                                   # is dedicated and revocable.
```

Generate a **dedicated, passphrase-less** keypair for CI (on your workstation,
not on the box):

```bash
ssh-keygen -t ed25519 -f ~/.ssh/aiforge_vps_deploy -C "github-actions-deploy" -N ""
```

Install the public half on the box:

```bash
sudo mkdir -p /home/deploy/.ssh && sudo chmod 700 /home/deploy/.ssh
sudo tee -a /home/deploy/.ssh/authorized_keys >/dev/null <<'KEY'
ssh-ed25519 AAAA...   github-actions-deploy
KEY
sudo chmod 600 /home/deploy/.ssh/authorized_keys
sudo chown -R deploy:deploy /home/deploy/.ssh
```

The **private** half goes into the GitHub repo secret `VPS_SSH_KEY` (§8).
Keep no other copy of it. To revoke CI's access, delete this one line from
`authorized_keys` — that is the entire blast-radius control.

## 5. Repo checkout

The compose file bind-mounts `./observability/*`, so the box needs the tree,
not just one file. The deploy script checks it out at the tag being deployed.

```bash
sudo mkdir -p /opt/aiforge && sudo chown deploy:deploy /opt/aiforge
sudo -u deploy git clone https://github.com/<owner>/<repo>.git /opt/aiforge
```

Public repo → HTTPS clone is fine (read-only, no creds on the box). Private repo
→ add a **read-only deploy key** for the repo and clone over SSH.

## 6. GHCR pull credentials

The box pulls images with its **own read-only token**. This is never a repo
secret and never passes through the workflow — CI pushes, the box pulls, and the
two credentials are separate on purpose.

Create a classic PAT with **only** `read:packages`
(github.com → Settings → Developer settings → Personal access tokens), then:

```bash
sudo su - deploy      # from here on you ARE the deploy user; no more sudo
echo 'ghp_xxxxxxxxxxxx' | docker login ghcr.io -u <github-username> --password-stdin
# writes ~/.docker/config.json; persists across reboots
```

Nothing else to configure here. The deploy workflow passes `GHCR_OWNER` inline
(it already knows the repo owner), so there is **no export to add to `.bashrc`**
— and adding one wouldn't work anyway: `ssh host 'cmd'` is a non-interactive
shell, and Ubuntu's default `~/.bashrc` returns early for those, so the export
is silently ignored.

Only if you run `deploy.sh` **by hand** on the box, pass it inline:

```bash
GHCR_OWNER=<owner-lowercase> ./deploy/vps/deploy.sh v1.2.3
```

Lowercase — GHCR rejects uppercase path segments, and GitHub owner names can
contain capitals.

## 7. Application secrets (`ENV_VPS`)

Every application secret — DB password, JWT secret, MinIO password, storage keys
— lives in **one GitHub secret named `ENV_VPS`**, holding the entire contents of
`.env.vps`. The deploy workflow installs it at `/opt/aiforge/.env.vps` on every
deploy and is its **only writer**.

> **Do not hand-edit `/opt/aiforge/.env.vps` on the box.** The next deploy
> overwrites it from `ENV_VPS`, so a local fix is a silent revert waiting to
> happen. To change a value: edit `ENV_VPS`, re-run the deploy. One source of
> truth, on purpose.

Generate the content **on your workstation** (not the box — nothing needs to be
written there):

```bash
# straight into the secret, never touching disk:
./deploy/vps/make-env.sh | gh secret set ENV_VPS --env vps

# or, to read it first:
./deploy/vps/make-env.sh > /tmp/env.vps
gh secret set ENV_VPS --env vps < /tmp/env.vps && shred -u /tmp/env.vps
```

Without the `gh` CLI: run `./deploy/vps/make-env.sh`, copy the stdout, and paste
it into Settings → Environments → `vps` → Add secret → `ENV_VPS`.

It asks for the two things only you know:

- **Postgres DSN** — managed, same region, `sslmode=require`, and it **must have
  the `vector` extension** (P-143 RAG). Verify before you pay for it.
- **Domain**, without scheme. It derives `AIFORGE_STORAGE_ENDPOINT=https://s3.<domain>`
  (the **public** host — see §9) and `AIFORGE_FRONTEND_URL=https://<domain>`.

The five secrets are generated with `openssl rand -hex 32`, each independent
(reusing one value across two vars means one leak compromises several
subsystems). The MinIO password/secret-key pair is kept in sync by construction
— compose does not expand `${VARS}` inside an env file, so those values are
written out twice and must move together.

**Re-running `make-env.sh` is a rotation, not a repair.** New secrets invalidate
every live session and make existing sealed connector credentials and
model-adapter keys undecryptable. Generate once.

### Trade-off you are accepting

`ENV_VPS` means GitHub holds every application secret. That is a deliberate
choice (see `plans/P-090`), and the honest accounting is:

- **What you gain:** the box holds no authoritative state. It dies → rebuild,
  deploy, done. No manual backup discipline to forget.
- **What you accept:** anyone who can push a workflow to this repo can exfiltrate
  `ENV_VPS`. Note this was *already* true of `VPS_SSH_KEY` — the `deploy` user is
  in the `docker` group, which is root-equivalent, so an SSH key leak reaches the
  same secrets via the box. `ENV_VPS` widens the exposure less than it first
  appears, but it does widen it: restrict who has write access to the repo, and
  keep required reviewers on the `vps` environment if that set is large.
- The workflow keeps `ENV_VPS` out of third-party actions and pipes it over
  stdin — never an argv, never a remote env var, never a runner file.

### Telegram alerting

Nothing to do on the box. The deploy workflow installs the bot token to
`observability/telegram_token` from the `TELEGRAM_BOT_TOKEN` secret (§8), for
the same reason as `ENV_VPS`: the box must hold nothing authoritative, or a
rebuild loses it.

Losing this one matters more than it looks — **broken alerting is invisible**.
It emits no alert; the absence of alerts is exactly what "healthy" looks like.
You would find out during the incident it was supposed to warn you about.

Get the token and chat id once:

1. Telegram → `@BotFather` → `/newbot` → copy the token.
2. Send the bot any message, open
   `https://api.telegram.org/bot<TOKEN>/getUpdates`, copy the numeric `chat.id`
   (a group id is negative, e.g. `-1001234567890`).
3. Put the **chat id** in `observability/alertmanager.yml` and **commit it**.
   It is an identifier, not a credential, and it has to be in git:
   `deploy.sh` runs `git checkout --force`, so anything edited on the box is
   reverted on the next deploy.
4. Put the **token** in the `TELEGRAM_BOT_TOKEN` secret (§8). Never in git.

## 8. GitHub secrets

First: Settings → Environments → **New environment: `vps`**. Add a required
reviewer here if you want a human gate before each deploy; leave it empty for
straight-through deploys. Either way the environment scopes these secrets to the
deploy job, so the build jobs never see them.

Put all of them on the **`vps` environment** (not repo-wide):

| Secret | Value | |
|---|---|---|
| `ENV_VPS` | entire `.env.vps` content, from §7 | required |
| `TELEGRAM_BOT_TOKEN` | @BotFather token, from §7 | required |
| `VPS_HOST` | box IP / hostname | required |
| `VPS_USER` | `deploy` | required |
| `VPS_SSH_KEY` | contents of the **private** key from §4 | required |
| `VPS_BASE_URL` | `https://<your-domain>` (smoke target) | required |
| `VPS_SSH_KNOWN_HOSTS` | output of `ssh-keyscan -H <host>` run from a machine you trust | recommended |
| `VPS_SSH_PORT` | defaults to 22 | optional |
| `SMOKE_TOKEN` | bearer token for the authenticated `/me` smoke check | optional |

`VPS_SSH_KNOWN_HOSTS` is worth the two minutes: without it, every deploy
re-runs `ssh-keyscan` and trusts whatever host key it gets back, so a MITM at
scan time is never detected. The workflow emits a warning when it's unset.

```bash
ssh-keyscan -H <box-ip> 2>/dev/null | gh secret set VPS_SSH_KNOWN_HOSTS --env vps
```

## 9. TLS proxy (Caddy)

Two vhosts. The `s3.` one is **not optional** and **not cosmetic**: the app
hands the browser presigned URLs (P-081 batch-prediction results), and a SigV4
presignature is bound to the host it was signed for. The proxy must serve that
host **and pass the original `Host` header through**, or every presigned URL
403s on a signature mismatch.

**Point DNS at the box first.** Two A records — `<domain>` and `s3.<domain>` —
must resolve before Caddy starts, or it fails to obtain certificates and retries.
Let's Encrypt rate-limits failures (5/hostname/hour), so a restart loop while
waiting on DNS costs you an hour.

```bash
dig +short your-domain.example      # both must return the box IP
dig +short s3.your-domain.example
```

```caddyfile
# /etc/caddy/Caddyfile
your-domain.example {
    reverse_proxy 127.0.0.1:8080    # aiforge-web (nginx): SPA + /api + /healthz
}

s3.your-domain.example {
    reverse_proxy 127.0.0.1:9000    # aiforge-minio
}
```

That is the whole file. No request-size directive: Caddy does not limit request
bodies by default, so dataset uploads pass through untouched. (Don't add
`request_body { max_size 0 }` — it's invalid Caddyfile syntax on one line, and
`0` would mean *zero bytes allowed*, not "unlimited".)

```bash
sudo caddy validate --config /etc/caddy/Caddyfile   # expect: Valid configuration
sudo systemctl restart caddy                        # restart, not reload: reload
                                                    # needs an already-running unit
```

Caddy preserves the inbound `Host` on `reverse_proxy` by default — that is
exactly what SigV4 needs. **If you use nginx instead, you must set
`proxy_set_header Host $host;` explicitly** (nginx defaults to the upstream
name, which silently breaks every presigned URL) and
`client_max_body_size 0;`.

MinIO binds to `127.0.0.1:9000` in the compose file, so the proxy is the only
public route in.

Firewall:

```bash
sudo ufw allow 22,80,443/tcp && sudo ufw enable
# 9000 (minio) and 80 (aiforge-web) are loopback/host-local — never open them.
```

## 10. First deploy

```bash
git tag v0.1.0 && git push origin v0.1.0
```

Watch Actions → **Deploy VPS**. Then verify on the box:

```bash
docker compose --env-file .env.vps --env-file .env.vps.images \
  -f docker-compose.vps.yml ps
curl -fsS https://your-domain.example/healthz
```

**Rollback:** Actions → Deploy VPS → Run workflow → enter the previous tag.
Nothing rebuilds; the old images are still in GHCR.

## 11. Verify the thing that silently breaks

A green healthz does **not** prove object storage works end to end. Upload
paths and presign paths fail differently, and the presign failure only shows up
in a browser. Do this once, manually, after the first deploy:

1. register → create a workspace/solution/capability
2. upload a dataset (proves server-side write to MinIO)
3. run a batch prediction
4. **click the result download link in the browser** (proves the presign host)

Step 4 is the acceptance test for §9. If it 403s, `AIFORGE_STORAGE_ENDPOINT` is
wrong or the proxy is rewriting `Host`.

## 12. External uptime monitor

Internal Prometheus cannot tell you the box is down — it's on the box. Point
UptimeRobot / BetterStack at `https://your-domain.example/healthz`.
