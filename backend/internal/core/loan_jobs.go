package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/core/coredb"
	"github.com/Heriel143/bank-system/backend/internal/core/coreevents"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/audit"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Repayments and collections. Every morning the bank charges the interest
// of instalments falling due, collects what's owed from each borrower's
// repayment account, as much as it holds above its minimum, charges late
// penalties once the grace days are over and then monthly, and works out
// how far behind each loan is. Borrowers may also pay in the app, or in
// cash at a branch, early: beyond what's due lowers what's left.

// ReminderDays is how many days before an instalment falls due its
// borrower is reminded.
const ReminderDays = 3

// maxPenaltyMonths is how far back a late run catches up on penalties.
const maxPenaltyMonths = 120

// loanState is where a loan stands on a day: what's owed now, instalment by
// instalment, and what it would take to pay it all off.
type loanState struct {
	rows      []coredb.LoanInstalment
	owed      []Owed  // instalments charged and unpaid, oldest first
	numbers   []int32 // their numbers
	owedTotal int64
	future    int64 // principal of the instalments not yet charged
	next      int32 // the first of those, for a payoff's accrued interest
	accrued   int64 // interest on that principal since the last due date
	payoff    int64
}

func stateOf(l coredb.Loan, rows []coredb.LoanInstalment, today time.Time) loanState {
	st := loanState{rows: rows}
	lastDue := today
	if l.DisbursedAt != nil {
		lastDue = BusinessDate(*l.DisbursedAt)
	}
	chargedAhead := false
	for _, r := range rows {
		if !r.DueDate.After(today) && r.DueDate.After(lastDue) {
			lastDue = r.DueDate
		}
		if r.Status != "due" {
			continue
		}
		if r.InterestCharged {
			o := Owed{Penalty: r.Penalty - r.PaidPenalty, Interest: r.Interest - r.PaidInterest, Principal: r.Principal - r.PaidPrincipal}
			st.owed, st.numbers = append(st.owed, o), append(st.numbers, r.Number)
			st.owedTotal += o.Penalty + o.Interest + o.Principal
			chargedAhead = chargedAhead || r.DueDate.After(today)
			continue
		}
		if st.next == 0 {
			st.next = r.Number
		}
		st.future += r.Principal - r.PaidPrincipal
	}
	if !chargedAhead {
		st.accrued = AccruedInterest(st.future, l.AnnualRateBps, DaysBetween(lastDue, today))
	}
	st.payoff = st.owedTotal + st.future + st.accrued
	return st
}

// chargeDue charges the interest of a loan's instalments due by today.
func (s *Service) chargeDue(ctx context.Context, l coredb.Loan, today time.Time) (int, error) {
	rows, err := s.q.LoanInstalments(ctx, l.ID)
	if err != nil {
		return 0, fmt.Errorf("instalments: %w", err)
	}
	n := 0
	for _, r := range rows {
		if r.InterestCharged || r.Status != "due" || r.DueDate.After(today) {
			continue
		}
		if r.Interest == 0 {
			if err := s.q.ChargeInstalmentInterest(ctx, coredb.ChargeInstalmentInterestParams{LoanID: l.ID, Number: r.Number}); err != nil {
				return n, fmt.Errorf("charge no interest: %w", err)
			}
			continue
		}
		charged, err := s.chargeInterest(ctx, l, r.Number, r.Interest)
		if err != nil {
			return n, err
		}
		if charged {
			n++
		}
	}
	return n, nil
}

