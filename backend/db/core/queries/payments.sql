-- name: InsertPayment :one
INSERT INTO payments (customer_id, client_key, kind, from_account_id, amount, fee, currency,
    target, target_name, reference, payee_name, description, status, risk_reasons)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, 'posting', $13)
RETURNING *;

-- name: GetPayment :one
SELECT * FROM payments WHERE id = $1;

-- name: GetPaymentByKey :one
SELECT * FROM payments WHERE customer_id = $1 AND client_key = $2;

-- name: MarkPaymentSending :one
UPDATE payments SET status = 'sending', ledger_tx_id = $2
WHERE id = $1 AND status = 'posting'
RETURNING *;

-- name: MarkPaymentFailed :one
UPDATE payments SET status = 'failed', failure_reason = $2, finished_at = now()
WHERE id = $1 AND status = 'posting'
RETURNING *;

-- name: MarkPaymentSent :one
UPDATE payments SET status = 'sent', receipt = $2, token = $3,
    payee_name = CASE WHEN payee_name = '' THEN sqlc.arg(payee_name)::text ELSE payee_name END,
    sent_at = now(), finished_at = now()
WHERE id = $1 AND status = 'sending'
RETURNING *;

-- name: MarkPaymentRefunding :one
UPDATE payments SET status = 'refunding', failure_reason = $2
WHERE id = $1 AND status = 'sending'
RETURNING *;

-- name: MarkPaymentRefunded :one
UPDATE payments SET status = 'refunded', refund_tx_id = $2, finished_at = now()
WHERE id = $1 AND status = 'refunding'
RETURNING *;

-- name: UnfinishedPayments :many
-- Payments some step of which didn't finish: by a crash, a ledger or a rail
-- out of reach.
SELECT * FROM payments
WHERE status IN ('posting', 'sending', 'refunding') AND created_at < sqlc.arg(before)::timestamptz
ORDER BY seq
LIMIT 100;

-- name: CustomerPayments :many
SELECT * FROM payments
WHERE customer_id = sqlc.arg(customer_id) AND seq < sqlc.arg(before)
ORDER BY seq DESC
LIMIT sqlc.arg(page_size);

-- name: PaidToday :many
-- Money paid out of an account today, in Dar es Salaam, by kind: anything
-- not failed or given back.
SELECT kind, coalesce(sum(amount), 0)::bigint AS total FROM payments
WHERE from_account_id = $1
  AND status IN ('posting', 'sending', 'sent', 'refunding')
  AND created_at >= date_trunc('day', now() AT TIME ZONE 'Africa/Dar_es_Salaam') AT TIME ZONE 'Africa/Dar_es_Salaam'
GROUP BY kind;

-- name: PaidPayeeBefore :one
-- Whether a customer has paid this payee before: a new payee is a risk signal.
SELECT EXISTS (
    SELECT 1 FROM payments
    WHERE customer_id = $1 AND target = $2 AND reference = $3 AND status = 'sent'
);

-- name: AccountLimits :many
SELECT * FROM customer_limits WHERE account_id = $1;

-- name: SetAccountLimit :exec
INSERT INTO customer_limits (account_id, channel, daily_limit) VALUES ($1, $2, $3)
ON CONFLICT (account_id, channel) DO UPDATE SET daily_limit = excluded.daily_limit, updated_at = now();
