BEGIN;

-- Cash without a card: the customer makes a one-time code in the app, the
-- money is held at once, and an agent or ATM pays it out against the code
-- and the customer's phone. Unused codes give everything back.
-- What it costs: NULL is not offered on this product (USD accounts).
ALTER TABLE account_products ADD COLUMN cash_fee bigint CHECK (cash_fee >= 0);
UPDATE account_products SET cash_fee = 100000 WHERE code = 'SAV-TZS'; -- TSh 1,000
UPDATE account_products SET cash_fee = 70000 WHERE code = 'CUR-TZS';  -- TSh 700

ALTER TABLE customer_limits DROP CONSTRAINT customer_limits_channel_check;
ALTER TABLE customer_limits ADD CONSTRAINT customer_limits_channel_check
    CHECK (channel IN ('transfer', 'tips', 'bill', 'cash'));

CREATE TABLE withdrawals (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    seq           bigint      NOT NULL GENERATED ALWAYS AS IDENTITY UNIQUE,
    customer_id   uuid        NOT NULL REFERENCES customers (id),
    client_key    text        NOT NULL CHECK (length(client_key) BETWEEN 1 AND 100),
    account_id    uuid        NOT NULL REFERENCES accounts (id),
    place         text        NOT NULL CHECK (place IN ('agent', 'atm')),
    amount        bigint      NOT NULL CHECK (amount > 0),
    fee           bigint      NOT NULL DEFAULT 0 CHECK (fee >= 0),
    currency      text        NOT NULL REFERENCES currencies (code),
    -- an HMAC of the code, with a server secret, salted by the id: the code
    -- itself is shown to the customer once and kept nowhere
    code_hash     bytea       NOT NULL,
    expires_at    timestamptz NOT NULL,
    status        text        NOT NULL CHECK (status IN (
        'holding',    -- on its way to the ledger: retried until it lands
        'open',       -- held, waiting for an agent or ATM
        'paying',     -- an agent has it: the payout is posting
        'used',       -- paid out: done
        'cancelling', -- the customer cancelled it: the money is on its way back
        'cancelled',
        'expiring',   -- not used in time: the money is on its way back
        'expired',
        'failed'      -- the ledger wouldn't hold it: nothing moved
    )),
    used_by       text        NOT NULL DEFAULT '', -- the agent or ATM
    used_by_name  text        NOT NULL DEFAULT '',
    failure_reason text       NOT NULL DEFAULT '',
    ledger_tx_id  uuid,       -- the hold
    settle_tx_id  uuid,       -- the payout, or the money given back
    created_at    timestamptz NOT NULL DEFAULT now(),
    finished_at   timestamptz,
    UNIQUE (customer_id, client_key),
    CHECK ((status IN ('holding', 'failed')) = (ledger_tx_id IS NULL)),
    CHECK ((status IN ('used', 'cancelled', 'expired')) = (settle_tx_id IS NOT NULL))
);
CREATE INDEX withdrawals_customer_idx ON withdrawals (customer_id, seq);
CREATE INDEX withdrawals_account_idx ON withdrawals (account_id, created_at);
CREATE INDEX withdrawals_live_idx ON withdrawals (status, expires_at)
    WHERE status IN ('holding', 'open', 'paying', 'cancelling', 'expiring');

-- Wrong codes, by phone: five in half an hour, and the phone's codes are
-- cancelled. Kept a day.
CREATE TABLE withdrawal_misses (
    phone text        NOT NULL,
    at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX withdrawal_misses_idx ON withdrawal_misses (phone, at);

REVOKE DELETE ON withdrawals FROM core_app;

COMMIT;
