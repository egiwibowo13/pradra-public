# P-084 — SSO

- Milestone: M8
- Status: Deferred
- Dependencies: P-012
- Doc Ref: docs/20-user-management.md, docs/25-security.md
- Started: -
- Finished: -

## Goal
SAML / OIDC SSO per organisasi.

## Scope
In:
- identity provider config per org
- OIDC authorization code flow
- SAML (POST binding)
- link external identity ke user
- JIT provisioning
Out:
- SCIM user provisioning

## Tasks
- [ ] idp config storage & admin
- [ ] OIDC flow (authorization code)
- [ ] SAML flow (POST)
- [ ] identity link ke existing user
- [ ] JIT provisioning
- [ ] tests

## Acceptance Criteria
- [ ] login via OIDC idp
- [ ] user auto-provisioned
- [ ] logout

## Notes
Simpan idp config per org; secret via secret store.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |