BEGIN;

-- Events about a customer's security: a phone trusted, a PIN reset, a phone
-- no longer trusted, fingerprint sign-in turned on. Written in the same
-- transaction as the change, and published by the relay, like core's.
CREATE TABLE outbox (
    seq           bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    event_id      uuid        NOT NULL UNIQUE,
    subject       text        NOT NULL,
    payload       json        NOT NULL,
    trace_context jsonb       NOT NULL DEFAULT '{}',
    created_at    timestamptz NOT NULL DEFAULT now(),
    published_at  timestamptz
);

CREATE INDEX outbox_unpublished_idx ON outbox (seq) WHERE published_at IS NULL;

CREATE FUNCTION outbox_notify() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_notify('outbox', '');
    RETURN NULL;
END;
$$;

CREATE TRIGGER outbox_notify
    AFTER INSERT ON outbox
    FOR EACH STATEMENT EXECUTE FUNCTION outbox_notify();

-- Fingerprint sign-in, per phone: the SHA-256 of a second secret, which the
-- app reads from secure storage only after the phone checks the finger.
ALTER TABLE devices ADD COLUMN biometric_hash bytea UNIQUE;

COMMIT;
