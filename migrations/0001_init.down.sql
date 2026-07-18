-- RESTRICT (the default) refuses to drop a non-empty schema; future migrations
-- own dropping their objects in their own down files before this one runs.
DROP SCHEMA IF EXISTS evm_client RESTRICT;
