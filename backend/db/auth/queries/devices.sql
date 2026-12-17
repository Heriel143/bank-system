-- name: CreateCustomerUser :one
-- A customer who signs up in the app: an email, and no password.
INSERT INTO users (email, password_hash)
VALUES ($1, NULL)
RETURNING *;

-- name: SetCustomerPIN :exec
INSERT INTO customer_pins (user_id, pin_hash)
VALUES ($1, $2)
ON CONFLICT (user_id) DO UPDATE SET pin_hash = excluded.pin_hash, updated_at = now();

-- name: GetCustomerPIN :one
SELECT pin_hash FROM customer_pins
WHERE user_id = $1;

-- name: CreateDevice :one
INSERT INTO devices (user_id, secret_hash, name)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetDeviceForUpdate :one
SELECT * FROM devices
WHERE id = $1
FOR UPDATE;

-- name: TouchDevice :exec
-- A right PIN: the count of wrong ones starts again.
UPDATE devices SET failed_pins = 0, last_used_at = now()
WHERE id = $1;

-- name: CountWrongPIN :one
UPDATE devices SET failed_pins = failed_pins + 1
WHERE id = $1
RETURNING failed_pins;

-- name: RevokeDevice :execrows
UPDATE devices SET revoked_at = now(), revoke_reason = sqlc.arg(reason)
WHERE id = sqlc.arg(id) AND revoked_at IS NULL;

-- name: RevokeUserDevices :execrows
UPDATE devices SET revoked_at = now(), revoke_reason = sqlc.arg(reason)
WHERE user_id = sqlc.arg(user_id) AND revoked_at IS NULL;

-- name: ListUserDevices :many
SELECT * FROM devices
WHERE user_id = $1 AND revoked_at IS NULL
ORDER BY last_used_at DESC;

-- name: CreatePhoneChallenge :one
INSERT INTO phone_challenges (user_id, purpose, code_hash, expires_at)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: CountRecentChallenges :one
SELECT count(*) FROM phone_challenges
WHERE user_id = $1 AND created_at > $2;

-- name: LastChallengeAt :one
SELECT coalesce(max(created_at), '1970-01-01T00:00:00Z'::timestamptz)::timestamptz FROM phone_challenges
WHERE user_id = $1;

-- name: GetPhoneChallengeForUpdate :one
SELECT * FROM phone_challenges
WHERE id = $1
FOR UPDATE;

-- name: CountChallengeTry :exec
UPDATE phone_challenges SET tries = tries + 1
WHERE id = $1;

-- name: VerifyPhoneChallenge :exec
UPDATE phone_challenges SET verified_at = now(), token_hash = $2
WHERE id = $1;

-- name: GetChallengeByTokenForUpdate :one
SELECT * FROM phone_challenges
WHERE token_hash = $1
FOR UPDATE;

-- name: UsePhoneChallenge :exec
UPDATE phone_challenges SET used_at = now()
WHERE id = $1;

-- name: SetDeviceBiometric :execrows
-- NULL turns fingerprint sign-in off on this phone.
UPDATE devices SET biometric_hash = sqlc.narg(biometric_hash)
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id) AND revoked_at IS NULL;