// chargeInterest charges an instalment's interest, once.
func (s *Service) chargeInterest(ctx context.Context, l coredb.Loan, number int32, amount int64) (bool, error) {
	lp, err := s.q.InsertLoanPosting(ctx, coredb.InsertLoanPostingParams{
		LoanID: &l.ID, Kind: LoanPostInterest, Amount: amount, Source: RepaySystem,
		InstalmentNumber: pgtype.Int4{Int32: number, Valid: true}, Allocation: []byte("{}"),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil // charged before, or on its way
	}
	if err != nil {
		return false, fmt.Errorf("insert interest: %w", err)
	}
	lp, err = s.postLoan(ctx, lp)
	if err != nil && !isFinal(err) {
		return false, err
	}
	return lp.Status == "posted", nil
}

// Payoff is what it takes to clear a loan today.
type Payoff struct {
	LoanID          uuid.UUID `json:"loan_id"`
	AsOf            string    `json:"as_of"`                 // YYYY-MM-DD
	Overdue         int64     `json:"overdue"`               // charged and unpaid: penalties, interest, principal
	PrincipalLeft   int64     `json:"principal_outstanding"` // not yet due
	AccruedInterest int64     `json:"accrued_interest"`      // on it, since the last due date
	Amount          int64     `json:"amount"`                // all of it
}

func (s *Service) payoff(ctx context.Context, l coredb.Loan) (Payoff, error) {
	if l.Status != LoanActive {
		return Payoff{}, ErrLoanNotActive
	}
	today := BusinessDate(s.Now())
	if _, err := s.chargeDue(ctx, l, today); err != nil {
		return Payoff{}, err
	}
	rows, err := s.q.LoanInstalments(ctx, l.ID)
	if err != nil {
		return Payoff{}, fmt.Errorf("instalments: %w", err)
	}
	st := stateOf(l, rows, today)
	return Payoff{LoanID: l.ID, AsOf: today.Format(time.DateOnly), Overdue: st.owedTotal, PrincipalLeft: st.future,
		AccruedInterest: st.accrued, Amount: st.payoff}, nil
}

// MyLoanPayoff says what it takes to clear one of a customer's loans today.
func (s *Service) MyLoanPayoff(ctx context.Context, userID, id uuid.UUID) (Payoff, error) {
	l, err := s.myLoan(ctx, userID, id)
	if err != nil {
		return Payoff{}, err
	}
	return s.payoff(ctx, l)
}

// LoanPayoffForStaff is the same, for staff who may see the loan.
func (s *Service) LoanPayoffForStaff(ctx context.Context, staff authn.User, id uuid.UUID) (Payoff, error) {
	l, err := s.staffLoan(ctx, staff, id)
	if err != nil {
		return Payoff{}, err
	}
	return s.payoff(ctx, l)
}

// repayment is a payment toward a loan, however it came.
type repayment struct {
	amount int64
	source string     // auto, app or branch
	key    *string    // the client's idempotency key, or the collection's day
	by     *uuid.UUID // the customer's login, or the teller
	till   *uuid.UUID // cash at a counter
	today  time.Time  // the business day it's for: a collection's may be another in development
}

// ErrPayoffAmount is a payment that would clear the principal but not the
// interest accrued since the last due date.
func errPayoffAmount(payoff int64) error {
	return &apperr.RuleError{Code: "payoff_amount",
		Message: fmt.Sprintf("to clear this loan, pay its payoff amount: %s", FormatMoney(payoff, "TZS"))}
}

// repay applies a payment to a loan: penalties, then interest, then
// principal, oldest first; beyond what's due, it lowers the instalments to
// come; exactly the payoff amount clears the loan.
func (s *Service) repay(ctx context.Context, l coredb.Loan, r repayment) (coredb.LoanPosting, error) {
	if r.amount <= 0 {
		return coredb.LoanPosting{}, apperr.FieldError("amount", "invalid", "must be more than zero, in minor units")
	}
	if r.key != nil {
		if prior, err := s.q.GetLoanPostingByKey(ctx, coredb.GetLoanPostingByKeyParams{LoanID: &l.ID, ClientKey: r.key}); err == nil {
			if prior.Amount != r.amount || prior.Source != r.source {
				return coredb.LoanPosting{}, ErrRepaymentKeyUsed
			}
			if prior.Status == "failed" {
				return prior, refusal(prior.FailureReason) // as the first answer said
			}
			return prior, nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return coredb.LoanPosting{}, fmt.Errorf("get repayment: %w", err)
		}
	}
	if l.Status != LoanActive {
		return coredb.LoanPosting{}, ErrLoanNotActive
	}
	today := r.today
	if today.IsZero() {
		today = BusinessDate(s.Now())
	}
	if _, err := s.chargeDue(ctx, l, today); err != nil {
		return coredb.LoanPosting{}, err
	}
	// Paying it all off: first, the interest accrued since the last due date.
	rows, err := s.q.LoanInstalments(ctx, l.ID)
	if err != nil {
		return coredb.LoanPosting{}, fmt.Errorf("instalments: %w", err)
	}
	if st := stateOf(l, rows, today); r.amount == st.payoff && st.accrued > 0 {
		if _, err := s.chargeInterest(ctx, l, st.next, st.accrued); err != nil {
			return coredb.LoanPosting{}, err
		}
	}
	var lp coredb.LoanPosting
	err = s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		l, err := q.GetLoanForUpdate(ctx, l.ID)
		if err != nil {
			return fmt.Errorf("lock loan: %w", err)
		}
		if l.Status != LoanActive {
			return ErrLoanNotActive
		}
		if n, err := q.LoanPostingsInFlight(ctx, &l.ID); err != nil {
			return fmt.Errorf("in flight: %w", err)
		} else if n > 0 {
			return ErrLoanBusy
		}
		rows, err := q.LoanInstalments(ctx, l.ID)
		if err != nil {
			return fmt.Errorf("instalments: %w", err)
		}
		st := stateOf(l, rows, today)
		switch {
		case st.payoff == 0:
			return ErrNothingOwed
		case r.amount > st.payoff:
			return ErrMoreThanOwed
		case r.amount >= st.owedTotal+st.future && r.amount != st.payoff:
			return errPayoffAmount(st.payoff)
		}
		a := Allocate(r.amount, st.owed)
		alloc := allocation{Prepay: a.Leftover}
		for i, applied := range a.Applied {
			if applied != (Owed{}) {
				alloc.Lines = append(alloc.Lines, allocLine{Number: st.numbers[i], Penalty: applied.Penalty,
					Interest: applied.Interest, Principal: applied.Principal})
			}
		}
		body, err := json.Marshal(alloc)
		if err != nil {
			return fmt.Errorf("encode allocation: %w", err)
		}
		lp, err = q.InsertLoanPosting(ctx, coredb.InsertLoanPostingParams{
			LoanID: &l.ID, Kind: LoanPostRepayment, Amount: r.amount, Source: r.source, Allocation: body,
			ClientKey: r.key, TillSessionID: r.till, CreatedBy: r.by,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return errSameKeyRace
		}
		if err != nil {
			return fmt.Errorf("insert repayment: %w", err)
		}
		actor := "system"
		if r.by != nil {
			actor = r.by.String()
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor: actor, Action: "loan.repay", Target: l.ID.String(),
			Details: map[string]any{"loan_posting_id": lp.ID, "amount": r.amount, "source": r.source, "prepay": a.Leftover},
		})
	})
	if errors.Is(err, errSameKeyRace) {
		return s.repay(ctx, l, r) // the other request's, by its key
	}
	if err != nil {
		return coredb.LoanPosting{}, err
	}
	return s.postLoan(ctx, lp)
}

