# 03-core-concepts.md

# Core Concepts

## Purpose

This document introduces the fundamental concepts that form the foundation of Pradra Studio.

These concepts are the building blocks used across the platform. Understanding them is essential before exploring the system architecture, modules, and technical design in the following documents.

---

# Concept Hierarchy

Pradra Studio organizes resources around business solutions rather than isolated machine learning models.

The concepts form a hierarchy from the organizational level down to operational monitoring.

```text
Organization
    │
    └── Workspace
            │
            └── AI Solution
                    │
                    └── AI Capability
                            │
                            ├── Dataset
                            │       │
                            │       └── Feature Set
                            │
                            ├── AI Model
                            │       │
                            │       └── Experiment
                            │
                            └── Deployment
                                    │
                                    └── Monitoring
```

Each concept has:

* A clear responsibility
* A distinct lifecycle
* Relationships with other concepts
* Versioning and traceability where applicable

The sections below describe each concept in detail.

---

# Organization

## Definition

An Organization is the top-level tenant in Pradra Studio.

It represents the enterprise or company that uses the platform.

## Responsibility

* Owns all workspaces and AI solutions
* Defines global governance and policies
* Manages billing, quotas, and platform configuration
* Provides tenant isolation between different enterprises

## Key Attributes

* Name and unique identifier
* Owner and administrators
* Configuration and feature flags
* Quotas and limits

## Relationships

* Contains one or more Workspaces
* Inherits down to all AI Solutions within its workspaces

## Lifecycle

Organizations are created by platform administrators and remain active for the duration of the enterprise contract.

---

# Workspace

## Definition

A Workspace is a logical boundary within an Organization used to group related AI Solutions.

## Responsibility

* Organizes AI Solutions by team, department, domain, or project
* Manages membership and collaboration
* Provides isolation between unrelated initiatives
* Shares configurations and resources across its AI Solutions

## Key Attributes

* Name and unique identifier
* Members and roles
* Default configurations
* Resource quotas

## Relationships

* Belongs to one Organization
* Contains one or more AI Solutions
* Has members with assigned roles

## Lifecycle

Workspaces are created by organization administrators. Members can be invited, assigned roles, and removed over time.

---

# AI Solution

## Definition

An AI Solution is the representation of a business problem solved through AI.

It is the central organizing unit in Pradra Studio. Instead of starting from algorithms or models, users start by defining a business problem as an AI Solution.

## Responsibility

* Captures the business objective
* Groups the AI Capabilities needed to deliver the solution
* Provides shared context across capabilities
* Tracks the overall solution lifecycle

## Example

An Asset Intelligence solution may consist of:

* Predictive Maintenance capability
* Remaining Useful Life capability
* Failure Prediction capability

Each capability solves a different aspect of the same business problem and may share datasets and infrastructure.

## Key Attributes

* Name and description
* Business context and objectives
* Owner and stakeholders
* Status and lifecycle stage
* Linked AI Capabilities

## Relationships

* Belongs to one Workspace
* Contains one or more AI Capabilities
* Consumed by enterprise applications

## Lifecycle

```text
Draft → Active → Deprecated → Archived
```

An AI Solution evolves as business needs change. Its capabilities can be added, updated, or retired independently.

---

# AI Capability

## Definition

An AI Capability is a modular, reusable intelligence unit within an AI Solution.

A capability solves one specific problem and can evolve independently from other capabilities in the same solution.

## Responsibility

* Delivers one specific business outcome
* Defines input and output contracts
* Encapsulates the models, datasets, and logic required to produce predictions
* Can be reused across multiple AI Solutions or applications

## Examples

* Customer Churn Prediction
* Production Quality Prediction
* HVAC Optimization
* Recommendation Engine

## Key Attributes

* Name and description
* Capability type (classification, regression, forecasting, clustering, recommendation)
* Input schema
* Output schema
* Active model version
* Status

## Relationships

* Belongs to one AI Solution
* Backed by one or more AI Models (one active version at a time)
* Consumes one or more Datasets and Feature Sets
* Exposed through one or more Deployments

## Lifecycle

```text
Draft → Configured → Trained → Deployed → Monitored → Retired
```

A capability is reusable. The same capability can power multiple applications without being rebuilt.

---

# AI Model

## Definition

An AI Model is the machine learning artifact that powers an AI Capability.

It is produced through training and registered as a versioned artifact before it can be deployed.

## Responsibility

* Encapsulates the trained algorithm
* Records the dataset, features, parameters, and metrics used during training
* Supports versioning and rollback
* Can be evaluated before being promoted to production

## Key Attributes

* Name and unique identifier
* Version
* Algorithm type
* Training configuration
* Linked dataset and feature set versions
* Evaluation metrics
* Status (draft, published, archived)

## Relationships

* Backs one AI Capability
* Produced by one or more Experiments
* Stored in the Model Registry
* Deployed through a Deployment

## Lifecycle

