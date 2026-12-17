BEGIN;

-- Asking someone at BOT for money. Asking moves nothing; the payer pays it
-- with an ordinary transfer that names the request. The transfer claims
-- the request in its own transaction (paying), so it is paid once; it
-- becomes paid when the transfer posts, and pending again if it fails.
CREATE TABLE money_requests (
    id                    uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    seq                   bigint      NOT NULL GENERATED ALWAYS AS IDENTITY UNIQUE,
    requester_customer_id uuid        NOT NULL REFERENCES customers (id),
    to_account_id         uuid        NOT NULL REFERENCES accounts (id), -- the requester's, to be paid into
    payer_customer_id     uuid        NOT NULL REFERENCES customers (id),
    amount                bigint      NOT NULL CHECK (amount > 0),
    currency              text        NOT NULL,
    note                  text        NOT NULL DEFAULT '' CHECK (length(note) <= 140),
    status                text        NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'paying', 'paid', 'declined', 'cancelled', 'expired')),
    transfer_id           uuid        REFERENCES transfers (id),
    expires_at            timestamptz NOT NULL,
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now(),
    CHECK (requester_customer_id <> payer_customer_id),
    CHECK ((status IN ('paying', 'paid')) = (transfer_id IS NOT NULL))
);

CREATE INDEX money_requests_requester ON money_requests (requester_customer_id, seq DESC);
CREATE INDEX money_requests_payer ON money_requests (payer_customer_id, seq DESC);
CREATE INDEX money_requests_pending ON money_requests (expires_at) WHERE status = 'pending';
CREATE UNIQUE INDEX money_requests_transfer ON money_requests (transfer_id) WHERE transfer_id IS NOT NULL;

COMMIT;