// refusal is the error a refused posting answered with, from the code it
// was failed with, for a retry under the same key to answer the same.
func refusal(code string) error {
	switch code {
	case ErrInsufficientFunds.Code:
		return ErrInsufficientFunds
	case ErrLedgerFrozen.Code:
		return ErrLedgerFrozen
	}
	return &apperr.RuleError{Code: code, Message: "this payment was refused: " + code}
}

// Repayment is a payment toward a loan, as the API shows it.
type Repayment struct {
	LoanPosting
	Allocation json.RawMessage `json:"allocation"`
}

func toRepayment(lp coredb.LoanPosting) Repayment {
	r := Repayment{LoanPosting: LoanPosting{ID: lp.ID, Kind: lp.Kind, Amount: lp.Amount, Source: lp.Source,
		Status: lp.Status, FailureReason: lp.FailureReason, CreatedAt: lp.CreatedAt, PostedAt: lp.PostedAt},
		Allocation: lp.Allocation}
	return r
}

// RepayMyLoan is a customer paying toward their loan from its repayment
// account, under their idempotency key.
func (s *Service) RepayMyLoan(ctx context.Context, userID, id uuid.UUID, amount int64, key string) (Repayment, error) {
	if key == "" || len(key) > 100 {
		return Repayment{}, ErrMissingClientKey
	}
	l, err := s.myLoan(ctx, userID, id)
	if err != nil {
		return Repayment{}, err
	}
	lp, err := s.repay(ctx, l, repayment{amount: amount, source: RepayApp, key: &key, by: &userID})
	if err != nil && lp.ID == uuid.Nil {
		return Repayment{}, err
	}
	return toRepayment(lp), err
}