```text
Trained → Evaluated → Published → Deployed → Archived
```

Only published model versions can be deployed to production.

---

# Dataset

## Definition

A Dataset is a versioned collection of data used to train and evaluate AI Models.

## Responsibility

* Provides the raw material for AI development
* Supports validation, profiling, and statistics
* Maintains lineage and version history
* Enables reproducibility across experiments

## Key Attributes

* Name and description
* Version
* Source (upload, connector, external system)
* Schema
* Statistics and quality metrics
* Storage location

## Relationships

* Belongs to a Workspace or AI Solution scope
* Consumed by Feature Engineering to produce Feature Sets
* Referenced by Experiments for reproducibility

## Lifecycle

```text
Uploaded → Validated → Versioned → Deprecated
```

Every dataset change produces a new version so that prior experiments remain reproducible.

---

# Feature Set

## Definition

A Feature Set is a derived, versioned set of features used as input for training an AI Model.

It is produced from a Dataset through Feature Engineering.

## Responsibility

* Transforms raw data into model-ready features
* Defines the target variable for supervised learning
* Applies encoding, scaling, and selection
* Ensures consistency between training and serving

## Key Attributes

* Name and version
* Source dataset version
* Feature definitions and mappings
* Target variable
* Transformations applied
* Validation results

## Relationships

* Derived from one Dataset version
* Consumed by Experiments and AI Models
* Shared across multiple AI Models where applicable

## Lifecycle

```text
Defined → Validated → Versioned → Deprecated
```

Feature Sets are versioned so that a model can always be retrained on the exact same feature definition.

---

# Experiment

## Definition

An Experiment is a single execution of a model training job.

It captures the full context of one training run so that results can be compared, reproduced, and audited.

## Responsibility

* Records parameters, hyperparameters, and configuration
* Captures metrics, logs, and artifacts
* Links the dataset and feature set versions used
* Produces a candidate AI Model for evaluation

## Key Attributes

* Experiment identifier
* Timestamp and duration
* Dataset version
* Feature set version
* Parameters and hyperparameters
* Metrics
* Logs and artifacts
* Status (running, succeeded, failed)

## Relationships

* Belongs to an AI Capability
* Consumes one Dataset version and one Feature Set version
* Produces one candidate AI Model

## Lifecycle

```text
Queued → Running → Completed → Archived
```

Multiple experiments can be compared to select the best performing model for publication.

---

# Deployment

## Definition

A Deployment is a running instance of a published AI Model exposed as an inference service.

## Responsibility

* Serves predictions through a stable API
* Isolates environments (development, staging, production)
* Supports scaling and rollback
* Binds a specific model version to a capability endpoint

## Key Attributes

* Deployment name
* Environment
* Model version
* Endpoint URL
* Replica count and resource configuration
* Status

## Relationships

* Deploys one published AI Model version
* Serves one AI Capability
* Observed by Monitoring

## Lifecycle

```text
Created → Starting → Running → Stopped → Deleted
```

Deployments can be updated to a new model version or rolled back to a previous version without changing the API contract.

---

# Monitoring

## Definition

Monitoring is the continuous observation of deployed AI Models and their prediction behavior.

## Responsibility

* Tracks operational performance (latency, throughput, error rate)
* Tracks prediction quality (accuracy, drift)
* Detects data drift and model drift
* Triggers alerts and retraining when needed

## Key Attributes

* Deployment reference
* Operational metrics
* Quality metrics
* Drift indicators
* Alert rules
* Prediction history

## Relationships

* Observes one or more Deployments
* Feeds back into Retraining decisions
* Informs AI Capability and AI Model lifecycle updates

## Lifecycle

Monitoring is a continuous process that starts when a Deployment becomes active and stops when the Deployment is retired.

```text
Deployed → Monitored → Drift Detected → Retraining Triggered
```

---

# Concept Relationships Summary

The following diagram shows how the concepts interact across the AI solution lifecycle.

```text
Organization
    │
    ▼
Workspace
    │
    ▼
AI Solution
    │
    ▼
AI Capability ────────────────┐
    │                         │
    ▼                         │
Dataset ──► Feature Set       │
    │                         │
    ▼                         │
Experiment ──► AI Model       │
                    │         │
                    ▼         │
              Model Registry  │
                    │         │
                    ▼         │
              Deployment ─────┘
                    │
                    ▼
              Monitoring
                    │
                    ▼
              Retraining
```

Each concept is documented in detail in its dedicated module document.

| Concept | Detailed Document |
| --- | --- |
| Organization | 18-organization.md |
| Workspace | 19-workspace.md |
| AI Solution | 05-ai-solution.md |
| AI Capability | 06-ai-capability.md |
| AI Model | 07-ai-model.md |
| Dataset | 08-dataset-management.md |
| Feature Set | 09-feature-engineering.md |
| Experiment | 11-experiment-tracking.md |
| Deployment | 14-model-deployment.md |
| Monitoring | 16-monitoring.md |