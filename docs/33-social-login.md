# 33-social-login.md

# Social Login (Sign in with Google)

## Purpose

This document describes how a user signs in to Pradra Studio with a third-party
identity provider — **Google first** — instead of an email/password pair. It
covers the OAuth 2.0 / OpenID Connect flow, how an external identity maps to a
platform user, account linking, sign-up, and the security rules that keep the
flow from becoming an account-takeover vector.

It extends `20-user-management.md` (the user identity it authenticates) and
`25-security.md` (the auth posture), and reuses the token machinery from the
password auth already built (`P-013`).

> **Not the same as enterprise SSO.** `P-084` (deferred) is **per-organization
> SSO**: an org admin configures the org's own SAML/OIDC IdP and users are
> just-in-time provisioned *into that org*. Social login here is the opposite: a
> **platform-wide, self-serve** "Sign in with Google" button any user may use;
> a brand-new user creates their **own** organization, exactly as email/password
> sign-up does today. The two are complementary and must not be conflated —
> this facility does **not** add per-org IdP configuration.

> **Implementation status.** Specified in plan **P-016** (decisions locked and
> detailed to file level, not yet built). The identity model is provider-generic
> (`user_identities` keyed by `provider`), so GitHub/Microsoft can follow later;
> P-016 ships **Google only**.

---

# Principles

* **One platform account, many identities.** A user may have a password *and*
  one or more linked social identities. Any of them signs into the same account.
* **Reuse the existing session.** Social login issues the **same** access/refresh
  JWT pair with family-based rotation as password login (`P-013`). No parallel
  session system.
* **Verified email is the only safe link key.** An external identity is linked to
  an existing account **only** when the provider asserts `email_verified = true`
  for a matching email. An unverified provider email never links — that would let
  anyone who can set an email at the provider hijack a platform account.
* **No password is created for social-only users.** Their `password_hash` stays
  empty, so password login is correctly refused for them (the existing check
  already treats an empty hash as "no password").
* **Never lock the user out.** A user cannot unlink their last remaining login
  method; at least one (password or a social identity) must always remain.
* **Standard OAuth hardening.** Authorization-code flow with PKCE, a CSRF `state`
  parameter, an OIDC `nonce`, `id_token` signature verification against Google's
  JWKS, and strict `iss`/`aud`/`exp` checks — no implicit flow, no trusting an
  unverified token.

---

# The Identity Model

Social identities live in their own table, **not** as columns on `users`, so the
design generalizes across providers.

## User Identity

| Field | Notes |
| --- | --- |
| `user_id` | The platform user this identity authenticates. |
| `provider` | `google` (first). The extension point for github/microsoft later. |
| `provider_subject` | The provider's stable subject id (Google `sub`) — **the join key**, never the email. |
| `email` | The verified email at link time (for display/audit; not the join key). |
| `created_at` / `updated_at` / `deleted_at` | Standard columns (`§6.1`). |

Uniqueness: `(provider, provider_subject)` is unique — one Google account maps to
exactly one platform user. Email is **not** the identity key (a user can change
their Google email; `sub` is stable).

---

# The Flow (Authorization Code + PKCE, SPA-driven)

