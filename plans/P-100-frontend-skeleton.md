# P-100 — Frontend Skeleton

- Milestone: FE
- Status: DONE
- Dependencies: P-004
- Doc Ref: docs/27-ui-ux-guidelines.md, docs/28-technology-stack.md
- Started: 2026-07-08
- Finished: 2026-07-08

## Goal
React app skeleton + tooling + API client gen sebagai fondasi track FE.

## Scope
In:
- Vite + React + TS
- Tailwind + Radix UI
- React Router
- TanStack Query
- Zustand
- React Hook Form + Zod
- ESLint/Prettier
- OpenAPI codegen client
- layout shell (sidebar/topbar)
- auth token storage
- error/toast system
- Dockerfile + dev proxy to backend
Out:
- implementasi page (per FE plan masing-masing)

## Tasks
- [x] scaffold Vite + React + TS
- [x] tooling (Tailwind, Radix, ESLint, Prettier)
- [x] layout shell (sidebar/topbar)
- [x] api client gen dari OpenAPI
- [x] auth interceptor
- [x] tests setup (vitest)
- [x] Dockerfile + dev proxy

## Acceptance Criteria
- [x] `pnpm dev` berjalan
- [x] layout render
- [x] api client typed dari openapi
- [x] lint pass

## Notes
Pakai pnpm; dev proxy ke backend `localhost:8080`.

Keputusan implementasi:
- Lokasi: `web/` di root repo. Vite 7 + React 19 + TS 5.8, Tailwind v4 (plugin `@tailwindcss/vite`, tanpa tailwind.config), Radix primitives (dialog/dropdown-menu/toast).
- API client: `openapi-typescript` men-generate `src/api/schema.d.ts` dari `openapi/aiforge.yaml` (script `pnpm api:gen`), dipakai `openapi-fetch` typed client di `src/api/client.ts`.
- Auth interceptor: custom fetch — attach Bearer dari store; 401 non-auth-endpoint → single-flight refresh (`/auth/refresh`) lalu retry sekali; refresh gagal → clear session.
- Token storage: Zustand persist ke sessionStorage (bukan localStorage) per catatan P-101.
- Toast: Zustand store + Radix Toast (`toast.success/error/info`).
- Layout shell: Topbar (brand, context switcher placeholder utk P-102, user menu) + Sidebar (Solutions/Datasets/Models/Deployments/Monitoring/Administration per docs/27) + routes placeholder.
- Dockerfile multi-stage node:22-alpine → nginx:1.27-alpine (SPA fallback + proxy /api ke service `aiforge:8080`). Dev proxy vite → localhost:8080.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-08 | DOING | Mulai scaffold web/. |
| 2026-07-08 | DONE | Build + lint + vitest green; `pnpm dev` smoke-tested. |