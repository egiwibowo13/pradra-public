# Future Enhancement — AI Marketplace

**Stage:** 5 (v5.0) · **Summary:** `docs/30-future-enhancement.md` · **Status:** Direction only, not committed

## Purpose

Let organizations share and consume reusable AI assets — solution templates, capability templates, and trained models — so a consumer organization can start from a proven pattern instead of a blank workspace.

Stage 5 pairs the marketplace with **federated learning**; that half is sketched at the end because it shares the marketplace's trust and isolation machinery.

---

# Asset Types

| Asset | What is shared | What is explicitly NOT shared |
| --- | --- | --- |
| Solution template | Solution structure: capabilities, contracts, acceptance criteria defaults, feature set definitions, recommended algorithms | Any dataset, any trained artifact |
| Capability template | One capability: type, input/output contract, feature definitions, training defaults | Datasets, artifacts |
| Shared model | Trained artifact + its contract + evaluation report + lineage metadata | **Training data, always.** Data never crosses tenants |

The hard tenancy line: **templates share structure, shared models share artifacts — nobody ever shares data.** A shared model's lineage shows *that* it was trained on N rows with these statistics, never the rows.

---

# Marketplace Flow

```text
Producer Organization
    │ publish (explicit, reviewed)
    ▼
Marketplace Listing (versioned)
    ├── Asset snapshot (immutable copy — later edits by producer don't mutate the listing)
    ├── License terms
    ├── Certification status
    └── Ratings / reviews
    │ instantiate
    ▼
Consumer Workspace
    └── Normal platform objects (solution/capability/model) with `source_listing_id` lineage
```

## Publish

* Publishing is a deliberate, permissioned act by an org admin — never implicit.
* The listing is an **immutable snapshot**; publishing a new version is a new listing version.
* Before a listing is visible beyond the producer org, it passes review: contract completeness, no embedded secrets/credentials, no PII in metadata or evaluation examples, license attached. Shared models additionally require their evaluation report so consumers see quality claims with evidence.

## Instantiate

Instantiation **copies** the asset into the consumer workspace as normal platform objects. From that moment it follows the standard lifecycle — the consumer trains templates on their own data, and shared models still cannot be deployed until they pass the *consumer's* acceptance criteria (the P-051 gate runs in the consumer workspace against the consumer's rules). Marketplace assets are starting points, not pre-approved deployments.

Updates are opt-in: a new listing version notifies consumers, who choose to re-instantiate. No producer can push code or models into a consumer workspace.

## Licensing, Ratings

* Each listing carries license terms; instantiation records acceptance (`accepted_by`, listing version, terms hash) for governance.
* Ratings/reviews are per listing version, from consumer orgs that actually instantiated it.

---

# Architecture Fit

The marketplace is the first **deliberately cross-tenant** surface, so it gets its own module (`marketplace`) with its own tables rather than loosening any existing tenant scoping:

```text
marketplace_listings:         id, producer_org_id, asset_type, name, status,
                              certified, license (jsonb), created_at/…/deleted_at
marketplace_listing_versions: id, listing_id, version, snapshot (jsonb or object-storage ref),
                              evaluation_report_ref, published_at
marketplace_installs:         id, listing_version_id, consumer_org_id, workspace_id,
                              accepted_license_hash, accepted_by, created_at
marketplace_reviews:          id, listing_version_id, consumer_org_id, rating, body
```

* Model artifacts for shared listings are **copied** to a marketplace-owned storage prefix at publish time — a consumer never reads from a producer's bucket prefix, and the producer deleting their model doesn't break consumers.
* API follows house conventions: `/api/v1/marketplace/listings`, instantiate via `POST /api/v1/marketplace/listings/{id}/install` returning `202` (copying artifacts is long-running).
* Discovery search can lean on the `pg_trgm` extension already enabled.

---

# Federated Learning (Stage 5 companion, sketch only)

Where the marketplace moves **models** between orgs, federated learning moves **training** to the data:

* A producer publishes a *federated training task* instead of a model; participating orgs run the training round locally against their own data and return only model updates (gradients/weights), never rows.
* Reuses: training runtime (executes local rounds), marketplace trust machinery (participation is opt-in, reviewed, licensed), acceptance gate (the aggregated model is still just a candidate).
* New and genuinely hard: secure aggregation, update validation (a malicious participant can poison the aggregate), and privacy accounting (updates can leak data). These need dedicated design before any commitment — this sketch only fixes where it would sit.

---

# Risks

| Risk | Mitigation |
| --- | --- |
| Data leakage across tenants | Structure/artifact-only sharing; publish review; artifacts copied to marketplace-owned storage; lineage carries statistics, never rows |
| Low-quality or misrepresented assets | Mandatory evaluation report on shared models; certification tier; ratings; consumer-side acceptance gate before any deployment |
| License disputes | Recorded acceptance (who, when, which terms) per install |
| Producer deletes/breaks consumers | Immutable listing snapshots; artifact copies; updates strictly opt-in |
| Marketplace becomes malware channel | Same review + isolation posture as certified plugins (`03-plugin-system.md`); templates are declarative data, not code |

---

# Related Documents

| Topic | Document |
| --- | --- |
| AI Solution / Capability | `docs/05-ai-solution.md`, `docs/06-ai-capability.md` |
| Model Registry (promotion gate) | `docs/13-model-registry.md` |
| Security | `docs/25-security.md` |
| Plugin certification | `docs/future/03-plugin-system.md` |
| Summary | `docs/30-future-enhancement.md` |
