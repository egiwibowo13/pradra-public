# 27-ui-ux-guidelines.md

# UI/UX Guidelines

## Purpose

This document defines the user experience standards across the Pradra Studio platform.

Pradra Studio serves business users, data engineers, and platform administrators. The UI must bridge these audiences while staying consistent, efficient, and accessible.

This document covers navigation, design principles, layout, components, and accessibility.

---

# Design Principles

## Business First

The UI starts from business problems, not algorithms. AI Solutions are the primary organizing unit, not models or datasets.

## Progressive Disclosure

Show what matters now; reveal detail on demand. A capability page summarizes status; drilling in reveals experiments, deployments, and metrics.

## Consistency

The same action looks and behaves the same everywhere. Promote, deploy, and rollback follow the same patterns across capabilities.

## Feedback

Every action gives immediate feedback. Long-running operations show progress and a job status link.

## Reversibility

Destructive or production-affecting actions are reversible or confirmed. Promote, rollback, and delete are never one-click silent operations.

## Trust

The UI surfaces lineage, status, and audit so users can trust what they see. A model version's page shows where it came from and who approved it.

---

# Navigation

## Top-Level Navigation

The platform is organized around the AI Solution lifecycle.

```text
┌─────────────────────────────────────────────────────────────┐
│  Pradra Studio   [Org ▼]  [Workspace ▼]              [User ▼]      │
├─────────────────────────────────────────────────────────────┤
│  Solutions   Datasets   Models   Deployments   Monitoring   │
│  Administration (admins only)                                │
└─────────────────────────────────────────────────────────────┘
```

## Primary Sections

| Section | Purpose |
| --- | --- |
| Solutions | Browse and manage AI Solutions and their capabilities |
| Datasets | Manage datasets and feature sets |
| Models | View model families, versions, experiments, and the registry |
| Deployments | View and manage deployments across environments |
| Monitoring | View operational and quality metrics, alerts |
| Administration | Manage organization, workspace, users, and quotas (admins) |

## Context Switcher

A context switcher at the top selects the current organization and workspace. All sections are scoped to the selected context.

## Breadcrumbs

Every page shows a breadcrumb trail so the user knows where they are and can navigate up.

```text
Workspaces / Asset Intelligence Team / Solutions / Asset Intelligence / Predictive Maintenance
```

## Deep Links

Every resource has a stable, shareable URL. Teams can link to a specific solution, model version, or deployment in chat and documentation.

---

# Layout

## Page Structure

```text
┌──────────────────────────────────────────────────────────┐
│  Top Bar (context switcher, user menu)                    │
├──────────────────────────────────────────────────────────┤
│  Primary Nav                                             │
├──────────────────────────────────────────────────────────┤
│  Breadcrumb                                              │
├──────────────────────────────────────────────────────────┤
│  Page Header (title, status, primary actions)            │
├──────────────────────────────────────────────────────────┤
│  Tabs / Sub-navigation (where applicable)                │
├──────────────────────────────────────────────────────────┤
│                                                          │
│  Content                                                 │
│                                                          │
├──────────────────────────────────────────────────────────┤
│  Footer (status, version, docs link)                     │
└──────────────────────────────────────────────────────────┘
```

## Page Header

Every page has a header with:

* Title
* Status badge (where applicable)
* Owner
* Primary actions (e.g. Train, Deploy, Promote)

## Content Density

* List pages are dense and scannable
* Detail pages give room to charts and tables
* Configuration forms are single-column on narrow screens, two-column on wide screens

## Empty States

Every list has an empty state that explains what the resource is and how to create the first one.

```text
No AI Solutions yet
─────────────────────
An AI Solution captures a business problem.
[ Create AI Solution ]
```

## Responsive Behavior

| Viewport | Behavior |
| --- | --- |
| Desktop (≥ 1280px) | Full layout with side panels |
| Tablet (768–1279px) | Collapsible side panels |
| Mobile (< 768px) | Stacked layout; administration hidden |

The web UI is desktop-first because the platform is a work tool, not a consumer app.

---

# Components

## Status Badges

Status is shown consistently with color-coded badges.

