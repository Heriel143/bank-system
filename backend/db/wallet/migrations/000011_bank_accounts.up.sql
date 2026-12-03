BEGIN;

-- The bank's own accounts, opened through the ledger API by the core service:
-- customers' savings and current accounts, and the cash in vaults and tills.
-- A customer may hold several in one currency, so the course's rule, one
-- wallet per owner and currency, now holds only for wallets it opens itself.
ALTER TABLE accounts ADD COLUMN bank_account boolean NOT NULL DEFAULT false;
DROP INDEX accounts_wallet_owner_currency_idx;
CREATE UNIQUE INDEX accounts_wallet_owner_currency_idx
    ON accounts (owner_id, currency) WHERE kind = 'wallet' AND NOT bank_account;

-- Tanzanian shillings: a settlement account to fund them, and a holds
-- account for transfer sagas, like every other currency.
INSERT INTO accounts (kind, name, currency, normal_balance) VALUES
    ('system', 'settlement', 'TZS', 'debit'),
    ('system', 'holds', 'TZS', 'credit')
ON CONFLICT (name, currency) WHERE kind = 'system' DO NOTHING;

-- A posting from another service carries the caller's key: the same key
-- again returns the first transaction, and posts nothing.
ALTER TABLE transactions ADD COLUMN idempotency_key text UNIQUE
    CHECK (idempotency_key IS NULL OR length(idempotency_key) BETWEEN 1 AND 100);

COMMIT;
