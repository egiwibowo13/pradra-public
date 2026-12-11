-- Admit the `plugin` connector type (P-122). A connector of type `plugin` pulls
-- its rows via a connector plugin running in the isolated plugin runtime, rather
-- than a built-in postgres/mysql/s3 adapter. The inline CHECK from 0025 is
-- auto-named connectors_type_check.
BEGIN;

ALTER TABLE connectors DROP CONSTRAINT connectors_type_check;
ALTER TABLE connectors ADD CONSTRAINT connectors_type_check
    CHECK (type IN ('postgres', 'mysql', 's3', 'plugin'));

COMMIT;
