# 25-security.md

# Security

## Purpose

This document describes the security architecture of Pradra Studio.

Pradra Studio is an enterprise platform that handles sensitive data, production models, and business-critical predictions. Security is designed in from the start, not added later.

This document covers authentication, authorization, encryption, secrets, and audit logging.

---

# Security Principles

* **Secure by Default** — every endpoint requires authentication unless explicitly public
* **Least Privilege** — users and services get the minimum access they need
* **Defense in Depth** — security is enforced at multiple layers
* **Encrypt Everywhere** — data is encrypted in transit and at rest
* **Auditable** — every meaningful action is recorded
* **Fail Secure** — errors default to denial, not to access

---

# Authentication

Authentication verifies identity before any access is granted. Detailed behavior is in `20-user-management.md`.

## Authentication Methods

| Method | Use |
| --- | --- |
| Password + MFA | Human users |
| SSO (SAML / OIDC) | Enterprise users via corporate IdP |
| API token | Service accounts and CLI |
| OAuth | Third-party application access |

## Token Security

* Access tokens are short-lived (minutes)
* Refresh tokens are longer-lived but revocable
* API tokens are long-lived, scoped, and rotatable
* Tokens are signed by the Authentication Service and validated at the API Gateway

## Session Controls

| Control | Description |
| --- | --- |
| Idle timeout | UI sessions expire after inactivity |
| Max session length | Absolute cap on token lifetime |
| Concurrent session limit | Caps parallel sessions per user |
| Revoke on suspension | All tokens invalidated when a user is suspended |

## Brute Force Protection

* Login attempts are rate-limited per IP and per account
* Repeated failures trigger temporary account lockout
* Failed attempts are logged for monitoring

---

# Authorization

Authorization decides what an authenticated user may do. Detailed behavior is in `21-role-permission.md`.

## Enforcement Layers

| Layer | Check |
| --- | --- |
| API Gateway | Token valid; tenant resolved |
| Service | Caller has permission for the action |
| Resource | Caller has access to the specific resource within scope |

## Tenant Isolation

* Every request is scoped to an organization
* Tenant context is resolved at the gateway and propagated to services
* Services filter all queries by organization context
* Cross-tenant access requires an explicit shared reference in the database

## Owner-Based Rules

Some actions require ownership in addition to permission.

| Action | Rule |
| --- | --- |
| Promote a model | Capability owner or reviewer |
| Manage a workspace | Workspace owner or administrator |
| Delete an organization | Organization owner |

## Denial Handling

* Denials return `FORBIDDEN`
* Denials are recorded in the audit log
* No resource is modified on denial

---

# Encryption

## In Transit

* All HTTP traffic uses TLS 1.2 or higher
* Internal service-to-service traffic is encrypted
* Database and object storage connections use TLS
* HSTS is enforced on the web UI

## At Rest

| Store | Encryption |
| --- | --- |
| Relational database | TDE or volume-level encryption |
| Object storage | Server-side encryption (SSE-S3 or SSE-KMS) |
| Time-series store | Volume-level encryption |
| Backups | Encrypted with separate keys |

## Key Management

* Encryption keys are managed in a KMS (e.g. AWS KMS, HashiCorp Vault)
* Keys are rotated on a schedule
* Different keys are used for different data classes where appropriate
* Key access is logged

## Sensitive Field Handling

* Sensitive input fields in prediction history are masked or encrypted
* Passwords are hashed with a strong, slow hash (bcrypt or argon2)
* API tokens are stored hashed; the plaintext is shown once at creation

---

# Secrets

Secrets are any value that grants access if leaked: credentials, API keys, connector passwords, signing keys.

## Secrets Store

Pradra Studio provides a central secret store: a service holds each secret sealed
with AES-256-GCM and hands resources a **reference** (`secret_id`) instead of the
value. The plaintext is decrypted server-side only at the moment a service uses
it. The full design — secret types, org scoping, encryption key, consumer
integration (model adapters, connectors), rotation, and the deletion guard — is
in `31-secret-management.md`.

```text
Service
    │  resolves at use time
    ▼
Secret Store  ──seals──▶  AES-256-GCM ciphertext at rest (Postgres)
    │
    ▼
Secret (llm_api_key · db_credential · s3_credential · opaque)
```

The encryption key is supplied via `AIFORGE_SECRET_KEY` (a mounted secret / env
value). An external key manager (HashiCorp Vault, cloud KMS) is the intended
future backend — the `ExternalSecret` seam in the deploy chart (P-080) is there
for it — but is not yet wired.

## Secrets Rules

* Secret **values** are stored only as AES-256-GCM ciphertext, never as plaintext
  — in the relational database or anywhere else. (Envelope encryption in Postgres,
  not a plaintext column; an external KMS backend is a future enhancement.)
