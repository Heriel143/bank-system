-- name: InsertWithdrawal :one
INSERT INTO withdrawals (id, customer_id, client_key, account_id, place, amount, fee, currency, code_hash, expires_at, status)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, 'holding')
RETURNING *;

-- name: GetWithdrawal :one
SELECT * FROM withdrawals WHERE id = $1;

-- name: GetWithdrawalByKey :one
SELECT * FROM withdrawals WHERE customer_id = $1 AND client_key = $2;

-- name: MarkWithdrawalOpen :one
UPDATE withdrawals SET status = 'open', ledger_tx_id = $2
WHERE id = $1 AND status = 'holding'
RETURNING *;

-- name: MarkWithdrawalFailed :one
UPDATE withdrawals SET status = 'failed', failure_reason = $2, finished_at = now()
WHERE id = $1 AND status = 'holding'
RETURNING *;

-- name: ClaimWithdrawal :one
-- An agent takes an open code that hasn't expired: only one of a payout, a
-- cancel and an expiry can win it.
UPDATE withdrawals SET status = 'paying', used_by = $2, used_by_name = $3
WHERE id = $1 AND status = 'open' AND expires_at > now()
RETURNING *;

-- name: CancelWithdrawal :one
UPDATE withdrawals SET status = 'cancelling', failure_reason = $2
WHERE id = $1 AND status = 'open'
RETURNING *;

-- name: ExpireWithdrawals :many
-- Codes not used in time: their money goes back.
UPDATE withdrawals SET status = 'expiring'
WHERE status = 'open' AND expires_at <= sqlc.arg(now)::timestamptz
RETURNING *;

-- name: MarkWithdrawalSettled :one
-- The payout, or the money given back, is in the ledger.
UPDATE withdrawals SET
    status = CASE status WHEN 'paying' THEN 'used' WHEN 'cancelling' THEN 'cancelled' ELSE 'expired' END,
    settle_tx_id = $2, finished_at = now()
WHERE id = $1 AND status IN ('paying', 'cancelling', 'expiring')
RETURNING *;

-- name: OpenWithdrawalsForCustomer :many
-- A customer's codes still waiting, for a payout: the newest first.
SELECT * FROM withdrawals
WHERE customer_id = $1 AND status = 'open' AND expires_at > now()
ORDER BY seq DESC;

-- name: CountLiveWithdrawals :one
SELECT count(*) FROM withdrawals
WHERE customer_id = $1 AND status IN ('holding', 'open') AND expires_at > now();

-- name: CustomerWithdrawals :many
SELECT * FROM withdrawals
WHERE customer_id = $1
ORDER BY seq DESC
LIMIT 20;

-- name: UnfinishedWithdrawals :many
-- A hold, payout or return some step of which didn't finish.
SELECT * FROM withdrawals
WHERE status IN ('holding', 'paying', 'cancelling', 'expiring') AND created_at < sqlc.arg(before)::timestamptz
ORDER BY seq
LIMIT 100;

-- name: CardlessToday :one
-- Cash taken out without a card today, in Dar es Salaam, or held for it.
SELECT coalesce(sum(amount), 0)::bigint FROM withdrawals
WHERE account_id = $1
  AND status IN ('holding', 'open', 'paying', 'used')
  AND created_at >= date_trunc('day', now() AT TIME ZONE 'Africa/Dar_es_Salaam') AT TIME ZONE 'Africa/Dar_es_Salaam';

-- name: RecordWithdrawalMiss :one
-- A wrong code for this phone; how many in the last half hour, this one too.
WITH added AS (INSERT INTO withdrawal_misses (phone) VALUES ($1) RETURNING at)
SELECT (SELECT count(*) FROM withdrawal_misses m WHERE m.phone = $1 AND m.at > now() - interval '30 minutes') + 1;

-- name: PruneWithdrawalMisses :exec
DELETE FROM withdrawal_misses WHERE at < now() - interval '1 day';

-- name: GetCustomerByPhone :one
SELECT * FROM customers WHERE phone = $1;
