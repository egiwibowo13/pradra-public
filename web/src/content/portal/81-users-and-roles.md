# Users & roles

Access in Pradra Studio is controlled by **roles**: a member's role determines
what they can see and do in an organization or workspace — from read-only
viewing through to full administration. The platform enforces roles on every
action, in the UI and the API alike.

## Who does what

Different people lean on different parts of the lifecycle:

| Role in the team | Typically cares about |
| --- | --- |
| **Business / product owner** | Defining the [solution](10-solutions.md) and what "good" means — the [acceptance criteria](12-acceptance-criteria.md). |
| **Data scientist** | [Datasets](20-datasets.md), [features](21-feature-sets.md), [training](30-training.md), and [evaluation](32-models-and-evaluation.md). |
| **ML engineer** | [Deployments](40-deployments.md), endpoints, and [monitoring](50-monitoring.md). |
| **Operator** | The day-to-day: dashboards, alerts, [approvals](72-agent-tools-and-approvals.md), [budgets](52-budgets-and-costs.md). |
| **Administrator** | Organizations, workspaces, members, [secrets](83-secrets.md), and access itself. |

You don't have to fit neatly into one box — the platform simply makes sure
each task has a clear home and a clear permission behind it.

## How permissions work

- Permissions are grouped into roles; administrators assign a role when adding
  a member to a workspace or organization.
- Sensitive surfaces carry their own permissions — managing secrets, granting
  fine-tuning consent, registering agent tools, editing the plan catalog —
  so "administrator" isn't one giant switch.
- An **agent run never exceeds the permissions of whoever started it**, and
  approving an agent's consequential action re-checks the *approver's*
  permission at that moment.
- Platform-level administration (e.g. the subscription plan catalog) is
  reserved for platform administrators and is not available to organization
  admins — the catalog is shared across tenants.

## Signing in

You reach the platform with an email and password. Sessions are short-lived
and refreshed automatically; signing out invalidates them. For programmatic
access — your application calling a deployed capability — use an
[API token](82-api-tokens.md) instead of a password.

## Managing members in the Studio

1. Go to **Administration → Users** to see and manage members (administrator
   role required).
2. Add a member to a workspace and pick their role; change or revoke it any
   time — enforcement is immediate.
3. A deactivated account is offline but not erased: its history and audit
   records stay intact.

Every assignment and revocation lands in the
[audit trail](86-governance-and-audit.md).

## Next

- Machine access: [API tokens](82-api-tokens.md).
- The full trust story: [Governance & audit](86-governance-and-audit.md).
