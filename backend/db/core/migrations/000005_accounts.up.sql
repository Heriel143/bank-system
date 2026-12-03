BEGIN;

-- Each branch gets a number, printed at the start of its accounts' numbers.
CREATE SEQUENCE branch_number_seq START 3;
GRANT USAGE ON SEQUENCE branch_number_seq TO core_app;
ALTER TABLE branches ADD COLUMN number integer;
UPDATE branches SET number = 1 WHERE code = 'HQ';
UPDATE branches SET number = 2 WHERE code = 'BR2';
UPDATE branches SET number = nextval('branch_number_seq') WHERE number IS NULL;
ALTER TABLE branches
    ALTER COLUMN number SET DEFAULT nextval('branch_number_seq'),
    ALTER COLUMN number SET NOT NULL,
    ADD CONSTRAINT branches_number_key UNIQUE (number),
    ADD CONSTRAINT branches_number_check CHECK (number BETWEEN 1 AND 999);

-- The currencies the bank holds, and the cash amount above which a teller's
-- withdrawal waits for a branch manager.
CREATE TABLE currencies (
    code               text   PRIMARY KEY CHECK (code ~ '^[A-Z]{3}$'),
    approval_threshold bigint NOT NULL CHECK (approval_threshold > 0) -- minor units
);
INSERT INTO currencies (code, approval_threshold) VALUES
    ('TZS', 500000000), -- TSh 5,000,000
    ('USD', 200000);    -- USD 2,000

-- What a customer can open: the rules of each kind of account.
CREATE TABLE account_products (
    id                     uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    code                   text        NOT NULL UNIQUE CHECK (code ~ '^[A-Z0-9-]{3,20}$'),
    name                   text        NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    type                   text        NOT NULL CHECK (type IN ('savings', 'current')),
    currency               text        NOT NULL REFERENCES currencies (code),
    -- what the account must keep: a withdrawal may not go below it
    min_balance            bigint      NOT NULL DEFAULT 0 CHECK (min_balance >= 0),
    -- cash paid out per day, in Dar es Salaam's day
    daily_withdrawal_limit bigint      NOT NULL CHECK (daily_withdrawal_limit > 0),
    -- a year's interest in basis points: 300 is 3%. Paid from Phase 3.
    interest_rate_bps      integer     NOT NULL DEFAULT 0 CHECK (interest_rate_bps BETWEEN 0 AND 10000),
    status                 text        NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'retired')),
    created_at             timestamptz NOT NULL DEFAULT now()
);
INSERT INTO account_products (code, name, type, currency, min_balance, daily_withdrawal_limit, interest_rate_bps) VALUES
    ('SAV-TZS', 'Savings Account',  'savings', 'TZS',  1000000,  200000000, 300), -- min TSh 10,000; TSh 2M a day
    ('CUR-TZS', 'Current Account',  'current', 'TZS',        0, 1000000000,   0), -- TSh 10M a day
    ('SAV-USD', 'USD Savings',      'savings', 'USD',     1000,     100000, 100), -- min USD 10; USD 1,000 a day
    ('CUR-USD', 'USD Current',      'current', 'USD',        0,     500000,   0); -- USD 5,000 a day

-- Account numbers: the branch's three digits, nine of sequence, and a Luhn
-- check digit, made by the service. 13 digits in all.
CREATE SEQUENCE account_number_seq;
GRANT USAGE ON SEQUENCE account_number_seq TO core_app;

-- A customer's account. Its money is in the ledger, in ledger_account_id.
CREATE TABLE accounts (
    id                uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    seq               bigint      NOT NULL GENERATED ALWAYS AS IDENTITY UNIQUE,
    account_number    text        NOT NULL UNIQUE CHECK (account_number ~ '^[0-9]{13}$'),
    customer_id       uuid        NOT NULL REFERENCES customers (id),
    product_id        uuid        NOT NULL REFERENCES account_products (id),
    branch_id         uuid        NOT NULL REFERENCES branches (id),
    currency          text        NOT NULL REFERENCES currencies (code),
    ledger_account_id uuid        NOT NULL UNIQUE,
    status            text        NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'frozen', 'dormant', 'closed')),
    -- who opened it: the customer in the app, or staff at a branch
    opened_by         uuid        NOT NULL,
    opened_channel    text        NOT NULL CHECK (opened_channel IN ('app', 'branch')),
    opened_at         timestamptz NOT NULL DEFAULT now(),
    closed_at         timestamptz,
    CHECK ((status = 'closed') = (closed_at IS NOT NULL))
);
CREATE INDEX accounts_customer_id_idx ON accounts (customer_id, seq);

