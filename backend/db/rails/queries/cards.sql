-- name: ListCardShops :many
SELECT * FROM card_shops ORDER BY kind DESC, name;

-- name: GetCardShop :one
SELECT * FROM card_shops WHERE id = $1;

-- name: InsertCardTransaction :one
INSERT INTO card_transactions (network_ref, shop_id, last4, entry, amount, currency, status, reason, auto_settle)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: GetCardTransaction :one
SELECT * FROM card_transactions WHERE network_ref = $1;

-- name: SettleCardTransaction :one
UPDATE card_transactions SET status = 'settled', settled = $2, settled_at = now()
WHERE network_ref = $1 AND status = 'approved'
RETURNING *;

-- name: ReverseCardTransaction :one
UPDATE card_transactions SET status = 'reversed'
WHERE network_ref = $1 AND status = 'approved'
RETURNING *;

-- name: AddCardRefund :one
UPDATE card_transactions SET refunded = refunded + sqlc.arg(amount)::bigint, refunds = refunds + 1
WHERE network_ref = sqlc.arg(network_ref) AND status = 'settled'
RETURNING *;

-- name: DueCardTransactions :many
SELECT * FROM card_transactions
WHERE status = 'approved' AND auto_settle AND created_at <= $1
ORDER BY created_at
LIMIT 50;

-- name: RecentCardTransactions :many
SELECT t.*, s.name AS shop_name FROM card_transactions t JOIN card_shops s ON s.id = t.shop_id
ORDER BY t.created_at DESC
LIMIT 15;
