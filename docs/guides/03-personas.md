# Working by Role (personas)

The lifecycle touches four kinds of people. You will usually be one of them.
This guide says, for each role, **what you own, the tasks you do, and the screens
you live in**. The full journey they collaborate on is the
[Solution Lifecycle](guide-02-solution-lifecycle.md).

## Business Owner

**You own the problem.** You decide what business outcome an AI Solution should
produce and whether a shipped capability is good enough to trust.

- **You care about:** the business goal, acceptance criteria (what "good enough"
  means), and whether a capability is delivering.
- **Typical tasks:** create an AI Solution; define capabilities and their success
  bar; review whether a model meets it; approve promotion to production.
- **Screens:** `/solutions`, capability detail, `/models/:id` (to read the
  evaluation and the gate result).
- **Read:** [Business Overview](guide-01-business-overview.md), [AI Solution](05-ai-solution.md).

You do not need to know the algorithm. You need to know the acceptance criteria
are honest — see [Governance & Trust](guide-04-governance-trust.md).

## Data Scientist

**You own the model's quality.** You turn data into a candidate that clears the
bar.

- **You care about:** representative data, sound features (no
  training-serving skew), and metrics that hold up on held-out data.
- **Typical tasks:** upload and version datasets; define feature sets; run
  training experiments; compare runs; read evaluation reports.
- **Screens:** `/datasets`, feature set detail, `/training`,
  `/training/experiments/:id`, `/training/compare`.
- **Read:** [Dataset](08-dataset-management.md), [Feature Set](09-feature-engineering.md),
  [Training](10-training-engine.md), [Evaluation](12-model-evaluation.md).

## ML Engineer

**You own the path to production and back.** You take a model that passed
evaluation and make it a running, callable, reversible endpoint.

- **You care about:** promotion, deployment health, rollback safety, and that the
  serving contract matches what was trained.
- **Typical tasks:** promote through the Model Registry; create and update
  deployments; wire batch prediction; own rollback (a pointer switch, never a
  retrain); configure retraining policies.
- **Screens:** `/models`, `/deployments`, `/deployments/:id`,
  `/batch-predictions`, retraining on capability detail.
- **Read:** [Model Registry](13-model-registry.md), [Deployment](14-model-deployment.md),
  [Retraining](17-retraining.md).

## Operator

**You own "is it healthy right now?"** You watch deployments in production and
catch decay before it costs the business.

- **You care about:** latency/error/throughput, drift, and alerts that fire on
  real evidence rather than on silence.
- **Typical tasks:** watch dashboards; investigate a drift run; decide whether an
  alert warrants retraining; keep an eye on prediction volume.
- **Screens:** `/monitoring`, drift on `/deployments/:id`.
- **Read:** [Monitoring](16-monitoring.md).

## How the roles hand off

```mermaid
sequenceDiagram
  participant BO as Business Owner
  participant DS as Data Scientist
  participant ML as ML Engineer
  participant OP as Operator
  BO->>DS: define Solution + Capability + acceptance criteria
  DS->>DS: data → features → train → evaluate
  DS->>ML: candidate model that passed evaluation
  ML->>BO: request promotion (gate re-checked)
  BO->>ML: approve
  ML->>OP: deployment running
  OP->>ML: drift / decay signal
  ML->>DS: retrain (same pipeline, same gate)
```

Roles are hats, not headcount — on a small team one person may wear all four. The
platform enforces the **gates** between them regardless of who is wearing which
hat.
