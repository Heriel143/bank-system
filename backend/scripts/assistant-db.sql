-- The assistant database, for a Postgres volume made before it existed: what
-- deploy/postgres's init scripts do for a new volume. Safe to run again.
-- make assistant-db
DO $$ BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'assistant_owner') THEN
    CREATE ROLE assistant_owner LOGIN PASSWORD 'assistant_owner';
  END IF;
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'assistant_app') THEN
    CREATE ROLE assistant_app LOGIN PASSWORD 'assistant_app';
  END IF;
END $$;
SELECT 'CREATE DATABASE assistant OWNER assistant_owner'
WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'assistant')\gexec
REVOKE CONNECT ON DATABASE assistant FROM PUBLIC;
GRANT CONNECT ON DATABASE assistant TO assistant_app;
\connect assistant
ALTER DEFAULT PRIVILEGES FOR ROLE assistant_owner IN SCHEMA public
    GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO assistant_app;
