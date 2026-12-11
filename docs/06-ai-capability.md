# 06-ai-capability.md

# AI Capability

## Purpose

This document describes the AI Capability concept in detail.

An AI Capability is a modular, reusable intelligence unit within an AI Solution. It delivers one specific business outcome and can evolve independently from other capabilities in the same solution.

This document covers capability types, lifecycle, configuration, input and output contracts, and relationships with other concepts.

---

# Capability Definition

An AI Capability solves one specific aspect of a business problem.

Where an AI Solution captures the business problem, an AI Capability delivers the outcome that solves it.

A capability is:

* **Outcome-oriented** — named after the result it delivers
* **Modular** — evolves independently from other capabilities
* **Reusable** — can power multiple AI Solutions or applications
* **Contract-bound** — exposes a stable input/output contract to consumers

## Example

Within an Asset Intelligence solution:

| Capability | Outcome |
| --- | --- |
| Predictive Maintenance | Predicts which asset will fail next |
| Remaining Useful Life | Estimates how long an asset can still operate |
| Failure Prediction | Predicts the failure mode of an asset |

Each capability has its own model, dataset, training, and deployment, but all roll up to the same AI Solution.

---

# Capability Types

Capabilities are classified by the type of intelligence they deliver.

| Capability Type | Description | Example |
| --- | --- | --- |
| Classification | Assigns an input to one of several categories | Failure Prediction |
| Regression | Predicts a continuous numerical value | Remaining Useful Life |
| Forecasting | Predicts future values over a time horizon | Energy Consumption Forecasting |
| Clustering | Groups similar items without predefined labels | Customer Segmentation |
| Recommendation | Suggests relevant items for a given context | Recommendation Engine |
| Anomaly Detection | Identifies unusual patterns or outliers | Defect Detection |
| Time Series Anomaly | Detects anomalies in sequential data | Machine Failure Detection |

The capability type determines:

* The set of applicable algorithms
* The evaluation metrics used
* The shape of input and output contracts
* The applicable monitoring metrics

---

# Capability Lifecycle

A capability progresses through lifecycle stages that track it from definition to retirement.

```text
Draft → Configured → Trained → Deployed → Monitored → Retired
```

## Draft

The capability is being defined.

* Name, description, and capability type are set
* Input and output contracts are defined
* No model is bound yet

## Configured

The capability is ready for training.

* Dataset and feature set are selected
* Algorithm and training configuration are chosen
* Target variable is defined (for supervised types)

## Trained

At least one candidate model has been trained and evaluated.

* One or more experiments exist
* Evaluation metrics are available
* No model has been published yet

## Deployed

A published model version is serving predictions.

* An active deployment exists
* The capability endpoint is callable
* Monitoring is collecting metrics

## Monitored

The deployed capability is under continuous observation.

* Operational and quality metrics are tracked
* Drift is being measured
* Retraining may be triggered

## Retired

The capability is no longer active.

* Deployments are stopped
* The endpoint is disabled
* Historical data is retained for audit

## Lifecycle Transitions

| Transition | Trigger |
| --- | --- |
| Draft → Configured | Dataset, feature set, and algorithm selected |
| Configured → Trained | First experiment completed successfully |
| Trained → Deployed | A model version published and deployed |
| Deployed → Monitored | Monitoring pipeline attached |
| Monitored → Retired | Business decision or solution deprecation |
| Retired → Draft | Capability revived for a new context |

A capability can be reused. Reviving a retired capability into Draft allows it to be retrained and redeployed for a new solution.

---

# Capability Configuration

Configuration defines how a capability is built and served.

## Model Binding

A capability is backed by one active model version at a time.

```text
AI Capability
    │
    ├── Model v1 (archived)
    ├── Model v2 (archived)
    └── Model v3 (active)
```

* Only one model version is active per capability
* Previous versions are retained for rollback
* Switching active versions does not change the capability's API contract

## Dataset and Feature Set Binding

| Binding | Purpose |
| --- | --- |
| Dataset version | Source data used for training |
| Feature set version | Model-ready features and target variable |
| Serving feature set | Features used at inference time |

The training and serving feature sets must be consistent to avoid training-serving skew.

## Training Configuration

| Field | Description |
| --- | --- |
| algorithm | Algorithm used for training |
| hyperparameters | Tunable parameters |
| compute_profile | CPU, memory, and GPU requirements |
| max_runtime | Timeout for the training job |
| tuning_strategy | Hyperparameter tuning strategy (none, grid, random, bayesian) |

## Deployment Configuration

| Field | Description |
| --- | --- |
| environment | dev, staging, production |
| min_replicas | Minimum number of inference replicas |
| max_replicas | Maximum number of inference replicas |
| cpu / memory | Resource requests per replica |
| autoscaling_target | Target metric for autoscaling |

---

# Input & Output

