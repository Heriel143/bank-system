BEGIN;

-- Card payments, as the card network asks for them. Approving one holds the
-- money: out of the customer's account, into the card holds account. The
-- network settles it later, for up to what was held, and the rest comes
-- back; or reverses it; and a hold nobody settles comes back after 7 days.
-- A shop's refund is a row of its own, pointing at the payment. Declines
-- are kept too, for the customer to see why.
CREATE TABLE card_payments (
    id             uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    seq            bigint      NOT NULL GENERATED ALWAYS AS IDENTITY UNIQUE,
    network_ref    text        NOT NULL UNIQUE CHECK (length(network_ref) BETWEEN 1 AND 64),
    kind           text        NOT NULL CHECK (kind IN ('purchase', 'refund')),
    parent_id      uuid        REFERENCES card_payments (id), -- a refund's payment
    card_id        uuid        NOT NULL REFERENCES cards (id),
    account_id     uuid        NOT NULL REFERENCES accounts (id),
    customer_id    uuid        NOT NULL REFERENCES customers (id),
    merchant       text        NOT NULL,
    merchant_id    text        NOT NULL,
    country        text        NOT NULL CHECK (country ~ '^[A-Z]{2}$'),
    entry          text        NOT NULL CHECK (entry IN ('online', 'contactless', 'chip', 'atm')),
    shop_amount    bigint      NOT NULL CHECK (shop_amount > 0),
    shop_currency  text        NOT NULL,
    amount         bigint      NOT NULL CHECK (amount >= 0), -- in the account's currency, the fx fee in it
    fx_fee         bigint      NOT NULL DEFAULT 0 CHECK (fx_fee >= 0),
    currency       text        NOT NULL REFERENCES currencies (code),
    captured       bigint      NOT NULL DEFAULT 0 CHECK (captured >= 0), -- settled to the network
    refunded       bigint      NOT NULL DEFAULT 0 CHECK (refunded >= 0), -- given back by the shop, later
    status         text        NOT NULL CHECK (status IN (
        'holding',   -- the hold on its way to the ledger; if the network was told no, it's given back
        'held',      -- approved: waiting for the network to settle
        'settling',  -- the network settled: posting
        'settled',
        'releasing', -- reversed, or never settled: the money on its way back
        'released',
        'refunding', -- a refund, posting
        'refunded',
        'declined'   -- nothing moved
    )),
    reason         text        NOT NULL DEFAULT '', -- a decline's, or why it was released
    hold_tx_id     uuid,
    settle_tx_id   uuid,
    expires_at     timestamptz NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    finished_at    timestamptz,
    CHECK ((kind = 'refund') = (parent_id IS NOT NULL)),
    CHECK (captured <= amount)
);
CREATE INDEX card_payments_card_idx ON card_payments (card_id, seq);
CREATE INDEX card_payments_account_idx ON card_payments (account_id, created_at);
CREATE INDEX card_payments_live_idx ON card_payments (status, expires_at)
    WHERE status IN ('holding', 'held', 'settling', 'releasing', 'refunding');

REVOKE DELETE ON card_payments FROM core_app;

COMMIT;
