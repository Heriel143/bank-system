-- name: ListProducts :many
SELECT * FROM account_products
WHERE status = 'active'
ORDER BY code;

-- name: GetProduct :one
SELECT * FROM account_products
WHERE id = $1;

-- name: GetCurrency :one
SELECT * FROM currencies
WHERE code = $1;

-- name: NextAccountSeq :one
SELECT nextval('account_number_seq')::bigint;

-- name: CreateAccount :one
INSERT INTO accounts (
    account_number, customer_id, product_id, branch_id, currency, ledger_account_id, opened_by, opened_channel
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: GetAccount :one
SELECT * FROM accounts
WHERE id = $1;

-- name: GetAccountForUpdate :one
-- Locks an account's row: its cash movements and status changes take turns.
SELECT * FROM accounts
WHERE id = $1
FOR UPDATE;

-- name: GetAccountByNumber :one
SELECT * FROM accounts
WHERE account_number = $1;

-- name: ListAccountsByCustomer :many
SELECT * FROM accounts
WHERE customer_id = $1
ORDER BY seq;

-- name: SetAccountStatus :one
UPDATE accounts
SET status = sqlc.arg(status),
    closed_at = CASE WHEN sqlc.arg(status) = 'closed' THEN now() ELSE NULL END
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: InsertVault :exec
INSERT INTO vaults (branch_id, currency, ledger_account_id)
VALUES ($1, $2, $3)
ON CONFLICT DO NOTHING;

-- name: GetVault :one
SELECT * FROM vaults
WHERE branch_id = $1 AND currency = $2;

-- name: ListVaults :many
-- Every vault, or one branch's.
SELECT * FROM vaults
WHERE sqlc.narg(branch_id)::uuid IS NULL OR branch_id = sqlc.narg(branch_id)::uuid
ORDER BY branch_id, currency;
