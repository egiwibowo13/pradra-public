# P-198 — UI Redesign: Timeline / Flow layout for the ML lifecycle pages

| Field | Value |
|---|---|
| Milestone | FE (design refresh) |
| Status | Planned |
| Dependencies | P-100–115 (existing FE), DESIGN.md v1.0 |
| Doc Ref | docs/27 (UI/UX), web/DESIGN.md, CLAUDE.md §3 (lifecycles) |
| Started | — |
| Finished | — |

## 1. Goal & non-goals

Redesign the **layout** of six lifecycle surfaces — Solutions, Capabilities,
Datasets, Connectors, Training, Models — list page **and** detail page each, so
they read as a professional, opinionated product rather than a CRUD template.

The organizing metaphor (chosen by the product owner): **timeline / flow —
lifecycle-as-spine**, applied at **two levels**:

- **Global (the sidebar).** The existing left nav stays exactly as-is —
  same items, same order, same grouping (locked decision). But the five
  Machine-Learning items (Solutions → Datasets → Connectors → Training →
  Models) are visually joined into a **vertical lifecycle spine**: a hairline
  connector line down the group with a node marker per item, so the nav itself
  reads as the platform data-flow and shows "where am I" on that flow. No item
  is added, removed, renamed or reordered.
- **Per page (rail + spine + flow).** Inside each area, the entity's own
  lifecycle becomes the layout axis — a horizontal **stage rail** across the
  top of each detail page, with the stage-relevant content hanging off the
  current stage, and vertical **timeline spines** for the version / run /
  promotion histories that this domain is full of.

Today those lifecycles are invisible: a detail page is a stack of
`SectionCard`s with a status badge in the corner and the nav is a flat list.

**In scope**
- Page composition / layout / information architecture of the 6 areas (list +
  detail), and the intermediate detail pages they own (Capability, Feature Set,
  Experiment, Model, Sync history).
- New shared layout primitives (§4) — we are free to replace `DataTable` /
  `SectionCard` composition on these pages where it blocks the vision.
- Static HTML mockups of the flagship screens for sign-off before coding.

**Out of scope / do NOT change**
- **Coloring & typography.** Monochrome zinc, single blue accent for
  focus/links, Inter, the 13px dense scale — all unchanged. DESIGN.md hard
  rules stay in force: semantic tokens only (the `grep -rE '(bg|text|border)-(green|amber|red|slate|gray|blue)-[0-9]'` guard must still return nothing), hairline borders not shadows, both themes.
- API surface, data model, business logic. This is `web/` composition only —
  no new endpoints, no OpenAPI change, no `pnpm api:gen`.
- The list-table *data* (columns/filters keep their meaning); we change how
  they are laid out and framed, not what they query.

## 2. Design language for the refresh

Four ideas, applied consistently so all six areas read as one system. The
**sidebar spine** (idea 0) is the global timeline; the **rail / spine / flow**
(ideas 1–3) are the per-page timeline.

0. **The sidebar spine (global timeline).** The `Machine Learning` nav group —
   Solutions, Datasets, Connectors, Training, Models — gets a hairline vertical
   connector line and a small node marker on each item, so the group reads as
   the platform lifecycle, not a flat list. The **active** area is the current
   node (ring + emphasis, `aria-current="page"` already present via NavLink);
   the others sit as quiet nodes on the line. Sidebar items, order, icons,
   labels and the other groups are **untouched** — this is a decorative spine
   behind the existing `NavLink`s, nothing more. *Optional, phase-later:* a node
   renders "filled" when the current workspace has ≥1 of that resource and
   "hollow" when empty (cheap count query), turning the spine into a real
   progress indicator; specced as an enhancement so the base spine ships
   without new data dependencies. Note Connectors is a *source that feeds*
   Datasets rather than a strictly later stage — we keep the existing order and
   let the per-page connector flow (§3.4) carry that nuance, rather than
   reordering the nav.

1. **The rail.** A horizontal lifecycle strip is the top of every detail page.
   Segments = the entity's canonical stages (CLAUDE.md §3). Each segment is in
   one of three states — `done` (past), `current` (highlighted), `pending`
   (muted, not yet reached) — plus a `blocked`/`failed` state where the domain
   allows it. **Monochrome-safe:** done = filled `bg-foreground` node + check
   glyph, current = ring + label emphasis, pending = `bg-muted` hollow node.
   Color is never the sole signal — every node carries a label and a glyph, so
   the rail passes WCAG 2.1 AA and the status-color rule (docs/27) unchanged.
   Clicking a stage scrolls/reveals that stage's panel (rail *is* the tab bar).

