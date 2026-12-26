-- name: ListInstitutions :many
SELECT * FROM institutions WHERE kind IN ('bank', 'wallet') ORDER BY kind, name;

-- name: GetInstitution :one
SELECT * FROM institutions WHERE code = $1;

-- name: GetAccountName :one
SELECT name FROM institution_accounts WHERE institution = $1 AND account = $2;

-- name: GetBill :one
SELECT * FROM gepg_bills WHERE control_number = $1;

-- name: GetBillForUpdate :one
SELECT * FROM gepg_bills WHERE control_number = $1 FOR UPDATE;

-- name: AddBillPayment :exec
UPDATE gepg_bills SET paid = paid + sqlc.arg(amount) WHERE control_number = sqlc.arg(control_number);

-- name: InsertBill :one
INSERT INTO gepg_bills (control_number, institution, description, payer, amount, pay_type, due_date)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: ListRecentBills :many
SELECT * FROM gepg_bills ORDER BY created_at DESC, control_number DESC LIMIT 50;

-- name: ListBillers :many
SELECT * FROM billers ORDER BY sort, code;

-- name: GetBiller :one
SELECT * FROM billers WHERE code = $1;

-- name: GetCredit :one
SELECT * FROM credits WHERE ref = $1;

-- name: InsertCredit :one
INSERT INTO credits (ref, rail, target, account, amount, accepted, reason, receipt, token)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (ref) DO NOTHING
RETURNING *;

-- name: CreditTotals :many
-- What each rail took in, accepted: for reconciling with the bank's
-- settlement accounts.
SELECT rail, coalesce(sum(amount), 0)::bigint AS total FROM credits WHERE accepted GROUP BY rail ORDER BY rail;

-- name: ListAgents :many
-- Agents and ATMs whose name, area or region has q in it; all, for ''.
SELECT * FROM agents
WHERE sqlc.arg(q)::text = ''
   OR name ILIKE '%' || sqlc.arg(q) || '%' OR area ILIKE '%' || sqlc.arg(q) || '%'
   OR region ILIKE '%' || sqlc.arg(q) || '%'
ORDER BY region, kind, name;

-- name: GetAgent :one
SELECT * FROM agents WHERE id = $1;

-- name: InsertPayout :exec
INSERT INTO payouts (id, agent_id, amount, pay_to) VALUES ($1, $2, $3, $4)
ON CONFLICT (id) DO NOTHING;

-- name: RecentPayouts :many
SELECT p.*, a.name AS agent_name FROM payouts p JOIN agents a ON a.id = p.agent_id
ORDER BY p.created_at DESC LIMIT 20;

-- name: PayoutTotal :one
-- All the cash agents and ATMs paid out: core's agent settlement account
-- should owe the same.
SELECT coalesce(sum(amount), 0)::bigint FROM payouts;
