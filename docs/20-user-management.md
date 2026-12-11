# 20-user-management.md

# User Management

## Purpose

This document describes how platform users are managed in Pradra Studio.

Users are the people and service accounts that interact with Pradra Studio. Managing them well is the foundation of access control, audit, and collaboration.

This document covers user accounts, invitations, authentication, and profile management.

---

# User Definition

A User is an identity that can authenticate to Pradra Studio and act on resources according to its permissions.

A user is:

* **Unique** — has one identity across the platform
* **Authenticated** — must prove identity before accessing anything
* **Scoped** — gains access to resources through membership in organizations and workspaces
* **Auditable** — every action is attributed to a user

```text
User
    │
    ├── Organization memberships
    ├── Workspace memberships
    ├── Roles and permissions
    └── Profile
```

A user may belong to multiple organizations and multiple workspaces within each organization.

---

# User Accounts

## Account Types

| Type | Description |
| --- | --- |
| Standard user | A person who uses the platform through the UI or API |
| Service account | A non-human identity used by applications and pipelines |
| Administrator | A user with platform-wide administrative privileges |

## Account Identity

| Field | Description |
| --- | --- |
| user_id | Unique identifier |
| email | Primary email address |
| username | Optional display handle |
| display_name | Human-readable name |
| type | standard, service, admin |
| status | active, suspended, deactivated |
| created_at | Account creation timestamp |
| last_login_at | Last successful authentication |

## Account Status

```text
Active → Suspended → Deactivated
```

| Status | Description |
| --- | --- |
| Active | Can authenticate and act |
| Suspended | Temporarily blocked (security, admin action) |
| Deactivated | Permanently disabled; history retained |

## Service Accounts

Service accounts represent applications and automated pipelines rather than people.

| Property | Description |
| --- | --- |
| No human owner of actions | Actions are attributed to the service account |
| Token-based authentication | Uses API tokens rather than passwords |
| Scoped permissions | Granted specific roles, never broad admin rights |
| Rotatable secrets | Tokens can be rotated without disrupting users |

Service accounts should be used for any non-human integration to keep human and automated actions separable in audit logs.

---

# Invitations

Users join organizations and workspaces through invitations.

## Invitation Flow

```text
Organization / Workspace Owner
    │
    ▼
Create Invitation (email, role)
    │
    ▼
Invitation Sent
    │
    ▼ recipient accepts
User Account Linked
    │
    ▼
Membership Active
```

## Invitation Types

| Type | Description |
| --- | --- |
| Organization invitation | Grants membership in an organization |
| Workspace invitation | Grants membership in a specific workspace |

## Invitation Record

| Field | Description |
| --- | --- |
| invitation_id | Unique identifier |
| email | Recipient email |
| scope | organization or workspace |
| scope_id | Target organization or workspace |
| role | Role to assign on acceptance |
| status | pending, accepted, expired, revoked |
| invited_by | User who sent the invitation |
| invited_at | When the invitation was sent |
| expires_at | When the invitation expires |

## Invitation Lifecycle

```text
Pending → Accepted
        ↘ Expired
        ↘ Revoked
```

* Pending invitations can be accepted by the recipient
* Expired invitations require a new invitation
* Revoked invitations immediately invalidate the pending offer

## Existing vs New Users

| Recipient | Behavior |
| --- | --- |
| Existing user | Membership is added to their account on acceptance |
| New user | Account is created on acceptance, then membership added |

---

# Authentication

Authentication verifies a user's identity before any access is granted.

## Authentication Methods

| Method | Description |
| --- | --- |
| Password | Email and password with strength policy |
| MFA | Multi-factor authentication (TOTP, SMS, hardware key) |
| SSO | Single sign-on via external identity provider |
| API token | Long-lived token for service accounts and CLI |
| OAuth | Delegated access for third-party applications |

## Authentication Flow

```text
Credentials
    │
    ▼
Authentication Service
    │
    ├── Valid ──► Issue Token
    │
    └── Invalid ──► Reject + Log
```

