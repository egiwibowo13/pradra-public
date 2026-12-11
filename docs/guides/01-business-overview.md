# Business Overview

> **Who this is for:** anyone deciding whether — and how — to use Pradra Studio
> to solve a business problem. No machine-learning background assumed.

## What Pradra Studio is

Pradra Studio is an **AI Solution Lifecycle Platform**. Most ML tools are
organized around *training a model*. Pradra Studio is organized around solving a
**business problem** end to end: getting data in, turning it into a governed,
deployed capability your applications can call, and keeping that capability
healthy over time.

The guiding question is **"what business problem am I solving?"** — not "which
algorithm should I use?". The algorithm is an implementation detail the platform
manages for you.

## The "Business First" idea

Everything in the platform hangs off one top-level concept: the **AI Solution** —
a business problem, represented in one place. A Solution groups one or more **AI
Capabilities** (a fraud check, a demand forecast, a churn score) that share the
same data, infrastructure, governance, and monitoring.

Concretely, an "Asset Intelligence" Solution might bundle three capabilities:
Predictive Maintenance, Remaining Useful Life, and Failure Prediction. They live
together because they serve one business goal, not because they use the same
math.

The five principles the platform is built on:

| Principle | What it means for you |
|---|---|
| **Business First** | You model the problem, not the pipeline. |
| **Reusable Infrastructure** | Data, compute, and governance are shared across capabilities, not rebuilt each time. |
| **Everything Versioned** | Every dataset, feature set, and model is a versioned, auditable artifact — nothing changes silently. |
| **API First** | Every capability is reachable over a stable REST API the moment it is deployed. |
| **Cloud Native** | Portable across environments; no single-cloud lock-in. |

## When to reach for an AI Solution — and when not to

Use Pradra Studio when the decision you want to automate is **repeated, data-rich,
and tolerant of a confidence score** rather than a hard rule: which transactions
to review, which machines to service next, what demand to expect. These are
problems where past examples predict future outcomes.

It is the **wrong tool** when a plain business rule already answers the question
("block orders over the credit limit"), when you have no representative history to
learn from, or when a wrong answer is unacceptable and un-reviewable. AI adds a
probabilistic layer with real governance cost — reach for it when that layer buys
you something a rule cannot.

## The seven capability types

Every AI Capability is one of exactly seven types — pick the one that matches the
shape of your question:

- **classification** — which category? (spam / not-spam, fraud / legitimate)
- **regression** — how much? (price, demand quantity)
- **forecasting** — how much, over future time? (next-quarter sales)
- **clustering** — which natural groups exist? (customer segments)
- **recommendation** — what next for this user? (products, content)
- **anomaly_detection** — what looks abnormal? (unusual transactions)
- **time_series_anomaly** — what looks abnormal *over time*? (sensor spikes)

## Where to go next

- Follow the whole journey once, top to bottom → [Solution Lifecycle](guide-02-solution-lifecycle.md)
- See what *you* specifically do → [Personas](guide-03-personas.md)
- Build your first one, hands-on → [Quickstart](guide-05-quickstart.md)
- Look up a term → [Glossary](guide-06-glossary.md)

The full conceptual background lives in the concept docs, starting at
[Introduction](01-introduction.md) and [Product Vision](02-product-vision.md).