The flow is **SPA-driven**: the platform is Bearer-token only (tokens live in
the SPA's session store; there is no cookie infrastructure), so the backend
never redirects the browser itself and tokens never appear in a URL. Google's
registered redirect URI points at an SPA route; the SPA hands the returned
`code`+`state` to the backend, which answers with the same JSON token pair as
password login. The `state`, `nonce`, and PKCE verifier are held **server-side
in Postgres** (`oauth_login_states`, short TTL, deleted on first use — single
use by construction).

```
User clicks "Continue with Google"
        │
        ▼
POST /api/v1/auth/google/start
        │  server generates state (CSRF), nonce, PKCE verifier; stores them
        │  (Postgres, 10-minute TTL); returns the Google authorize URL
        │  (scope=openid email profile, S256 code_challenge)
        ▼
SPA navigates to Google; Google authenticates the user,
redirects to {FrontendURL}/auth/google/callback?code&state (SPA route)
        │
        ▼
POST /api/v1/auth/google/callback  {code, state}
        │  consume state (single-use; unknown/expired/replayed → 401)
        │  exchange code (+ PKCE verifier) for tokens
        │  verify id_token: Google JWKS signature, iss, aud=client_id, exp, nonce
        │  require email_verified = true
        ▼
Resolve the identity ─────────────────────────────────────────────┐
        │                                                          │
  (google, sub) exists? ── yes ──► load user ──────────────────────┤
        │ no                                                       │
  user with that verified email exists?                            │
        │ yes ──► LINK identity to that user ─────────────────────►│ issue
        │ no  ──► SIGN-UP: create user (no password) + default     │ token
        │          org + workspace + auto-subscribe default plan   │ pair
        │          (+ platform_admin if first user)  ─────────────►│ (P-013)
        ▼                                                          ▼
   403 if the user account is not active            access + refresh JWT
```

## Sign-up specifics

Password sign-up today requires an organization name in the form. Social sign-up
has no form, so a **default organization is created automatically** from the
user's Google display name (slugified), which the user can rename afterwards —
this keeps social sign-up one-click. Auto-subscription to the default plan
(`P-190`) and the first-user `platform_admin` bootstrap happen exactly as in
password sign-up; social login introduces no second path to org creation.

## Linking specifics

If the callback's verified email matches an existing password account, the Google
identity is **linked** to it rather than creating a duplicate account — so a user
who signed up with a password can later use the Google button for the same
account. Linking is allowed only because Google asserted `email_verified`.

---

# Security Rules (non-negotiable)

| Rule | Why |
| --- | --- |
| Link/sign-up only when `email_verified = true` | Prevents account takeover via an unverified provider email. |
| `state` parameter verified on callback | CSRF protection on the redirect. |
| `state`/`nonce`/PKCE verifier held server-side (Postgres, short TTL, single-use) | The browser only ever carries the opaque `state`; nothing to tamper with client-side. |
| PKCE (`code_challenge`/`verifier`) | Protects the code exchange even if the redirect leaks. |
| OIDC `nonce` bound to the session, checked in `id_token` | Prevents token replay. |
| `id_token` signature verified against Google JWKS (cached, rotated) | Never trust an unverified token. |
| `iss`, `aud = client_id`, `exp` strictly checked | Rejects tokens minted for another app. |
| Redirect URI on a server-side allowlist | Prevents open-redirect abuse. |
| Client secret in config/secret store, never in logs or the client | Standard secret hygiene (`25-security.md`). |
| Cannot unlink the last login method | Prevents self-lockout. |

---

# Configuration

New environment variables (documented in `LOCAL_DEV.md` when built):

| Var | Purpose |
| --- | --- |
| `AIFORGE_GOOGLE_OAUTH_CLIENT_ID` | Google OAuth client id |
| `AIFORGE_GOOGLE_OAUTH_CLIENT_SECRET` | Google OAuth client secret |
| `AIFORGE_GOOGLE_OAUTH_REDIRECT_URL` | Registered callback URL — an **SPA route** (e.g. `http://localhost:5173/auth/google/callback`), must match the Google Console entry exactly |
| `AIFORGE_SOCIAL_LOGIN_ENABLED` | Feature toggle (off → the button and routes are disabled) |

When unset, social login is simply unavailable; password auth is unaffected.

---

# API Direction

Base path `/api/v1`, conventions per `22-api-design.md`.

| Method & path | Purpose |
| --- | --- |
| `GET /auth/providers` | Public discovery: which social providers are enabled (the SPA gates the button on this). |
| `POST /auth/google/start` | Begin the flow; returns the Google authorize URL (+ state) for the SPA to navigate to. |
| `POST /auth/google/callback` | The SPA posts back `{code, state}` from Google's redirect; issues the platform token pair on success. |
| `GET /auth/identities` | List the caller's linked identities. |
| `DELETE /auth/identities/{provider}` | Unlink a social identity (refused with `409` if it is the last login method). |

When `AIFORGE_SOCIAL_LOGIN_ENABLED` is off, the Google routes answer `404` and
`GET /auth/providers` reports the provider disabled.

Errors use the standard envelope; a failed verification returns `401 UNAUTHORIZED`
without leaking which check failed.

---

# Relationships to Other Concepts

| Concept | Relationship |
| --- | --- |
| User Management (`20`) | Social identities authenticate the same platform user. |
| Auth / tokens (`P-013`) | Reused verbatim — same JWT pair and family rotation. |
| Security (`25`) | The hardening rules above apply the platform secret/auth posture. |
| Enterprise SSO (`P-084`) | Sibling but distinct: per-org SAML/OIDC + JIT, not a platform social button. |
| Subscription Plans (`32`, `P-190`) | Social sign-up auto-subscribes the new org to the default plan, same hook as password sign-up. |

---

# Related Documents

| Topic | Document |
| --- | --- |
| User management | `docs/20-user-management.md` |
| Security posture | `docs/25-security.md` |
| API design & error envelope | `docs/22-api-design.md` |
| Enterprise SSO (distinct) | `plans/P-084-sso.md` |
| Subscription auto-provision | `docs/32-subscription-plans.md` |
| Implementation plan | `plans/P-016-social-login-google.md` |