Every capability exposes a stable input/output contract. This contract is what enterprise applications depend on.

## Input Contract

The input contract defines the schema of requests accepted by the capability.

```json
{
  "inputs": [
    {
      "name": "asset_age_months",
      "type": "number",
      "required": true
    },
    {
      "name": "operating_hours",
      "type": "number",
      "required": true
    },
    {
      "name": "temperature",
      "type": "number",
      "required": false
    }
  ]
}
```

## Output Contract

The output contract defines the schema of predictions returned by the capability.

```json
{
  "outputs": [
    {
      "name": "failure_probability",
      "type": "number"
    },
    {
      "name": "predicted_failure_class",
      "type": "string",
      "values": ["none", "mechanical", "electrical", "thermal"]
    }
  ]
}
```

## Contract Stability

The input/output contract is versioned independently from the model.

* A new model version can be deployed without changing the contract
* A contract change requires a new capability version
* Applications depend on the contract, not on the underlying model

This separation is what allows models to be retrained and swapped without breaking consumers.

## Request and Response

A prediction request carries input values aligned with the input contract.

```json
{
  "inputs": {
    "asset_age_months": 48,
    "operating_hours": 12000,
    "temperature": 72
  }
}
```

A prediction response carries output values aligned with the output contract.

```json
{
  "outputs": {
    "failure_probability": 0.82,
    "predicted_failure_class": "mechanical"
  },
  "model_version": "v3",
  "request_id": "req_01HZK..."
}
```

---

# Capability Relationships

```text
AI Solution
    │
    └── AI Capability
            │
            ├── Dataset ──► Feature Set
            │
            ├── AI Model (active version)
            │       │
            │       └── Experiment(s)
            │
            └── Deployment
                    │
                    └── Monitoring
```

## Upstream Relationships

| Concept | Relationship |
| --- | --- |
| AI Solution | Contains the capability and provides business context |
| Workspace | Governs access to the capability |

## Downstream Relationships

| Concept | Relationship |
| --- | --- |
| Dataset | Provides raw data for training the capability |
| Feature Set | Provides model-ready features for the capability |
| AI Model | Backs the capability; one active version at a time |
| Experiment | Produces candidate models for the capability |
| Deployment | Serves the capability to applications |
| Monitoring | Observes the deployed capability |

## External Relationships

| Concept | Relationship |
| --- | --- |
| Enterprise Applications | Consume the capability through its endpoint |
| Retraining | Improves the capability based on monitoring signals |
| AI Template Library | Provides preconfigured capability templates |

## Reuse Across Solutions

A capability can be referenced by multiple AI Solutions.

```text
AI Solution A ─┐
               ├──► AI Capability (Churn Prediction)
AI Solution B ─┘
```

* The capability has one active model version and one endpoint
* Both solutions consume the same predictions
* Governance and monitoring are centralized on the capability

---

# Capability in the Platform

The AI Capability Service is responsible for managing capabilities.

## Responsibilities

* Create, update, and retire capabilities
* Define and version input/output contracts
* Bind active model versions
* Track capability lifecycle
* Expose capability metadata for reuse and discovery

## Interactions

```text
AI Capability Service
        │
        ├──► AI Model Service (bind model versions)
        ├──► Dataset Service (resolve training data)
        ├──► Feature Engineering Service (resolve feature sets)
        ├──► Deployment Service (manage serving)
        └──► Monitoring Service (track health)
```

---

# Best Practices

## Name by Outcome

Name capabilities after the outcome they deliver, not the algorithm or dataset. "Predictive Maintenance" is clear; "Random Forest Model v2" is not.

## Keep Contracts Stable

Applications depend on the input/output contract. Change the model freely, but change the contract only with a new capability version.

## One Active Model

Bind only one active model version per capability. Multiple simultaneous active versions create confusion for consumers and monitoring.

## Ensure Training-Serving Consistency

Use the same feature set definition for training and serving. Training-serving skew is a common cause of degraded production performance.

## Reuse Before Rebuilding

Before creating a new capability, check whether an existing one already delivers the same outcome. Reuse reduces duplication and centralizes governance.

## Monitor from Day One

Attach monitoring as soon as a capability is deployed. Unmonitored capabilities drift silently and erode business value.

## Plan for Versioning

Anticipate contract and model changes. Design consumers to handle capability versioning gracefully.

---

# Related Documents

| Topic | Document |
| --- | --- |
| Core concepts | 03-core-concepts.md |
| System architecture | 04-system-architecture.md |
| AI Solution | 05-ai-solution.md |
| AI Model | 07-ai-model.md |
| Dataset Management | 08-dataset-management.md |
| Feature Engineering | 09-feature-engineering.md |
| Deployment | 14-model-deployment.md |
| Prediction Service | 15-prediction-service.md |
| Monitoring | 16-monitoring.md |