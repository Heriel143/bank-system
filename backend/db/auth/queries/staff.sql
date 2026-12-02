-- name: CreateStaff :one
INSERT INTO staff (email, password_hash, full_name, roles, branch_id, must_change_password)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: GetStaff :one
SELECT * FROM staff
WHERE id = $1;

-- name: GetStaffForUpdate :one
-- Locks the row: two admins changing the same person take turns.
SELECT * FROM staff
WHERE id = $1
FOR UPDATE;

-- name: GetStaffByEmail :one
SELECT * FROM staff
WHERE email = $1;

-- name: ListStaff :many
-- Five hundred employees fit on one page; the staff portal filters them.
SELECT * FROM staff
ORDER BY full_name, id;

-- name: UpdateStaff :one
UPDATE staff
SET roles = $2, branch_id = $3, status = $4, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: SetStaffPassword :exec
UPDATE staff
SET password_hash = $2, must_change_password = $3, updated_at = now()
WHERE id = $1;

-- name: CreateStaffRefreshToken :exec
INSERT INTO staff_refresh_tokens (staff_id, token_hash, family_id, parent_id, expires_at)
VALUES ($1, $2, $3, $4, $5);

-- name: GetStaffRefreshTokenForUpdate :one
SELECT * FROM staff_refresh_tokens
WHERE token_hash = $1
FOR UPDATE;

-- name: RotateStaffRefreshToken :exec
UPDATE staff_refresh_tokens SET rotated_at = now()
WHERE id = $1;

-- name: RevokeStaffFamily :execrows
UPDATE staff_refresh_tokens SET revoked_at = now()
WHERE family_id = $1 AND revoked_at IS NULL;

-- name: RevokeStaffFamilyOf :execrows
UPDATE staff_refresh_tokens SET revoked_at = now()
WHERE revoked_at IS NULL
  AND family_id = (SELECT t.family_id FROM staff_refresh_tokens t WHERE t.token_hash = $1);

-- name: RevokeStaffSessions :execrows
-- Every session a staff member has: when they're disabled, or their password changes.
UPDATE staff_refresh_tokens SET revoked_at = now()
WHERE staff_id = $1 AND revoked_at IS NULL;
