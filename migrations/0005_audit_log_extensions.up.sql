-- 0005_audit_log_extensions.up.sql
-- Extend audit_logs for P-015: add actor_type, ip, request_id and enforce
-- append-only immutability via a trigger that rejects UPDATE/DELETE.
BEGIN;

ALTER TABLE audit_logs
    ADD COLUMN IF NOT EXISTS actor_type text NOT NULL DEFAULT 'user'
        CHECK (actor_type IN ('user', 'service', 'system', 'anonymous')),
    ADD COLUMN IF NOT EXISTS ip text,
    ADD COLUMN IF NOT EXISTS request_id text;

CREATE INDEX IF NOT EXISTS idx_audit_logs_actor_time ON audit_logs (actor_id, created_at);
CREATE INDEX IF NOT EXISTS idx_audit_logs_action_time ON audit_logs (action, created_at);
CREATE INDEX IF NOT EXISTS idx_audit_logs_resource ON audit_logs (resource_type, resource_id, created_at);

-- audit_logs is append-only: any UPDATE or DELETE is rejected.
CREATE OR REPLACE FUNCTION aiforge_audit_immutable()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
    RAISE EXCEPTION 'audit_logs is append-only: % not allowed on row %',
        TG_OP, OLD.id;
END;
$$;

DROP TRIGGER IF EXISTS trg_audit_logs_no_update ON audit_logs;
DROP TRIGGER IF EXISTS trg_audit_logs_no_delete ON audit_logs;
CREATE TRIGGER trg_audit_logs_no_update
    BEFORE UPDATE ON audit_logs
    FOR EACH ROW EXECUTE FUNCTION aiforge_audit_immutable();
CREATE TRIGGER trg_audit_logs_no_delete
    BEFORE DELETE ON audit_logs
    FOR EACH ROW EXECUTE FUNCTION aiforge_audit_immutable();

COMMIT;
