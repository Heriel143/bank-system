BEGIN;

-- Sensitive actions by staff: who did what, to what, when, and from where.
-- Rows are only ever added: core_app may INSERT, and nothing else.
CREATE TABLE audit_log (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    at         timestamptz NOT NULL DEFAULT now(),
    actor      text        NOT NULL, -- who: a staff member's or a customer's ID
    action     text        NOT NULL, -- what, like customer.kyc_approve
    target     text        NOT NULL, -- to what: a customer's ID, say
    details    jsonb       NOT NULL DEFAULT '{}',
    client     text        NOT NULL DEFAULT '',
    request_id text        NOT NULL DEFAULT '',
    trace_id   text        NOT NULL DEFAULT ''
);
REVOKE ALL ON audit_log FROM core_app;
GRANT INSERT ON audit_log TO core_app;

-- Events waiting to be published, written in the transaction that made them
-- happen, exactly like the wallet's outbox.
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

COMMIT;
