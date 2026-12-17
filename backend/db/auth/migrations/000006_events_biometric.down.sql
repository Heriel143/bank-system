BEGIN;
ALTER TABLE devices DROP COLUMN biometric_hash;
DROP TABLE outbox;
DROP FUNCTION outbox_notify();
COMMIT;
