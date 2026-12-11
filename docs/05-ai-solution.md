# 05-ai-solution.md

# AI Solution

## Purpose

This document describes the AI Solution concept in detail.

An AI Solution is the central organizing unit in Pradra Studio. It represents a business problem that is solved through one or more AI Capabilities.

This document covers the definition, lifecycle, metadata, relationships, and best practices for working with AI Solutions.

---

# AI Solution Definition

An AI Solution is a business-driven container that captures a problem to be solved using Artificial Intelligence.

Instead of starting from algorithms or datasets, Pradra Studio starts from the business problem. The AI Solution is where that problem is defined and managed throughout its lifecycle.

A single AI Solution typically consists of:

* A clear business objective
* One or more AI Capabilities that each solve a specific aspect of the problem
* Shared datasets and context across capabilities
* Stakeholders and ownership

## Why AI Solutions?

Traditional platforms organize work around machine learning models. This forces every initiative to start from a technical question:

> Which algorithm should I use?

Pradra Studio flips this by starting from the business question:

> What business problem am I trying to solve?

This shift enables stronger collaboration between business and engineering teams and makes AI outcomes traceable to business value.

## Example

An Asset Intelligence solution may aim to reduce unplanned downtime across a fleet of equipment.

To deliver this, the solution combines several capabilities:

* Predictive Maintenance — predicts which asset will fail next
* Remaining Useful Life — estimates how long an asset can still operate
* Failure Prediction — predicts the failure mode of an asset

Each capability is a separate model with its own dataset, training, and deployment, but all roll up to the same AI Solution.

---

# AI Solution Lifecycle

An AI Solution progresses through defined lifecycle stages.

```text
Draft → Active → Deprecated → Archived
```

## Draft

The solution is being defined.

* Business objective is captured
* Stakeholders are assigned
* Capabilities are identified but not yet trained or deployed

## Active

The solution is operational.

* At least one capability is deployed and serving predictions
* Business applications are consuming the solution
* Monitoring is in place

## Deprecated

The solution is no longer recommended for new use.

* Still running for existing consumers
* Marked for retirement
* Consumers are notified to migrate

## Archived

The solution is no longer active.

* Deployments are stopped
* Resources are released
* Historical data and artifacts are retained for audit

## Lifecycle Transitions

| Transition | Trigger |
| --- | --- |
| Draft → Active | First capability deployed |
| Active → Deprecated | Business decision to retire |
| Deprecated → Archived | All consumers migrated or deadline reached |
| Archived → Draft | Solution revived for a new initiative |

A solution can be revived from Archived back to Draft if the business problem re-emerges.

---

# AI Solution Metadata

Metadata captures the business and operational context of a solution.

## Core Metadata

| Field | Description |
| --- | --- |
| id | Unique identifier |
| name | Human-readable name |
| description | Business problem statement |
| business_domain | Industry or domain (e.g. Manufacturing, Finance) |
| owner | Accountable user for the solution |
| stakeholders | List of involved users and roles |
| status | Lifecycle stage (draft, active, deprecated, archived) |
| created_at | Creation timestamp |
| updated_at | Last update timestamp |

## Business Context

| Field | Description |
| --- | --- |
| objectives | Expected business outcomes |
| success_criteria | How the solution is measured |
| kpis | Business KPIs influenced by the solution |
| constraints | Business or regulatory constraints |

## Operational Metadata

| Field | Description |
| --- | --- |
| workspace_id | Workspace the solution belongs to |
| capability_ids | Linked AI Capabilities |
| tags | Free-form labels for discovery and governance |
| version | Solution definition version |

---

# AI Solution Relationships

An AI Solution sits between the organizational structure and the AI Capabilities that implement it.

```text
Organization
    │
    └── Workspace
            │
            └── AI Solution
                    │
                    ├── AI Capability
                    ├── AI Capability
                    └── AI Capability
```

## Upstream Relationships

| Concept | Relationship |
| --- | --- |
| Organization | Owns the solution indirectly through the workspace |
| Workspace | Contains the solution and governs access |

## Downstream Relationships

| Concept | Relationship |
| --- | --- |
| AI Capability | Implements one aspect of the solution |
| Dataset | Shared across capabilities within the solution |
| Deployment | Exposes capabilities to applications |

## External Relationships

| Concept | Relationship |
| --- | --- |
| Enterprise Applications | Consume the solution through prediction APIs |
| Monitoring | Aggregates health across the solution's capabilities |
| Retraining | Improves capabilities based on solution-level KPIs |

---

# AI Solution vs AI Capability

A common source of confusion is the boundary between an AI Solution and an AI Capability.

| Aspect | AI Solution | AI Capability |
| --- | --- | --- |
| Orientation | Business problem | Specific outcome |
| Granularity | Coarse | Fine |
| Lifecycle | Business-driven | Model-driven |
| Reusability | Unique to a context | Reusable across solutions |
| Example | Asset Intelligence | Predictive Maintenance |

One AI Solution contains one or more AI Capabilities. A capability can be reused across multiple solutions where the same outcome is needed.

---

# AI Solution in the Platform

The AI Solution Service is responsible for managing solutions.

## Responsibilities

* Create, update, and delete solutions
* Track solution lifecycle and status
* Link capabilities to a solution
* Store business context and stakeholders
* Provide solution-level aggregation for monitoring and governance

## Interactions

```text
AI Solution Service
        │
        ├──► AI Capability Service (link capabilities)
        ├──► Monitoring Service (aggregate health)
        └──► Administration Service (audit, governance)
```

---

# Best Practices

## Start from the Business Problem

Always define the business objective before creating capabilities or datasets. A solution without a clear objective tends to drift.

## Keep Solutions Focused

A solution should address one coherent business problem. If scope grows significantly, split into multiple solutions rather than overloading one.

## Name Capabilities by Outcome

Name capabilities after the outcome they deliver (e.g. "Predictive Maintenance"), not after the algorithm or dataset used.

## Assign Clear Ownership

Every solution must have an accountable owner. Without ownership, lifecycle decisions such as deprecation or retraining stall.

## Reuse Capabilities Across Solutions

When two solutions need the same outcome (e.g. churn prediction), reuse the existing capability rather than rebuilding it.

## Track Business KPIs

Tie the solution to measurable business KPIs. This keeps the AI initiative accountable to business value, not just model metrics.

## Plan for Retirement

Define what happens when a solution is no longer needed. Deprecation and archiving should be first-class operations, not afterthoughts.

## Version the Solution Definition

When the business context or capability set changes meaningfully, version the solution definition so that historical state remains traceable.

---

# Example AI Solutions

## Asset Intelligence

* Predictive Maintenance
* Remaining Useful Life
* Failure Prediction
* Energy Optimization

## Manufacturing Intelligence

* Production Forecasting
* Quality Prediction
* Defect Detection

## Customer Intelligence

* Customer Segmentation
* Recommendation Engine
* Churn Prediction
* Lifetime Value Prediction

## Smart Building

* Occupancy Prediction
* HVAC Optimization
* Energy Consumption Forecasting

---

# Related Documents

| Topic | Document |
| --- | --- |
| Core concepts | 03-core-concepts.md |
| System architecture | 04-system-architecture.md |
| AI Capability | 06-ai-capability.md |
| AI Model | 07-ai-model.md |
| Monitoring | 16-monitoring.md |
| Organization | 18-organization.md |
| Workspace | 19-workspace.md |