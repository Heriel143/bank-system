BEGIN;

-- The loans the bank offers: reducing balance, equal monthly instalments.
CREATE TABLE loan_products (
    id                 uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    code               text        NOT NULL UNIQUE CHECK (code ~ '^[A-Z0-9-]{3,20}$'),
    name               text        NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    currency           text        NOT NULL DEFAULT 'TZS' REFERENCES currencies (code),
    annual_rate_bps    integer     NOT NULL CHECK (annual_rate_bps BETWEEN 0 AND 10000),
    min_amount         bigint      NOT NULL CHECK (min_amount > 0),
    max_amount         bigint      NOT NULL,
    min_term_months    integer     NOT NULL CHECK (min_term_months >= 1),
    max_term_months    integer     NOT NULL,
    -- taken from the money disbursed, as fee income
    processing_fee_bps integer     NOT NULL DEFAULT 0 CHECK (processing_fee_bps BETWEEN 0 AND 1000),
    -- a month's late penalty on an overdue instalment, after the grace days
    penalty_bps        integer     NOT NULL DEFAULT 0 CHECK (penalty_bps BETWEEN 0 AND 1000),
    grace_days         integer     NOT NULL DEFAULT 0 CHECK (grace_days BETWEEN 0 AND 30),
    -- above this, only a branch manager may approve
    approval_limit     bigint      NOT NULL CHECK (approval_limit > 0),
    status             text        NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'retired')),
    created_at         timestamptz NOT NULL DEFAULT now(),
    CHECK (max_amount >= min_amount),
    CHECK (max_term_months >= min_term_months)
);
INSERT INTO loan_products (code, name, annual_rate_bps, min_amount, max_amount, min_term_months, max_term_months,
                           processing_fee_bps, penalty_bps, grace_days, approval_limit) VALUES
    ('LN-SALARY',    'Salary Loan',    1800, 10000000, 1000000000, 3, 24, 100, 200, 3, 500000000),   -- TSh 100k-10M; managers above TSh 5M
    ('LN-BUSINESS',  'Business Loan',  2100, 50000000, 5000000000, 6, 36, 150, 200, 3, 1000000000),  -- TSh 500k-50M; above TSh 10M
    ('LN-EMERGENCY', 'Emergency Loan', 2400, 5000000,  100000000,  1, 6,  50,  300, 3, 100000000);   -- TSh 50k-1M

-- How a loan is classed by days in arrears, and how much of it is provided
-- for: illustrative of the Bank of Tanzania's approach, and tunable here.
CREATE TABLE loan_classes (
    classification text    PRIMARY KEY CHECK (classification IN
        ('current', 'especially_mentioned', 'substandard', 'doubtful', 'loss')),
    min_days       integer NOT NULL UNIQUE CHECK (min_days >= 0),
    provision_bps  integer NOT NULL CHECK (provision_bps BETWEEN 0 AND 10000)
);
INSERT INTO loan_classes VALUES
    ('current', 0, 100), ('especially_mentioned', 31, 500), ('substandard', 91, 2500),
    ('doubtful', 181, 5000), ('loss', 361, 10000);

-- A customer asking to borrow, and the bank's decisions on it.
CREATE TABLE loan_applications (
    id                   uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    seq                  bigint      NOT NULL GENERATED ALWAYS AS IDENTITY UNIQUE,
    customer_id          uuid        NOT NULL REFERENCES customers (id),
    product_id           uuid        NOT NULL REFERENCES loan_products (id),
    branch_id            uuid        NOT NULL REFERENCES branches (id),
    amount               bigint      NOT NULL CHECK (amount > 0),
    term_months          integer     NOT NULL CHECK (term_months > 0),
    purpose              text        NOT NULL CHECK (length(purpose) BETWEEN 1 AND 300),
    monthly_income       bigint      NOT NULL CHECK (monthly_income > 0),
    repayment_account_id uuid        NOT NULL REFERENCES accounts (id),
    channel              text        NOT NULL CHECK (channel IN ('app', 'branch')),
    created_by           uuid        NOT NULL, -- the customer's login, or the officer who keyed it in
    -- the quote, and whether it's affordable: all instalments within 40% of income
    instalment           bigint      NOT NULL,
    existing_instalments bigint      NOT NULL DEFAULT 0,
    affordable           boolean     NOT NULL,
    status               text        NOT NULL DEFAULT 'submitted' CHECK (status IN
        ('submitted', 'recommended', 'declined', 'approved', 'rejected', 'disbursed', 'cancelled')),
    recommended_by       uuid,
    recommend_reason     text        NOT NULL DEFAULT '' CHECK (length(recommend_reason) <= 500),
    recommended_at       timestamptz,
    decided_by           uuid,
    decision_reason      text        NOT NULL DEFAULT '' CHECK (length(decision_reason) <= 500),
    decided_at           timestamptz,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    -- maker-checker: who recommends never approves
    CHECK (decided_by IS NULL OR recommended_by IS NULL OR decided_by <> recommended_by)
);
CREATE INDEX loan_applications_status_idx ON loan_applications (status, seq);
CREATE INDEX loan_applications_customer_idx ON loan_applications (customer_id, seq);

