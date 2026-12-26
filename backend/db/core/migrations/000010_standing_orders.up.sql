BEGIN;

-- Standing orders: the same payment again and again, weekly or monthly,
-- confirmed with the PIN once. A job pays those due each morning, under a
-- key per order and date, so a rerun moves nothing twice.
CREATE TABLE standing_orders (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    seq             bigint      NOT NULL GENERATED ALWAYS AS IDENTITY UNIQUE,
    customer_id     uuid        NOT NULL REFERENCES customers (id),
    user_id         uuid        NOT NULL, -- whose PIN set it up: each run pays as them
    client_key      text        NOT NULL CHECK (length(client_key) BETWEEN 1 AND 100),
    from_account_id uuid        NOT NULL REFERENCES accounts (id),
    kind            text        NOT NULL CHECK (kind IN ('transfer', 'tips', 'biller')),
    target          text        NOT NULL, -- an account number, an institution or a biller code
    target_name     text        NOT NULL DEFAULT '', -- M-Pesa, TANESCO LUKU
    reference       text        NOT NULL DEFAULT '', -- tips: the account or phone; biller: the meter
    payee_name      text        NOT NULL,
    amount          bigint      NOT NULL CHECK (amount > 0),
    currency        text        NOT NULL,
    note            text        NOT NULL DEFAULT '' CHECK (length(note) <= 140),
    frequency       text        NOT NULL CHECK (frequency IN ('weekly', 'monthly')),
    day             smallint    NOT NULL, -- weekly: 1 Monday to 7 Sunday; monthly: 1 to 28
    start_date      date        NOT NULL,
    end_date        date,
    next_run        date        NOT NULL,
    status          text        NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'paused', 'ended', 'cancelled')),
    failures        integer     NOT NULL DEFAULT 0, -- in a row
    last_run_at     timestamptz,
    last_result     text        NOT NULL DEFAULT '',
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (customer_id, client_key),
    CHECK ((frequency = 'weekly' AND day BETWEEN 1 AND 7) OR (frequency = 'monthly' AND day BETWEEN 1 AND 28)),
    CHECK (end_date IS NULL OR end_date >= start_date)
);
CREATE INDEX standing_orders_due ON standing_orders (next_run) WHERE status = 'active';
CREATE INDEX standing_orders_customer ON standing_orders (customer_id, created_at DESC);

-- Each date an order was due, and what happened.
CREATE TABLE standing_order_runs (
    order_id    uuid        NOT NULL REFERENCES standing_orders (id),
    run_date    date        NOT NULL,
    result      text        NOT NULL CHECK (result IN ('paid', 'held', 'failed')),
    transfer_id uuid,
    payment_id  uuid,
    reason      text        NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (order_id, run_date)
);

REVOKE DELETE ON standing_orders, standing_order_runs FROM core_app;

COMMIT;
