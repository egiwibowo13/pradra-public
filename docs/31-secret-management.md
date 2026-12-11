# 31-secret-management.md

# Secret Management

## Purpose

This document describes how Pradra Studio stores, references, and serves the
sensitive credentials its features need — LLM provider API keys, external
database usernames/passwords, and object-storage access keys — through a single
central **secret store** rather than embedding secret material in each feature's
own table.

It complements `25-security.md`, which states the platform-wide secrets rules;
this document is the concrete design of the store those rules apply to.

> **Implementation status.** The central secret store is specified in plan
> **P-148** (decisions locked, not yet built). What ships **today** is the same
> encryption envelope applied *per resource*: the model-adapter module (P-140)
> seals each provider API key in `model_adapters.secret_ciphertext`, and the
> connector module (P-085) seals each connection credential in
> `connectors.secret_ciphertext` — both via `internal/pkg/secret` (AES-256-GCM).
> The store below unifies those into one reusable, referenceable resource. The
> per-resource sealed columns remain valid during and after the transition
> (see **Backward compatibility**).

---

# Principles

* **Reference, never embed** — a resource stores a `secret_id`, never the secret
  value. The plaintext is resolved only at the moment it is used (calling a
  provider, connecting to a source), never earlier.
* **Sealed at rest** — every secret value is encrypted with AES-256-GCM before it
  touches the database. The database never holds a plaintext credential.
* **Write-only value** — a secret's value can be set and rotated, but never read
  back through the API. Only non-sensitive metadata (type, name, a small hint) is
  returned.
* **Reusable** — one stored secret can back many resources (e.g. the same
  Anthropic key used by several model adapters), so a key is entered once.
* **Deny leakage** — a secret value never appears in an API response, an audit
  event, a log line, or an OpenAPI example. This is the same posture the
  connector module already enforces (P-085).

---

# The Secret Resource

A **Secret** is a named, typed, encrypted credential owned by an organization.

| Field | Notes |
| --- | --- |
| `id` | UUID. |
| `org_id` | Owning organization. Secrets are **org-scoped** (see Scoping). |
| `name` | Human label, unique per org (case-insensitive). |
| `type` | One of the secret types below; fixes the value shape. |
| `value_ciphertext` | AES-256-GCM sealed JSON payload. Never returned. |
| `hint` | Non-sensitive display aid, e.g. an API key's last 4 characters or a database username. Safe to show. |
| `created_at` / `updated_at` / `rotated_at` | Timestamps. `rotated_at` records the last value change. |
| `created_by` / `updated_by` | Actor references. |
| `deleted_at` | Soft delete. |

## Secret Types

The type fixes the structured payload that is sealed, so a consumer knows which
fields it will get back at resolve time.

| Type | Sealed payload | Used by |
| --- | --- | --- |
| `llm_api_key` | `{ api_key }` | Model adapters (P-140) — Anthropic/OpenAI/self-hosted. |
| `db_credential` | `{ username, password }` | SQL connectors (P-085). |
| `s3_credential` | `{ access_key, secret_key }` | S3 connectors (P-085). |
| `opaque` | `{ value }` | Generic single-value secret (custom headers, tokens) — future consumers. |

---

# Scoping

Secrets are **organization-scoped**. Every workspace in the organization may
reference them.

* Model adapters are org-scoped, so an `llm_api_key` naturally lives at the org.
* Connectors are workspace-scoped, but a workspace belongs to exactly one org, so
  a connector references a secret in **its own org**. When a connector sets a
  `secret_id`, the store validates that the secret's `org_id` matches the
  workspace's org.

This keeps a single credential from being duplicated per workspace and matches
the model-adapter scope, at the cost of org-level (not workspace-level) blast
radius — acceptable because managing secrets is an org-admin responsibility.

---

# Encryption

Secret values are sealed with **AES-256-GCM** using `internal/pkg/secret`
(`Seal` writes `nonce || ciphertext`; a fresh random nonce per call means the
same value encrypts to different bytes each time).

* The key is a base64-encoded 32-byte value in **`AIFORGE_SECRET_KEY`** — one
  key for the whole store.
