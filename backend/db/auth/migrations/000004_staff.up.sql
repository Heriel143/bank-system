BEGIN;

-- Bank employees. They are not customers: they sign in on their own routes,
-- get tokens for another audience, and live in a table of their own, so a
-- customer can never become staff by a bug in a query.
CREATE TABLE staff (
    id                   uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    email                citext      NOT NULL UNIQUE CHECK (length(email) <= 254),
    -- argon2id, in the PHC string format, like users.password_hash
    password_hash        text        NOT NULL,
    full_name            text        NOT NULL CHECK (full_name <> '' AND length(full_name) <= 200),
    -- What they may do. The check catches a typo, like kyc_oficer, before it
    -- locks someone out.
    roles                text[]      NOT NULL CHECK (
        cardinality(roles) > 0
        AND roles <@ ARRAY['admin', 'branch_manager', 'teller', 'kyc_officer', 'loan_officer', 'reviewer']
    ),
    -- Their branch, in the core service's database: no foreign key across
    -- databases. NULL is head office, which sees every branch.
    branch_id            uuid,
    status               text        NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled')),
    -- Set for a temporary password, from an admin: no tokens until it's changed.
    must_change_password boolean     NOT NULL DEFAULT true,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now()
);

-- Staff sessions: refresh tokens in families, exactly like refresh_tokens.
CREATE TABLE staff_refresh_tokens (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    staff_id   uuid        NOT NULL REFERENCES staff (id) ON DELETE CASCADE,
    token_hash bytea       NOT NULL UNIQUE,
    family_id  uuid        NOT NULL,
    parent_id  uuid        REFERENCES staff_refresh_tokens (id) ON DELETE CASCADE,
    rotated_at timestamptz,
    revoked_at timestamptz,
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX staff_refresh_tokens_family_id_idx ON staff_refresh_tokens (family_id);
CREATE INDEX staff_refresh_tokens_staff_id_idx ON staff_refresh_tokens (staff_id);

-- auth_app changes a staff member's password, roles, branch and status, and
-- nothing else: not their email, not their name, and it never deletes them.
REVOKE UPDATE, DELETE ON staff FROM auth_app;
GRANT UPDATE (password_hash, roles, branch_id, status, must_change_password, updated_at)
    ON staff TO auth_app;

-- Who changed which staff member, and how. Rows are only ever added.
CREATE TABLE audit_log (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    at         timestamptz NOT NULL DEFAULT now(),
    actor      text        NOT NULL, -- who: a staff member's ID
    action     text        NOT NULL, -- what, like staff.create
    target     text        NOT NULL, -- to whom: a staff member's ID
    details    jsonb       NOT NULL DEFAULT '{}',
    client     text        NOT NULL DEFAULT '',
    request_id text        NOT NULL DEFAULT '',
    trace_id   text        NOT NULL DEFAULT ''
);
REVOKE ALL ON audit_log FROM auth_app;
GRANT INSERT ON audit_log TO auth_app;

-- Reviewing transfers is a job for staff now. Customers have no roles at all.
ALTER TABLE users DROP COLUMN roles;

COMMIT;
