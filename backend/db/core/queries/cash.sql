-- name: CreateTill :one
INSERT INTO till_sessions (teller_staff_id, branch_id, currency, ledger_account_id)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetTill :one
SELECT * FROM till_sessions
WHERE id = $1;

-- name: GetTillForUpdate :one
SELECT * FROM till_sessions
WHERE id = $1
FOR UPDATE;

-- name: OpenTills :many
-- A teller's open tills, one per currency at most.
SELECT * FROM till_sessions
WHERE teller_staff_id = $1 AND status = 'open'
ORDER BY currency;

-- name: ClosedTills :many
-- Tills closed in the last 30 days, newest first: one teller's, one branch's,
-- or every branch's, for the variance after the count.
SELECT * FROM till_sessions
WHERE status = 'closed'
  AND closed_at > now() - interval '30 days'
  AND (sqlc.narg(teller_staff_id)::uuid IS NULL OR teller_staff_id = sqlc.narg(teller_staff_id)::uuid)
  AND (sqlc.narg(branch_id)::uuid IS NULL OR branch_id = sqlc.narg(branch_id)::uuid)
ORDER BY closed_at DESC
LIMIT 100;

-- name: CloseTill :one
UPDATE till_sessions
SET status = 'closed', counted_amount = $2, expected_amount = $3, variance = $4, closed_at = now()
WHERE id = $1
RETURNING *;

-- name: InsertCashTransaction :one
INSERT INTO cash_transactions (
    kind, branch_id, account_id, till_session_id, amount, currency, status, note, maker_staff_id
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: GetCashTransaction :one
SELECT * FROM cash_transactions
WHERE id = $1;

-- name: GetCashTransactionForUpdate :one
SELECT * FROM cash_transactions
WHERE id = $1
FOR UPDATE;

-- name: DecideCashTransaction :one
-- A manager's decision: approved goes on to posting, or rejected stops it.
UPDATE cash_transactions
SET status = $2, checker_staff_id = $3, decided_at = now()
WHERE id = $1 AND status = 'pending_approval'
RETURNING *;

-- name: MarkCashPosted :one
UPDATE cash_transactions
SET status = 'posted', ledger_tx_id = $2, posted_at = now()
WHERE id = $1 AND status = 'posting'
RETURNING *;

-- name: MarkCashFailed :one
UPDATE cash_transactions
SET status = 'failed', failure_reason = $2
WHERE id = $1 AND status = 'posting'
RETURNING *;

-- name: StuckPostings :many
-- Postings that started a while ago and never finished: a crash, or the
-- ledger out of reach. Retried, under the same key.
SELECT * FROM cash_transactions
WHERE status = 'posting' AND created_at < sqlc.arg(before)::timestamptz
ORDER BY seq
LIMIT 100;

-- name: WithdrawnToday :one
-- Cash paid out of an account today, in Dar es Salaam, or on its way out.
SELECT coalesce(sum(amount), 0)::bigint FROM cash_transactions
WHERE account_id = $1
  AND kind = 'withdrawal'
  AND status IN ('pending_approval', 'posting', 'posted')
  AND created_at >= date_trunc('day', now() AT TIME ZONE 'Africa/Dar_es_Salaam') AT TIME ZONE 'Africa/Dar_es_Salaam';

-- name: UnfinishedForTill :one
-- A till's cash movements still waiting: it can't close until they're done.
SELECT count(*) FROM cash_transactions
WHERE till_session_id = $1 AND status IN ('pending_approval', 'posting');

-- name: PendingApprovals :many
-- What waits for a manager: every branch's, or one branch's, oldest first,
-- with the account's number for a deposit or withdrawal.
SELECT sqlc.embed(cash_transactions), accounts.account_number
FROM cash_transactions
LEFT JOIN accounts ON accounts.id = cash_transactions.account_id
WHERE cash_transactions.status = 'pending_approval'
  AND (sqlc.narg(branch_id)::uuid IS NULL OR cash_transactions.branch_id = sqlc.narg(branch_id)::uuid)
ORDER BY cash_transactions.seq;

-- name: ListTillTransactions :many
SELECT * FROM cash_transactions
WHERE till_session_id = $1
ORDER BY seq;

-- name: Dashboard :one
-- The numbers on the staff portal's home page, for every branch or one.
SELECT
    (SELECT count(*) FROM customers c WHERE c.status = 'kyc_submitted'
        AND (sqlc.narg(branch_id)::uuid IS NULL OR c.home_branch_id = sqlc.narg(branch_id)::uuid)) AS kyc_waiting,
    (SELECT count(*) FROM cash_transactions t WHERE t.status = 'pending_approval'
        AND (sqlc.narg(branch_id)::uuid IS NULL OR t.branch_id = sqlc.narg(branch_id)::uuid)) AS approvals_waiting,
    (SELECT count(*) FROM customers c WHERE c.status = 'active'
        AND (sqlc.narg(branch_id)::uuid IS NULL OR c.home_branch_id = sqlc.narg(branch_id)::uuid)) AS active_customers,
    (SELECT count(*) FROM accounts a WHERE a.status <> 'closed'
        AND (sqlc.narg(branch_id)::uuid IS NULL OR a.branch_id = sqlc.narg(branch_id)::uuid)) AS open_accounts,
    (SELECT count(*) FROM till_sessions s WHERE s.status = 'open'
        AND (sqlc.narg(branch_id)::uuid IS NULL OR s.branch_id = sqlc.narg(branch_id)::uuid)) AS open_tills;