* When the key is not configured, secret **writes are refused** with a clear
  configuration error rather than persisting anything in the clear (the same
  nil-safe posture the connector and model-adapter modules already take).
* The legacy keys `AIFORGE_MODEL_ADAPTER_SECRET_KEY` and
  `AIFORGE_CONNECTOR_SECRET_KEY` remain only to open pre-existing per-resource
  inline secrets (and, if the optional backfill runs, to re-seal them under
  `AIFORGE_SECRET_KEY`).

External key managers (HashiCorp Vault, cloud KMS) are the intended future
backend — the `ExternalSecret` support already present in the deploy chart
(P-080) is the seam for that. Until then the key is supplied via environment /
mounted secret and the ciphertext lives in Postgres.

---

# API Surface

Base path `/api/v1`, org-scoped, gated on a `manage:secret` permission
(platform_admin, or the org's org_admin).

| Method & path | Purpose |
| --- | --- |
| `POST /organizations/{id}/secrets` | Create a secret (value write-only). |
| `GET /organizations/{id}/secrets` | List secrets — **metadata + hint only**, filterable by `type`. |
| `GET /organizations/{id}/secrets/{secretID}` | Get one secret's metadata. Never its value. |
| `POST /organizations/{id}/secrets/{secretID}/rotate` | Replace the value (bumps `rotated_at`). |
| `DELETE /organizations/{id}/secrets/{secretID}` | Delete — **refused (422) while referenced**. |

Consumers do not fetch plaintext over the API; the value is resolved
**server-side** by the store when a model adapter calls a provider or a connector
runs a sync.

---

# Consumer Integration

## Model Adapters

A model adapter gains a nullable `secret_id`. On create/edit the user **picks an
existing `llm_api_key` secret or creates one inline**; the adapter stores the
reference. At call time the adapter service resolves the key from the store.

## Connectors

A connector gains a nullable `secret_id` referencing a `db_credential` or
`s3_credential` secret. At sync time the connector resolves the credential from
the store and hands it to the SQL/S3 adapter.

## Resolution order (backward compatibility)

Both consumers resolve in this order, so old and new records coexist:

1. If `secret_id` is set → resolve the value from the secret store
   (`AIFORGE_SECRET_KEY`).
2. Otherwise → open the resource's own inline `secret_ciphertext`
   (legacy key), exactly as today.

New resources use `secret_id`; existing inline secrets keep working untouched.
An optional one-off backfill can migrate inline secrets into the store (open with
the legacy key, re-seal under `AIFORGE_SECRET_KEY`, set `secret_id`); the inline
columns are **not dropped**, so the migration is reversible and needs no
plaintext window.

---

# Lifecycle

```text
Create (value sealed)  →  Referenced by adapters/connectors  →  Rotate (value replaced, references unchanged)
                                                             →  Delete (refused while referenced)
```

## Rotation

Rotating a secret replaces its sealed value in place and updates `rotated_at`.
Consumers pick up the new value on their **next** call — no adapter re-pin and no
connector re-configuration. A model adapter's pinned *model identifier* (the
P-140 lineage anchor) is independent of the key, so rotating the key does not
disturb lineage.

## Deletion Guard

A secret that is still referenced by any adapter or connector **cannot be
deleted**; the API returns `422` and reports how many resources still use it. The
operator must repoint or remove those consumers first. This prevents a running
deployment from losing its credential out from under it.

---

# Rules (invariants)

* A secret value is **never** returned by any endpoint — only `type`, `name`, and
  `hint`.
* A secret value **never** enters an audit event, a log line, or telemetry.
* A resource row stores a `secret_id`, never a value.
* Deleting a referenced secret is refused.
* With no `AIFORGE_SECRET_KEY` configured, secret writes are refused rather than
  stored in the clear.
* Cross-org references are rejected: a connector's secret must belong to the
  connector's org.

---

# Related Documents

| Topic | File |
| --- | --- |
| Security (overall) | 25-security.md |
| Database Design | 23-database-design.md |
| Storage Design | 24-storage-design.md |
| Generative AI / model adapters | future/05-generative-ai.md |
| Implementation plan | ../plans/P-148-secret-management.md |
