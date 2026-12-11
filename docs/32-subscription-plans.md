# 32-subscription-plans.md

# Subscription Plans & Entitlements

## Purpose

This document describes how Pradra Studio meters **what an organization is
allowed to create** — its plan and the resource limits that plan grants —
through a central **subscription** facility, rather than hard-coding quotas or
leaving them unenforced.

Every organization is on exactly one subscription plan. The plan defines
**entitlements**: the maximum number of AI Solutions, AI Capabilities per
Solution, workspaces, datasets, deployments, and members it may create. A new
organization is placed on a default plan automatically at registration; moving
to a higher plan is a **paid upgrade** handled by the separate payment facility.

It complements `18-organization.md` (the tenant this applies to),
`21-role-permission.md` (who may manage plans)..

> **Implementation status.** Specified in plan **P-190**. This document grants and
> enforces limits; it does not charge money.

---

# Principles

* **One plan per organization** — an org always has exactly one active
  subscription. Enforced by the database, not only the application.
* **Default on registration** — a newly registered org is auto-subscribed to the
  single plan marked as default (`regular`), so the platform is usable
  immediately without a purchase.
* **Super-admin owns the catalog** — the set of plans and each plan's limits is
  managed only by a platform administrator (`platform_admin`), never by an
  ordinary org member.
* **Entitlement, not metering** — a plan limits *counts of resources* (how many
  solutions, capabilities…). This is distinct from **usage metering**
  (tokens/cost per prediction), which is the budget facility's job
  (plan P-145). The two never merge.
* **Live limits, grandfathered resources** — limits are read live from the plan,
  so a super-admin raising a limit benefits subscribers instantly. Lowering a
  limit never deletes existing resources; it only blocks *new* creation beyond
  the count already in place.
* **Upgrade is paid, downgrade is a plan change** — a self-serve upgrade always
  is handled by an administrator. The subscription facility itself only exposes a
  `ChangePlan` operation, callable by a platform admin or by the payment
  facility once a charge succeeds.

---

# The Domain Model

Two resources, plus the enforcement seam.

## Subscription Plan

A **Plan** is a platform-level catalog entry (not owned by any organization),
managed by `platform_admin`.

| Field | Notes |
| --- | --- |
| `code` | Stable unique identifier (`regular`, `pro`, `enterprise`). |
| `name` / `description` | Human-facing catalog copy. |
| `limits` | JSON map of limit key → maximum. Absent/null key = unlimited. |
| `is_default` | Exactly one plan is the default (auto-subscribe target). |
| `is_active` | Inactive plans are hidden from new subscriptions; existing subscribers keep them. |
| `display_price_usd` | Optional catalog price for display only — this module does not charge. |
| `sort_order` | Presentation order in the catalog. |

### Limit keys (the "subscription configuration")

Limits are a whitelisted, typed key set — adding a new key needs no schema
migration, only a whitelist entry.

| Key | Caps |
| --- | --- |
| `max_solutions` | AI Solutions per org |
| `max_capabilities_per_solution` | AI Capabilities inside one Solution |
| `max_workspaces` | Workspaces per org |
| `max_datasets` | Datasets per org |
| `max_deployments` | Running deployments per org |
| `max_members` | Users per org |

Example — the default `regular` plan:

```json
{ "max_solutions": 1, "max_capabilities_per_solution": 3, "max_workspaces": 1 }
```

`regular` → one Solution holding at most three Capabilities. `pro` /
`enterprise` raise or unset these.

## Organization Subscription

An **Org Subscription** binds one organization to one plan.

| Field | Notes |
| --- | --- |
| `org_id` | The subscriber (one active subscription per org, DB-enforced). |
| `plan_id` | The plan in force; limits are read live from it. |
| `status` | `active`, `past_due`, `canceled`. |
| `current_period_start` / `end` | Plan period window (null unless an administrator sets it). |
| `started_at` | When the org first went onto this subscription. |

## Entitlement check (the enforcement seam)

Enforcement is a single operation the resource modules call before creating a
limited resource:

```
Check(org, limit_key, current_count)
    → ok            if current_count < limit  (or the limit is unset)
    → 403 PLAN_LIMIT_EXCEEDED   otherwise
```

The **calling module supplies the current count** (it owns that data); the
subscription facility only resolves the plan's limit and compares. So creating a
second Solution on `regular` is refused, and creating a fourth Capability in a
Solution on `regular` is refused — each with `403 PLAN_LIMIT_EXCEEDED` and a
message pointing at the upgrade path.

---

# Lifecycle

```
Org registered ──auto──► Subscription(active, plan = default `regular`)
      │
      │  create resources … each create: Check(org, key, count)
      │        within limit → allowed
      │        over  limit → 403 PLAN_LIMIT_EXCEEDED (upgrade to proceed)
      │
      ▼
Upgrade requested ──► administrator approves ──► ChangePlan(org, pro)
      │                                                   │
      │                                                   ▼
      │                                        limits widen immediately
      ▼
Downgrade / cancel ──► ChangePlan(org, lower)  (existing resources grandfathered)
```

A `platform_admin` may call `ChangePlan` directly (manual or complimentary
grants) without going through payment.

---

# Roles & Permissions

| Action | Who |
| --- | --- |
| Create / edit / delete plans, set limits | `platform_admin` only (permission `manage:subscription_plan`, platform scope) |
| View an org's own subscription & usage | Org member (`org_admin` and above) |
| Change an org's plan (`ChangePlan`) | `platform_admin`, or the payment facility after a successful charge |
| Request an upgrade | Any org member → handled by an administrator |

The catalog is a cross-tenant surface (one set of plans for the whole platform),
which is exactly why it is `platform_admin`-only, consistent with how other
platform-level surfaces are gated.

---

# API Direction

Base path `/api/v1`, conventions per `22-api-design.md`.

| Method & path | Purpose | Auth |
| --- | --- | --- |
| `GET/POST /subscription-plans` | List / create catalog plans | `platform_admin` |
| `GET/PATCH/DELETE /subscription-plans/{id}` | Read / update limits / retire a plan | `platform_admin` |
| `GET /organizations/{id}/subscription` | The org's current plan, limits, and usage | org member |
| `PUT /organizations/{id}/subscription` | Change plan (`ChangePlan`) | `platform_admin` / payment |

Over-limit creation returns the standard error envelope with code
`PLAN_LIMIT_EXCEEDED` at HTTP 403 — kept inside the documented code set of
`22-api-design.md` rather than introducing 402, with a message that names the
limit hit and points to upgrading.

---

# Relationships to Other Concepts

| Concept | Relationship |
| --- | --- |
| Organization (`18`) | The subscriber; every org has exactly one subscription. |
| Role & Permission (`21`) | `platform_admin` gates the catalog; `manage:subscription_plan`. |
| AI Solution (`05`) / AI Capability (`06`) | The first entitlements enforced (`max_solutions`, `max_capabilities_per_solution`). |
| Budget & Cost (P-145) | Sibling but distinct: entitlement = resource counts; budget = token/cost usage. Never merged. |

---

# Related Documents

| Topic | Document |
| --- | --- |
| Organization (tenant) | `docs/18-organization.md` |
| Roles & permissions | `docs/21-role-permission.md` |
| API design & error envelope | `docs/22-api-design.md` |
| Operating model (SaaS/on-prem) | `docs/future/10-generative-ai-operating-model.md` |
| Implementation plan | `plans/P-190-subscription-plans.md` |
