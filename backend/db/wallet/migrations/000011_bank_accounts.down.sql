BEGIN;
ALTER TABLE transactions DROP COLUMN idempotency_key;
DROP INDEX accounts_wallet_owner_currency_idx;
CREATE UNIQUE INDEX accounts_wallet_owner_currency_idx
    ON accounts (owner_id, currency) WHERE kind = 'wallet';
ALTER TABLE accounts DROP COLUMN bank_account;
COMMIT;
