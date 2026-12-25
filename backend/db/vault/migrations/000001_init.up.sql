BEGIN;

-- Card numbers, kept apart from everything else: only core may ask for one,
-- and core keeps nothing but the token and the last four digits. The number
-- is sealed with AES-256-GCM, its token bound in as associated data, so a
-- sealed number moved to another row won't open. pan_hash, an HMAC, finds a
-- card by its number without opening every row. The CVV isn't kept at all:
-- it's worked out from the number and a key, as issuers do.
CREATE TABLE cards (
    token        uuid        PRIMARY KEY,
    kind         text        NOT NULL CHECK (kind IN ('virtual', 'physical')),
    pan_sealed   bytea,                       -- NULL once the card is closed
    pan_hash     bytea       NOT NULL UNIQUE, -- kept after closing: a number is never issued twice
    last4        text        NOT NULL CHECK (last4 ~ '^[0-9]{4}$'),
    exp_month    int         NOT NULL CHECK (exp_month BETWEEN 1 AND 12),
    exp_year     int         NOT NULL CHECK (exp_year BETWEEN 2000 AND 2100),
    pin_hash     text,                        -- argon2id; physical cards only
    pin_tries    int         NOT NULL DEFAULT 0,
    pin_blocked  boolean     NOT NULL DEFAULT false,
    created_at   timestamptz NOT NULL DEFAULT now(),
    closed_at    timestamptz
);

-- Who saw a card's number, and when: every reveal and every lookup.
CREATE TABLE access_log (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    token      uuid        NOT NULL REFERENCES cards (token),
    action     text        NOT NULL CHECK (action IN ('issue', 'reveal', 'lookup', 'set_pin', 'verify_pin', 'close')),
    ok         boolean     NOT NULL,
    at         timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX access_log_token ON access_log (token, at);

COMMIT;
