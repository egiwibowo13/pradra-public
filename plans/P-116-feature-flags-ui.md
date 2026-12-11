# P-116 — Feature Flags UI

- Milestone: FE
- Status: Deferred
- Dependencies: P-120, P-100, P-014 (RBAC)
- Doc Ref: docs/future/README.md, docs/27-ui-ux-guidelines.md
- Started: -
- Finished: -

## Goal
UI Administrasi untuk feature flags (P-120): melihat setiap flag di katalog,
statusnya untuk organisasi aktif (default vs override), dan menyalakan/mematikan
flag per-org. Tanpa layar ini flag hanya bisa di-toggle lewat `curl` — operator
tak punya cara melihat flag apa yang tersedia, mana yang aktif untuk org-nya,
atau efek override vs default. Manajemen katalog (mendefinisikan flag baru)
hanya untuk platform admin.

## Scope
In:
- `FeatureFlagsPage` (`/admin/feature-flags`) di grup **Administration** —
  daftar semua flag katalog dengan status efektif untuk org aktif: `enabled`
  badge, `overridden` vs default, tipe, deskripsi
- toggle boolean per-org: on → `PUT override {value:true}`, off/kembali-default →
  `DELETE override` (revert ke default katalog), bukan `PUT false`
- flag `config`: editor JSON untuk set nilai override (validasi JSON di FE)
- kontrol katalog (define/hapus flag) **hanya** tampil untuk platform admin —
  sembunyikan bila user bukan platform admin (org_admin tetap bisa toggle
  override org-nya)
- item nav "Feature Flags" di grup Administration (tersembunyi di mobile per
  docs/27)
Out:
- percentage rollout / A-B testing (P-120 explicitly out of scope)
- flag per workspace atau per user (P-120 out of scope)
- riwayat audit perubahan flag (sudah ada di halaman Audit Log)
- visualisasi dependency antar-flag / dampak flag ke fitur

## Tasks
- [x] **Prasyarat**: path feature-flag di `openapi/aiforge.yaml` (7 endpoint,
      lint hijau) + `pnpm api:gen` → `schema.d.ts` sudah memuat `FeatureFlag`,
      `FeatureFlagResolution`, `FeatureFlagType`, request/envelope/list
- [ ] `src/features/feature-flags/featureFlag.ts` — resolusi enabled dari
      value+type, guard toggle (unset vs set-false), validasi JSON config
- [ ] `src/features/feature-flags/featureFlag.test.ts`
- [ ] `src/pages/admin/FeatureFlagsPage.tsx` — `DataTable` + toggle + editor config
- [ ] deteksi peran platform-admin untuk menampilkan kontrol katalog
- [ ] item nav + route di `App.tsx` (grup Administration)
- [ ] tests: vitest per halaman/komponen

## Acceptance Criteria
- [ ] daftar flag menampilkan status org aktif; flag tanpa override → `enabled`
      mengikuti default katalog (off untuk boolean)
- [ ] toggle on → override `true`, badge jadi `overridden`+enabled; toggle off →
      **DELETE** override (kembali ke default), bukan set `false`
- [ ] org_admin bisa toggle override org-nya tapi **tidak** melihat kontrol
      define/hapus katalog (platform-admin only); mencoba akses org lain → 403
- [ ] flag `config` menerima JSON valid; JSON invalid ditolak di FE sebelum kirim
- [ ] nilai boolean invalid dari server (422) ditampilkan, tidak ditelan

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |

## Notes

### Penempatan
Feature flags adalah surface **Administration** (docs/27), bukan Machine
Learning: ia mengatur org, bukan lifecycle solusi. Per-org toggle terlihat oleh
org_admin org tsb; katalog global (define flag) hanya platform_admin. Karena
Administration disembunyikan di mobile, halaman ini pun begitu.

### Yang sudah disediakan backend
`openapi/aiforge.yaml` + `schema.d.ts` sudah memuat tujuh endpoint —
`POST`/`GET /feature-flags`, `GET`/`DELETE /feature-flags/{key}` (platform admin,
`admin:platform`), `GET /organizations/{id}/feature-flags`, `PUT`/`DELETE
/organizations/{id}/feature-flags/{key}` (org-scoped, `manage:feature_flag`) —
plus tipe `FeatureFlag` (`key`,`type`,`default_value`,`description`),
`FeatureFlagResolution` (`key`,`type`,`value`,`enabled`,`overridden`,
`default_value`,`description`), `FeatureFlagType`, dan envelope/list/request.
Set-override body: `{value: <json>}`. Catatan: `value`/`default_value` bertipe
JSON bebas (di TS jadi `unknown`) — sempitkan sendiri per `type` flag.

### Jebakan yang sudah diketahui

**1. Off itu default, override itu eksplisit.** Flag tanpa row override
me-resolve ke `default_value` katalog (boolean default `false`). Bedakan visual
antara "off karena default" dan "off karena override eksplisit `false`" —
`Resolution.overridden` yang memberitahu. Jangan render keduanya identik.

**2. Matikan = DELETE override, bukan PUT false.** Untuk boolean, "kembali ke
default" berarti **hapus** override (`DELETE`), sedangkan set eksplisit `false`
adalah override yang menimpa default (mis. default `true`, org ini paksa off).
Dua aksi berbeda. Toggle sederhana: on = `PUT {value:true}`, off = `DELETE`.
Sediakan set-eksplisit-false hanya bila default flag `true`.

**3. Boolean vs config.** `type=boolean` → toggle. `type=config` → editor JSON.
Backend menolak 422 nilai non-boolean untuk flag boolean; jangan tawarkan editor
JSON bebas untuk flag boolean.

**4. Peran menentukan kontrol.** org_admin: hanya toggle override org-nya
(`manage:feature_flag` scoped). platform_admin: plus define/hapus katalog
(`admin:platform`). Sembunyikan kontrol katalog bila bukan platform admin —
jangan render tombol yang pasti 403. Akses org lain → 403 (scope enforcement).

**5. Cache TTL 30s di backend.** Resolusi di-cache in-process; set/unset
meng-invalidate langsung, dan respons `PUT`/`DELETE` sudah membawa Resolution
terbaru — pakai respons itu untuk update UI, jangan re-fetch dan berharap konsisten
seketika dari instance lain (saat multi-replica belum ada, tak masalah).

**6. Flag men-gate fitur = berkonsekuensi.** Menyalakan flag bisa membuka
fitur produksi untuk seluruh org. Bukan destruktif, tapi production-affecting —
beri konfirmasi ringan pada toggle (docs/27 reversibility), bukan diam-diam.
