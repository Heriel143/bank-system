-- name: ListLoanProducts :many
SELECT * FROM loan_products
WHERE status = 'active'
ORDER BY min_amount;

-- name: GetLoanProduct :one
SELECT * FROM loan_products
WHERE id = $1;

-- name: LoanClasses :many
SELECT * FROM loan_classes
ORDER BY min_days;

-- name: ClassFor :one
-- The class of a loan this many days in arrears.
SELECT classification FROM loan_classes
WHERE min_days <= sqlc.arg(days)::integer
ORDER BY min_days DESC
LIMIT 1;

-- name: InsertLoanApplication :one
INSERT INTO loan_applications (
    customer_id, product_id, branch_id, amount, term_months, purpose, monthly_income,
    repayment_account_id, channel, created_by, instalment, existing_instalments, affordable
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
RETURNING *;

-- name: GetLoanApplication :one
SELECT * FROM loan_applications
WHERE id = $1;

-- name: GetLoanApplicationForUpdate :one
SELECT * FROM loan_applications
WHERE id = $1
FOR UPDATE;

-- name: CustomerLoanApplications :many
SELECT * FROM loan_applications
WHERE customer_id = $1
ORDER BY seq DESC;

-- name: ListLoanApplications :many
-- The applications staff may see, newest first: by status, at a branch.
SELECT a.*, c.first_name, c.last_name, c.customer_number, p.name AS product_name
FROM loan_applications a
JOIN customers c ON c.id = a.customer_id
JOIN loan_products p ON p.id = a.product_id
WHERE (sqlc.narg(status)::text IS NULL OR a.status = sqlc.narg(status))
  AND (sqlc.narg(branch_id)::uuid IS NULL OR a.branch_id = sqlc.narg(branch_id))
ORDER BY a.seq DESC
LIMIT 200;

-- name: RecommendLoanApplication :one
UPDATE loan_applications
SET status = $2, recommended_by = $3, recommend_reason = $4, recommended_at = now(), updated_at = now()
WHERE id = $1
RETURNING *;

-- name: DecideLoanApplication :one
UPDATE loan_applications
SET status = $2, decided_by = $3, decision_reason = $4, decided_at = now(), updated_at = now()
WHERE id = $1
RETURNING *;

-- name: SetLoanApplicationStatus :one
UPDATE loan_applications
SET status = $2, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: ExistingInstalments :one
-- What a customer already pays a month: their loans', and those approved.
SELECT (coalesce((SELECT sum(l.instalment) FROM loans l
                  WHERE l.customer_id = $1 AND l.status IN ('disbursing', 'active')), 0) +
        coalesce((SELECT sum(a.instalment) FROM loan_applications a
                  WHERE a.customer_id = $1 AND a.status = 'approved'), 0))::bigint AS total;

-- name: InsertLoan :one
INSERT INTO loans (
    id, application_id, customer_id, branch_id, product_id, principal, fee, annual_rate_bps, term_months,
    instalment, repayment_account_id, ledger_account_id
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
RETURNING *;

-- name: GetLoan :one
SELECT * FROM loans
WHERE id = $1;

-- name: GetLoanByApplication :one
SELECT * FROM loans
WHERE application_id = $1 AND status <> 'failed';

-- name: GetLoanForUpdate :one
-- Locks a loan: its payments take turns.
SELECT * FROM loans
WHERE id = $1
FOR UPDATE;

-- name: ActivateLoan :one
UPDATE loans
SET status = 'active', disbursed_at = now()
WHERE id = $1 AND status = 'disbursing'
RETURNING *;

-- name: FailLoan :one
UPDATE loans
SET status = 'failed'
WHERE id = $1 AND status = 'disbursing'
RETURNING *;

-- name: CloseLoan :one
UPDATE loans
SET status = 'closed', closed_at = now(), days_in_arrears = 0, classification = 'current'
WHERE id = $1 AND status = 'active'
RETURNING *;

-- name: SetLoanInstalment :exec
UPDATE loans
SET instalment = $2
WHERE id = $1;

-- name: SetLoanArrears :exec
UPDATE loans
SET days_in_arrears = $2, classification = $3
WHERE id = $1;

-- name: ProposeWriteOff :one
UPDATE loans
SET writeoff_proposed_by = $2
WHERE id = $1
RETURNING *;

-- name: WriteOffLoan :one
UPDATE loans
SET status = 'written_off', written_off_by = $2, written_off_at = now()
WHERE id = $1 AND status = 'active'
RETURNING *;

-- name: CustomerLoans :many
SELECT * FROM loans
WHERE customer_id = $1 AND status <> 'failed'
ORDER BY seq DESC;

-- name: ListLoans :many
-- The loan book staff may see: by status and class, at a branch.
SELECT l.*, c.first_name, c.last_name, c.customer_number, p.name AS product_name
FROM loans l
JOIN customers c ON c.id = l.customer_id
JOIN loan_products p ON p.id = l.product_id
WHERE l.status <> 'failed'
  AND (sqlc.narg(status)::text IS NULL OR l.status = sqlc.narg(status))
  AND (sqlc.narg(classification)::text IS NULL OR l.classification = sqlc.narg(classification))
  AND (sqlc.narg(branch_id)::uuid IS NULL OR l.branch_id = sqlc.narg(branch_id))
ORDER BY l.seq DESC
LIMIT 500;

-- name: ActiveLoans :many
SELECT * FROM loans
WHERE status = 'active'
ORDER BY seq;

-- name: PortfolioLoans :many
-- The active loans of a branch, or of every branch.
SELECT * FROM loans
WHERE status = 'active' AND (sqlc.narg(branch_id)::uuid IS NULL OR branch_id = sqlc.narg(branch_id))
ORDER BY seq;

-- name: InsertInstalment :exec
INSERT INTO loan_instalments (loan_id, number, due_date, principal, interest)
VALUES ($1, $2, $3, $4, $5);

-- name: LoanInstalments :many
SELECT * FROM loan_instalments
WHERE loan_id = $1
ORDER BY number;

-- name: ChargeInstalmentInterest :exec
-- The instalment's interest, now owed: as scheduled, or accrued to a payoff.
UPDATE loan_instalments
SET interest = $3, interest_charged = true,
    status = CASE WHEN principal = paid_principal AND $3 = paid_interest AND penalty = paid_penalty
                  THEN 'paid' ELSE 'due' END
WHERE loan_id = $1 AND number = $2;

-- name: AddInstalmentPenalty :exec
UPDATE loan_instalments
SET penalty = penalty + $3, status = 'due'
WHERE loan_id = $1 AND number = $2;

-- name: PayInstalment :exec
UPDATE loan_instalments
SET paid_penalty = paid_penalty + sqlc.arg(penalty), paid_interest = paid_interest + sqlc.arg(interest),
    paid_principal = paid_principal + sqlc.arg(principal),
    status = CASE WHEN principal = paid_principal + sqlc.arg(principal) AND interest_charged
                   AND interest = paid_interest + sqlc.arg(interest) AND penalty = paid_penalty + sqlc.arg(penalty)
                  THEN 'paid' ELSE 'due' END
WHERE loan_id = sqlc.arg(loan_id) AND number = sqlc.arg(number);

-- name: RescheduleInstalment :exec
-- A future instalment, recalculated after a prepayment or a payoff.
UPDATE loan_instalments
SET principal = sqlc.arg(principal)::bigint, interest = sqlc.arg(interest)::bigint,
    status = CASE WHEN sqlc.arg(principal)::bigint = paid_principal AND sqlc.arg(interest)::bigint = 0
                       AND penalty = paid_penalty THEN 'paid' ELSE 'due' END,
    interest_charged = interest_charged OR sqlc.arg(interest)::bigint = 0
WHERE loan_id = sqlc.arg(loan_id) AND number = sqlc.arg(number) AND NOT interest_charged;

-- name: DueForReminder :many
-- Instalments due within the next few days that nobody's reminded about.
SELECT i.* FROM loan_instalments i
JOIN loans l ON l.id = i.loan_id
WHERE l.status = 'active' AND i.status = 'due' AND NOT i.reminded
  AND i.due_date > sqlc.arg(today)::date AND i.due_date <= sqlc.arg(until)::date;

-- name: MarkReminded :exec
UPDATE loan_instalments
SET reminded = true
WHERE loan_id = $1 AND number = $2;

-- name: InsertLoanPosting :one
-- A movement of a loan's money. Interest per instalment, a penalty per
-- instalment and period, provisioning per month: once each; a second
-- insert finds the first, and inserts nothing.
INSERT INTO loan_postings (
    loan_id, kind, amount, source, instalment_number, period, allocation, client_key, till_session_id,
    created_by, status
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, 'posting')
ON CONFLICT DO NOTHING
RETURNING *;

-- name: GetLoanPosting :one
SELECT * FROM loan_postings
WHERE id = $1;

-- name: GetLoanPostingByKey :one
SELECT * FROM loan_postings
WHERE loan_id = $1 AND client_key = $2;

-- name: MarkLoanPostingPosted :one
UPDATE loan_postings
SET status = 'posted', ledger_tx_id = $2, posted_at = now()
WHERE id = $1 AND status = 'posting'
RETURNING *;

-- name: MarkLoanPostingFailed :one
UPDATE loan_postings
SET status = 'failed', failure_reason = $2
WHERE id = $1 AND status = 'posting'
RETURNING *;

-- name: StuckLoanPostings :many
SELECT * FROM loan_postings
WHERE status = 'posting' AND created_at < sqlc.arg(before)::timestamptz
ORDER BY seq
LIMIT 100;

-- name: LoanPostingsInFlight :one
-- A loan's payments and charges still on their way to the ledger.
SELECT count(*) FROM loan_postings
WHERE loan_id = $1 AND status = 'posting';

-- name: LoanPostings :many
SELECT * FROM loan_postings
WHERE loan_id = $1
ORDER BY seq DESC;

-- name: InsertLoanProvision :execrows
INSERT INTO loan_provisions (period, classification, loans, outstanding, provision_bps, provision)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT DO NOTHING;

-- name: LoanProvisions :many
-- The latest month's provisioning, by class.
SELECT * FROM loan_provisions
WHERE period = (SELECT max(period) FROM loan_provisions)
ORDER BY provision_bps;

-- name: MarkOverdueNotified :exec
UPDATE loan_instalments
SET overdue_notified = true
WHERE loan_id = $1 AND number = $2;
