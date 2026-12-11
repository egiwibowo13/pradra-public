# Pradra Studio Documentation Structure

## Overview

This document describes the documentation structure of Pradra Studio and the purpose of each document.

The documentation is organized to guide readers from understanding the product vision, learning the core concepts, exploring the platform architecture, and finally understanding each module required to build and operate Pradra Studio.

> **As-built vs. planned:** the numbered docs below (04, 26, 28, ...) describe the *target* architecture written before implementation. `ARCHITECTURE.md` (repo `docs/` root, alongside this file) maps that target onto what is actually in the repo today — module inventory, infra state, and the gap to what's still planned — and is the fastest way to orient on current state.

---

# Documentation Structure

```text
docs/
│
├── 01-introduction.md
├── 02-product-vision.md
├── 03-core-concepts.md
├── 04-system-architecture.md
│
├── 05-ai-solution.md
├── 06-ai-capability.md
├── 07-ai-model.md
│
├── 08-dataset-management.md
├── 09-feature-engineering.md
├── 10-training-engine.md
├── 11-experiment-tracking.md
├── 12-model-evaluation.md
├── 13-model-registry.md
├── 14-model-deployment.md
├── 15-prediction-service.md
├── 16-monitoring.md
├── 17-retraining.md
│
├── 18-organization.md
├── 19-workspace.md
├── 20-user-management.md
├── 21-role-permission.md
│
├── 22-api-design.md
├── 23-database-design.md
├── 24-storage-design.md
├── 25-security.md
├── 26-deployment-architecture.md
│
├── 27-ui-ux-guidelines.md
├── 28-technology-stack.md
├── 29-development-roadmap.md
├── 30-future-enhancement.md
├── 31-secret-management.md
├── 32-subscription-plans.md
├── 33-social-login.md
├── 36-developer-platform.md
│
└── future/                      # detailed design notes per future enhancement
    ├── README.md
    ├── 01-automl.md
    ├── 02-ai-workflow.md
    ├── 03-plugin-system.md
    ├── 04-ai-marketplace.md
    ├── 05-generative-ai.md
    ├── 06-ai-agent-support.md
    ├── 07-multi-cloud.md
    ├── 08-other-ideas.md
    ├── 09-llm-ml-hybrid.md
    ├── 10-generative-ai-operating-model.md
    └── 11-generative-ai-monetization.md
```

---

# Documentation Purpose

## 01. Introduction

### Purpose

Introduce Pradra Studio, explain the background, the problems it solves, and provide an overview of the platform.

### Topics

* Background
* Problem Statement
* Objectives
* Scope
* Target Users
* Key Benefits

---

## 02. Product Vision

### Purpose

Define the long-term vision, mission, product goals, guiding principles, and overall direction of Pradra Studio.

### Topics

* Vision
* Mission
* Product Goals
* Core Principles
* Success Metrics
* Product Strategy

---

## 03. Core Concepts

### Purpose

Introduce the fundamental concepts that form the foundation of Pradra Studio.

### Topics

* Organization
* Workspace
* AI Solution
* AI Capability
* AI Model
* Dataset
* Feature Set
* Experiment
* Deployment
* Monitoring

---

## 04. System Architecture

### Purpose

Describe the high-level architecture of Pradra Studio and explain how each component interacts.

### Topics

* High-Level Architecture
* Component Overview
* Service Responsibilities
* Data Flow
* AI Lifecycle
* Deployment Overview

---

## 05. AI Solution

### Purpose

Explain how business problems are represented as AI Solutions.

### Topics

* AI Solution Definition
* Lifecycle
* Metadata
* Relationships
* Best Practices

---

## 06. AI Capability

### Purpose

Describe reusable AI capabilities within an AI Solution.

### Topics

* Capability Types
* Capability Lifecycle
* Capability Configuration
* Input & Output
* Relationships

---

## 07. AI Model

### Purpose

Describe the machine learning model and its lifecycle.

### Topics