## Tokens

Authenticated sessions use signed tokens rather than repeated password submission.

| Token Type | Description |
| --- | --- |
| Access token | Short-lived; used for API calls |
| Refresh token | Longer-lived; used to obtain new access tokens |
| API token | Long-lived; for service accounts and automation |

Tokens carry the user identity, organization context, and role claims. They are validated at the API Gateway on every request.

## Session Management

| Aspect | Description |
| --- | --- |
| Token expiry | Access tokens expire; refresh tokens renew them |
| Revocation | Tokens can be revoked (logout, suspension, breach) |
| Concurrent sessions | Multiple sessions per user are allowed within limits |
| Idle timeout | UI sessions expire after inactivity |

## External Identity Providers

Pradra Studio integrates with external identity providers via SSO.

| Provider Type | Example |
| --- | --- |
| Corporate IdP | Okta, Azure AD, Google Workspace |
| Social | Google, Microsoft (for lower-trust environments) |
| SAML | SAML 2.0 federations |
| OIDC | OpenID Connect providers |

When SSO is used, password login is typically disabled for that organization.

---

# Profile Management

Profiles hold user-controlled and admin-controlled attributes.

## Profile Fields

| Field | Editable By | Description |
| --- | --- | --- |
| display_name | User | Shown in UI and audit |
| email | Admin | Primary contact and login |
| username | User | Optional handle |
| avatar | User | Profile picture |
| timezone | User | Affects schedule display |
| notification_preferences | User | Email, chat, alert preferences |
| mfa_enabled | User | Whether MFA is active |
| api_tokens | User | Tokens the user has created |

## Profile Operations

| Operation | Description |
| --- | --- |
| Update profile | User edits their own attributes |
| Change password | User changes their password |
| Enable MFA | User activates MFA |
| Create API token | User creates a token for automation |
| Revoke API token | User removes a token |
| View activity | User sees their own recent actions |

## Notification Preferences

Users control how they receive alerts and platform notifications.

| Channel | Use |
| --- | --- |
| Email | Default notifications |
| Chat | Optional integration with chat apps |
| In-app | Always on |
| Pager | Reserved for on-call roles |

---

# User Management in the Platform

## Responsibilities

* Manage user accounts and status
* Issue and validate invitations
* Authenticate users and service accounts
* Manage tokens and sessions
* Maintain user profiles and preferences
* Provide user directory and search

## Interactions

```text
User Service
    │
    ├──>> Authentication Service (verify identity, issue tokens)
    ├──► Organization Service (resolve memberships)
    ├──► Workspace Service (resolve memberships)
    ├──► Role & Permission Service (resolve permissions)
    └──► Administration Service (audit user events)
```

---

# Best Practices

## Use Service Accounts for Automation

Never share a human user's credentials with an automated pipeline. Create a service account with scoped permissions instead.

## Require MFA for Production Access

Any user who can touch production models or data should have MFA enabled. Treat it as mandatory, not optional.

## Prefer SSO for Enterprises

For organizations with a corporate identity provider, use SSO. It centralizes identity and allows instant deactivation when people leave.

## Rotate API Tokens

API tokens are long-lived secrets. Rotate them on a schedule and revoke unused tokens promptly.

## Keep Suspended Users Auditable

Suspending a user blocks access but preserves history. Avoid deleting users when suspension suffices.

## Audit New and Removed Members

Periodically review who joined or left each workspace. Stale memberships are a common security gap.

## Scope Tokens Narrowly

Issue API tokens scoped to a specific organization and role. Avoid tokens that span everything the user can do.

---

# Related Documents

| Topic | Document |
| --- | --- |
| Core concepts | 03-core-concepts.md |
| System architecture | 04-system-architecture.md |
| Organization | 18-organization.md |
| Workspace | 19-workspace.md |
| Role & Permission | 21-role-permission.md |
| Security | 25-security.md |
| API Design | 22-api-design.md |