# Quickstart — build your first AI Solution

This is the hands-on path from an empty account to one live prediction. Follow the
steps in order; each links the screen you use. It assumes the app is running and
you can sign in (see [Local Dev](LOCAL_DEV.md) to bring the stack up).

For the *why* behind each step, keep [Solution Lifecycle](guide-02-solution-lifecycle.md)
open alongside this.

## Before you start

- An account, and an **Organization + Workspace** selected in the context
  switcher at the top of the app. Everything you create lands inside that
  workspace.
- We will build a simple **classification** capability (the shape is the same for
  the other six types).

## Steps

### 1. Create an AI Solution
Go to `/solutions` → **New Solution**. Give it a business name ("Customer
Retention"). It starts as `Draft`. → [AI Solution](05-ai-solution.md)

### 2. Add an AI Capability
Open the solution, add a capability. Pick the **type** (`classification`) and
declare its **input contract** — the fields callers will send and their types.
The contract is validated on save. → [AI Capability](06-ai-capability.md)

### 3. Bring in a Dataset
Go to `/datasets` → upload a CSV (or set up a **Connector** at `/connectors` to
pull from Postgres / MySQL / S3). The upload is validated and becomes an
immutable **version 1**. → [Dataset](08-dataset-management.md)

### 4. Define a Feature Set
On the dataset, define a **Feature Set** from that version: choose the features
and, for supervised learning, the **target** column. This versioned definition is
used identically at train and serve time. → [Feature Set](09-feature-engineering.md)

### 5. Train — run an Experiment
Go to `/training` → start a training job for your capability against the feature
set version. Watch it at `/training/experiments/:id`. A successful run produces a
**candidate model**. → [Training](10-training-engine.md)

### 6. Evaluate
Review the **evaluation report** on the model — the metrics computed on held-out
data. This is the evidence the promotion gate will read. → [Evaluation](12-model-evaluation.md)

### 7. Promote through the Model Registry
Go to `/models` → promote the candidate toward **Production**. Promotion only
succeeds if the evaluation clears the capability's **acceptance criteria**; a
failing rule blocks it with a reason. → [Model Registry](13-model-registry.md)

### 8. Deploy
Go to `/deployments` → create a deployment of the Production model. It exposes a
stable prediction endpoint once `Running`. → [Deployment](14-model-deployment.md)

### 9. Make a prediction
From the deployment detail page you can send a test prediction. Programmatically,
call the endpoint with a Bearer token and a body shaped like the contract:

```bash
curl -X POST https://your-host/api/v1/predict/{capability} \
  -H "Authorization: Bearer $AIFORGE_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"inputs": {"age": 30, "income": 50000}}'
```

The response carries the prediction, and every call is logged to Prediction
History. → [Prediction](15-prediction-service.md)

> The **Getting Started** page in the portal has runnable curl / fetch tabs
> against your live API — and SDK tabs once the SDKs ship.

### 10. Watch it
Go to `/monitoring` to see latency, errors, throughput, and drift for your new
deployment. When drift or a schedule says the model is stale, **retraining**
re-runs this same pipeline on fresh data — gated the same way. → [Monitoring](16-monitoring.md), [Retraining](17-retraining.md)

## You're done

You took a business problem to a governed, deployed, monitored capability serving
predictions over an API. That is the whole loop — everything else is depth on one
of these ten stages.

- Confused by a term? → [Glossary](guide-06-glossary.md)
- Want the guarantees behind the gates? → [Governance & Trust](guide-04-governance-trust.md)
