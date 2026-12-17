BEGIN;

-- Payments out of the bank: to other banks and phone wallets over TIPS, and
-- bills, GePG's and the billers'. The outside world is the rails service.
-- What they cost: NULL is not offered on this product (USD accounts).
ALTER TABLE account_products
    ADD COLUMN tips_fee bigint CHECK (tips_fee >= 0),
    ADD COLUMN bill_fee bigint CHECK (bill_fee >= 0);
UPDATE account_products SET tips_fee = 150000, bill_fee = 50000 WHERE code = 'SAV-TZS'; -- TSh 1,500; TSh 500
UPDATE account_products SET tips_fee = 100000, bill_fee = 30000 WHERE code = 'CUR-TZS'; -- TSh 1,000; TSh 300

-- A customer's own daily limits, per account and channel, each at most the
-- product's. None set: the product's.
CREATE TABLE customer_limits (
    account_id  uuid        NOT NULL REFERENCES accounts (id),
    channel     text        NOT NULL CHECK (channel IN ('transfer', 'tips', 'bill')),
    daily_limit bigint      NOT NULL CHECK (daily_limit >= 0),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (account_id, channel)
);

CREATE TABLE payments (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    seq             bigint      NOT NULL GENERATED ALWAYS AS IDENTITY UNIQUE,
    customer_id     uuid        NOT NULL REFERENCES customers (id),
    client_key      text        NOT NULL CHECK (length(client_key) BETWEEN 1 AND 100),
    kind            text        NOT NULL CHECK (kind IN ('tips', 'gepg', 'biller')),
    from_account_id uuid        NOT NULL REFERENCES accounts (id),
    amount          bigint      NOT NULL CHECK (amount > 0),
    fee             bigint      NOT NULL DEFAULT 0 CHECK (fee >= 0),
    currency        text        NOT NULL REFERENCES currencies (code),
    -- who is paid: a TIPS institution and account (a phone as 255…), a GePG
    -- control number, or a biller and its reference
    target          text        NOT NULL, -- institution code, control number, or biller code
    target_name     text        NOT NULL, -- M-Pesa; Dar es Salaam City Council; TANESCO LUKU
    reference       text        NOT NULL DEFAULT '', -- the account, phone, or meter
    payee_name      text        NOT NULL DEFAULT '', -- the name the rail gave
    description     text        NOT NULL DEFAULT '' CHECK (length(description) <= 200),
    status          text        NOT NULL CHECK (status IN (
        'posting',   -- on its way to the ledger: retried until it lands
        'sending',   -- out of the account; the rail hasn't answered yet
        'sent',      -- the rail took it: done
        'refunding', -- the rail said no; the money is on its way back
        'refunded',  -- the money is back, fee and all
        'failed'     -- the ledger said no: nothing moved
    )),
    risk_reasons    text[]      NOT NULL DEFAULT '{}',
    receipt         text        NOT NULL DEFAULT '', -- the rail's: a TIPS reference, a GePG receipt
    token           text        NOT NULL DEFAULT '', -- LUKU's, for the meter
    failure_reason  text        NOT NULL DEFAULT '',
    ledger_tx_id    uuid,
    refund_tx_id    uuid,
    created_at      timestamptz NOT NULL DEFAULT now(),
    sent_at         timestamptz,
    finished_at     timestamptz,
    UNIQUE (customer_id, client_key),
    CHECK ((status IN ('posting', 'failed')) = (ledger_tx_id IS NULL)),
    CHECK ((status = 'refunded') = (refund_tx_id IS NOT NULL))
);
CREATE INDEX payments_customer_idx ON payments (customer_id, seq);
CREATE INDEX payments_account_idx ON payments (from_account_id, created_at);
CREATE INDEX payments_status_idx ON payments (status, seq) WHERE status IN ('posting', 'sending', 'refunding');

REVOKE DELETE ON payments FROM core_app;

COMMIT;