// RepayAtCounter is a teller taking cash toward a loan, into their till.
func (s *Service) RepayAtCounter(ctx context.Context, teller authn.User, id uuid.UUID, amount int64) (Repayment, error) {
	if _, err := branchOf(teller); err != nil {
		return Repayment{}, err
	}
	l, err := s.staffLoan(ctx, teller, id)
	if err != nil {
		return Repayment{}, err
	}
	till, err := s.myOpenTill(ctx, s.q, teller, "TZS")
	if err != nil {
		return Repayment{}, err
	}
	lp, err := s.repay(ctx, l, repayment{amount: amount, source: RepayBranch, by: &teller.ID, till: &till.ID})
	if err != nil && lp.ID == uuid.Nil {
		return Repayment{}, err
	}
	return toRepayment(lp), err
}

// CollectionSummary is what a collections run did.
type CollectionSummary struct {
	Date      string `json:"date"`
	Loans     int    `json:"loans"`
	Interest  int    `json:"interest_charged"`
	Collected int    `json:"collected"`
	Amount    int64  `json:"amount_collected"`
	Penalties int    `json:"penalties"`
	Closed    int    `json:"closed"`
	Overdue   int    `json:"overdue_notices"`
	Reminders int    `json:"reminders"`
	Errors    int    `json:"errors"`
}

// CollectLoans does the morning's work on every active loan as of at.
func (s *Service) CollectLoans(ctx context.Context, at time.Time) (CollectionSummary, error) {
	today := BusinessDate(at)
	sum := CollectionSummary{Date: today.Format(time.DateOnly)}
	loans, err := s.q.ActiveLoans(ctx)
	if err != nil {
		return sum, fmt.Errorf("active loans: %w", err)
	}
	for _, l := range loans {
		sum.Loans++
		if err := s.collect(ctx, l, today, &sum); err != nil {
			if !isFinal(err) && ctx.Err() != nil {
				return sum, err
			}
			sum.Errors++
			slog.ErrorContext(ctx, "loan collection failed", "loan_id", l.ID, "err", err)
		}
	}
	due, err := s.q.DueForReminder(ctx, coredb.DueForReminderParams{Today: today, Until: today.AddDate(0, 0, ReminderDays)})
	if err != nil {
		return sum, fmt.Errorf("due for reminder: %w", err)
	}
	for _, r := range due {
		err := s.inTx(ctx, func(_ pgx.Tx, q *coredb.Queries) error {
			l, err := q.GetLoan(ctx, r.LoanID)
			if err != nil {
				return fmt.Errorf("get loan: %w", err)
			}
			owed := r.Principal + r.Interest + r.Penalty - r.PaidPrincipal - r.PaidInterest - r.PaidPenalty
			if err := s.loanEvent(ctx, q, coreevents.LoanDueSoon, l, owed, r.DueDate.Format(time.DateOnly)); err != nil {
				return err
			}
			return q.MarkReminded(ctx, coredb.MarkRemindedParams{LoanID: r.LoanID, Number: r.Number})
		})
		if err != nil {
			return sum, err
		}
		sum.Reminders++
	}
	return sum, nil
}

