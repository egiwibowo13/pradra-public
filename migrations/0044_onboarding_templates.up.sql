-- Onboarding Templates & Guided First-Run (P-018). A new user lands on a
-- populated workspace: 3 sample AI Solutions + 3 sample Datasets are seeded
-- after registration, plus a server-side onboarding state that drives the
-- WelcomeDialog and the Getting Started checklist.
--
-- is_sample marks seeded resources so the FE can badge them and (critically)
-- so they do not consume the org's subscription plan quota (P-190): a `regular`
-- plan caps max_solutions:1, and 3 sample solutions would otherwise lock the
-- user out of creating their own. The ai_solution quota count excludes samples.
BEGIN;

ALTER TABLE ai_solutions ADD COLUMN is_sample boolean NOT NULL DEFAULT false;
ALTER TABLE datasets     ADD COLUMN is_sample boolean NOT NULL DEFAULT false;

-- Server-side onboarding state (per user), shape:
--   {"welcome_dismissed":bool,"tour_dismissed":bool,"steps":{"1":true,...}}
-- Kept on the user row rather than a new table: it is small, single-row, and
-- always read alongside the profile.
ALTER TABLE users ADD COLUMN onboarding_state jsonb NOT NULL DEFAULT '{}';

COMMIT;
