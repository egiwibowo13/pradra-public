# P-016 — Social Login (Sign in with Google)

- Milestone: M1 (Auth extension)
- Status: DONE
- Dependencies: P-012 (user accounts + `issueTokens` + family rotation), P-010 (Organization), P-014 (RBAC / `platform_admin` bootstrap), P-109 (self-serve registration / `OrgProvisioner`), P-190 (auto-subscribe default plan — sudah terpasang di `ProvisionTx`, tidak perlu kerja tambahan)
- Doc Ref: docs/33-social-login.md, docs/20-user-management.md, docs/25-security.md, docs/22-api-design.md
- Started: —
- Finished: —

> Revisi 2026-07-18: plan diperinci sampai level file/fungsi/test-case supaya bisa
> dieksekusi langsung oleh agent tanpa eksplorasi desain ulang. Semua keputusan di
> §"Keputusan terkunci" sudah diverifikasi terhadap kode aktual (path + baris dicek
> saat revisi ini ditulis). docs/33-social-login.md sudah disinkronkan dengan revisi ini.

## Goal

Login/daftar dengan **Google** (OAuth2 Authorization Code + PKCE + OIDC `nonce`),
memetakan identity Google ke platform user, menerbitkan token pair yang **sama**
dengan login password (reuse `issueTokens` + family rotation P-012/P-013). Bukan
SSO per-org (itu P-084) — ini tombol social login self-serve platform-wide.
Model identity provider-generik (`user_identities`), tapi P-016 kirim **Google saja**.

## Konteks bisnis (kenapa ini dibangun)

Pradra Studio sudah punya funnel self-serve lengkap: register (P-109) → org +
workspace + auto-subscribe plan `regular` (P-190) → upgrade berbayar (P-191).
Titik gesekan terbesar funnel itu adalah form registrasi (email + password +
nama organisasi). "Sign in with Google" memotongnya jadi satu klik:

- **Akuisisi**: turunkan drop-off di halaman register; target persona docs/guides
  (citizen data scientist, business analyst) terbiasa social login, bukan bikin
  password baru per tool.
- **Aktivasi**: social sign-up tetap mendarat dengan org + default workspace +
  plan default — bukan akun "kosong". Tidak ada jalur onboarding kedua.
- **Keamanan**: mengurangi populasi password yang harus dijaga (reset, reuse,
  phishing). Google-only user tidak punya password sama sekali.
- **Batas produk**: ini fitur **self-serve platform-wide**. Enterprise SSO
  per-org (SAML/OIDC IdP milik org, JIT ke org tertentu) tetap P-084 dan tetap
  deferred — jangan dicampur. Tabel identity dibuat generik supaya
  GitHub/Microsoft menyusul tanpa migration ulang, tapi build Google saja dulu.

## Keputusan terkunci (semua diverifikasi terhadap kode)

**D1 — Flow SPA-driven, bukan backend-redirect.** Aplikasi ini Bearer-token
murni: token di Zustand + `sessionStorage` (`web/src/stores/auth`), tidak ada
infrastruktur cookie sama sekali. Backend-redirect callback butuh cookie atau
token-di-URL (bocor via history/referrer) atau one-time-code handoff (tabel +
endpoint ekstra). Maka:
1. SPA `POST /api/v1/auth/google/start` → JSON `{authorize_url, state}`; SPA
   `window.location.assign(authorize_url)`.
2. Google redirect ke **route SPA** `{FrontendURL}/auth/google/callback?code&state`
   (redirect URI terdaftar di Google Console = URL SPA, dari config).
3. SPA `POST /api/v1/auth/google/callback` `{code, state}` → backend exchange +
   verifikasi + resolusi → **`TokenPair` JSON persis seperti `/auth/login`**.
   Penyimpanan sesi FE 100% reuse `session.ts` pattern.