// collect is one loan's morning: interest, collection, penalties, notices,
// arrears.
func (s *Service) collect(ctx context.Context, l coredb.Loan, today time.Time, sum *CollectionSummary) error {
	n, err := s.chargeDue(ctx, l, today)
	sum.Interest += n
	if err != nil {
		return err
	}
	rows, err := s.q.LoanInstalments(ctx, l.ID)
	if err != nil {
		return fmt.Errorf("instalments: %w", err)
	}
	if st := stateOf(l, rows, today); st.owedTotal > 0 {
		key := "auto:" + today.Format(time.DateOnly)
		_, err := s.q.GetLoanPostingByKey(ctx, coredb.GetLoanPostingByKeyParams{LoanID: &l.ID, ClientKey: &key})
		if errors.Is(err, pgx.ErrNoRows) {
			available, err := s.available(ctx, l.RepaymentAccountID)
			if err != nil {
				return err
			}
			if amount := min(st.owedTotal, available); amount > 0 {
				lp, err := s.repay(ctx, l, repayment{amount: amount, source: RepayAuto, key: &key, today: today})
				if err != nil && !isFinal(err) {
					return err
				}
				if lp.Status == "posted" {
					sum.Collected++
					sum.Amount += amount
				}
			}
		} else if err != nil {
			return fmt.Errorf("get collection: %w", err)
		}
	}
	p, err := s.q.GetLoanProduct(ctx, l.ProductID)
	if err != nil {
		return fmt.Errorf("get loan product: %w", err)
	}
	if rows, err = s.q.LoanInstalments(ctx, l.ID); err != nil {
		return fmt.Errorf("instalments: %w", err)
	}
	for _, r := range rows {
		if !r.InterestCharged || r.Status != "due" || !r.DueDate.Before(today) {
			continue
		}
		overdue := r.Interest - r.PaidInterest + r.Principal - r.PaidPrincipal
		for k := range maxPenaltyMonths {
			date := AddMonths(r.DueDate, k).AddDate(0, 0, int(p.GraceDays))
			amount := Penalty(overdue, p.PenaltyBps)
			if !today.After(date) || amount == 0 {
				break
			}
			lp, err := s.q.InsertLoanPosting(ctx, coredb.InsertLoanPostingParams{
				LoanID: &l.ID, Kind: LoanPostPenalty, Amount: amount, Source: RepaySystem,
				InstalmentNumber: pgtype.Int4{Int32: r.Number, Valid: true}, Period: pgtype.Date{Time: date, Valid: true},
				Allocation: []byte("{}"),
			})
			if errors.Is(err, pgx.ErrNoRows) {
				continue // charged before
			}
			if err != nil {
				return fmt.Errorf("insert penalty: %w", err)
			}
			if lp, err = s.postLoan(ctx, lp); err != nil && !isFinal(err) {
				return err
			}
			if lp.Status == "posted" {
				sum.Penalties++
			}
		}
	}
	return s.inTx(ctx, func(_ pgx.Tx, q *coredb.Queries) error {
		l, err := q.GetLoanForUpdate(ctx, l.ID)
		if err != nil {
			return fmt.Errorf("lock loan: %w", err)
		}
		if l.Status == LoanClosed && l.ClosedAt != nil {
			sum.Closed++
			return nil
		}
		rows, err := q.LoanInstalments(ctx, l.ID)
		if err != nil {
			return fmt.Errorf("instalments: %w", err)
		}
		for _, r := range rows {
			owed := r.Principal + r.Interest + r.Penalty - r.PaidPrincipal - r.PaidInterest - r.PaidPenalty
			if r.Status != "due" || !r.InterestCharged || r.DueDate.After(today) || r.OverdueNotified || owed == 0 {
				continue
			}
			if err := s.loanEvent(ctx, q, coreevents.LoanOverdue, l, owed, r.DueDate.Format(time.DateOnly)); err != nil {
				return err
			}
			if err := q.MarkOverdueNotified(ctx, coredb.MarkOverdueNotifiedParams{LoanID: l.ID, Number: r.Number}); err != nil {
				return fmt.Errorf("mark notified: %w", err)
			}
			sum.Overdue++
		}
		return s.refreshArrears(ctx, q, l, rows, today)
	})
}

// available is what an account can pay toward a loan: its balance above
// its product's minimum, if it's active.
func (s *Service) available(ctx context.Context, account uuid.UUID) (int64, error) {
	a, err := s.q.GetAccount(ctx, account)
	if err != nil {
		return 0, fmt.Errorf("get account: %w", err)
	}
	if a.Status != AccountActive && a.Status != AccountDormant {
		return 0, nil
	}
	p, err := s.q.GetProduct(ctx, a.ProductID)
	if err != nil {
		return 0, fmt.Errorf("get product: %w", err)
	}
	b, err := s.ledger.Balances(ctx, a.LedgerAccountID)
	if err != nil {
		return 0, err
	}
	return max(b[a.LedgerAccountID]-p.MinBalance, 0), nil
}
