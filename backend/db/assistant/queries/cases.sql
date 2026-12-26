-- name: OpenCase :one
-- A chat's case that isn't closed, if there is one.
SELECT * FROM support_cases WHERE conversation_id = $1 AND status <> 'closed';

-- name: CreateCase :one
INSERT INTO support_cases (id, conversation_id, customer_id, subject)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetCase :one
SELECT * FROM support_cases WHERE id = $1;

-- name: GetCaseForUpdate :one
SELECT * FROM support_cases WHERE id = $1 FOR UPDATE;

-- name: SetCaseStatus :one
UPDATE support_cases
SET status = $2, updated_at = now(),
    closed_at = CASE WHEN $2 = 'closed' THEN now() END,
    closed_by = CASE WHEN $2 = 'closed' THEN sqlc.narg('closed_by') END
WHERE id = $1
RETURNING *;

-- name: ListCases :many
-- Oldest waiting first: the queue staff work through.
SELECT * FROM support_cases
WHERE (sqlc.narg('status')::text IS NULL OR status = sqlc.narg('status'))
ORDER BY CASE status WHEN 'open' THEN 0 WHEN 'answered' THEN 1 ELSE 2 END, updated_at
LIMIT $1;
