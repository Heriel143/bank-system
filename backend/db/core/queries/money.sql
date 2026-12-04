-- name: AccrualCandidates :many
-- Accounts that earn interest: open savings accounts on a product with a
-- rate, with the day after their last accrual, or the day they opened.
SELECT a.id, a.ledger_account_id, a.currency, p.interest_rate_bps,
       coalesce((SELECT max(i.business_date) + 1 FROM interest_accruals i WHERE i.account_id = a.id),
                (a.opened_at AT TIME ZONE 'Africa/Dar_es_Salaam')::date)::date AS next_date
FROM accounts a
JOIN account_products p ON p.id = a.product_id
WHERE p.type = 'savings' AND p.interest_rate_bps > 0 AND a.status IN ('active', 'dormant', 'frozen');

-- name: InsertAccrual :exec
INSERT INTO interest_accruals (account_id, business_date, balance, rate_bps, accrued_micro)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT DO NOTHING;

-- name: InterestCandidates :many
-- What each account accrued in a month, with last month's carried fraction.
SELECT a.id, a.ledger_account_id, a.currency, a.customer_id,
       coalesce(sum(i.accrued_micro), 0)::bigint AS accrued_micro,
       coalesce((SELECT c.carried_micro FROM account_charges c
                 WHERE c.account_id = a.id AND c.kind = 'interest'
                   AND c.period = (sqlc.arg(period)::date - interval '1 month')::date), 0)::bigint AS carried_micro
FROM accounts a
JOIN interest_accruals i ON i.account_id = a.id
WHERE i.business_date >= sqlc.arg(period)::date
  AND i.business_date < (sqlc.arg(period)::date + interval '1 month')::date
GROUP BY a.id;

-- name: FeeCandidates :many
-- Accounts that owe a monthly fee: open on a product with one, and open
-- before the month ended.
SELECT a.id, a.ledger_account_id, a.currency, a.customer_id, p.monthly_fee
FROM accounts a
JOIN account_products p ON p.id = a.product_id
WHERE p.monthly_fee > 0
  AND a.status IN ('active', 'dormant')
  AND a.opened_at < (sqlc.arg(period)::date + interval '1 month')::timestamptz;

-- name: InsertCharge :one
-- A month-end charge, once: a second run finds the first, and inserts nothing.
INSERT INTO account_charges (account_id, period, kind, gross, tax, net, carried_micro, status)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (account_id, period, kind) DO NOTHING
RETURNING *;

-- name: GetCharge :one
SELECT * FROM account_charges
WHERE id = $1;

-- name: MarkChargePosted :one
UPDATE account_charges
SET status = 'posted', ledger_tx_id = $2, posted_at = now()
WHERE id = $1 AND status = 'posting'
RETURNING *;

-- name: MarkChargeUnpaid :one
UPDATE account_charges
SET status = 'unpaid', failure_reason = $2
WHERE id = $1 AND status = 'posting'
RETURNING *;

-- name: MarkChargeFailed :one
UPDATE account_charges
SET status = 'failed', failure_reason = $2
WHERE id = $1 AND status = 'posting'
RETURNING *;

-- name: StuckCharges :many
SELECT * FROM account_charges
WHERE status = 'posting' AND created_at < sqlc.arg(before)::timestamptz
ORDER BY created_at
LIMIT 100;

-- name: AccountCharges :many
-- An account's month-end charges, newest first.
SELECT * FROM account_charges
WHERE account_id = $1
ORDER BY period DESC, kind;

-- name: GoDormant :many
-- Active accounts nobody has moved money from in a year go dormant.
UPDATE accounts SET status = 'dormant'
WHERE status = 'active' AND last_activity_at < sqlc.arg(before)::timestamptz
RETURNING id;

-- name: ListDormant :many
-- Dormant accounts, at one branch or all.
SELECT * FROM accounts
WHERE status = 'dormant'
  AND (sqlc.narg(branch_id)::uuid IS NULL OR branch_id = sqlc.narg(branch_id)::uuid)
ORDER BY last_activity_at;

-- name: RecentJobRuns :many
SELECT id, job, slot, status, summary, started_at, finished_at FROM job_runs
ORDER BY id DESC
LIMIT 50;

-- name: StartJobRun :one
-- A run an admin started by hand, beside the scheduled ones.
INSERT INTO job_runs (job, slot) VALUES ($1, $2)
RETURNING id;

-- name: FinishJobRun :exec
UPDATE job_runs SET status = $2, summary = $3, finished_at = now()
WHERE id = $1;
