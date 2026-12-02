BEGIN;

-- The bank's branches. Staff belong to one, or to head office; customers
-- choose one as their home branch.
CREATE TABLE branches (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    -- a short code staff type and see on screens, like HQ
    code       text        NOT NULL UNIQUE CHECK (code ~ '^[A-Z0-9]{2,10}$'),
    name       text        NOT NULL CHECK (name <> '' AND length(name) <= 100),
    region     text        NOT NULL DEFAULT '' CHECK (length(region) <= 100),
    district   text        NOT NULL DEFAULT '' CHECK (length(district) <= 100),
    address    text        NOT NULL DEFAULT '' CHECK (length(address) <= 300),
    phone      text        NOT NULL DEFAULT '' CHECK (phone = '' OR phone ~ '^\+255[0-9]{9}$'),
    status     text        NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- The two branches the bank opens with. Their IDs are fixed, so seed data,
-- tests and the walkthroughs in api/ can name them. An admin fills in the
-- details from the staff portal.
INSERT INTO branches (id, code, name) VALUES
    ('b7a2c3d4-0001-4a00-8000-000000000001', 'HQ', 'Main Branch'),
    ('b7a2c3d4-0002-4a00-8000-000000000002', 'BR2', 'Second Branch');

-- Branches are closed, never deleted: customers and history point at them.
REVOKE DELETE ON branches FROM core_app;

COMMIT;
