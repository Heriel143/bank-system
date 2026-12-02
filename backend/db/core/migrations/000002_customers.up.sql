BEGIN;

-- Customer numbers, like CUS0000001: what a customer quotes at the counter.
CREATE SEQUENCE customer_number_seq;
GRANT USAGE ON SEQUENCE customer_number_seq TO core_app;

-- A customer of the bank: a person, with the login from the auth service.
-- Everything a bank must know about them before they can hold money.
CREATE TABLE customers (
    id               uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    -- the order customers joined in: what staff lists page by
    seq              bigint      NOT NULL GENERATED ALWAYS AS IDENTITY UNIQUE,
    customer_number  text        NOT NULL UNIQUE
                                 DEFAULT 'CUS' || lpad(nextval('customer_number_seq')::text, 7, '0'),
    -- the auth service's user: one customer per login
    user_id          uuid        NOT NULL UNIQUE,
    first_name       text        NOT NULL CHECK (length(first_name) BETWEEN 1 AND 100),
    middle_name      text        NOT NULL DEFAULT '' CHECK (length(middle_name) <= 100),
    last_name        text        NOT NULL CHECK (length(last_name) BETWEEN 1 AND 100),
    -- Adults only; the service checks the age, which changes every day.
    date_of_birth    date        NOT NULL CHECK (date_of_birth > '1900-01-01'),
    gender           text        NOT NULL CHECK (gender IN ('female', 'male')),
    -- a Tanzanian mobile number, in international format: +255 7XX XXX XXX
    phone            text        NOT NULL UNIQUE CHECK (phone ~ '^\+255[67][0-9]{8}$'),
    nationality      text        NOT NULL DEFAULT 'TZ' CHECK (nationality ~ '^[A-Z]{2}$'),
    -- The national ID number from NIDA: 20 digits. Tanzanians must have one;
    -- foreigners identify with a passport instead.
    nida_number      text        UNIQUE CHECK (nida_number ~ '^[0-9]{20}$'),
    region           text        NOT NULL CHECK (length(region) BETWEEN 1 AND 100),
    district         text        NOT NULL CHECK (length(district) BETWEEN 1 AND 100),
    street           text        NOT NULL CHECK (length(street) BETWEEN 1 AND 200),
    occupation       text        NOT NULL DEFAULT '' CHECK (length(occupation) <= 100),
    home_branch_id   uuid        NOT NULL REFERENCES branches (id),
    status           text        NOT NULL DEFAULT 'pending_kyc' CHECK (status IN (
        'pending_kyc',   -- filling in their details and documents
        'kyc_submitted', -- waiting for a KYC officer
        'active',        -- approved: may open accounts
        'rejected',      -- not approved; may fix things and submit again
        'suspended',     -- frozen by a branch manager
        'closed'         -- no longer a customer
    )),
    -- set by the KYC officer who approves them
    risk_rating      text        CHECK (risk_rating IN ('low', 'medium', 'high')),
    kyc_submitted_at timestamptz,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    CHECK (nationality <> 'TZ' OR nida_number IS NOT NULL),
    CHECK (status <> 'active' OR risk_rating IS NOT NULL)
);

-- Staff lists: by status, and by branch, newest first.
CREATE INDEX customers_status_seq_idx ON customers (status, seq);
CREATE INDEX customers_home_branch_seq_idx ON customers (home_branch_id, seq);

-- Customers leave by being closed, never deleted.
REVOKE DELETE ON customers FROM core_app;

COMMIT;
