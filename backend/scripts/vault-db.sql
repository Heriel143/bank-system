-- The vault database, for a Postgres volume made before it existed: what
-- deploy/postgres's init scripts do for a new volume. Safe to run again.
-- make vault-db
DO $$ BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'vault_owner') THEN
    CREATE ROLE vault_owner LOGIN PASSWORD 'vault_owner';
  END IF;
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'vault_app') THEN
    CREATE ROLE vault_app LOGIN PASSWORD 'vault_app';
  END IF;
END $$;
SELECT 'CREATE DATABASE vault OWNER vault_owner'
WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'vault')\gexec
REVOKE CONNECT ON DATABASE vault FROM PUBLIC;
GRANT CONNECT ON DATABASE vault TO vault_app;
\connect vault
ALTER DEFAULT PRIVILEGES FOR ROLE vault_owner IN SCHEMA public
    GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO vault_app;