-- A loan, once disbursed. What's owed is in the ledger, in ledger_account_id.
CREATE TABLE loans (
    id                   uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    seq                  bigint      NOT NULL GENERATED ALWAYS AS IDENTITY UNIQUE,
    application_id       uuid        NOT NULL REFERENCES loan_applications (id),
    customer_id          uuid        NOT NULL REFERENCES customers (id),
    branch_id            uuid        NOT NULL REFERENCES branches (id),
    product_id           uuid        NOT NULL REFERENCES loan_products (id),
    principal            bigint      NOT NULL CHECK (principal > 0),
    fee                  bigint      NOT NULL DEFAULT 0 CHECK (fee >= 0),
    annual_rate_bps      integer     NOT NULL,
    term_months          integer     NOT NULL,
    instalment           bigint      NOT NULL, -- as scheduled; lower after a prepayment
    repayment_account_id uuid        NOT NULL REFERENCES accounts (id),
    ledger_account_id    uuid        NOT NULL UNIQUE,
    status               text        NOT NULL DEFAULT 'disbursing' CHECK (status IN
        ('disbursing', 'active', 'closed', 'written_off', 'failed')), -- failed: the disbursement was refused
    days_in_arrears      integer     NOT NULL DEFAULT 0 CHECK (days_in_arrears >= 0),
    classification       text        NOT NULL DEFAULT 'current' REFERENCES loan_classes (classification),
    disbursed_at         timestamptz,
    closed_at            timestamptz,
    writeoff_proposed_by uuid,
    written_off_by       uuid,
    written_off_at       timestamptz,
    created_at           timestamptz NOT NULL DEFAULT now(),
    CHECK (written_off_by IS NULL OR written_off_by <> writeoff_proposed_by)
);
CREATE UNIQUE INDEX loans_one_per_application ON loans (application_id) WHERE status <> 'failed';
CREATE INDEX loans_customer_idx ON loans (customer_id, seq);
CREATE INDEX loans_status_idx ON loans (status, classification);

-- The schedule: what each month owes, and what's been paid of it.
CREATE TABLE loan_instalments (
    loan_id          uuid    NOT NULL REFERENCES loans (id),
    number           integer NOT NULL CHECK (number >= 1),
    due_date         date    NOT NULL,
    principal        bigint  NOT NULL CHECK (principal >= 0),
    interest         bigint  NOT NULL CHECK (interest >= 0),
    interest_charged boolean NOT NULL DEFAULT false, -- in the ledger, as owed
    penalty          bigint  NOT NULL DEFAULT 0 CHECK (penalty >= 0), -- charged so far
    paid_principal   bigint  NOT NULL DEFAULT 0 CHECK (paid_principal >= 0),
    paid_interest    bigint  NOT NULL DEFAULT 0 CHECK (paid_interest >= 0),
    paid_penalty     bigint  NOT NULL DEFAULT 0 CHECK (paid_penalty >= 0),
    reminded         boolean NOT NULL DEFAULT false, -- told it was coming
    overdue_notified boolean NOT NULL DEFAULT false, -- told it was missed
    status           text    NOT NULL DEFAULT 'due' CHECK (status IN ('due', 'paid')),
    PRIMARY KEY (loan_id, number),
    CHECK (paid_principal <= principal AND paid_interest <= interest AND paid_penalty <= penalty)
);

-- Every movement of a loan's money, written first, then posted under its own
-- ID, like cash and transfers. Interest per instalment, a penalty per
-- instalment and month, and provisioning per month happen once each.
CREATE TABLE loan_postings (
    id                 uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    seq                bigint      NOT NULL GENERATED ALWAYS AS IDENTITY UNIQUE,
    loan_id            uuid        REFERENCES loans (id), -- none for a month's provisioning
    kind               text        NOT NULL CHECK (kind IN
        ('disbursement', 'interest', 'penalty', 'repayment', 'provision', 'write_off')),
    amount             bigint      NOT NULL CHECK (amount > 0),
    source             text        NOT NULL DEFAULT 'system' CHECK (source IN ('system', 'auto', 'app', 'branch')),
    instalment_number  integer,
    period             date,
    allocation         jsonb       NOT NULL DEFAULT '{}', -- a repayment's split, applied when posted
    client_key         text        CHECK (client_key IS NULL OR length(client_key) BETWEEN 1 AND 100),
    till_session_id    uuid        REFERENCES till_sessions (id),
    created_by         uuid,
    status             text        NOT NULL CHECK (status IN ('posting', 'posted', 'failed')),
    failure_reason     text        NOT NULL DEFAULT '',
    ledger_tx_id       uuid,
    created_at         timestamptz NOT NULL DEFAULT now(),
    posted_at          timestamptz,
    CHECK ((status = 'posted') = (ledger_tx_id IS NOT NULL))
);
CREATE UNIQUE INDEX loan_postings_interest_once ON loan_postings (loan_id, instalment_number)
    WHERE kind = 'interest';
CREATE UNIQUE INDEX loan_postings_penalty_once ON loan_postings (loan_id, instalment_number, period)
    WHERE kind = 'penalty';
CREATE UNIQUE INDEX loan_postings_provision_once ON loan_postings (period) WHERE kind = 'provision';
CREATE UNIQUE INDEX loan_postings_key ON loan_postings (loan_id, client_key) WHERE client_key IS NOT NULL;
CREATE INDEX loan_postings_status_idx ON loan_postings (status, created_at);
CREATE INDEX loan_postings_loan_idx ON loan_postings (loan_id, seq);

-- A month's provisioning, by class: for the books and the portfolio report.
CREATE TABLE loan_provisions (
    period         date        NOT NULL,
    classification text        NOT NULL REFERENCES loan_classes (classification),
    loans          integer     NOT NULL,
    outstanding    bigint      NOT NULL,
    provision_bps  integer     NOT NULL,
    provision      bigint      NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (period, classification)
);

REVOKE DELETE ON loan_products, loan_classes, loan_applications, loans, loan_instalments,
    loan_postings, loan_provisions FROM core_app;

COMMIT;
