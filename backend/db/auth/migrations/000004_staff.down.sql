BEGIN;

ALTER TABLE users ADD COLUMN roles text[] NOT NULL DEFAULT '{}'
    CHECK (roles <@ ARRAY['reviewer']);

DROP TABLE audit_log;
DROP TABLE staff_refresh_tokens;
DROP TABLE staff;

COMMIT;