-- A branch's vault: its cash in one currency, in a ledger cash account.
CREATE TABLE vaults (
    branch_id         uuid NOT NULL REFERENCES branches (id),
    currency          text NOT NULL REFERENCES currencies (code),
    ledger_account_id uuid NOT NULL UNIQUE,
    PRIMARY KEY (branch_id, currency)
);

-- A teller's cash drawer for one shift, in one currency.
CREATE TABLE till_sessions (
    id                uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    teller_staff_id   uuid        NOT NULL,
    branch_id         uuid        NOT NULL REFERENCES branches (id),
    currency          text        NOT NULL REFERENCES currencies (code),
    ledger_account_id uuid        NOT NULL UNIQUE,
    status            text        NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed')),
    opened_at         timestamptz NOT NULL DEFAULT now(),
    -- at closing: what the teller counted, what the ledger expected, and the difference
    counted_amount    bigint      CHECK (counted_amount >= 0),
    expected_amount   bigint,
    variance          bigint,
    closed_at         timestamptz,
    CHECK ((status = 'closed') = (closed_at IS NOT NULL AND counted_amount IS NOT NULL))
);
-- One open till per teller and currency.
CREATE UNIQUE INDEX till_sessions_one_open_idx ON till_sessions (teller_staff_id, currency) WHERE status = 'open';

-- Every movement of cash, and the life of each: some wait for a manager's
-- approval; all are posted to the ledger, under their own ID as the key.
CREATE TABLE cash_transactions (
    id               uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    seq              bigint      NOT NULL GENERATED ALWAYS AS IDENTITY UNIQUE,
    kind             text        NOT NULL CHECK (kind IN (
        'deposit',       -- a customer's cash into their account, through a till
        'withdrawal',    -- cash out of an account, through a till
        'vault_to_till', -- a float for a teller
        'till_to_vault', -- cash back to the vault
        'vault_cash_in', -- a cash delivery into a vault
        'till_shortage', -- a till's count came up short of the ledger
        'till_overage'   -- a till's count found more than the ledger
    )),
    branch_id        uuid        NOT NULL REFERENCES branches (id),
    account_id       uuid        REFERENCES accounts (id),
    till_session_id  uuid        REFERENCES till_sessions (id),
    amount           bigint      NOT NULL CHECK (amount > 0),
    currency         text        NOT NULL REFERENCES currencies (code),
    status           text        NOT NULL CHECK (status IN (
        'pending_approval', -- waiting for a branch manager
        'posting',          -- on its way to the ledger: retried until it lands
        'posted',           -- in the ledger
        'rejected',         -- a manager said no
        'failed'            -- the ledger said no, with the reason
    )),
    note             text        NOT NULL DEFAULT '' CHECK (length(note) <= 500),
    failure_reason   text        NOT NULL DEFAULT '',
    maker_staff_id   uuid        NOT NULL,
    checker_staff_id uuid,
    ledger_tx_id     uuid,
    created_at       timestamptz NOT NULL DEFAULT now(),
    decided_at       timestamptz,
    posted_at        timestamptz,
    CHECK (checker_staff_id IS NULL OR checker_staff_id <> maker_staff_id),
    CHECK ((status = 'posted') = (ledger_tx_id IS NOT NULL)),
    CHECK ((kind IN ('deposit', 'withdrawal')) = (account_id IS NOT NULL))
);
CREATE INDEX cash_transactions_status_idx ON cash_transactions (status, seq);
CREATE INDEX cash_transactions_account_idx ON cash_transactions (account_id, created_at) WHERE account_id IS NOT NULL;
CREATE INDEX cash_transactions_till_idx ON cash_transactions (till_session_id) WHERE till_session_id IS NOT NULL;

-- Records of money are closed or kept, never deleted.
REVOKE DELETE ON account_products, accounts, vaults, till_sessions, cash_transactions, currencies FROM core_app;

COMMIT;