* Secrets are never logged in plain text
* Secret values are never returned in API responses — only non-sensitive metadata
  (type, name, hint)
* Resources reference a secret by id, never by value
* Secrets are accessed at runtime by services that need them, decrypted only at
  the point of use

## Secret Rotation

| Secret Type | Rotation |
| --- | --- |
| Database credentials | Automated, periodic |
| Connector credentials | On schedule or on demand |
| API tokens | User-initiated, with overlap for safe rotation |
| Signing keys | On schedule, with old keys honored during overlap |

## Connector Credentials

External dataset connectors resolve their credentials from the secret store; the
connector record holds only a reference (`secret_id`), never the credential
itself. See `31-secret-management.md` for how connector and model-adapter secrets
are stored and resolved.

---

# Audit Log

The audit log records every meaningful action for accountability and investigation.

## Audited Events

| Category | Examples |
| --- | --- |
| Authentication | login, logout, failed login, token issued |
| Authorization | permission denied |
| Resource lifecycle | create, update, delete, promote, deploy, rollback |
| Membership | invite, accept, remove, role change |
| Configuration | organization or workspace config changes |
| Data access | dataset export, model download |

## Audit Record

| Field | Description |
| --- | --- |
| event_id | Unique identifier |
| organization_id | Tenant context |
| actor_id | User or service that acted |
| action | What was done |
| resource_type | Type of resource affected |
| resource_id | Identifier of the resource |
| details | Additional context (JSON) |
| request_id | Correlates to the API request |
| ip_address | Source IP |
| user_agent | Client user agent |
| created_at | When the event occurred |

## Audit Properties

* Append-only — audit records are never modified or deleted
* Retained per the organization's retention policy
* Searchable by actor, resource, action, and time range
* Exportable for compliance reviews

## Tamper Protection

* Audit logs are stored in a separate location from operational data
* Administrative access to audit logs is itself audited
* Logs are replicated to a separate region

---

# Network Security

## Network Segmentation

| Zone | Description |
| --- | --- |
| Public | API Gateway and web UI only |
| Internal | Service-to-service traffic |
| Data | Database, object storage, secrets store |
| Compute | Training and inference runtimes |

Traffic between zones is restricted by network policy. Only the API Gateway is exposed to the public internet.

## IP Allowlisting

Organizations can configure IP allowlists that restrict API access to known networks.

## Service-to-Service Auth

Internal services authenticate to each other using short-lived service identities, not long-lived shared credentials.

---

# Vulnerability and Patching

* Dependencies are scanned for known vulnerabilities
* Base container images are kept current
* Security patches are applied on a rolling schedule
* Findings are tracked to closure

---

# Security in the Platform

## Responsibilities

* Enforce authentication at the gateway
* Enforce authorization at every service
* Manage encryption keys via KMS
* Manage secrets via the secrets store
* Record audit events for all meaningful actions
* Detect and alert on suspicious patterns

## Interactions

```text
API Gateway
    │
    ├──► Authentication Service (validate tokens)
    ├──► Role & Permission Service (authorize)
    │
    ▼
Services
    │
    ├──► Secrets Store (fetch secrets at runtime)
    ├──► KMS (encrypt/decrypt data)
    └──► Audit Log (record events)
```

---

# Best Practices

## Deny by Default

Every new endpoint starts requiring authentication and authorization. Open endpoints are the exception, not the rule.

## Rotate Everything

Rotate credentials, tokens, and keys on a schedule. Manual rotation is acceptable; never rotating is not.

## Never Log Secrets

Audit logs must never contain credentials, tokens, or sensitive values. Mask them at the logging boundary.

## Separate Duties

The person who builds a model should not be the only one who can promote it. Separation of duties prevents unilateral production changes.

## Monitor Denials

A spike in authorization denials often signals a misconfigured role or a probing attacker. Investigate, don't ignore.

## Test Backups Encrypted

Backups must be encrypted and tested. An unencrypted or unrestorable backup is a liability, not a safeguard.

## Plan for Breach

Define what happens if a token or secret leaks: revocation, audit review, notification. Incident response is faster when planned.

## Keep Audit Append-Only

Never allow edits to audit records. The moment audit is editable, it stops being audit.

---

# Related Documents

| Topic | Document |
| --- | --- |
| Core concepts | 03-core-concepts.md |
| System architecture | 04-system-architecture.md |
| User Management | 20-user-management.md |
| Role & Permission | 21-role-permission.md |
| API Design | 22-api-design.md |
| Database Design | 23-database-design.md |
| Storage Design | 24-storage-design.md |
| Secret Management | 31-secret-management.md |
| Deployment Architecture | 26-deployment-architecture.md |