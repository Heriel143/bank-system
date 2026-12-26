-- name: InsertMoneyRequest :one
INSERT INTO money_requests (requester_customer_id, to_account_id, payer_customer_id, amount, currency, note, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: GetMoneyRequest :one
SELECT * FROM money_requests
WHERE id = $1;

-- name: CustomerMoneyRequests :many
-- Asked of the customer and by them, newest first.
SELECT * FROM money_requests
WHERE requester_customer_id = sqlc.arg(customer_id) OR payer_customer_id = sqlc.arg(customer_id)
ORDER BY seq DESC
LIMIT sqlc.arg(row_limit);

-- name: CountPendingMoneyRequests :one
SELECT count(*) FROM money_requests
WHERE requester_customer_id = $1 AND status = 'pending' AND expires_at > now();

-- name: SetMoneyRequestStatus :one
-- Declined by the payer or cancelled by the requester: only while pending.
UPDATE money_requests
SET status = sqlc.arg(status), updated_at = now()
WHERE id = sqlc.arg(id) AND status = 'pending'
RETURNING *;

-- name: ClaimMoneyRequest :one
-- A transfer pays the request: it must be pending, unexpired, asked of this
-- customer, into this account, for this amount.
UPDATE money_requests
SET status = 'paying', transfer_id = sqlc.arg(transfer_id), updated_at = now()
WHERE id = sqlc.arg(id) AND status = 'pending' AND expires_at > now()
  AND payer_customer_id = sqlc.arg(payer_customer_id) AND to_account_id = sqlc.arg(to_account_id)
  AND amount = sqlc.arg(amount)
RETURNING *;

-- name: SettleMoneyRequest :one
-- The transfer posted.
UPDATE money_requests
SET status = 'paid', updated_at = now()
WHERE transfer_id = $1 AND status = 'paying'
RETURNING *;

-- name: ReopenMoneyRequest :one
-- The transfer failed or was rejected: the request may be paid again.
UPDATE money_requests
SET status = 'pending', transfer_id = NULL, updated_at = now()
WHERE transfer_id = $1 AND status = 'paying'
RETURNING *;

-- name: ExpireMoneyRequests :many
UPDATE money_requests
SET status = 'expired', updated_at = now()
WHERE status = 'pending' AND expires_at <= $1
RETURNING *;
