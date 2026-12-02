-- name: ListBranches :many
SELECT * FROM branches
ORDER BY code;

-- name: ListOpenBranches :many
SELECT * FROM branches
WHERE status = 'open'
ORDER BY code;

-- name: GetBranch :one
SELECT * FROM branches
WHERE id = $1;

-- name: GetBranchForUpdate :one
SELECT * FROM branches
WHERE id = $1
FOR UPDATE;

-- name: CreateBranch :one
INSERT INTO branches (code, name, region, district, address, phone)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: UpdateBranch :one
UPDATE branches
SET name = $2, region = $3, district = $4, address = $5, phone = $6, status = $7, updated_at = now()
WHERE id = $1
RETURNING *;
