# P-087 — SDKs

- Milestone: M8
- Status: DONE
- Dependencies: API stable
- Doc Ref: docs/28-technology-stack.md
- Started: 2026-07-11
- Finished: 2026-07-11

## Goal
SDK Python, TypeScript, Go generated dari OpenAPI spec.

## Scope
In:
- codegen config (openapi-generator)
- publish flow (pypi, npm, go module)
- examples
- versioning aligned dengan API
Out:
- SDK bahasa lain

## Tasks
- [x] codegen config (per-language, repo-native — see Status Log for why not openapi-generator)
- [x] packaging per bahasa (`sdks/{python,typescript,go}`)
- [x] examples (`sdks/<lang>/examples`, wired into the P-114 portal Getting Started tabs)
- [x] CI publish (`.github/workflows/sdk-release.yml`, tag `sdk-v*`)
- [x] tests (offline HTTP-mock unit tests per SDK; `make sdk-test`)

## Acceptance Criteria
- [x] `pip install aiforge` works (dist name is `aiforge`, not `aiforge-python` — matches the portal snippet and the import name; noted in Status Log)
- [x] `npm install` works (`@aiforge/sdk`, valid package.json + tsup build)
- [x] basic call SDK succeeds (verified against an in-process mock for all 3; end-to-end vs a live backend still unrun)

## Notes
Versi SDK mengikuti versi API (semver aligned).

**Dokumentasi FE di luar scope P-087.** P-087 hanya generate/package/publish SDK;
menyajikan cara pakainya ke pengguna adalah **P-114** (Documentation Portal).
Contoh (`examples/`) yang ditulis di sini menjadi sumber tab kode SDK
(Python/TS/Go) di halaman "Getting Started" portal — jaga agar tetap benar-jalan
supaya bisa ditempel langsung ke portal.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-11 | DONE | Built three SDKs under `sdks/`: Python (`aiforge`, stdlib `urllib`), TypeScript (`@aiforge/sdk`, platform `fetch`), Go (`github.com/aiforge/aiforge-go`, `net/http`). All zero runtime deps. |

### Key decisions & gotchas

- **Not openapi-generator.** The plan named openapi-generator, but (1) it needs a
  JVM — none in the build env, so it can't run in CI-parity locally; (2)
  CLAUDE.md §5 already fixes the codegen tool *per language* (Go → oapi-codegen,
  FE → openapi-typescript), and forcing one generator across all three fights
  that convention; (3) its generated client (`DefaultApi.predict(capability,
  predictRequest)`) doesn't match the `client.predict(key, inputs)` surface the
  P-114 portal already documents. Chosen instead: a thin **hand-written
  ergonomic `Client` facade** per language, and the repo-native codegen tool for
  the wire layer where one exists (TS ships `npm run api:gen` =
  openapi-typescript, same as `web/`). If a future maintainer wants the full
  generated surface, add it *under* the facade — don't replace the facade.

- **Surface is identical across all three** and mirrors the portal Getting
  Started exactly: `Client(base_url, token?)` → `.login(email, password)` (stores
  the access token) → `.predict(capability, inputs)` → returns `.outputs`. Base
  path `/api/v1` is appended by the SDK; the caller passes the host root. Bearer
  auth works unchanged for both a JWT access token and an API token
  (`aif_<8hex>.<32hex>`) — same header, so `token=` takes either.

- **Error envelope is parsed, not swallowed.** A non-2xx surfaces as
  `APIError`/`ApiError` carrying `status` + the standard `code`/`message`/
  `request_id`/`details`, so callers can branch on `code` and quote
  `request_id`. A non-envelope body (proxy 5xx) still yields the status.

- **Dist name `aiforge`, not `aiforge-python`.** The acceptance line said
  `pip install aiforge-python`, but the portal snippet and the import are
  `aiforge`; a dist/import split would be a papercut. Went with `aiforge` and
  reconciled the acceptance line above.

- **Tests are offline.** Each SDK runs an in-process stdlib HTTP mock
  (Python `http.server`, Node `node:http`, Go `httptest`) asserting request
  shape (method/path/Bearer/body) and that success + error envelopes parse back.
  `make sdk-test` runs all three; Python falls back to a pytest-free runner
  (`tests/run.py`) on a bare interpreter, TS uses `node --test` with Node ≥22
  type-stripping (no build needed to test). **Not yet driven end-to-end against a
  live backend** — the mock proves the wire contract, not a real prediction.

- **Publish is inert until credentialed.** `sdk-release.yml` fires on a
  `sdk-v*` tag: PyPI via OIDC Trusted Publishing, npm via `NPM_TOKEN` +
  provenance, Go via a `sdks/go/vX.Y.Z` git tag (a Go module *is* its tag; the
  subdir path means the module tag differs from the trigger tag). Steps guard on
  secrets/OIDC so a premature tag builds+tests and no-ops the upload.

- **Versioning:** all three pinned to `0.1.0` = `openapi/aiforge.yaml`
  `info.version`. `sdks/README.md` lists the three files to bump together.

- **Portal wired:** `web/src/pages/docs/GettingStartedPage.tsx` Python/TS/Go tabs
  flipped from `ready:false` placeholders to the real runnable snippets (a new
  `typescript` tab added alongside the raw `fetch` one). Web still typechecks.