* Model Definition
* Model Types
* Training Configuration
* Versioning
* Publishing

---

## 08. Dataset Management

### Purpose

Describe how datasets are uploaded, validated, versioned, and managed.

### Topics

* Dataset Sources
* Upload Process
* Validation
* Versioning
* Statistics
* Metadata

---

## 09. Feature Engineering

### Purpose

Describe how features are selected and transformed before training.

### Topics

* Feature Selection
* Feature Mapping
* Target Variable
* Encoding
* Scaling
* Feature Validation

---

## 10. Training Engine

### Purpose

Describe the AI training process.

### Topics

* Training Pipeline
* Algorithms
* Hyperparameters
* Resource Management
* Job Execution

---

## 11. Experiment Tracking

### Purpose

Track every model training execution.

### Topics

* Experiments
* Metrics
* Parameters
* Logs
* Artifacts
* Comparison

---

## 12. Model Evaluation

### Purpose

Evaluate model quality before deployment.

### Topics

* Evaluation Metrics
* Classification Metrics
* Regression Metrics
* Performance Reports
* Acceptance Criteria

---

## 13. Model Registry

### Purpose

Manage production-ready AI models.

### Topics

* Model Version
* Registry
* Release Management
* Rollback
* Metadata

---

## 14. Model Deployment

### Purpose

Deploy AI models into production.

### Topics

* Deployment Process
* Deployment Environments
* API Generation
* Scaling
* Rollback

---

## 15. Prediction Service

### Purpose

Provide inference APIs for applications.

### Topics

* Real-time Prediction
* Batch Prediction
* API Request
* API Response
* Prediction History

---

## 16. Monitoring

### Purpose

Monitor AI models after deployment.

### Topics

* Performance
* Latency
* Accuracy
* Data Drift
* Model Drift
* Alerting

---

## 17. Retraining

### Purpose

Manage continuous model improvement.

### Topics

* Retraining Strategy
* Scheduling
* Trigger Rules
* Dataset Update
* Automatic Retraining

---

## 18. Organization

### Purpose

Manage organizations using Pradra Studio.

### Topics

* Organization Structure
* Ownership
* Configuration
* Governance

---

## 19. Workspace

### Purpose

Organize AI Solutions into logical workspaces.

### Topics

* Workspace Structure
* Membership
* Isolation
* Collaboration

---

## 20. User Management

### Purpose

Manage platform users.

### Topics

* User Accounts
* Invitations
* Authentication
* Profile Management

---

## 21. Role & Permission

### Purpose

Control platform access.

### Topics

* RBAC
* Permissions
* Roles
* Authorization

---

## 22. API Design

### Purpose

Define all REST APIs exposed by Pradra Studio.

### Topics

* API Standards
* Endpoint Structure
* Authentication
* Error Handling
* Examples

---

## 23. Database Design

### Purpose

Describe the logical and physical database design.

### Topics

* ERD
* Tables
* Relationships
* Indexes
* Constraints

---

## 24. Storage Design

### Purpose

Describe how datasets and model artifacts are stored.

### Topics

* Object Storage
* Dataset Storage
* Model Artifacts
* File Organization
* Backup Strategy

---

## 25. Security

### Purpose

Describe the security architecture of Pradra Studio.

### Topics

* Authentication
* Authorization
* Encryption
* Secrets
* Audit Log

---

## 26. Deployment Architecture

### Purpose

Describe how Pradra Studio is deployed and operated.

### Topics

* Docker
* Kubernetes
* Environments
* CI/CD
* Scaling
* High Availability

---

## 27. UI/UX Guidelines

### Purpose

Define user experience standards across the platform.

### Topics

* Navigation
* Design Principles
* Layout
* Components
* Accessibility

---

## 28. Technology Stack

### Purpose

Document the technology choices used to build Pradra Studio.

### Topics

* Frontend
* Backend
* Database
* Infrastructure
* Development Tools

---

## 29. Development Roadmap

### Purpose

Define the implementation plan and milestones.

