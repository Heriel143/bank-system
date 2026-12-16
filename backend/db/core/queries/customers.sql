-- name: CreateCustomer :one
INSERT INTO customers (
    user_id, first_name, middle_name, last_name, date_of_birth, gender, phone,
    nationality, nida_number, region, district, street, occupation, home_branch_id
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
RETURNING *;

-- name: GetCustomer :one
SELECT * FROM customers
WHERE id = $1;

-- name: GetCustomerForUpdate :one
-- Locks the row: a submission and a review of the same customer take turns.
SELECT * FROM customers
WHERE id = $1
FOR UPDATE;

-- name: GetCustomerByUser :one
SELECT * FROM customers
WHERE user_id = $1;

-- name: UpdateCustomerDetails :one
UPDATE customers
SET first_name = $2, middle_name = $3, last_name = $4, date_of_birth = $5, gender = $6,
    phone = $7, nationality = $8, nida_number = $9, region = $10, district = $11,
    street = $12, occupation = $13, home_branch_id = $14, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: SetCustomerStatus :one
-- Moves a customer to a new status. The risk rating changes only when one is
-- given; a submission stamps the time.
UPDATE customers
SET status = sqlc.arg(status),
    risk_rating = coalesce(sqlc.narg(risk_rating), risk_rating),
    kyc_submitted_at = CASE WHEN sqlc.arg(status) = 'kyc_submitted' THEN now() ELSE kyc_submitted_at END,
    updated_at = now()
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: ListCustomers :many
-- A page of customers, oldest first, so a queue is served in order. Every
-- filter is optional; q matches a customer number, phone or NIDA number
-- exactly, or part of a name.
SELECT * FROM customers
WHERE (sqlc.narg(status)::text IS NULL OR status = sqlc.narg(status)::text)
  AND (sqlc.narg(branch_id)::uuid IS NULL OR home_branch_id = sqlc.narg(branch_id)::uuid)
  AND (sqlc.narg(q)::text IS NULL
       OR customer_number = upper(sqlc.narg(q)::text)
       OR phone = sqlc.narg(q)::text
       OR nida_number = sqlc.narg(q)::text
       OR concat_ws(' ', first_name, middle_name, last_name) ILIKE '%' || sqlc.narg(name_pattern)::text || '%')
  AND seq > sqlc.arg(after)::bigint
ORDER BY seq
LIMIT sqlc.arg(page_size)::int;

-- name: IdentifyByAccount :one
-- Whose account this is, if the phone on their record is this one too: for
-- the auth service, before it trusts a new phone. Closed accounts and
-- customers who've left never match.
SELECT c.user_id, c.first_name, c.middle_name, c.last_name, c.phone
FROM accounts a
JOIN customers c ON c.id = a.customer_id
WHERE a.account_number = $1
  AND c.phone = $2
  AND a.status <> 'closed'
  AND c.status NOT IN ('closed', 'suspended');
