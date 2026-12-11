-- 0005_audit_log_extensions.down.sql
BEGIN;
DROP TRIGGER IF EXISTS trg_audit_logs_no_update ON audit_logs;
DROP TRIGGER IF EXISTS trg_audit_logs_no_delete ON audit_logs;
DROP FUNCTION IF EXISTS aiforge_audit_immutable();
ALTER TABLE audit_logs
    DROP COLUMN IF EXISTS request_id,
    DROP COLUMN IF EXISTS ip,
    DROP COLUMN IF EXISTS actor_type;
COMMIT;
