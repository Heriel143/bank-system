BEGIN;

-- Customers sign in with a 4-digit PIN, on a phone BOT trusts. A customer who
-- signed up in the app has no password: their PIN is all they type.
ALTER TABLE users ALTER COLUMN password_hash DROP NOT NULL;

-- A customer's PIN. argon2id, like passwords: never the PIN itself.
CREATE TABLE customer_pins (
    user_id    uuid        PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    pin_hash   text        NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- The phones a customer has trusted. The app keeps a random secret; we keep
-- only its SHA-256, so a leaked table holds no working secrets.
CREATE TABLE devices (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    secret_hash   bytea       NOT NULL UNIQUE,
    name          text        NOT NULL DEFAULT '' CHECK (length(name) <= 100),
    -- wrong PINs in a row: on the fifth, the phone stops being trusted
    failed_pins   integer     NOT NULL DEFAULT 0 CHECK (failed_pins BETWEEN 0 AND 5),
    created_at    timestamptz NOT NULL DEFAULT now(),
    last_used_at  timestamptz NOT NULL DEFAULT now(),
    revoked_at    timestamptz,
    revoke_reason text        CHECK (revoke_reason IN ('wrong_pins', 'signed_out', 'pin_reset', 'expired', 'staff')),
    CHECK ((revoked_at IS NULL) = (revoke_reason IS NULL))
);
CREATE INDEX devices_user_id_idx ON devices (user_id);

-- An SMS code, sent to check a phone before we trust it, or before a PIN reset.
CREATE TABLE phone_challenges (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    purpose      text        NOT NULL CHECK (purpose IN ('trust_phone', 'reset_pin')),
    code_hash    bytea       NOT NULL, -- SHA-256 of the code, with the challenge's ID
    tries        integer     NOT NULL DEFAULT 0 CHECK (tries BETWEEN 0 AND 5),
    expires_at   timestamptz NOT NULL,
    -- after the right code: a one-time token for the last step
    token_hash   bytea       UNIQUE,
    verified_at  timestamptz,
    used_at      timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX phone_challenges_user_id_created_idx ON phone_challenges (user_id, created_at);

-- Nothing here is ever deleted by the service.
REVOKE DELETE ON customer_pins, devices, phone_challenges FROM auth_app;

-- The customer's own actions go in the audit log too. Customers have no staff
-- row, so actor is their user ID; the column was always free text.

COMMIT;
