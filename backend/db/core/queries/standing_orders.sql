-- name: InsertStandingOrder :one
INSERT INTO standing_orders (
    customer_id, user_id, client_key, from_account_id, kind, target, target_name, reference, payee_name,
    amount, currency, note, frequency, day, start_date, end_date, next_run
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17
) RETURNING *;

-- name: GetStandingOrder :one
SELECT * FROM standing_orders WHERE id = $1;

-- name: GetStandingOrderByKey :one
SELECT * FROM standing_orders WHERE customer_id = $1 AND client_key = $2;

-- name: CustomerStandingOrders :many
-- Live ones first, then the rest, newest first.
SELECT * FROM standing_orders WHERE customer_id = $1
ORDER BY (status IN ('active', 'paused')) DESC, created_at DESC
LIMIT 50;

-- name: CountLiveStandingOrders :one
SELECT count(*) FROM standing_orders WHERE customer_id = $1 AND status IN ('active', 'paused');

-- name: DueStandingOrders :many
SELECT * FROM standing_orders WHERE status = 'active' AND next_run <= sqlc.arg(today)::date
ORDER BY next_run, seq LIMIT 500;

-- name: SetStandingOrderStatus :one
-- Pause, resume or cancel; resuming starts the count of failures again,
-- and picks the next date from today.
UPDATE standing_orders SET status = sqlc.arg(status),
    failures = CASE WHEN sqlc.arg(status) = 'active' THEN 0 ELSE failures END,
    next_run = CASE WHEN sqlc.arg(status) = 'active' THEN sqlc.arg(next_run)::date ELSE next_run END,
    updated_at = now()
WHERE id = $1 AND status = ANY(sqlc.arg(from_statuses)::text[])
RETURNING *;

-- name: InsertStandingOrderRun :one
-- The first answer for an order and date stands: a rerun records nothing.
INSERT INTO standing_order_runs (order_id, run_date, result, transfer_id, payment_id, reason)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (order_id, run_date) DO NOTHING
RETURNING *;

-- name: AdvanceStandingOrder :one
-- After a run: the next date, the failures in a row, and paused or ended
-- when that's due. Only from the date that ran: a second replica changes
-- nothing.
UPDATE standing_orders SET next_run = sqlc.arg(next_run), failures = sqlc.arg(failures), status = sqlc.arg(status),
    last_run_at = now(), last_result = sqlc.arg(last_result), updated_at = now()
WHERE id = sqlc.arg(id) AND next_run = sqlc.arg(ran)::date AND status = 'active'
RETURNING *;

-- name: StandingOrderRuns :many
SELECT * FROM standing_order_runs WHERE order_id = $1 ORDER BY run_date DESC LIMIT 12;
