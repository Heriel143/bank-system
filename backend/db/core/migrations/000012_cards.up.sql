BEGIN;

-- Debit cards on an account: virtual, for paying online at once, and
-- physical, ordered to a branch and switched on in the app. Core keeps only
-- the vault's token and the last four digits: the number, and the PIN's
-- hash, are in the vault.
-- What a physical card costs: NULL is no cards on this product (USD accounts).
ALTER TABLE account_products ADD COLUMN card_fee bigint CHECK (card_fee >= 0);
UPDATE account_products SET card_fee = 500000 WHERE code IN ('SAV-TZS', 'CUR-TZS'); -- TSh 5,000

ALTER TABLE customer_limits DROP CONSTRAINT customer_limits_channel_check;
ALTER TABLE customer_limits ADD CONSTRAINT customer_limits_channel_check
    CHECK (channel IN ('transfer', 'tips', 'bill', 'cash', 'card'));

CREATE TABLE cards (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    seq          bigint      NOT NULL GENERATED ALWAYS AS IDENTITY UNIQUE,
    customer_id  uuid        NOT NULL REFERENCES customers (id),
    account_id   uuid        NOT NULL REFERENCES accounts (id),
    client_key   text        NOT NULL CHECK (length(client_key) BETWEEN 1 AND 100),
    kind         text        NOT NULL CHECK (kind IN ('virtual', 'physical')),
    vault_token  uuid        NOT NULL UNIQUE,
    last4        text        NOT NULL CHECK (last4 ~ '^[0-9]{4}$'),
    exp_month    int         NOT NULL CHECK (exp_month BETWEEN 1 AND 12),
    exp_year     int         NOT NULL,
    status       text        NOT NULL CHECK (status IN (
        'ordered',   -- physical, being made: not usable yet
        'ready',     -- physical, at the branch: the customer switches it on
        'active',
        'cancelled', -- by the customer, or replaced
        'expired'
    )),
    frozen       boolean     NOT NULL DEFAULT false, -- the customer's pause: everything declined
    online       boolean     NOT NULL DEFAULT true,  -- shops and apps on the internet
    contactless  boolean     NOT NULL DEFAULT true,  -- tap to pay
    abroad       boolean     NOT NULL DEFAULT false, -- outside Tanzania
    pin_set      boolean     NOT NULL DEFAULT false,
    pin_blocked  boolean     NOT NULL DEFAULT false, -- the vault's word, kept for showing
    branch_id    uuid        REFERENCES branches (id), -- physical: where to collect it
    ready_on     date,                                 -- physical: when it reaches the branch
    fee          bigint      NOT NULL DEFAULT 0 CHECK (fee >= 0),
    fee_tx_id    uuid,
    replaces     uuid        REFERENCES cards (id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    closed_at    timestamptz,
    UNIQUE (customer_id, client_key),
    CHECK ((kind = 'physical') = (branch_id IS NOT NULL AND ready_on IS NOT NULL)),
    CHECK ((status IN ('cancelled', 'expired')) = (closed_at IS NOT NULL))
);
-- One live card of each kind on an account.
CREATE UNIQUE INDEX cards_one_live ON cards (account_id, kind) WHERE status NOT IN ('cancelled', 'expired');
CREATE INDEX cards_customer_idx ON cards (customer_id, seq);
CREATE INDEX cards_ordered_idx ON cards (ready_on) WHERE status = 'ordered';

REVOKE DELETE ON cards FROM core_app;

COMMIT;
