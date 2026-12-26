BEGIN;

-- What each kind of account costs, and how much may leave it in a day.
ALTER TABLE account_products
    ADD COLUMN monthly_fee          bigint NOT NULL DEFAULT 0 CHECK (monthly_fee >= 0),
    -- charged on a transfer to someone else's account; free between one's own
    ADD COLUMN transfer_fee         bigint NOT NULL DEFAULT 0 CHECK (transfer_fee >= 0),
    ADD COLUMN daily_transfer_limit bigint NOT NULL DEFAULT 1 CHECK (daily_transfer_limit > 0);
UPDATE account_products SET monthly_fee = 0,      transfer_fee = 100000, daily_transfer_limit = 500000000  WHERE code = 'SAV-TZS'; -- TSh 1,000 a transfer; TSh 5M a day
UPDATE account_products SET monthly_fee = 200000, transfer_fee = 50000,  daily_transfer_limit = 2000000000 WHERE code = 'CUR-TZS'; -- TSh 2,000 a month; TSh 500; TSh 20M
UPDATE account_products SET monthly_fee = 0,      transfer_fee = 50,     daily_transfer_limit = 200000     WHERE code = 'SAV-USD'; -- USD 0.50; USD 2,000
UPDATE account_products SET monthly_fee = 100,    transfer_fee = 25,     daily_transfer_limit = 1000000    WHERE code = 'CUR-USD'; -- USD 1 a month; USD 0.25; USD 10,000

-- When the customer last moved money themselves: a year without, and the
-- account goes dormant.
ALTER TABLE accounts ADD COLUMN last_activity_at timestamptz NOT NULL DEFAULT now();

-- Money a customer sends from one of their accounts to another account in
-- the bank: their own, or someone else's.
CREATE TABLE transfers (
    id                uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    seq               bigint      NOT NULL GENERATED ALWAYS AS IDENTITY UNIQUE,
    customer_id       uuid        NOT NULL REFERENCES customers (id), -- the sender
    -- the app's idempotency key: a retry with it returns the first transfer
    client_key        text        NOT NULL CHECK (length(client_key) BETWEEN 1 AND 100),
    from_account_id   uuid        NOT NULL REFERENCES accounts (id),
    to_account_id     uuid        NOT NULL REFERENCES accounts (id),
    amount            bigint      NOT NULL CHECK (amount > 0),
    fee               bigint      NOT NULL DEFAULT 0 CHECK (fee >= 0),
    currency          text        NOT NULL REFERENCES currencies (code),
    note              text        NOT NULL DEFAULT '' CHECK (length(note) <= 140),
    status            text        NOT NULL CHECK (status IN (
        'pending_review', -- the risk rules want a person to look first
        'posting',        -- on its way to the ledger: retried until it lands
        'posted',         -- done
        'rejected',       -- a reviewer said no
        'failed'          -- the ledger said no, with the reason
    )),
    risk_reasons      text[]      NOT NULL DEFAULT '{}',
    reviewer_staff_id uuid,
    decision_reason   text        NOT NULL DEFAULT '' CHECK (length(decision_reason) <= 500),
    failure_reason    text        NOT NULL DEFAULT '',
    ledger_tx_id      uuid,
    created_at        timestamptz NOT NULL DEFAULT now(),
    decided_at        timestamptz,
    posted_at         timestamptz,
    UNIQUE (customer_id, client_key),
    CHECK (from_account_id <> to_account_id),
    CHECK ((status = 'posted') = (ledger_tx_id IS NOT NULL))
);
CREATE INDEX transfers_from_idx ON transfers (from_account_id, created_at);
CREATE INDEX transfers_to_idx ON transfers (to_account_id, created_at);
CREATE INDEX transfers_status_idx ON transfers (status, seq);

-- Accounts a customer pays often, by a name they chose.
CREATE TABLE beneficiaries (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    customer_id uuid        NOT NULL REFERENCES customers (id),
    account_id  uuid        NOT NULL REFERENCES accounts (id),
    nickname    text        NOT NULL CHECK (length(nickname) BETWEEN 1 AND 50),
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (customer_id, account_id)
);

-- Interest earned each day, kept in millionths of a minor unit so no fraction
-- is lost: a savings account earns a few shillings a day. One row per account
-- and day, written once.
CREATE TABLE interest_accruals (
    account_id    uuid        NOT NULL REFERENCES accounts (id),
    business_date date        NOT NULL, -- a day in Dar es Salaam
    balance       bigint      NOT NULL, -- at the end of that day
    rate_bps      integer     NOT NULL,
    accrued_micro bigint      NOT NULL CHECK (accrued_micro >= 0),
    created_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (account_id, business_date)
);

-- What month-end charges or pays each account: interest, with tax withheld,
-- or a monthly fee. One per account, month and kind, so running month-end
-- twice changes nothing.
CREATE TABLE account_charges (
    id             uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id     uuid        NOT NULL REFERENCES accounts (id),
    period         date        NOT NULL CHECK (extract(day FROM period) = 1), -- the month's first day
    kind           text        NOT NULL CHECK (kind IN ('interest', 'monthly_fee')),
    gross          bigint      NOT NULL CHECK (gross >= 0),
    tax            bigint      NOT NULL DEFAULT 0 CHECK (tax >= 0),
    net            bigint      NOT NULL CHECK (net >= 0),
    -- interest too small to pay this month, in millionths, carried to the next
    carried_micro  bigint      NOT NULL DEFAULT 0 CHECK (carried_micro >= 0),
    -- skipped: nothing to post this month, only a fraction carried to the next
    status         text        NOT NULL CHECK (status IN ('posting', 'posted', 'unpaid', 'failed', 'skipped')),
    failure_reason text        NOT NULL DEFAULT '',
    ledger_tx_id   uuid,
    created_at     timestamptz NOT NULL DEFAULT now(),
    posted_at      timestamptz,
    UNIQUE (account_id, period, kind),
    CHECK (net = gross - tax),
    CHECK ((status = 'posted') = (ledger_tx_id IS NOT NULL))
);
CREATE INDEX account_charges_status_idx ON account_charges (status, created_at);

-- Every run of a scheduled job, like the wallet's: one per job and slot.
CREATE TABLE job_runs (
    id          bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    job         text        NOT NULL,
    slot        timestamptz NOT NULL,
    status      text        NOT NULL DEFAULT 'running'
                            CHECK (status IN ('running', 'succeeded', 'failed')),
    summary     jsonb,
    started_at  timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz,
    UNIQUE (job, slot)
);

-- Money's records are kept: no deleting transfers, accruals or charges; and
-- accruals, once written, are never changed.
REVOKE DELETE ON transfers, interest_accruals, account_charges FROM core_app;
REVOKE UPDATE ON interest_accruals FROM core_app;

COMMIT;
