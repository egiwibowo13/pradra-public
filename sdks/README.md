# Pradra Studio SDKs (P-087)

Official client SDKs for the **Pradra Studio** (internal codename `aiforge`)
REST API, one per language:

| Language   | Package             | Install                                | Source            |
| ---------- | ------------------- | -------------------------------------- | ----------------- |
| Python     | `aiforge`           | `pip install aiforge`                  | [`python/`](python/)         |
| TypeScript | `@aiforge/sdk`      | `npm install @aiforge/sdk`             | [`typescript/`](typescript/) |
| Go         | `aiforge-go`        | `go get github.com/aiforge/aiforge-go` | [`go/`](go/)                 |

All three expose the same small, ergonomic surface — authenticate, then call a
deployed capability — wrapping exactly the endpoints shown in the docs portal's
**Getting Started** page (P-114):

```
Client(base_url, token?)     construct against a host root; Bearer works for
                             both a JWT access token and an API token (aif_…)
.login(email, password)      exchange credentials, store the access token
.predict(capability, inputs) run a real-time prediction, return the outputs
```

Errors surface as a language-native error/exception carrying the API's uniform
envelope (`code`, `message`, `request_id`, `details` — docs/22-api-design.md).

## Design decisions

- **Repo-native codegen, not one generator for all three.** CLAUDE.md §5 already
  fixes the codegen tool per language (Go → oapi-codegen, frontend →
  openapi-typescript). The SDKs follow that: the TypeScript package regenerates
  wire types with `openapi-typescript` (`npm run api:gen`), and the ergonomic
  `Client` is a thin hand-written facade on top. openapi-generator (the tool
  named in the P-087 plan) needs a JVM and produces a verbose client that
  doesn't match the `client.predict(key, inputs)` surface the portal documents —
  so it isn't used. See the P-087 Status Log for the full rationale.
- **Zero runtime dependencies** in every SDK (stdlib `urllib` / platform
  `fetch` / stdlib `net/http`). Trivial installs, small supply chain.

## Versioning

SDK versions track the OpenAPI spec's `info.version` (`openapi/aiforge.yaml`) —
semver-aligned with the API. When the API version bumps, bump all three package
versions to match in the same change:

- Python: `python/pyproject.toml` → `[project].version`
- TypeScript: `typescript/package.json` → `version`
- Go: `go/aiforge.go` → `const Version`, and tag `sdks/go/vX.Y.Z`

## Publishing

Automated by [`.github/workflows/sdk-release.yml`](../.github/workflows/sdk-release.yml),
triggered by pushing a `sdk-v*` tag (e.g. `sdk-v0.1.0`):

- **Python** → PyPI via OIDC Trusted Publishing (no long-lived token).
- **TypeScript** → npm via `NPM_TOKEN` with provenance.
- **Go** has no registry: publishing a Go module *is* the git tag. The workflow
  tags `sdks/go/vX.Y.Z` and warms the module proxy.

The publish jobs are gated on repository secrets / environments and are inert
until those are provisioned — see the workflow header.

## Testing

Each SDK ships offline unit tests that run a stdlib HTTP mock in-process (no live
backend needed), asserting the request shape (method/path/Bearer/body) and that
the standard success and error envelopes parse back correctly:

```bash
cd python     && python -m pytest          # or the standalone runner in tests/
cd typescript && npm test                  # node --test (types stripped, Node >=22)
cd go         && go test ./...
```