### Topics

* MVP Scope
* Version Planning
* Milestones
* Release Strategy

---

## 30. Future Enhancement

### Purpose

Capture ideas and capabilities planned beyond the MVP.

### Topics

* AutoML
* AI Workflow
* Plugin System
* AI Marketplace
* Generative AI Integration
* AI Agent Support
* Multi-Cloud Deployment

Detailed design notes per enhancement live under `future/` (see `future/README.md`) — direction and design intent only, no committed scope or dates.

---

## 31. Secret Management

### Purpose

Describe the central secret store: how LLM provider API keys and connector
DB/S3 credentials are sealed, referenced by id, resolved at use time, rotated,
and protected from deletion while in use. Complements `25-security.md`.

### Topics

* Secret resource and types
* Organization scoping
* AES-256-GCM encryption and the encryption key
* API surface (write-only value)
* Consumer integration (model adapters, connectors) and backward compatibility
* Rotation and the deletion guard

Design specified in plan `P-148`; the central store is not yet implemented (secrets are currently sealed per resource).

---

## 32. Subscription Plans & Entitlements

### Purpose

Describe how each organization is bound to one subscription plan whose limits
(max solutions, capabilities per solution, workspaces, …) are enforced when
resources are created. New orgs auto-subscribe to the default plan; plan
changes are performed by an administrator. Complements
`18-organization.md`, `21-role-permission.md`, and `future/`.

### Topics

* Plan catalog and limit keys (subscription configuration), super-admin owned
* Organization subscription and the default-on-registration rule
* Entitlement check and the `PLAN_LIMIT_EXCEEDED` (403) response
* Live limits with grandfathered existing resources
* `ChangePlan` and plan changes

Design specified in plan `P-190`.

---

## 33. Social Login

### Purpose

Describe "Sign in with Google" — a platform-wide, self-serve social login using
OAuth 2.0 / OpenID Connect, how an external identity maps to a platform user
(login / link / sign-up), and the security rules that prevent account takeover.
Distinct from per-org enterprise SSO (`P-084`). Extends `20-user-management.md`
and `25-security.md`.

### Topics

* Authorization Code + PKCE / OIDC flow and `id_token` verification
* `user_identities` model (provider-generic; Google first)
* Verified-email linking rule and social sign-up (default org auto-created)
* Reuse of the P-013 token pair; social-only users have no password
* Unlink guard (never remove the last login method) and configuration

Design specified in plan `P-016`; not yet implemented. Google only; other providers follow.

---

## 36. Developer Platform

### Purpose

Describe how **another product** uses Pradra Studio as its AI backend: tools that
call the product's own business code, RAG over its own documents, agents and
chat — from a TypeScript SDK, without uploading code to the platform and without
opening an inbound port. The developer's code runs in the developer's process; a
worker connects outbound and waits for dispatched tool calls, so Pradra keeps the
loop, trace, approvals, budgets and evaluation gates while the developer keeps
the code and the data.

### Topics

* Ownership split: Pradra decides whether a call is allowed, your code decides what it does
* New `external` tool backing; worker (outbound long-poll) first, webhook later
* Auto-registration from the worker manifest and the four fences that keep it safe
* Tenancy (`D6`): the product's API key is the boundary; end-user identity rides an opaque `principal` never visible to the model
* Mixing `external`, `native.predict` (gated ML models) and knowledge search in one loop
* How `external` differs from the plugin system (`P-122`) and connectors (`P-085`)

Design specified in plans `P-200`–`P-206` (M17); not yet implemented.

---

# Documentation Reading Order

For first-time readers, the recommended reading order is:

1. Introduction
2. Product Vision
3. Core Concepts
4. System Architecture
5. AI Solution
6. AI Capability
7. AI Model
8. AI Lifecycle (Dataset → Retraining)
9. Platform Management
10. Technical Design
11. Development Roadmap

This sequence provides a gradual understanding of Pradra Studio, starting from business concepts and progressing toward technical implementation.
