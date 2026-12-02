BEGIN;
DROP TABLE outbox;
DROP FUNCTION outbox_notify();
DROP TABLE audit_log;
COMMIT;
