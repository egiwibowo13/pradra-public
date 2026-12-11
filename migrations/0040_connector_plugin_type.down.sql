-- Revert to the pre-P-122 connector types. Any existing `plugin` connector rows
-- must be removed first (the tighter CHECK would otherwise refuse to apply).
BEGIN;

DELETE FROM connectors WHERE type = 'plugin';

ALTER TABLE connectors DROP CONSTRAINT connectors_type_check;
ALTER TABLE connectors ADD CONSTRAINT connectors_type_check
    CHECK (type IN ('postgres', 'mysql', 's3'));

COMMIT;