2. **The spine.** A vertical timeline for anything that is a history of
   discrete events: dataset **versions**, connector **sync runs**, model
   **promotions**, training **experiment runs**, feature-set versions. Newest
   at top, hairline connector line down the left, each node expandable to its
   detail. This replaces five bespoke history tables with one grammar.

3. **The flow.** A left-to-right node graph for the *lineage* relationships the
   platform is built on: `Dataset → Feature Set → Experiment → Model →
   Deployment`, and `Solution → Capabilities`. Nodes are hairline cards joined
   by thin connector lines (CSS/SVG, monochrome, re-resolving on theme switch
   via `var(--border)`). Not a heavy graph lib — a deliberate, hand-laid flow
   of ≤6 nodes. Each node deep-links to that entity's own detail page.

None of these introduce a new color. They introduce **structure**.

## 3. Per-surface layout spec

Notation: **List** = the index route; **Detail** = the `:id` route.

### 3.1 Solutions  (`/solutions`, `/solutions/:id`)
- **List** — Replace the flat table with a **card grid** where each solution
  card carries a compact *capability distribution bar*: a one-line segmented
  meter showing how many of its capabilities sit in each lifecycle stage
  (Draft/Configured/Trained/Deployed/Monitored). Card also shows domain,
  status, version, updated. The grid answers "which solutions are actually
  shipping" at a glance, which the table never did. Keep create-dialog as-is.
- **Detail** — Header with the **Solution rail** (Draft → Active → Deprecated →
  Archived). Body = the **capability flow**: capabilities laid out as flow
  nodes, each node a mini-card showing that capability's *own* stage on a tiny
  inline rail + its type. This turns "a solution is a bag of capabilities" into
  "a solution is an orchestrated set of capabilities, here's where each one
  is." Add-capability is an inline node at the end of the flow.

### 3.2 Capabilities  (`/solutions/:id/capabilities/:capId`) — **flagship**
- The single most important redesign. Header (breadcrumb + name + type +
  version) then the full **Capability lifecycle rail**:
  `Draft → Configured → Trained → Deployed → Monitored → Retired`.
