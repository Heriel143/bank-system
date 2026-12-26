BEGIN;

-- One chat per customer at a time: with the BOT Assistant, or with a person
-- once the customer asks for one. A closed chat is kept 90 days.
CREATE TABLE conversations (
    id          uuid        PRIMARY KEY,
    customer_id uuid        NOT NULL,
    locale      text        NOT NULL DEFAULT 'en' CHECK (locale IN ('en', 'sw')),
    status      text        NOT NULL DEFAULT 'assistant' CHECK (status IN ('assistant', 'with_person', 'closed')),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    closed_at   timestamptz
);
CREATE UNIQUE INDEX conversations_open_idx ON conversations (customer_id) WHERE status <> 'closed';

-- What was said. text is stored after redaction: a PIN or card number typed
-- by mistake never reaches this table, or the model. cards and actions are
-- what the assistant showed; trace, the tools it called, kept 30 days.
CREATE TABLE messages (
    id              uuid        PRIMARY KEY,
    conversation_id uuid        NOT NULL REFERENCES conversations (id) ON DELETE CASCADE,
    role            text        NOT NULL CHECK (role IN ('customer', 'assistant', 'staff', 'system')),
    text            text        NOT NULL,
    cards           jsonb       NOT NULL DEFAULT '[]',
    actions         jsonb       NOT NULL DEFAULT '[]',
    staff_id        uuid,
    staff_name      text        NOT NULL DEFAULT '',
    trace           jsonb,
    client_key      text,
    created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX messages_conversation_idx ON messages (conversation_id, created_at);
-- A message sent twice with the same Idempotency-Key is kept once.
CREATE UNIQUE INDEX messages_client_key_idx ON messages (conversation_id, client_key) WHERE client_key IS NOT NULL;

-- A customer asked for a person. Staff read and answer it through the staff
-- API; the replies land in the same chat.
CREATE TABLE support_cases (
    id              uuid        PRIMARY KEY,
    conversation_id uuid        NOT NULL REFERENCES conversations (id) ON DELETE CASCADE,
    customer_id     uuid        NOT NULL,
    status          text        NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'answered', 'closed')),
    subject         text        NOT NULL,
    opened_at       timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    closed_at       timestamptz,
    closed_by       text
);
CREATE UNIQUE INDEX support_cases_open_idx ON support_cases (conversation_id) WHERE status <> 'closed';
CREATE INDEX support_cases_status_idx ON support_cases (status, updated_at);

-- Sensitive actions: staff reading a customer's chat, and replying.
CREATE TABLE audit_log (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    at         timestamptz NOT NULL DEFAULT now(),
    actor      text        NOT NULL,
    action     text        NOT NULL,
    target     text        NOT NULL,
    details    jsonb       NOT NULL DEFAULT '{}',
    client     text        NOT NULL DEFAULT '',
    request_id text        NOT NULL DEFAULT '',
    trace_id   text        NOT NULL DEFAULT ''
);
REVOKE ALL ON audit_log FROM assistant_app;
GRANT INSERT ON audit_log TO assistant_app;

-- Events waiting to be published, written in the transaction that made them
-- happen, as in the other services.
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
