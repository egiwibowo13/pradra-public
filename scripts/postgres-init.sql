-- AIForge PostgreSQL init script.
-- Runs once on first container start (docker-entrypoint-initdb.d).
--
-- THIS IS THE LOCAL DEV STACK ONLY. Production Postgres is managed and
-- external; nothing here runs against it. So an extension created here is NOT
-- a guarantee for prod, and a migration that assumes one passes locally and
-- fails on deploy — that is precisely how 0033's uuid_generate_v4() default
-- shipped. Migrations must carry their own CREATE EXTENSION IF NOT EXISTS.

-- pg_trgm: trigram search across resources and audit logs (docs/28). Nothing
-- uses it yet; P-170/P-193 plan to, and those migrations must create it
-- themselves rather than rely on this file.
CREATE EXTENSION IF NOT EXISTS pg_trgm;

-- vector: pgvector for the RAG embeddings store (P-143). Migration 0033 also
-- creates it idempotently; this keeps a fresh dev DB ready before migrations run.
CREATE EXTENSION IF NOT EXISTS vector;
