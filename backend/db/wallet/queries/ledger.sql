-- name: CreateTransaction :one
INSERT INTO transactions (description)
VALUES ($1)
RETURNING *;

-- name: CreateEntry :one
INSERT INTO entries (transaction_id, account_id, direction, amount, currency, memo)
VALUES ($1, $2, $3, $4, $5, sqlc.narg(memo))
RETURNING *;

-- name: ListEntriesByAccount :many
-- Newest first, one page at a time: pass the last id you saw as before_id.
SELECT * FROM entries
WHERE account_id = @account_id
  AND id < @before_id
ORDER BY id DESC
LIMIT @page_size;

-- name: BalanceBefore :one
-- An account's balance from its entries before a moment: a statement's
-- opening balance.
SELECT coalesce(sum(CASE WHEN e.direction = a.normal_balance THEN e.amount ELSE -e.amount END), 0)::bigint
FROM entries e
JOIN accounts a ON a.id = e.account_id
WHERE e.account_id = @account_id AND e.created_at < @before;

-- name: StatementPage :many
-- A page of an account's entries posted before until, oldest first, after the
-- entry at (after_at, after_id): keyset pagination, in the order of the index
-- on (account_id, created_at, id), as fast for the last page as the first.
-- The first page starts after (since, 0).
SELECT e.id, e.created_at, e.transaction_id, coalesce(e.memo, t.description)::text AS description, e.direction, e.amount
FROM entries e
JOIN transactions t ON t.id = e.transaction_id
WHERE e.account_id = @account_id
  AND (e.created_at, e.id) > (@after_at::timestamptz, @after_id::bigint)
  AND e.created_at < @until
ORDER BY e.created_at, e.id
LIMIT @page_size;

-- name: TrialBalance :many
-- Every ledger account's debits and credits before a moment, with customer
-- wallets as one account, and a total per currency, where the two must match.
SELECT currency, coalesce(account, 'total')::text AS account,
       sum(debit)::bigint AS debits, sum(credit)::bigint AS credits
FROM (
    SELECT a.currency, CASE a.kind WHEN 'wallet' THEN 'customer wallets' ELSE a.name END AS account,
           CASE e.direction WHEN 'debit' THEN e.amount ELSE 0 END AS debit,
           CASE e.direction WHEN 'credit' THEN e.amount ELSE 0 END AS credit
    FROM entries e
    JOIN accounts a ON a.id = e.account_id
    WHERE e.created_at < @before
) AS lines
GROUP BY currency, ROLLUP (account)
ORDER BY currency, account IS NULL, account;

-- name: CreateKeyedTransaction :one
-- A transaction posted for another service, under its idempotency key.
INSERT INTO transactions (description, idempotency_key)
VALUES ($1, $2)
RETURNING *;

-- name: GetTransactionByKey :one
SELECT * FROM transactions
WHERE idempotency_key = $1;

-- name: ListEntriesByTransaction :many
SELECT * FROM entries
WHERE transaction_id = $1
ORDER BY id;

-- name: ListAccountActivity :many
-- An account's entries with their transactions' descriptions, newest first,
-- one page at a time: what a customer's transaction history shows.
SELECT e.id, e.transaction_id, e.account_id, e.direction, e.amount, e.currency, e.created_at,
       coalesce(e.memo, t.description)::text AS description
FROM entries e
JOIN transactions t ON t.id = e.transaction_id
WHERE e.account_id = @account_id
  AND e.id < @before_id
ORDER BY e.id DESC
LIMIT @page_size;