| Status Class | Color | Examples |
| --- | --- | --- |
| Success | Green | active, succeeded, running, deployed |
| Warning | Amber | degraded, drift detected, deprecated |
| Danger | Red | failed, critical, suspended |
| Neutral | Gray | draft, queued, archived |

## Resource Tables

Tables are the primary list component.

* Sortable columns
* Filterable by status and time
* Pagination at the bottom
* Row click navigates to the detail page
* Row actions available on hover or via a kebab menu

## Forms

* Required fields marked
* Inline validation on blur
* Submit disabled until valid
* Destructive actions require confirmation

## Long-Running Operations

Long operations (training, batch prediction) are submitted and tracked via a job panel.

```text
Training Job
─────────────────────
Status:     Running
Started:    10:32
Progress:   ▓▓▓▓▓▓▓░░░  70%
[ View Logs ]  [ Cancel ]
```

## Charts

* Operational metrics over time
* Accuracy and drift trends
* Learning curves from experiments
* Use consistent colors and axes across charts

## Wizards

Multi-step flows (create solution, configure capability, deploy) use a wizard with a visible step indicator.

```text
Step 1 · Details   →   Step 2 · Dataset   →   Step 3 · Review
●─────────────────────○─────────────────────○
```

## Confirmation Dialogs

Destructive or production-affecting actions require confirmation.

```text
Promote model v3 to production?
This will replace the currently active version v2.
v2 will be retained for rollback.

[ Cancel ]   [ Promote ]
```

## Notifications

| Type | Use |
| --- | --- |
| Toast | Transient success or info |
| Inline alert | Persistent warning or error on a page |
| Notification center | Recent alerts and events |

---

# Accessibility

## Standards

The UI targets WCAG 2.1 AA compliance.

## Keyboard Navigation

* Every action is reachable via keyboard
* Focus order follows visual order
* Focus is always visible
* Modals trap focus while open

## Color and Contrast

* Text contrast meets AA ratios
* Color is never the only signal for status (icons and labels accompany color)
* Dark mode preserves contrast

## Forms

* Every field has a label
* Errors are announced to assistive technology
* Required fields are marked with text, not color alone

## Charts

* Charts include text alternatives or tables for users who cannot perceive visuals
* Color is supplemented with patterns or labels

## Internationalization

* UI text is externalized for translation
* Date and time respect the user's timezone
* Number formats respect locale

---

# UI/UX in the Platform

## Responsibilities

* Provide a consistent visual language across all sections
* Bridge business, engineering, and administrative audiences
* Surface lifecycle status and lineage clearly
* Keep long-running operations observable
* Meet accessibility standards

## Interactions

```text
Web UI
    │
    ▼
API Gateway ──► Pradra Studio APIs
    │
    ▼
Services
```

The UI is a thin client over the API. There is no business logic in the UI; all state comes from the API.

---

# Best Practices

## Start from the Business Object

Design pages around AI Solutions and capabilities, not around models or jobs. The business object is what users care about.

## Show Status Everywhere

Status badges should appear on lists, headers, and detail pages. Users should never have to open a page to know if something is healthy.

## Make Long Operations Visible

Training, batch prediction, and retraining take time. Show progress and provide a path to logs.

## Confirm Production Actions

Promote, rollback, and delete should require confirmation. One-click production changes are dangerous.

## Keep the UI a Thin Client

All logic belongs in the API. The UI renders state and triggers actions; it does not compute results.

## Design Empty States

Empty lists are common early in a workspace. Use empty states to teach users what to do next.

## Test with Keyboard and Screen Reader

Accessibility is verified by testing, not by assumption. Run keyboard-only and screen-reader passes before shipping.

## Be Consistent

Reuse the same components, colors, and patterns. Inconsistency forces users to relearn every page.

---

# Related Documents

| Topic | Document |
| --- | --- |
| Core concepts | 03-core-concepts.md |
| System architecture | 04-system-architecture.md |
| AI Solution | 05-ai-solution.md |
| AI Capability | 06-ai-capability.md |
| API Design | 22-api-design.md |
| Technology Stack | 28-technology-stack.md |