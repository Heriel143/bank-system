-- The rails database, for a Postgres volume made before it existed: what
-- deploy/postgres's init scripts do for a new volume. Safe to run again.
-- make rails-db
DO $$ BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'rails_owner') THEN
    CREATE ROLE rails_owner LOGIN PASSWORD 'rails_owner';
  END IF;
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'rails_app') THEN
    CREATE ROLE rails_app LOGIN PASSWORD 'rails_app';
  END IF;
END $$;
SELECT 'CREATE DATABASE rails OWNER rails_owner'
WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'rails')\gexec
REVOKE CONNECT ON DATABASE rails FROM PUBLIC;
GRANT CONNECT ON DATABASE rails TO rails_app;
\connect rails
ALTER DEFAULT PRIVILEGES FOR ROLE rails_owner IN SCHEMA public
    GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO rails_app;
