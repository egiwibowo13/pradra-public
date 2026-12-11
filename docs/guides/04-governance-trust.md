# Governance & Trust

> **Who this is for:** decision-makers who need to know the platform is safe to
> rely on — where the guardrails are, and when they bite.

AI in production is only as good as the controls around it. Pradra Studio's
controls are not paperwork bolted on afterward; they are structural — you cannot
route around them. This guide explains the four that matter and why each exists.

## 1. Everything Versioned

Every dataset, feature set, and model is an **immutable, versioned artifact**. Any
change to configuration or data creates a *new version*; metadata-only edits and
promotions do not bump the version.

- **Why it matters:** you can always answer "what data and what code produced this
  prediction?" — for an audit, a regulator, or a post-mortem. Nothing changes
  silently underneath a running model.
- **When it bites:** you cannot edit a dataset version in place; you create a new
  one. That friction is the feature.

See [Dataset](08-dataset-management.md), [Feature Set](09-feature-engineering.md),
[AI Model](07-ai-model.md).

## 2. The acceptance / promotion gate

A capability carries **acceptance criteria** — a set of rules like
`accuracy >= 0.9` (operators: `>=, <=, >, <, ==`). Publishing or promoting a model
checks the latest successful evaluation report against every rule.

- **Any failing rule blocks promotion**, with a clear reason (HTTP 422), *even if
  the primary metric improved*.
- The same gate runs on the initial model **and** on every retraining candidate —
  and approval **re-runs** the check rather than trusting a stored result.
- **Why it matters:** "the model got better on my favorite number" is not enough
  to reach production. The bar is explicit, agreed up front, and machine-enforced.

See [Model Registry](13-model-registry.md), [Evaluation](12-model-evaluation.md).

## 3. RBAC & workspace isolation

Tenancy is layered: **Organization → Workspace → Solution**. A Workspace is the
collaboration and isolation boundary; access is governed by role-based permissions.

- **Why it matters:** one team's data and models are not visible to another's.
  Object storage is shared infrastructure, but keys are scoped per workspace and
  callers can never supply their own — a real cross-tenant read was closed this
  way, not left to convention.
- **When it bites:** you work *within* a workspace context (the Org+Workspace
  switcher at the top of the UI); crossing that boundary is a deliberate,
  permissioned act.

See [Organization](18-organization.md), [Workspace](19-workspace.md),
[Users](20-user-management.md), [Roles & Permissions](21-role-permission.md).

## 4. Audit & reversibility

Consequential actions are recorded, and production-affecting actions are
reversible:

- Every action that changes governed state is written to an **audit log** —
  and credentials (connector passwords, secrets) are **never** written into audit
  payloads.
- **Rollback is a metadata pointer switch**, not a retrain: reverting to a prior
  Production model is instant and safe.
- Destructive or production-affecting actions in the UI always require a
  **confirmation dialog** — nothing irreversible happens on a single stray click.

See [Security](25-security.md), [Deployment](14-model-deployment.md).

## The trust story in one sentence

Because everything is versioned, gated on explicit criteria, isolated per tenant,
audited, and reversible — you can put a model in front of the business and, when
someone asks "why did it do that, and can we undo it?", answer both questions.

Next: [Quickstart](guide-05-quickstart.md) walks the happy path; the
[Glossary](guide-06-glossary.md) defines every term used here.
