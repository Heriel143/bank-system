-- name: InsertCard :exec
INSERT INTO cards (token, kind, pan_sealed, pan_hash, last4, exp_month, exp_year)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: GetCard :one
SELECT * FROM cards WHERE token = $1;

-- name: GetCardForUpdate :one
SELECT * FROM cards WHERE token = $1 FOR UPDATE;

-- name: CardByHash :one
SELECT * FROM cards WHERE pan_hash = $1;

-- name: SetPIN :exec
UPDATE cards SET pin_hash = $2, pin_tries = 0, pin_blocked = false WHERE token = $1;

-- name: SetPINTries :exec
UPDATE cards SET pin_tries = $2, pin_blocked = $3 WHERE token = $1;

-- name: CloseCard :exec
UPDATE cards SET pan_sealed = NULL, pin_hash = NULL, closed_at = now()
WHERE token = $1 AND closed_at IS NULL;

-- name: LogAccess :exec
INSERT INTO access_log (token, action, ok) VALUES ($1, $2, $3);

-- name: CountAccess :one
SELECT count(*) FROM access_log WHERE token = $1 AND action = $2;
