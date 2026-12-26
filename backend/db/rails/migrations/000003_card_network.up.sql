BEGIN;

-- The card network, simulated: the shops that take BOT cards, and every
-- payment the network asked the bank about. The network keeps the last four
-- digits only; the number passes through, to the bank, and isn't stored.
CREATE TABLE card_shops (
    id       text PRIMARY KEY CHECK (id ~ '^SHOP-[A-Z0-9]+$'),
    name     text NOT NULL,
    city     text NOT NULL,
    country  text NOT NULL CHECK (country ~ '^[A-Z]{2}$'),
    currency text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    kind     text NOT NULL CHECK (kind IN ('till', 'online', 'atm')) -- a till takes taps and the chip
);

INSERT INTO card_shops (id, name, city, country, currency, kind) VALUES
    ('SHOP-PLAZA',  'Shoppers Plaza Masaki', 'Dar es Salaam', 'TZ', 'TZS', 'till'),
    ('SHOP-ZANZI',  'Zanzi Online Store',    'Zanzibar',      'TZ', 'TZS', 'online'),
    ('SHOP-SAFARI', 'Safari Gear Ltd',       'Nairobi',       'KE', 'USD', 'online'),
    ('SHOP-ATM',    'BOT ATM, Posta',        'Dar es Salaam', 'TZ', 'TZS', 'atm');

CREATE TABLE card_transactions (
    network_ref text        PRIMARY KEY,
    shop_id     text        NOT NULL REFERENCES card_shops (id),
    last4       text        NOT NULL,
    entry       text        NOT NULL CHECK (entry IN ('online', 'contactless', 'chip', 'atm')),
    amount      bigint      NOT NULL CHECK (amount > 0), -- in the shop's currency
    currency    text        NOT NULL,
    status      text        NOT NULL CHECK (status IN ('approved', 'declined', 'settled', 'reversed')),
    reason      text        NOT NULL DEFAULT '',
    settled     bigint      NOT NULL DEFAULT 0,
    refunded    bigint      NOT NULL DEFAULT 0,
    refunds     int         NOT NULL DEFAULT 0,
    auto_settle boolean     NOT NULL DEFAULT true, -- settled by the network after a while, as real ones are
    created_at  timestamptz NOT NULL DEFAULT now(),
    settled_at  timestamptz
);
CREATE INDEX card_transactions_recent ON card_transactions (created_at DESC);
CREATE INDEX card_transactions_due ON card_transactions (created_at) WHERE status = 'approved' AND auto_settle;

COMMIT;