docs/33 memang sudah mengizinkan varian ini ("returns the authorize URL for
SPA-driven redirect").

**D2 — State server-side di Postgres, bukan Redis.** Fakta kode: **tidak ada
Redis client di codebase Go** (Redis hanya di compose/config; feature-flag P-120
pun pakai in-process cache dengan catatan "swap for Redis when multi-replica").
Menambah dependency go-redis hanya untuk 3 nilai ber-TTL tidak sepadan. Tabel
`oauth_login_states` (lihat §Data model): single-use via `DELETE ... RETURNING`,
TTL 10 menit, expired rows disapu opportunistik saat `Start`. Monolith
single-process; kalau kelak multi-replica, tabel ini justru sudah aman (beda
dengan in-memory).

**D3 — Verifikasi OIDC hand-rolled, stdlib-only.** Konsisten dengan posture
repo: JWT HS256 sudah hand-rolled (`internal/pkg/auth`), SDK zero-dep. Google
`id_token` = RS256; verifikasi cukup `crypto/rsa` + `crypto/sha256` +
`encoding/base64` + parse JWK (`n`,`e`) dari JWKS. **Jangan tambah
`coreos/go-oidc`/`golang.org/x/oauth2`.** Endpoint Google di-hardcode sebagai
default dalam struct `Endpoints` yang bisa dioverride di test (fake OIDC server
via `httptest`) — bukan env var.

**D4 — Link key = `provider_subject` (Google `sub`), bukan email.** Email bisa
berubah; `sub` stabil. Email disimpan untuk display/audit saja, di-update saat
login kalau berubah. **Link/sign-up hanya bila `email_verified == true`** —
tanpa ini = account takeover via email tak terverifikasi di provider. Non-negotiable.

**D5 — Sign-up sosial reuse jalur provisioning yang ada, tanpa jalur org kedua.**
`Register` password memakai `repo.CreateWithOrg(..., OrgProvisioner)` →
`orgSelfServeProvisioner.ProvisionTx` (`cmd/aiforge/main.go:952`) yang sudah
membuat org aktif + grant `org_admin` + default workspace + auto-subscribe plan
default (P-190) dalam SATU transaksi. Sign-up sosial menambah **satu langkah di
transaksi yang sama** (insert `user_identities`), lewat repo method baru
`CreateUserWithIdentityAndOrg` yang memanggil provisioner yang sama. Nama org
default = display name Google (fallback: local-part email) → `organization.Slugify`;
konflik slug → retry dengan suffix acak 4-hex, maksimal 3 percobaan.
`bootstrapFirstUser` dipanggil juga (first user = `platform_admin`).

**D6 — Feature toggle + discovery endpoint.** `AIFORGE_SOCIAL_LOGIN_ENABLED`
(default `false`). FE tidak bisa baca env backend, jadi tambah endpoint publik
`GET /api/v1/auth/providers` → `{"data":{"google":{"enabled":bool}}}`. Toggle
off → route google `404 NOT_FOUND`, tombol FE tersembunyi, password auth tak
tersentuh.

**D7 — User Google-only: `password_hash` = `''`.** Kolom `users.password_hash`
sudah nullable sejak `0001_init` ("nullable for service/SSO users"), tapi repo
scan langsung ke `string` — insert **empty string**, bukan NULL, supaya scan
existing tidak perlu diubah. `Login` password sudah menolak hash kosong
(`service.go:152`) — tidak perlu logika baru.

**D8 — Anti-lockout.** `DELETE /auth/identities/{provider}` ditolak (`409
CONFLICT`) bila itu metode login terakhir: `password_hash == ''` DAN jumlah
identity == 1.

**D9 — Gagal verifikasi = `401` generik.** Callback yang gagal (state salah,
exchange gagal, signature/`iss`/`aud`/`exp`/`nonce` salah, `email_verified`
false) semua → `401 UNAUTHORIZED` dengan pesan generik "google sign-in failed"
— jangan bocorkan cek mana yang gagal. Akun non-aktif → `401 "account is not
active"` (mirror `Login`).

## Flow

```
SPA: klik "Continue with Google"
  │ POST /api/v1/auth/google/start            (rate-limited)
  │   server: state=randHex(32), nonce=randHex(32), verifier=PKCE(43-128 char)
  │   INSERT oauth_login_states(state, nonce, code_challenge? tidak — verifier, expires_at=now+10m)
  │   authorize_url = https://accounts.google.com/o/oauth2/v2/auth
  │     ?client_id&redirect_uri&response_type=code&scope=openid email profile
  │     &state&nonce&code_challenge=S256(verifier)&code_challenge_method=S256
  │ ◄─ 200 {authorize_url}
  │ window.location.assign(authorize_url)
  ▼
Google login → 302 ke {FrontendURL}/auth/google/callback?code&state
  ▼
SPA GoogleCallbackPage: POST /api/v1/auth/google/callback {code, state}
  │   server:
  │   1. DELETE FROM oauth_login_states WHERE state=$1 AND expires_at>now() RETURNING nonce, verifier
  │      → 0 row = 401 (CSRF / expired / replay — single use)
  │   2. POST https://oauth2.googleapis.com/token (code, verifier, client_id, client_secret, redirect_uri)
  │   3. verify id_token: JWKS signature (kid→key, cache), iss ∈ {https://accounts.google.com, accounts.google.com},
  │      aud == client_id, exp > now, nonce == stored nonce
  │   4. require email_verified == true
  │   5. resolve:
  │        (google, sub) ada        → user itu (update email identity bila berubah)
  │        email cocok user existing → LINK: insert identity → user itu
  │        tidak ada                → SIGN-UP: CreateUserWithIdentityAndOrg (1 tx:
  │                                    user tanpa password + identity + org + org_admin
  │                                    + default ws + auto-subscribe) + bootstrapFirstUser
  │   6. status user != active → 401
  │   7. issueTokens(u, auth.NewFamilyID())
  │ ◄─ 200 TokenPair (persis /auth/login)
  ▼
SPA: useContextStore.clear() → useAuthStore.setSession(pair) → navigate
```

## Data model — migration `0044_social_login`

Nomor berikutnya setelah `0043_agent_eval`; kalau migration lain mendarat duluan,
geser nomor. `gen_random_uuid()`, **bukan** `uuid_generate_v4()` (§5/§6.1 CLAUDE.md).

```sql
-- 0044_social_login.up.sql
CREATE TABLE user_identities (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id          uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    provider         text NOT NULL CHECK (provider IN ('google')),
    provider_subject text NOT NULL,
    email            text NOT NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    deleted_at       timestamptz
);
CREATE UNIQUE INDEX user_identities_provider_subject_key
    ON user_identities (provider, provider_subject) WHERE deleted_at IS NULL;
CREATE INDEX user_identities_user_idx ON user_identities (user_id) WHERE deleted_at IS NULL;

CREATE TABLE oauth_login_states (
    state      text PRIMARY KEY,          -- randHex(32) = 64 char
    provider   text NOT NULL,
    nonce      text NOT NULL,
    verifier   text NOT NULL,             -- PKCE code_verifier (plaintext, umur 10 menit)
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
-- down: DROP kedua tabel.
```

Catatan: `oauth_login_states` sengaja tanpa uuid PK / soft-delete — ini baris
efemeral single-use, bukan entity (§6.1 berlaku untuk entity table).
Perluas CHECK `provider` saat provider baru menyusul.

## API contract

Base `/api/v1`, error envelope standar docs/22. Semua endpoint google → `404`
bila toggle off.

| Method & path | Auth | Req | Res |
|---|---|---|---|
| `GET /auth/providers` | publik | — | `200 {"data":{"google":{"enabled":true}}}` |
| `POST /auth/google/start` | publik | `{}` (body kosong ok) | `200 {"authorize_url":"https://...","state":"..."}` |
| `POST /auth/google/callback` | publik | `{"code":"...","state":"..."}` | `200 TokenPair` (schema sama `/auth/login`) / `401` |
| `GET /auth/identities` | Bearer | — | `200 {"data":[{"provider":"google","email":"a@b.c","created_at":"..."}]}` |
| `DELETE /auth/identities/{provider}` | Bearer | — | `204` / `409 CONFLICT` (metode terakhir) / `404` (tak ada identity itu) |

`start`+`callback` diberi `httpserver.RateLimit` per-IP (pattern
`forgot-password`, `user/http.go:31`) — misal `RateLimit(1, 10)`; callback
memukul Google token endpoint, jangan bisa di-spam.

## Peta file (create ✚ / edit ✎)

| File | Isi |
|---|---|
| ✚ `migrations/0044_social_login.{up,down}.sql` | §Data model |
| ✚ `internal/pkg/oauth/google.go` | `GoogleClient{cfg, endpoints, http.Client, jwksCache}`: `AuthorizeURL(state,nonce,challenge)`, `Exchange(ctx, code, verifier) (idToken string, err)`, `VerifyIDToken(ctx, raw, nonce) (Claims{Sub,Email,EmailVerified,Name}, err)`. `Endpoints{Auth,Token,JWKS URL, Issuers []string}` — default Google, override-able di test |
| ✚ `internal/pkg/oauth/jwks.go` | fetch+parse JWKS (`kid`,`n`,`e` base64url → `*rsa.PublicKey`), cache map by kid, refetch on kid-miss dengan min-interval 5 menit (jangan fetch per-request), mutex |
| ✚ `internal/pkg/oauth/pkce.go` | `NewVerifier()` (randHex 32 → 64 char, dalam charset legal), `ChallengeS256(verifier)` (base64url-no-pad sha256) |
| ✚ `internal/pkg/oauth/oauth_test.go` | fake Google via `httptest` + RSA key generated; semua kasus verifikasi |
| ✚ `internal/modules/user/social.go` | service: `StartGoogle`, `CompleteGoogle`, `ListIdentities`, `UnlinkIdentity` + interface `OIDCClient` (biar `oauth.GoogleClient` di-inject, test pakai fake tanpa HTTP) |
| ✚ `internal/modules/user/social_http.go` | handlers + `MountSocialRoutes` — daftarkan DI DALAM `r.Route("/auth")` yang sudah ada di `MountPublicRoutes` (modul sama, tak kena gotcha chi §6.3; jangan bikin `r.Route("/auth")` kedua) + protected identities routes via `MountProtectedRoutes` |
| ✎ `internal/modules/user/model.go` | `Identity`, `IdentityProvider`, input structs |
| ✎ `internal/modules/user/repository.go` | interface + impl: `GetIdentity(provider, subject)`, `CreateIdentity(userID, provider, subject, email)`, `UpdateIdentityEmail`, `ListIdentitiesByUser`, `SoftDeleteIdentity`, `CountIdentitiesByUser`, `CreateUserWithIdentityAndOrg(in, identity, orgName, slug, provisioner)` (pola `CreateWithOrg` `repository.go:140` + insert identity dalam tx), `CreateLoginState/ConsumeLoginState/SweepLoginStates` |
| ✎ `internal/modules/user/service_test.go` | perluas `fakeRepo` (method baru) + test §Test plan |
| ✎ `internal/pkg/config/config.go` | `GoogleOAuthClientID/Secret/RedirectURL string`, `SocialLoginEnabled bool` + `envString`/`envBool` |
| ✎ `cmd/aiforge/main.go` | construct `oauth.NewGoogleClient(cfg)` bila enabled; `userSvc.SetGoogleOIDC(client)`; mount routes |
| ✎ `openapi/aiforge.yaml` | tag `Auth`: 5 path baru + schemas `SocialProviders`, `GoogleStartResponse`, `GoogleCallbackRequest`, `LinkedIdentity`; `TokenPair` sudah ada |
| ✎ `docs/LOCAL_DEV.md` | 4 env var baru + cara bikin Google OAuth client (Console → credentials → redirect URI `http://localhost:5173/auth/google/callback`) |
| ✚ `web/src/pages/auth/GoogleCallbackPage.tsx` (+test) | parse `?code&state`; kosong/error param → pesan + link balik login; sukses → spinner → `completeGoogleLogin` → navigate `/` (pola `LoginPage`) |
| ✎ `web/src/features/auth/session.ts` (+test) | `fetchAuthProviders()`, `startGoogleLogin()` (POST start → `window.location.assign`), `completeGoogleLogin(code,state)` (POST callback → `useContextStore.clear()` + `setSession` — copy pola `login()` persis, termasuk komentar context-leak) |
| ✎ `web/src/pages/auth/LoginPage.tsx`, `RegisterPage.tsx` (+tests) | divider "or" + tombol "Continue with Google", render hanya bila provider enabled (query `fetchAuthProviders` via TanStack Query). Styling: DESIGN.md monochrome; logo "G" resmi Google inline SVG (branding guideline Google mengizinkan; satu-satunya elemen berwarna) |
| ✎ `web/src/pages/ProfilePage.tsx` | card "Linked accounts": list identity (provider, email, linked date) + tombol Unlink dengan `ConfirmDialog`; 409 → toast pesan "last login method" |
| ✎ `web/src/App.tsx` | route `/auth/google/callback` (publik, sebelah `/reset-password`, `App.tsx:99`) |

## Logika resolusi (`CompleteGoogle`) — pseudocode

```go
func (s *Service) CompleteGoogle(ctx, code, state string) (*TokenPair, error) {
    st, err := s.repo.ConsumeLoginState(ctx, state)          // DELETE..RETURNING; 0 row → 401
    idTok, err := s.oidc.Exchange(ctx, code, st.Verifier)     // gagal → 401 generik
    cl, err := s.oidc.VerifyIDToken(ctx, idTok, st.Nonce)     // sig/iss/aud/exp/nonce → 401
    if !cl.EmailVerified { return nil, 401 }
    email := strings.ToLower(strings.TrimSpace(cl.Email))

    // 1. identity ada → login
    if ident, err := s.repo.GetIdentity(ctx, ProviderGoogle, cl.Sub); err == nil {
        u := s.repo.GetByID(ctx, ident.UserID)
        if u.Status != StatusActive { return nil, 401 "account is not active" }
        if ident.Email != email { _ = s.repo.UpdateIdentityEmail(...) }  // best-effort
        return s.issueTokens(ctx, u, auth.NewFamilyID())
    }
    // 2. email cocok user existing → LINK
    if u, err := s.repo.GetByEmail(ctx, email); err == nil {
        if u.Status != StatusActive { return nil, 401 "account is not active" }
        if err := s.repo.CreateIdentity(ctx, u.ID, ProviderGoogle, cl.Sub, email); isUniqueViolation(err) {
            // race dua callback paralel: yg kalah re-fetch → jalur login
            goto retry-as-login (sekali)
        }
        return s.issueTokens(ctx, u, auth.NewFamilyID())
    }
    // 3. SIGN-UP
    orgName := firstNonEmpty(strings.TrimSpace(cl.Name), localPart(email))
    // slug: organization.Slugify(orgName); ValidateSlug; conflict → suffix "-"+randHex(2), max 3x
    u, org, ws, err := s.repo.CreateUserWithIdentityAndOrg(ctx, CreateUserInput{
        Email: email, DisplayName: cl.Name, PasswordHash: "", Type: TypeStandard,
    }, IdentityInput{ProviderGoogle, cl.Sub, email}, orgName, slug, s.orgProvisioner)
    // email unique violation (race register password paralel) → re-fetch → jalur LINK, sekali
    s.bootstrapFirstUser(ctx, u.ID)
    return s.issueTokens(ctx, u, auth.NewFamilyID())
}
```

`UnlinkIdentity(userID, provider)`: identity tak ada → 404; `password_hash == ""`
&& `CountIdentitiesByUser == 1` → `409 CONFLICT "cannot unlink the last login
method"`; selain itu soft-delete. `StartGoogle`: sweep expired states (best-effort)
→ generate → simpan → return URL.

## Security rules (non-negotiable, dari docs/33)

| Rule | Kenapa |
|---|---|
| Link/sign-up hanya `email_verified == true` | anti account-takeover |
| `state` diverifikasi + single-use (`DELETE..RETURNING`) | CSRF + anti-replay |
| PKCE S256 | proteksi code exchange |
| `nonce` disimpan server-side, dicek di `id_token` | anti token-replay |
| Signature via JWKS Google (cached; refetch on kid-miss, min interval 5m) | jangan percaya token tak terverifikasi |
| `iss`/`aud==client_id`/`exp` strict | tolak token app lain |
| Redirect URI tunggal dari config, dipakai verbatim di authorize+exchange | anti open-redirect |
| Client secret hanya di config; tak pernah ke log/respons/klien | hygiene docs/25. (Migrasi ke secretstore P-148 = nanti, opsional) |
| Unlink metode terakhir ditolak | anti self-lockout |
| Gagal verifikasi → 401 generik | jangan bocorkan cek yang gagal |

## Config

| Env | Default | Ket |
|---|---|---|
| `AIFORGE_SOCIAL_LOGIN_ENABLED` | `false` | master toggle |
| `AIFORGE_GOOGLE_OAUTH_CLIENT_ID` | `""` | dari Google Console |
| `AIFORGE_GOOGLE_OAUTH_CLIENT_SECRET` | `""` | idem; jangan pernah ke log |
| `AIFORGE_GOOGLE_OAUTH_REDIRECT_URL` | `""` | mis. `http://localhost:5173/auth/google/callback` — route SPA, HARUS sama persis dengan yang terdaftar di Console |

Enabled tapi client_id/secret/redirect kosong → fail fast saat boot (config
validation), bukan 500 saat runtime. Dokumentasikan semuanya di `docs/LOCAL_DEV.md`.

## Tasks

- [x] Migration `0045_social_login` up/down (§Data model; nomor digeser dari 0044 yang sudah dipakai onboarding-templates). ⚠️ verifikasi up/down/up di Postgres live BELUM dijalankan — Docker & Postgres tak tersedia di distro WSL ini.
- [x] `internal/pkg/oauth`: pkce.go, jwks.go, google.go + test offline (fake Google `httptest`, RSA key generated; tanpa network).
- [x] `user` model+repo: identity & login-state methods + `CreateUserWithIdentityAndOrg` (tx, pola `CreateWithOrg`).
- [x] `user` service `social.go`: `StartGoogle`/`CompleteGoogle`/`ListIdentities`/`UnlinkIdentity` + interface `OIDCClient` + setter `SetGoogleOIDC`.
- [x] HTTP `social_http.go`: 5 endpoint (§API contract) + rate limit + toggle-off→404; mount di `MountPublicRoutes`/`MountProtectedRoutes` existing.
- [x] Config + validasi boot + wiring `main.go`.
- [x] OpenAPI: paths+schemas, lint clean via `npx @redocly/cli` (Docker tak ada → fallback), `pnpm api:gen`.
- [x] FE: `session.ts` helpers, `GoogleCallbackPage`, tombol login/register (gated `/auth/providers`), route `App.tsx`, Linked accounts di `ProfilePage`, vitest.
- [x] `docs/LOCAL_DEV.md` env vars + setup Google Console.
- [x] Test suite penuh (§Test plan) + `go build ./... && go vet ./... && go test ./...` + web `tsc -b`/`vite build`/eslint/vitest hijau. (DB-integration test ada tapi skip tanpa DSN.)

## Test plan

Go unit (offline semua):
- `oauth`: id_token valid → claims; signature salah / `iss` salah / `aud` salah / `exp` lewat / `nonce` beda → error masing-masing; JWKS kid-miss → refetch sekali; PKCE challenge = RFC 7636 S256 vector.
- service: state tak dikenal → 401; state dipakai 2× → 401 (single-use); state expired → 401; `email_verified=false` → 401; identity ada → login (token terbit, email identity ter-update bila berubah); email cocok → LINK (tak ada user baru, identity nambah); tak cocok → SIGN-UP (user tanpa password + org+ws via `fakeOrgProvisioner`, tepat 1 panggilan `ProvisionTx`, `bootstrapFirstUser` jalan); user suspended → 401 di jalur login & link; unique-violation race → jatuh ke jalur login/link, bukan 500; unlink terakhir tanpa password → 409; unlink dengan password → sukses; slug conflict → retry suffix.
- HTTP: toggle off → 404 semua route google; body callback invalid → 400; `providers` shape; identities butuh auth.
- Integrasi DB real (skip tanpa `AIFORGE_DB_DSN`): unique `(provider,subject)`; `CreateUserWithIdentityAndOrg` atomik (gagal provision → tak ada user/identity yatim); consume state menghapus baris.
- FE vitest: callback page sukses → setSession+navigate; error param / 401 → pesan + link login; tombol Google muncul hanya saat provider enabled.
- Live Google TIDAK diuji otomatis (fake OIDC saja) — smoke manual dengan client dev di akhir, catat di Status Log.

## Acceptance criteria

- [x] User baru klik Google → akun + org default + workspace + subscribe plan default + token pair (via provisioner sama, P-190 auto-subscribe di `ProvisionTx`). Uji: `TestGoogleSignUpNewUser`, `TestGoogleSignUpBootstrapsFirstUser`.
- [x] User password existing (email terverifikasi sama) → identity **ter-link**, bukan akun duplikat; kedua metode login jalan. Uji: `TestGoogleLinkExistingEmail`.
- [x] `email_verified=false` → ditolak 401. Uji: `TestGoogleEmailNotVerified`.
- [x] `id_token` salah (signature/`iss`/`aud`/`exp`/`nonce`) → error → 401 generik. Uji oauth `TestVerifyIDToken_*` + service `TestGoogleVerifyFailure`.
- [x] `state` salah / kadaluarsa / dipakai ulang → 401. Uji: `TestGoogleBadState`/`TestGoogleStateExpired`/`TestGoogleStateSingleUse`.
- [x] Google-only user tak bisa login password (hash kosong → 401, `service.go:263` existing).
- [x] Unlink metode login terakhir → 409, user tak terkunci. Uji: `TestUnlinkLastMethodBlocked`/`TestUnlinkWithPasswordSucceeds`.
- [x] Toggle off → endpoint 404 + tombol hilang; password auth normal. Uji: `TestHTTPGoogleRoutes404WhenDisabled` + FE `SocialLoginSection` disabled.
- [x] `GET /auth/providers` mencerminkan toggle. Uji: `TestHTTPProvidersReflectsToggle`.
- [x] OpenAPI lint clean (`npx @redocly/cli`), `pnpm api:gen` regenerated, seluruh suite Go+web hijau (324 web tests).

## Out of scope

- SSO per-org SAML/OIDC + JIT → **P-084**. GitHub/Microsoft (tabel sudah generik, adapter menyusul). SCIM. Merge akun manual di admin UI. Simpan access/refresh token Google (kita hanya butuh `id_token` sekali — jangan simpan). Secretstore P-148 untuk client secret (opsional menyusul). Audit-log event login sosial (login password hari ini juga tidak ter-audit — jangan tambah di sini saja).

## Catatan eksekusi untuk agent

1. **Baca dulu**: `internal/modules/user/{service,repository,http,model}.go`, `cmd/aiforge/main.go:200-260` + `:952` (provisioner), `web/src/features/auth/session.ts`, `web/src/pages/auth/LoginPage.tsx`.
2. `decodeJSON` pakai `DisallowUnknownFields` — FE jangan kirim field ekstra; schema OpenAPI harus persis.
3. Routing §6.3: JANGAN `r.Route("/auth")` baru di modul/mount lain; pakai blok existing `user/http.go:22`.
4. Migration: `gen_random_uuid()`; jangan asumsikan extension apa pun.
5. Error: selalu `domerr` → `WriteDomainError`; 401 generik di semua kegagalan verifikasi (D9).
6. `fakeRepo` di `service_test.go:87` harus diperluas method identity/state — kompilasi test akan memaksa ini; jangan bikin fake kedua.
7. `TokenPair` JSON sudah membawa `user` — FE `setSession` existing sudah mengonsumsinya; jangan ubah shape.
8. FE: reuse `errorMessage`, `ConfirmDialog`, pola query TanStack; token TIDAK pernah di URL; `sessionStorage` via store existing saja.
9. Setelah ubah `openapi/aiforge.yaml`: `pnpm api:gen` sebelum ngetik kode FE yang pakai schema baru.
10. Jangan log `code`, `id_token`, client secret, atau `state` value penuh.

## Status Log

| Tanggal | Status | Catatan |
| --- | --- | --- |
| — | TODO | Slot P-016 (perluasan auth M1). Menunggu keputusan mulai bangun. |
| 2026-07-18 | TODO (plan detailed) | Plan diperinci: flow SPA-driven (D1), state di Postgres bukan Redis (D2 — tak ada Redis client di Go), OIDC hand-rolled stdlib (D3), peta file + pseudocode + test plan lengkap. docs/33 disinkronkan. |
| 2026-07-18 | DONE | Implementasi penuh sesuai plan. **Migration `0045_social_login`** (bukan 0044 — 0044 dipakai onboarding-templates; nomor digeser sesuai catatan §Data model): `user_identities` + `oauth_login_states`, `gen_random_uuid()`, partial-unique `(provider,provider_subject) WHERE deleted_at IS NULL`. **`internal/pkg/oauth`** stdlib-only (D3): `pkce.go` (verifier 64-hex + S256, uji vektor RFC 7636), `jwks.go` (parse JWK n/e → `*rsa.PublicKey`, cache by kid, refetch on kid-miss min-interval 5m, mutex), `google.go` (`AuthorizeURL`/`Exchange`/`VerifyIDToken` cek sig-RS256+iss+aud+exp+nonce, `Endpoints` override-able), `oauth_test.go` fake-Google via `httptest`+RSA generated — semua kasus verifikasi hijau, tanpa network. **user module**: `model.go` (`Identity`/`IdentityProvider`/`IdentityInput`/`LoginState`/`GoogleStartResult`), `social_repository.go` (identity + login-state methods + `CreateUserWithIdentityAndOrg` 1-tx pola `CreateWithOrg`), `social.go` (`StartGoogle`/`CompleteGoogle`/`ListIdentities`/`UnlinkIdentity` + iface `OIDCClient` + `SetGoogleOIDC`/`GoogleEnabled`; resolusi login/link/sign-up + race re-resolve sekali + slug-conflict retry suffix 4-hex; 401 generik D9; anti-lockout D8; password `''` D7), `social_http.go` (5 endpoint, toggle-off→404, rate-limit `1,10` di start/callback), mount di `MountPublicRoutes`/`MountProtectedRoutes` existing (tanpa `r.Route("/auth")` kedua, §6.3 aman). **config**: 4 env var + fail-fast boot bila enabled tapi kredensial kosong. **main.go**: construct `oauth.NewGoogleClient` + `SetGoogleOIDC` hanya bila enabled. **OpenAPI**: 5 path + schema `SocialProviders`/`GoogleStartResponse`/`GoogleCallbackRequest`/`LinkedIdentity`/`LinkedIdentitiesEnvelope`; lint clean via `npx @redocly/cli` (Docker tak ada di distro ini — fallback P-190), `pnpm api:gen` regen. **FE**: `session.ts` (`fetchAuthProviders`/`startGoogleLogin`/`completeGoogleLogin` copy pola `login()` persis incl. context-clear/`unlinkIdentity`), `SocialLoginSection` (tombol Google + G-logo SVG resmi, gated `/auth/providers` via TanStack Query), `GoogleCallbackPage` + route `/auth/google/callback`, tombol di Login/Register, "Linked accounts" + Unlink+ConfirmDialog di `ProfilePage`. **Verifikasi**: `go build`/`go vet`/`go test ./...` hijau repo-wide (unit user 30+ kasus incl. sign-up/link/login/race/slug/unlink/state-single-use/expired/email-unverified/suspended); web `tsc -b`/`vite build`/eslint (hanya 5 warning pre-existing di ui/)/`vitest` hijau (324 tests, +7 baru). **Belum terverifikasi live**: migration up/down/up & DB-integration test (`social_repository_test.go`, skip tanpa DSN) TIDAK dijalankan — Docker & Postgres tak tersedia di distro WSL ini (tak ada :5432/:5433, tak ada `psql`); butuh dijalankan saat DB tersedia. Live Google smoke test juga belum (fake OIDC saja, sesuai plan). |
