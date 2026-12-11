# How the platform works

Pradra Studio takes an AI capability through one continuous life: define the
problem, prepare the data, train and evaluate, deploy, and keep watching it in
production. This page is the map; every stage links to its own section.

## The lifecycle at a glance

```mermaid
flowchart LR
  subgraph Define
    S[Solution] --> C[Capability]
  end
  subgraph Build
    D[Dataset] --> T[Train & evaluate]
  end
  subgraph Operate
    P[Deploy & predict] --> M[Monitor]
  end
  C --> D
  T -->|passes the quality gate| P
  M -->|drift detected| T
```

The arrows only move forward through a **quality gate**: a trained model
reaches production only when it passes the [acceptance
criteria](12-acceptance-criteria.md) you defined. And the loop closes — when
[monitoring](50-monitoring.md) sees the real world drift away from the training
data, [retraining](51-drift-and-retraining.md) feeds a fresh candidate back
through the very same gate.

## Stage by stage

1. **Define the solution.** Create an [AI Solution](10-solutions.md) for the
   business problem, then add one [capability](11-capabilities.md) per
   prediction you need. Each capability declares its contract — the inputs it
   takes and the outputs it returns.
2. **Prepare the data.** [Upload a dataset](20-datasets.md) (or pull one in
   through a [connector](22-connectors.md)), let the platform validate it, and
   define the [feature set](21-feature-sets.md) the model will learn from.
3. **Train and evaluate.** [Submit a training run](30-training.md). Every run
   is recorded as an [experiment](31-experiments.md); the resulting candidate
   model is [evaluated](32-models-and-evaluation.md) against your acceptance
   criteria.
4. **Deploy.** Promote the model that passed and [deploy
   it](40-deployments.md). Your applications call a stable endpoint —
   [in real time](41-realtime-predictions.md) or [in batch](42-batch-predictions.md).
5. **Operate.** [Monitoring](50-monitoring.md) tracks health and quality,
   [drift detection](51-drift-and-retraining.md) watches the data, and
   [budgets](52-budgets-and-costs.md) keep generative spend under control.

## The same rails for every kind of AI

Classic machine learning, [generative capabilities](60-ai-studio.md) built on
large language models, and [agents](71-agents.md) all live inside the same
solutions, pass the same kind of quality gate, and are monitored in the same
place. Your team learns one workflow, not three.

## Everything is versioned

Datasets, feature sets, models, prompts, and knowledge sources are all
**versioned**: a change never overwrites what production depends on, and going
back is a pointer switch, not a rebuild. That is what makes rollback instant
and audits possible — see [Governance & audit](86-governance-and-audit.md).

## Next

- Do it yourself in ten steps: the [Quickstart](03-quickstart.md).
- Or start with the first concept: [Solutions](10-solutions.md).
