-- AI Studio (P-147). Generative capabilities are surfaced at a top-level
-- "AI Studio" instead of buried under Solution → Capability. The DATA MODEL is
-- unchanged: a generative capability still lives inside a solution (FK
-- solution_id NOT NULL), so governance/RBAC/audit stay intact. What is new is a
-- per-workspace SYSTEM solution that AI Studio auto-attaches generative
-- capabilities to, so the user never has to pick a solution.
--
-- is_default_generative marks that system solution. The partial unique index
-- enforces AT MOST ONE per workspace in the DB (§6.1: "only one active X" via a
-- partial unique index, not an app-only check) — the lazy-provision path relies
-- on this to win a create race deterministically.
BEGIN;

ALTER TABLE ai_solutions
    ADD COLUMN is_default_generative boolean NOT NULL DEFAULT false;

CREATE UNIQUE INDEX idx_ai_solutions_default_generative
    ON ai_solutions (workspace_id)
    WHERE is_default_generative AND deleted_at IS NULL;

COMMENT ON COLUMN ai_solutions.is_default_generative IS
    'AI Studio system solution (P-147): the per-workspace container generative capabilities are auto-attached to. Locked from rename/archive/delete via the app.';

COMMIT;
