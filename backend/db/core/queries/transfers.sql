-- name: InsertTransfer :one
INSERT INTO transfers (
    customer_id, client_key, from_account_id, to_account_id, amount, fee, currency, note, status, risk_reasons
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
RETURNING *;

-- name: GetTransfer :one
SELECT * FROM transfers
WHERE id = $1;

-- name: GetTransferForUpdate :one
SELECT * FROM transfers
WHERE id = $1
FOR UPDATE;

-- name: GetTransferByKey :one
SELECT * FROM transfers
WHERE customer_id = $1 AND client_key = $2;

-- name: DecideTransfer :one
-- A reviewer's decision: approved goes on to posting, or rejected stops it.
UPDATE transfers
SET status = $2, reviewer_staff_id = $3, decision_reason = $4, decided_at = now()
WHERE id = $1 AND status = 'pending_review'
RETURNING *;

-- name: MarkTransferPosted :one
UPDATE transfers
SET status = 'posted', ledger_tx_id = $2, posted_at = now()
WHERE id = $1 AND status = 'posting'
RETURNING *;

-- name: MarkTransferFailed :one
UPDATE transfers
SET status = 'failed', failure_reason = $2
WHERE id = $1 AND status = 'posting'
RETURNING *;

-- name: StuckTransfers :many
SELECT * FROM transfers
WHERE status = 'posting' AND created_at < sqlc.arg(before)::timestamptz
ORDER BY seq
LIMIT 100;

-- name: TransferredToday :one
-- Money sent out of an account today, in Dar es Salaam, or on its way out.
SELECT coalesce(sum(amount), 0)::bigint FROM transfers
WHERE from_account_id = $1
  AND status IN ('pending_review', 'posting', 'posted')
  AND created_at >= date_trunc('day', now() AT TIME ZONE 'Africa/Dar_es_Salaam') AT TIME ZONE 'Africa/Dar_es_Salaam';

-- name: PaidBefore :one
-- Whether a customer has paid this account before: a new recipient is a risk signal.
SELECT EXISTS (
    SELECT 1 FROM transfers
    WHERE customer_id = $1 AND to_account_id = $2 AND status = 'posted'
)::bool;

-- name: PendingTransferReviews :many
SELECT * FROM transfers
WHERE status = 'pending_review'
ORDER BY seq;

-- name: CustomerTransfers :many
-- A customer's transfers, sent or received, newest first, one page at a time.
SELECT t.* FROM transfers t
WHERE (t.customer_id = sqlc.arg(customer_id)::uuid
       OR t.to_account_id IN (SELECT a.id FROM accounts a WHERE a.customer_id = sqlc.arg(customer_id)::uuid))
  AND t.seq < sqlc.arg(before)::bigint
ORDER BY t.seq DESC
LIMIT sqlc.arg(page_size)::int;

-- name: TouchAccount :exec
-- The customer moved money themselves: not dormant.
UPDATE accounts SET last_activity_at = now()
WHERE id = $1;

-- name: ListBeneficiaries :many
SELECT b.id, b.nickname, b.created_at, a.id AS account_id, a.account_number, a.currency, a.status,
       c.first_name, c.last_name
FROM beneficiaries b
JOIN accounts a ON a.id = b.account_id
JOIN customers c ON c.id = a.customer_id
WHERE b.customer_id = $1
ORDER BY b.nickname, b.id;

-- name: InsertBeneficiary :one
INSERT INTO beneficiaries (customer_id, account_id, nickname)
VALUES ($1, $2, $3)
RETURNING *;

-- name: DeleteBeneficiary :execrows
DELETE FROM beneficiaries
WHERE id = $1 AND customer_id = $2;
