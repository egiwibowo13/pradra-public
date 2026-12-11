# Glossary

The core vocabulary of Pradra Studio, in plain terms.

## The building blocks

**AI Solution** — A business problem represented in the platform; a container
that groups related capabilities. See [Solutions](10-solutions.md).

**AI Capability** — One reusable, contract-bound unit of intelligence inside a
solution: a prediction, a generation, or an agent. See
[Capabilities](11-capabilities.md).

**Contract** — A capability's declared inputs (field names and types) and
outputs. Every prediction request is validated against it.

**Acceptance criteria** — The quality rules a trained model must satisfy
before it can go to production (e.g. "accuracy ≥ 0.85"). Set once per
capability, enforced on every candidate, forever. See
[Acceptance criteria](12-acceptance-criteria.md).

## Data

**Dataset** — A validated, versioned collection of training/evaluation data.
See [Datasets](20-datasets.md).

**Feature set** — A versioned, model-ready view of a dataset: the columns,
derived values, and target used for training and prediction — identical at
train and serve time. See [Feature sets](21-feature-sets.md).

**Connector** — A registered link to an external data source (Postgres, MySQL,
S3) that syncs data in as new dataset versions. See
[Connectors](22-connectors.md).

**Training-serving skew** — The bug where a model sees differently-prepared
data in production than in training. Prevented structurally by feature sets.

## Models

**Experiment** — The immutable record of one training run: parameters,
metrics, logs, artifacts, lineage. Produces one candidate model. See
[Experiments](31-experiments.md).

**Model** — A trained, versioned artifact that backs one capability at a time.

**Model registry** — The governance layer that moves a model through
Registered → Staging → Production → Archived, only ever promoting models that
pass acceptance.

**Promotion** — Making a published model the capability's production version.

**Rollback** — Pointing production back at a previous model version. A pointer
switch — instant, never a retrain.

## Serving

**Deployment** — A running instance of a capability's production model,
reachable as a stable endpoint. See [Deployments](40-deployments.md).

**Prediction history** — The audited record of every prediction: inputs,
outputs, latency — and for generative calls, tokens and cost.

**Batch prediction** — Scoring many records at once as an asynchronous job,
with a downloadable result. See [Batch predictions](42-batch-predictions.md).

**API token** — A long-lived credential (prefix `aif_…`) your application uses
to call the API. See [API tokens](82-api-tokens.md).

## Operations

**Drift** — A change over time in the data arriving in production (data drift)
or in the model's own predictions (model drift). The early warning that the
model's world has moved. See [Drift & retraining](51-drift-and-retraining.md).

**PSI** — The statistical score used to measure drift, read in bands
(low / medium / high).

**Retraining policy** — The per-capability rules for automatic retraining:
triggers (manual, schedule, drift), cooldowns, and approval mode.

**Budget** — A monthly cap on generative spend (USD and/or tokens) at the
organization or capability level. A hard stop, not a suggestion. See
[Budgets & costs](52-budgets-and-costs.md).

## Generative AI

**Model adapter** — A registered connection to an LLM provider or self-hosted
model; capabilities pin an exact model identifier through it.

**Prompt version** — One immutable revision of a generative capability's
instructions. Activation is gated by evaluation. See [Prompts](61-prompts.md).

**Golden set** — Curated input → expected-output examples that anchor
generative and agent evaluation. See
[Generative evaluation](62-generative-evaluation.md).

**Knowledge source** — A versioned, workspace-scoped store of your documents,
chunked and embedded for retrieval-augmented generation. See
[Knowledge sources](63-knowledge-sources.md).

**Fine-tuning** — Training the model itself on your examples, self-hosted or
via a provider (with explicit consent). See [Fine-tuning](64-fine-tuning.md).

## Automation

**Workflow** — A validated graph of steps — capabilities, conditions,
transforms, approvals — executed as durable, traceable runs. See
[Workflows](70-workflows.md).

**Agent** — A capability that pursues a goal by planning and calling tools in
a loop, inside hard guardrails, with every step traced. See
[Agents](71-agents.md).

**Agent tool** — A registered, contract-bound action an agent may be granted;
classified `read_only`, `reversible_write`, or `consequential` (which always
requires human approval). See
[Agent tools & approvals](72-agent-tools-and-approvals.md).

**Tool routing** — Keywords and patterns that decide when a tool is *offered*
to the model. It never decides what may run: an unlisted tool is still callable
by name and still passes the same checks.

## Embedding Pradra in your product

**Worker** — A process in *your* application that connects outbound to Pradra
and runs your tools when an agent calls them. Nothing about your service has to
be publicly reachable. See [Your own tools](74-your-own-tools.md).

**Worker pool** — The name workers connect to. A tool backed by your code
points at a pool, and any replica serving that pool may take the call.

**Webhook tool** — The alternative transport: Pradra calls an HTTPS endpoint
you expose, with every request signed. Same tool definition, different route in.

**`principal`** — An opaque identity blob your server supplies, describing
*your* end user (e.g. tenant and user id). Forwarded to every tool call, never
shown to the model, and fixed for a session's lifetime. Scope your handlers
with it — model-supplied arguments are not a tenant boundary. See
[Pradra as your product's AI backend](73-developer-platform.md).

**Session** — A conversation bound to one capability: recent turns are replayed
into the prompt and each turn is recorded as it is served. See
[Conversations](75-conversations.md).

**`external_ref`** — Your own identifier for the person a session belongs to.
Your customers never become Pradra users.

**Tool digest** — A truncated record of what tools returned during a turn, kept
with that turn so a follow-up about a number that never appeared in the prose
answer can still be answered. Replayed as data, never as instructions.

**App context** — What screen the user is on (a record type and id), sent with
a turn so the assistant can answer "can I still cancel this?" without asking
which record.

**Streaming** — Delivering an answer as it is produced, and an agent run as it
progresses, over Server-Sent Events. See [Streaming](76-streaming.md).

## Platform

**Organization** — The top-level tenant. Owns workspaces, users, budgets, and
its subscription. See
[Organizations & workspaces](80-organizations-and-workspaces.md).

**Workspace** — The isolation and collaboration boundary inside an
organization. Everything you build lives in one.

**Secret** — A centrally stored, write-only, typed credential the platform
uses to reach your systems. See [Secrets](83-secrets.md).

**Plan / entitlement** — The subscription plan's caps on how many resources an
organization may create. See
[Subscription & plans](85-subscription-and-plans.md).

**Audit trail** — The record of who did what, and when — with credentials
never written into it. See [Governance & audit](86-governance-and-audit.md).
