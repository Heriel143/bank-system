-- name: InsertCard :one
INSERT INTO cards (customer_id, account_id, client_key, kind, vault_token, last4, exp_month, exp_year,
    status, branch_id, ready_on, fee, fee_tx_id, replaces)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
RETURNING *;

-- name: GetCard :one
SELECT * FROM cards WHERE id = $1;

-- name: GetCardForUpdate :one
SELECT * FROM cards WHERE id = $1 FOR UPDATE;

-- name: GetCardByKey :one
SELECT * FROM cards WHERE customer_id = $1 AND client_key = $2;

-- name: GetCardByToken :one
SELECT * FROM cards WHERE vault_token = $1;

-- name: CustomerCards :many
-- Live cards first, then the closed ones of the last 90 days.
SELECT * FROM cards
WHERE customer_id = $1 AND (closed_at IS NULL OR closed_at > now() - interval '90 days')
ORDER BY closed_at IS NOT NULL, seq DESC;

-- name: LiveCardOfKind :one
SELECT * FROM cards WHERE account_id = $1 AND kind = $2 AND status NOT IN ('cancelled', 'expired');

-- name: SetCardControls :one
UPDATE cards SET frozen = $2, online = $3, contactless = $4, abroad = $5, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: ActivateCard :one
UPDATE cards SET status = 'active', pin_set = true, pin_blocked = false, updated_at = now()
WHERE id = $1 AND status = 'ready'
RETURNING *;

-- name: SetCardPIN :one
UPDATE cards SET pin_set = true, pin_blocked = false, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: SetCardPINBlocked :exec
UPDATE cards SET pin_blocked = $2, updated_at = now() WHERE id = $1;

-- name: CloseCard :one
UPDATE cards SET status = $2, closed_at = now(), updated_at = now()
WHERE id = $1 AND status NOT IN ('cancelled', 'expired')
RETURNING *;

-- name: DeliverCards :many
-- Physical cards that have reached their branch by date.
UPDATE cards SET status = 'ready', updated_at = now()
WHERE status = 'ordered' AND ready_on <= $1
RETURNING *;

-- name: ExpiringCards :many
-- Cards past their expiry: the last day of the month on the card.
SELECT * FROM cards
WHERE status NOT IN ('cancelled', 'expired')
  AND make_date(exp_year, exp_month, 1) + interval '1 month' <= sqlc.arg(as_of)::date;
