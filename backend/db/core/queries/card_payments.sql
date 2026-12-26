-- name: InsertCardPayment :one
INSERT INTO card_payments (network_ref, kind, parent_id, card_id, account_id, customer_id, merchant, merchant_id,
    country, entry, shop_amount, shop_currency, amount, fx_fee, currency, status, reason, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)
RETURNING *;

-- name: GetCardPayment :one
SELECT * FROM card_payments WHERE id = $1;

-- name: GetCardPaymentByRef :one
SELECT * FROM card_payments WHERE network_ref = $1;

-- name: GetCardPaymentByRefForUpdate :one
SELECT * FROM card_payments WHERE network_ref = $1 FOR UPDATE;

-- name: MarkCardPaymentHeld :one
UPDATE card_payments SET status = 'held', hold_tx_id = $2
WHERE id = $1 AND status = 'holding'
RETURNING *;

-- name: MarkCardPaymentDeclined :one
UPDATE card_payments SET status = 'declined', reason = $2, finished_at = now()
WHERE id = $1 AND status = 'holding'
RETURNING *;

-- name: ReleaseCardPayment :one
-- Give a hold back: reversed by the network, never settled, or never
-- confirmed to it.
UPDATE card_payments SET status = 'releasing', reason = $2
WHERE id = $1 AND status = 'held'
RETURNING *;

-- name: CaptureCardPayment :one
UPDATE card_payments SET status = 'settling', captured = $2
WHERE id = $1 AND status = 'held'
RETURNING *;

-- name: FinishCardPayment :one
-- Posted: settling becomes settled, releasing released, refunding refunded.
UPDATE card_payments SET status = CASE status
        WHEN 'settling' THEN 'settled' WHEN 'releasing' THEN 'released' ELSE 'refunded' END,
    settle_tx_id = $2, finished_at = now()
WHERE id = $1 AND status IN ('settling', 'releasing', 'refunding')
RETURNING *;

-- name: AddCardRefund :one
-- Count a refund against its payment: never more than was settled.
UPDATE card_payments SET refunded = refunded + sqlc.arg(amount)::bigint
WHERE id = sqlc.arg(id) AND status = 'settled' AND refunded + sqlc.arg(amount)::bigint <= captured
RETURNING *;

-- name: ExpireCardHolds :many
UPDATE card_payments SET status = 'releasing', reason = 'not_settled'
WHERE status = 'held' AND expires_at <= $1
RETURNING *;

-- name: UnfinishedCardPayments :many
SELECT * FROM card_payments
WHERE status IN ('holding', 'settling', 'releasing', 'refunding') AND created_at < $1
ORDER BY seq
LIMIT 100;

-- name: CardActivity :many
SELECT * FROM card_payments WHERE card_id = $1 ORDER BY seq DESC LIMIT 30;

-- name: CardSpentToday :one
-- What an account's cards spent today, in Dar es Salaam: held, or settled
-- with its fee. Refunds don't give limit back.
SELECT coalesce(sum(CASE WHEN status = 'settled' THEN captured + fx_fee ELSE amount END), 0)::bigint FROM card_payments
WHERE account_id = $1 AND kind = 'purchase'
  AND status IN ('holding', 'held', 'settling', 'settled')
  AND created_at >= date_trunc('day', now() AT TIME ZONE 'Africa/Dar_es_Salaam') AT TIME ZONE 'Africa/Dar_es_Salaam';

-- name: PendingCardHolds :many
-- Which of these ledger transactions are card holds not yet settled.
SELECT hold_tx_id::uuid FROM card_payments
WHERE hold_tx_id = ANY(sqlc.arg(tx_ids)::uuid[]) AND status IN ('held', 'settling');
