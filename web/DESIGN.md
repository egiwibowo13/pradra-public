---
version: 1.0
name: Pradra Studio Monochrome
description: The Pradra Studio design language — a Linear/Vercel-inspired monochrome system. Cool zinc neutrals, hairline borders, dense 13px UI type, near-black primary actions, and a single blue accent reserved exclusively for focus rings and links. Light and dark themes are first-class; every color in the app flows from the semantic tokens in src/index.css.

colors:
  # All values live in src/index.css as CSS custom properties (light / dark).
  background: "#ffffff / #0a0a0a"
  foreground: "#18181b / #ededed"
  card: "#ffffff / #111111"
  popover: "#ffffff / #171717"
  primary: "#18181b / #ededed"          # near-black button (near-white on dark)
  muted: "#f4f4f5 / #171717"
  muted-foreground: "#71717a / #a1a1aa"
  border: "#e4e4e7 / #27272a"           # hairline
  ring: "#0070f3 / #52a9ff"             # the ONLY chromatic accent (focus)
  link: "#0070f3 / #52a9ff"             # …and links
  destructive: "#dc2626 / #f87171"
  success: "#16a34a / #22c55e"          # + success-fg, success-bg tints
  warning: "#d97706 / #f59e0b"          # + warning-fg, warning-bg tints
  danger: "#dc2626 / #ef4444"           # + danger-fg, danger-bg tints
  chart-1: "#0070f3 / #52a9ff"
  chart-2: "#7c3aed / #a78bfa"
  chart-3: "#0d9488 / #2dd4bf"
  chart-4: "#d97706 / #f59e0b"
  chart-5: "#71717a / #a1a1aa"
  chart-grid: "var(--border)"

typography:
  family: Inter Variable (self-hosted, @fontsource-variable/inter)
  features: "cv11, ss01, lnum — the Geist-like cut of Inter"
  body-tracking: "-0.006em"
  text-sm: 13px / 1.5          # the app's working size — dense, technical
  text-title: 15px / 600       # section headers (h2 on detail pages)
  text-heading-3: 16px / 600
  text-heading-2: 20px / 600   # page titles (h1)
  text-heading-1: 28px / 600
  display: 44–56px / 650       # landing page only

radius: 6px base (--radius); sm 4 / md 6 / lg 8 / xl 12
---

# Pradra Studio design language

Monochrome, hairline, dense. The chrome disappears; the user's data is the
interface. If a surface draws attention to itself, it is wrong.

## Hard rules

1. **One chromatic accent.** Blue (`--ring`/`--link`) appears ONLY on focus
   rings and inline links. Primary buttons are near-black (light) /
   near-white (dark) via `bg-primary text-primary-foreground` — never blue,
   never `text-white` (which breaks in dark mode).
2. **Semantic tokens only.** Never write a raw Tailwind palette class
   (`green-100`, `amber-800`, `slate-600`…). Status semantics use the token
   triples: `bg-success-bg text-success-fg`, `text-warning-fg`, `bg-danger`,
   etc. Neutral leaks use `text-muted-foreground` / `bg-muted`. The Phase-12
   guard: `grep -rE '(bg|text|border)-(green|amber|red|slate|gray|blue)-[0-9]' src`
   must return nothing.
3. **Hairline borders, not shadows.** Cards, tables, inputs, buttons carry a
   `border-border` hairline and no shadow. `shadow-md/lg` is reserved for
   floating layers: popover, dropdown, dialog, toast.
4. **Both themes, always.** Every new surface must be checked in light and
   dark. Colors that reach SVG/charts go through CSS vars (`var(--chart-1)`)
   so they re-resolve on theme switch. Render-once embeds (RapiDoc, Mermaid)
   must key on `useResolvedTheme()` or they silently stay stale.
5. **Status colors per docs/27** — green=success, amber=warning, red=danger,
   gray=neutral — and color is never the sole signal: the label or icon
   always carries the meaning (WCAG 2.1 AA).

## Theme architecture

- Store: `src/stores/theme.ts` — Zustand persisted to **localStorage** under
  `aiforge.theme` (`light | dark | system`, default `system`). This is the
  one deliberate exception to the sessionStorage rule (a preference, not a
  credential).
- `index.html` carries an inline anti-FOUC script that reads the same
  persist envelope (`{state:{theme}}`) before first paint — keep key and
  shape in sync with the store.
- `initTheme()` (called in `main.tsx`) applies `.dark` on `<html>` and
  follows OS changes while in `system`.
- UI: Light/Dark/System items in the Topbar user menu;
  `components/ThemeToggle.tsx` for shells without a user menu (docs, auth,
  landing).

## Component grammar

- **StatusBadge** (`ui/StatusBadge.tsx`) — hairline pill + colored dot +
  neutral-text label, `data-kind` attr for tests. `statusKind(status)` is the
  single status→kind mapping; never re-invent a local color map. Its
  per-status comments encode domain decisions (rejected=warning not danger,
  skipped=neutral not success) — preserve them.
- **PageHeader** (`layout/PageHeader.tsx`) — `{title, description?, actions?}`.
  Every page opens with this (or the equivalent h1 `text-heading-2` block).
- **MissingWorkspaceNotice** (`components/MissingWorkspaceNotice.tsx`) — the
  one way a workspace-scoped page asks for context. No per-page amber divs.
- **SectionCard** (`layout/SectionCard.tsx`) — hairline card with a titled
  header row, for prose/meta/mixed section content.
  **Do not wrap a DataTable in it** — DataTable is already a card; the
  grammar for table sections is a flat `<h2 className="text-title">` heading
  above the table (all detail pages follow this).
- **DataTable / PaginationBar / ConfirmDialog / Toaster** — the shared four;
  reuse, never rebuild per page. DataTable owns loading/error/empty states
  and renders dense rows (`py-2.5`, 13px, `tabular-nums`, normal-case
  headers).
- Buttons are compact: default `h-8`, sm `h-7`, lg `h-9`. Inputs/selects
  `h-8`.
- Numbers in tables and stat tiles are `tabular-nums`.

## Shell

Topbar `h-12` on `bg-background` (logo lockup + quiet org `/` workspace ghost
switchers left; user menu with theme items right). Sidebar `w-56`, fixed,
non-collapsible, `bg-sidebar`, normal-case 11px group labels, active row =
`bg-sidebar-accent text-foreground font-medium` — no blue, no shadow. Main
content is centered in `max-w-[1400px] px-6 py-5`.

Breadcrumbs are deliberately deferred (IA work): detail pages use a back-link
plus `text-heading-2` title.

## Landing page

Theme-aware like the app. The single dark moment is the CTA band — fixed
near-black (`#0a0a0a`) in both themes with fixed white/black CTA colors.
Illustrations use `currentColor` ramps or `var(--chart-*)` tints, never baked
hexes. The `Logo` `horizontal`/`stacked` SVG variants have dark text baked in
— only use them on guaranteed-light surfaces; prefer the live-text `Wordmark`
lockup.
