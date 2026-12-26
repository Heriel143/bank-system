BEGIN;

-- Agents and ATMs: where customers take cash out without a card, with a
-- code from the app. Each payout is the agent's float going out; core owes
-- it back, in its agent settlement account.
CREATE TABLE agents (
    id     text PRIMARY KEY CHECK (id ~ '^(AG|ATM)-[0-9]{3}$'),
    kind   text NOT NULL CHECK (kind IN ('agent', 'atm')),
    name   text NOT NULL,
    area   text NOT NULL,
    region text NOT NULL
);

INSERT INTO agents (id, kind, name, area, region) VALUES
    ('AG-001',  'agent', 'Mama Upendo Shop',          'Kariakoo',        'Dar es Salaam'),
    ('AG-002',  'agent', 'Msasani Mini Market',       'Msasani',         'Dar es Salaam'),
    ('AG-003',  'agent', 'Ubungo Bus Stand Agency',   'Ubungo',          'Dar es Salaam'),
    ('AG-004',  'agent', 'Sinza Pharmacy & Agency',   'Sinza',           'Dar es Salaam'),
    ('ATM-001', 'atm',   'BOT ATM, Samora Avenue',    'Posta',           'Dar es Salaam'),
    ('ATM-002', 'atm',   'BOT ATM, Mlimani City',     'Mwenge',          'Dar es Salaam'),
    ('AG-005',  'agent', 'Kilimanjaro Traders',       'Central Market',  'Arusha'),
    ('ATM-003', 'atm',   'BOT ATM, Clock Tower',      'Clock Tower',     'Arusha'),
    ('AG-006',  'agent', 'Jamhuri Stores',            'Jamhuri Street',  'Dodoma'),
    ('ATM-004', 'atm',   'BOT ATM, Nyerere Square',   'City Centre',     'Dodoma'),
    ('AG-007',  'agent', 'Kirumba Fish Market Agent', 'Kirumba',         'Mwanza'),
    ('ATM-005', 'atm',   'BOT ATM, Rock City Mall',   'Ilemela',         'Mwanza');

-- Cash an agent or ATM paid out against a code: core said yes to each.
CREATE TABLE payouts (
    id         uuid        PRIMARY KEY, -- core's withdrawal
    agent_id   text        NOT NULL REFERENCES agents (id),
    amount     bigint      NOT NULL CHECK (amount > 0),
    pay_to     text        NOT NULL, -- as core gave it: Amina J.
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX payouts_created_at ON payouts (created_at DESC);

COMMIT;