- The rail **replaces the current stacked-section layout as the navigation**.
  Selecting a stage swaps the panel below:
  - **Draft/Configured** → Details + Input/Output Contracts + Acceptance
    Criteria (today's three sections), now framed as "what must be true to
    leave Configured."
  - **Trained** → binding to the active model + a jump into Training/Models.
  - **Deployed** → deployment status + endpoint.
  - **Monitored** → the type-specific section that already exists
    (`RetrainingSection` / `GenerativeSection` / `AgentSection`) — unchanged
    internally, re-hosted under the Monitored stage.
- Edit dialogs (Details/Contracts/Acceptance) are unchanged; only their host
  layout moves. Type-branching (agent / generative / classic) is preserved —
  the rail's later stages differ per type, but the rail component is shared.

### 3.3 Datasets  (`/datasets`, `/datasets/:id`, `/datasets/:id/feature-sets/:fsId`)
- **List** — Card/row hybrid; each dataset shows its lifecycle chip (Uploaded →
  Validated → Versioned → Deprecated) and a *version count* badge. Keep the
  workspace scope + create/upload flow.
- **Detail** — Header with the Dataset rail. Body dominated by the **version
  spine**: each dataset version a timeline node (newest top), expandable to its
  validation summary + stats (`DatasetStatsSection` re-hosted) and the feature
  sets derived from it (flow links to Feature Set detail). Emphasizes
  immutability-as-history, which is the dataset module's whole model.
- **Feature Set detail** — same spine grammar for feature-set versions; the
  `transform_program` / definition panel hangs off the selected version.

### 3.4 Connectors  (`/connectors`, `/connectors/:id`)
- **List** — Cards per connector showing type icon, enabled/disabled,
  last-sync outcome, and the linked dataset (if any). Neutral for `disabled`,
  danger tint only for a failed last sync (unchanged semantics).
- **Detail** — Top = the **connector flow**: `Configure → Sync → Dataset`
  (three flow nodes; the Dataset node deep-links once the first sync lands).
  Below = the **sync-run spine**: every sync a timeline node with its outcome,
  row counts, timestamps; "Sync now" (202 → poll to terminal) sits at the head
  of the spine. Configure/edit form dialog unchanged (write-only secret rule
  preserved).

### 3.5 Training  (`/training`, `/training/experiments/:id`, `/training/compare`)
- **List** — The training-jobs table becomes a **run feed**: each job a row on
  a spine with its status (Queued → Running → Succeeded/Failed/Cancelled),
  duration, algorithm, and a link to the candidate model it produced. The
  submit dialog (cascading dataset → feature set → version → algorithm) is
  unchanged. Keep the compare-selection affordance.
- **Experiment detail** — Header with the run rail (Queued → Running →
  terminal). Body = the **training-lineage flow**
  (`Dataset ver → Feature Set ver → Experiment → Candidate Model`) so the
  provenance is legible, then params / metrics / logs / artifacts panels.

### 3.6 Models  (`/models`, `/models/:id`)
- **List** — Rows/cards grouped or badged by **registry stage**
  (Candidate/Registered → Staging → Production → Archived); the production
  model per capability is visually distinguished. Keep filters.
- **Detail** — Header with the **promotion rail**
  (`Registered → Staging → Production → Archived`) as the hero; the
  publish/activate/rollback actions attach to the rail (promote = advance one
  segment, with the acceptance-gate check surfaced *on the rail* before it
  moves — reinforces §6.7). Below: the **promotion-history spine** and the
  `EvaluationReport` panel hanging off the evaluated stage. Rollback is shown
  as a pointer-switch on the rail, never a retrain (matches the domain model).

## 4. New shared components (`web/src/components/lifecycle/`)

Built once, used across all six areas. Monochrome, token-only, theme-aware.

- `SidebarSpine` — the global timeline. Wraps the `Machine Learning` group's
  `NavLink`s in a hairline connector line + per-item node markers; the active
  route is the current node. Pure decoration over the existing `Sidebar.tsx`
  markup — no routing/label/order change. Optional `filled` prop per item for
  the phase-later workspace-count enhancement.
- `LifecycleRail` — props: `stages: {key,label}[]`, `current`, `reached`
  (set of done keys), optional `blocked`/`failed` per stage, `onSelect`.
  Renders the horizontal rail; keyboard-navigable (roving tabindex), each
  segment a real button with `aria-current`. Doubles as the tab bar.
- `TimelineSpine` + `SpineNode` — vertical event history; `SpineNode` takes a
  title, timestamp, status chip, and expandable children.
- `LineageFlow` + `FlowNode` — horizontal ≤6-node lineage graph with SVG
  hairline connectors resolving through `var(--border)`; each node a link.
- `StageDistributionBar` — the segmented meter for the Solutions list card.
- Reuse existing `StatusBadge`, `ConfirmDialog`, dialogs, `Button` verbatim.

`SectionCard` stays for the panels that hang off a rail stage — the rail
changes *navigation*, the panel interior keeps the established section grammar
so we don't rebuild every form. `DataTable` is retired only on the list pages
that move to cards/feeds; it stays available for other areas of the app.

## 5. Phasing

1. **P-198.0 Sidebar spine** — overlay the vertical spine on the existing
   `Machine Learning` nav group. Small, self-contained, high visibility, zero
   data dependency; ships the "global timeline" first so the flow reads even
   before the detail pages change. No item/order/label change.
2. **P-198.1 Primitives** — build & unit-test the `lifecycle/` components
   (`LifecycleRail`, `TimelineSpine`, `LineageFlow`, `StageDistributionBar`) in
   isolation (Storybook-less: vitest + a tiny demo route), verify light/dark +
   keyboard + the token guard.
3. **P-198.2 Capability detail (flagship)** — highest value, exercises the rail
   hardest (6 stages, 3 type branches). Ship, review in a browser.
4. **P-198.3 Models + Training** — promotion rail + run spine + lineage flow.
5. **P-198.4 Datasets + Connectors** — version spine + sync spine + flow.
6. **P-198.5 Solutions** — distribution-bar list + capability flow detail.
7. **P-198.6 Polish** — responsive pass (≥1280 full, 768–1279 rail wraps to a
   vertical stepper, admin/dense bits hidden per docs/27), a11y sweep, remove
   dead layout code, update any page tests that assert on old DOM.

Each phase: `tsc -b` + `vite build` + `eslint` + `vitest` green, the monochrome
grep guard clean, and a browser check in both themes before moving on.

## 6. Acceptance criteria

- The sidebar keeps every item, order, label and group unchanged, but the
  `Machine Learning` group renders as a connected lifecycle spine with the
  active area as the current node.
- All six list pages and all six+ detail pages use the rail / spine / flow
  grammar; no page still opens as an undifferentiated stack of `SectionCard`s.
- Zero new chromatic classes (grep guard passes); Inter + 13px scale untouched;
  every rail/spine state carries a non-color signal (label/glyph).
- Existing behavior preserved: every edit dialog, create flow, poll-to-terminal
  action, acceptance-gate surface, and deep-link route still works.
- Responsive down to 768px (rail → vertical stepper); WCAG 2.1 AA keyboard +
  focus on the new interactive rail/spine.
- Web test suite green; new primitives have their own unit tests.

## 7. Open questions (resolved before build)

- Rail-as-tabs vs rail-plus-scroll: default is rail selects a panel (tab-like);
  confirm during 198.2 mockup review whether long panels should instead scroll
  with the rail sticky.
- Solutions list: card grid vs the distribution feed — mockup shows the grid;
  revisit if a workspace routinely has >50 solutions (then paginate the grid).

## Status Log

- (planned) Layout metaphor chosen by product owner: timeline/flow. Free to
  replace shared list components; coloring/type frozen. Mockups first.
- (planned) Product owner: keep the sidebar exactly as-is (Solutions, Datasets,
  Connectors, Training, Models — same order/group), and make the timeline show
  at **two levels** — a global lifecycle spine *in the sidebar* over those five
  items, plus the per-page rail/spine inside each area. Sidebar spine is
  build-phase 0 (cheap, high visibility, no data dependency).
- **REVERTED — sidebar spine dropped.** Product owner reviewed the shipped
  sidebar lifecycle spine and judged it didn't fit ("tidak pas"). `Sidebar.tsx`
  restored to the original flat nav (no spine, no node markers, items/order/
  labels unchanged). The global-timeline idea (idea 0 / phase P-198.0) is
  **abandoned**; the timeline now lives only at the per-page level (rail /
  spine / flow). `SidebarSpine` was never extracted as a component, so nothing
  lingers in `components/lifecycle/`.
- **DONE (P-198.1–.5, detail pages):** Shipped the
  `web/src/components/lifecycle/` primitives (`LifecycleRail`, `TimelineSpine`
  /`SpineNode`, `LineageFlow`/`FlowNode`, `StageDistributionBar`; +5 unit tests)
  + redesigned all six **detail** pages: Capability (6-stage rail, tab-switched
  panels; type section re-hosted under Monitored; honest nav panels for
  Trained/Deployed, no fabricated metrics), Model (promotion rail + promotion
  spine), Experiment (run rail + lineage flow), Dataset (lifecycle rail +
  version spine), Connector (Configure→Sync→Dataset flow + sync-run spine, no
  rail — connectors have no publish lifecycle), Solution (lifecycle rail +
  capability cards). Rail decision: **tab-switch** (Capability); Model/Dataset/
  Solution rails are status steppers. Sidebar `filled` node = base spine ships
  hollow (no workspace-count query yet — the phase-later enhancement stands).
  Test churn kept minimal + intent-preserving: Connector sync-history assert
  moved from `table` role to the "Sync history" region; two Connector +
  Experiment `findByText` singletons relaxed to `findAllByText` where the flow
  legitimately repeats a name. Verified: `tsc -b` + `vite build` green,
  `vitest` 351/351 (71 files), monochrome grep guard clean across touched files
  (one pre-existing `amber-500` in `auth/LoginPage.tsx` untouched, out of
  scope). Not driven in a browser.
- **DONE — Capability = stepper + tabs + real lifecycle transitions (owner
  feedback).** Owner clarified the capability rail conflated two things and
  Retired shouldn't be a progress target. Split into two axes: (1) a **read-only
  progress stepper** — 5 steps `Draft→Configured→Trained→Deployed→Monitored`
  (Retired dropped from the stepper; surfaces only as a banner when
  `status==retired`), and (2) a **content tab bar** (Details / Contract /
  Acceptance / Operations). `LifecycleRail` gained an `interactive` prop:
  `false` renders a semantic `<ol role=list>` stepper (no fake tabs); the
  Model/Dataset/Solution/Experiment rails now use that read-only mode too
  (better a11y — they were never meant to be clickable). **New BE:** capability
  lifecycle transitions were never implemented (status was dead since P-021).
  Added `ai_capability.Service.Transition` (forward one step, or retire from any
  live state; illegal jumps 422; `draft→configured` requires a defined input
  contract — the one guard the module can own), `Repository.UpdateStatus`, and
  `POST /api/v1/capabilities/{id}/transition` (OpenAPI `CapabilityTransition`
  schema + path, `pnpm api:gen` regenerated; `make openapi-lint` unavailable in
  this WSL — docker missing, same as prior plans — validated via clean
  `openapi-typescript`). FE wires an **Advance to {next}** button + a **Retire**
  confirm on the capability page; cross-stage work (train/deploy/monitor) still
  happens in those modules, the transition records the milestone. Verified: Go
  build/vet/gofmt/test green (+`TestTransition`, `TestTransitionConfiguredRequiresContract`);
  web `tsc`/`vite build` green, `vitest` 353/353 (71 files), guard clean.
- **CORRECTED — stage is DERIVED from real work, not a manual button (owner
  feedback).** Owner rejected the manual "Advance to X" button as fake: the
  status should reflect actual work — you train a model and it *becomes*
  Trained, you don't click Trained. Reworked: `ai_capability.Service` gained
  three optional, structurally-typed stage lookups (`ModelBindingLookup`,
  `DeploymentLookup`, `MonitoringLookup`) and `EffectiveStatus` derives the
  stage — contract defined → Configured, a bound model → Trained, a running
  deployment → Deployed, monitoring activity → Monitored; a stored `retired`
  overrides; a lookup error degrades to "not observed" (never crashes). The GET
  detail endpoint returns the derived stage (`GetWithStage`); `Get` stays pure.
  `main.go` wires `capBindingLookup` (→ `capability_binding.ListHistory`) and
  `capDeploymentLookup` (→ `deployment.List` filtered capability+running); the
  monitoring signal is left nil for now (continuous, no cheap per-capability
  query yet — the seam exists). `Transition` was narrowed to the only two
  *deliberate* decisions — **retire** (any live → retired) and **reinstate**
  (retired → draft, then the stage re-derives); manually setting a forward stage
  is refused 422 with a message pointing at the real work. FE dropped the
  Advance button; the stepper reflects the derived stage and a **Next:** panel
  links to where the work happens (Contract tab / Training / Deployments /
  Monitoring), with Retire/Reinstate the only actions. OpenAPI transition
  path/description updated; `pnpm api:gen` regenerated. Verified: Go
  build/vet/gofmt/test green (`TestEffectiveStatus`,
  `TestTransitionRetireReinstate`); web `tsc`/`vite build` green, `vitest`
  353/353, guard clean. Deferred: the monitoring stage signal (needs a per-
  capability drift-run query); deriving stage in list views (detail-only for
  now — lists still show the stored field).
- **Configured gate = input + output contract (owner decision).** `Configured`
  now requires BOTH `InputFields` and `OutputFields` non-empty (contract
  complete), not input alone. Acceptance criteria stay OUT of it — they are the
  publish gate (P-051), optional by design; coupling them to "configured" would
  block a capability that legitimately needs no gate. FE draft guidance updated
  to name both contracts. Go test covers input-only → still draft.
- **Deferred (P-198.6 + list pages):** the **list** pages (Solutions grid with
  `StageDistributionBar`, Training run-feed, Datasets/Connectors/Models cards)
  are NOT yet redesigned — they still use `DataTable`. `StageDistributionBar`
  is built + exported but unwired: it needs per-capability stage counts the
  solutions-list API doesn't return (N+1 or a new count field — decide before
  wiring). Responsive/a11y polish sweep and the Feature-Set-detail version
  spine also remain.
