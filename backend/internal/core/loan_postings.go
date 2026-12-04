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
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Loan postings: every movement of a loan's money, sent to the ledger under
// the row's own ID, and what each changes here once the ledger has it.

// allocation is a repayment's split over the instalments, decided when it
// was made and applied once it's posted; or which way provisioning moved.
type allocation struct {
	Lines     []allocLine `json:"lines,omitempty"`
	Prepay    int64       `json:"prepay,omitempty"`    // beyond what was due: lowers the principal
	Direction string      `json:"direction,omitempty"` // provisioning: up or down
}

type allocLine struct {
	Number    int32 `json:"number"`
	Penalty   int64 `json:"penalty,omitempty"`
	Interest  int64 `json:"interest,omitempty"`
	Principal int64 `json:"principal,omitempty"`
}

// loanLegs says where a loan posting's money goes.
func (s *Service) loanLegs(ctx context.Context, lp coredb.LoanPosting) (Posting, error) {
	p := Posting{Key: lp.ID.String(), Amount: lp.Amount, Currency: "TZS", Floors: map[uuid.UUID]int64{}}
	var alloc allocation
	if err := json.Unmarshal(lp.Allocation, &alloc); err != nil {
		return Posting{}, fmt.Errorf("loan posting %s: allocation: %w", lp.ID, err)
	}
	book := func(kind Book, name string) (uuid.UUID, error) { return s.bookAccount(ctx, kind, name, p.Currency) }
	if lp.Kind == LoanPostProvision {
		expense, err := book(BookExpense, "provision_expense")
		if err != nil {
			return Posting{}, err
		}
		allowance, err := book(BookLiability, "loan_loss_allowance")
		if err != nil {
			return Posting{}, err
		}
		month := lp.Period.Time.Format("January 2006")
		if alloc.Direction == "down" {
			p.Description = "Loan loss provision released for " + month
			p.Debit, p.Credit = allowance, expense
		} else {
			p.Description = "Loan loss provision for " + month
			p.Debit, p.Credit = expense, allowance
		}
		return p, nil
	}
	l, err := s.q.GetLoan(ctx, *lp.LoanID)
	if err != nil {
		return Posting{}, fmt.Errorf("get loan: %w", err)
	}
	number := LoanNumber(l.Seq)
	account := func() (coredb.Account, error) {
		a, err := s.q.GetAccount(ctx, l.RepaymentAccountID)
		if err != nil {
			return a, fmt.Errorf("get account: %w", err)
		}
		return a, nil
	}
	switch lp.Kind {
	case LoanPostDisbursement:
		a, err := account()
		if err != nil {
			return Posting{}, err
		}
		p.Description = "Loan " + number + " disbursement"
		p.Debit, p.Credit = l.LedgerAccountID, a.LedgerAccountID
		if l.Fee > 0 {
			income, err := book(BookIncome, "fee_income")
			if err != nil {
				return Posting{}, err
			}
			memo := "Loan " + number + " processing fee"
			p.Extra = []Leg{
				{Account: a.LedgerAccountID, Debit: true, Amount: l.Fee, Memo: memo},
				{Account: income, Amount: l.Fee, Memo: memo},
			}
		}
	case LoanPostInterest:
		income, err := book(BookIncome, "interest_income")
		if err != nil {
			return Posting{}, err
		}
		p.Description = fmt.Sprintf("Loan %s interest, instalment %d", number, lp.InstalmentNumber.Int32)
		p.Debit, p.Credit = l.LedgerAccountID, income
	case LoanPostPenalty:
		income, err := book(BookIncome, "penalty_income")
		if err != nil {
			return Posting{}, err
		}
		p.Description = fmt.Sprintf("Loan %s late penalty, instalment %d", number, lp.InstalmentNumber.Int32)
		p.Debit, p.Credit = l.LedgerAccountID, income
	case LoanPostRepayment:
		p.Description = "Loan " + number + " repayment"
		p.Credit = l.LedgerAccountID
		p.Floors[l.LedgerAccountID] = 0 // never more than is owed
		if lp.Source == RepayBranch {
			till, err := s.q.GetTill(ctx, *lp.TillSessionID)
			if err != nil {
				return Posting{}, fmt.Errorf("get till: %w", err)
			}
			p.Debit = till.LedgerAccountID
			branch, err := s.q.GetBranch(ctx, till.BranchID)
			if err != nil {
				return Posting{}, fmt.Errorf("get branch: %w", err)
			}
			p.DebitMemo = "Loan " + number + " repayment in cash at " + branch.Name
		} else {
			a, err := account()
			if err != nil {
				return Posting{}, err
			}
			product, err := s.q.GetProduct(ctx, a.ProductID)
			if err != nil {
				return Posting{}, fmt.Errorf("get product: %w", err)
			}
			p.Debit = a.LedgerAccountID
			p.Floors[a.LedgerAccountID] = product.MinBalance
		}
	case LoanPostWriteOff:
		allowance, err := book(BookLiability, "loan_loss_allowance")
		if err != nil {
			return Posting{}, err
		}
		p.Description = "Loan " + number + " written off"
		p.Debit, p.Credit = allowance, l.LedgerAccountID
		p.Floors[l.LedgerAccountID] = 0
	default:
		return Posting{}, fmt.Errorf("loan posting %s: unknown kind %q", lp.ID, lp.Kind)
	}
	return p, nil
}

// postLoan sends a loan posting to the ledger, records the answer, and
// makes its changes here. A refusal fails it, and comes back as the error; a
// ledger out of reach leaves it posting, for RetryPostings.
func (s *Service) postLoan(ctx context.Context, lp coredb.LoanPosting) (coredb.LoanPosting, error) {
	p, err := s.loanLegs(ctx, lp)
	if err != nil {
		return lp, err
	}
	ledgerTx, postErr := s.ledger.Post(ctx, p)
	if postErr != nil && !isFinal(postErr) {
		slog.WarnContext(ctx, "loan posting will be retried", "loan_posting_id", lp.ID, "err", postErr)
		return lp, nil
	}
	var done coredb.LoanPosting
	err = s.inTx(ctx, func(_ pgx.Tx, q *coredb.Queries) error {
		var err error
		if postErr != nil {
			done, err = q.MarkLoanPostingFailed(ctx, coredb.MarkLoanPostingFailedParams{ID: lp.ID, FailureReason: reason(postErr)})
		} else {
			done, err = q.MarkLoanPostingPosted(ctx, coredb.MarkLoanPostingPostedParams{ID: lp.ID, LedgerTxID: &ledgerTx})
		}
		if errors.Is(err, pgx.ErrNoRows) {
			done, err = q.GetLoanPosting(ctx, lp.ID) // a retry finished it first
			return err
		}
		if err != nil {
			return err
		}
		if postErr != nil {
			return s.loanPostingFailed(ctx, q, done)
		}
		return s.loanPostingPosted(ctx, q, done)
	})
	if err != nil {
		return lp, err
	}
	if postErr != nil {
		return done, postErr
	}
	return done, nil
}

// loanPostingFailed undoes what waited on a refused posting: a refused
// disbursement fails the loan, and the application can be disbursed again.
func (s *Service) loanPostingFailed(ctx context.Context, q *coredb.Queries, lp coredb.LoanPosting) error {
	if lp.Kind != LoanPostDisbursement {
		return nil
	}
	l, err := q.FailLoan(ctx, *lp.LoanID)
	if err != nil {
		return fmt.Errorf("fail loan: %w", err)
	}
	_, err = q.SetLoanApplicationStatus(ctx, coredb.SetLoanApplicationStatusParams{ID: l.ApplicationID, Status: AppApproved})
	return err
}

// loanPostingPosted makes a posted loan posting's changes here.
func (s *Service) loanPostingPosted(ctx context.Context, q *coredb.Queries, lp coredb.LoanPosting) error {
	if lp.LoanID == nil {
		return nil // provisioning: the books only
	}
	n := lp.InstalmentNumber.Int32
	switch lp.Kind {
	case LoanPostDisbursement:
		l, err := q.ActivateLoan(ctx, *lp.LoanID)
		if err != nil {
			return fmt.Errorf("activate loan: %w", err)
		}
		return s.loanEvent(ctx, q, coreevents.LoanDisbursed, l, l.Principal-l.Fee, "")
	case LoanPostInterest:
		return q.ChargeInstalmentInterest(ctx, coredb.ChargeInstalmentInterestParams{LoanID: *lp.LoanID, Number: n, Interest: lp.Amount})
	case LoanPostPenalty:
		if err := q.AddInstalmentPenalty(ctx, coredb.AddInstalmentPenaltyParams{LoanID: *lp.LoanID, Number: n, Penalty: lp.Amount}); err != nil {
			return fmt.Errorf("add penalty: %w", err)
		}
		l, err := q.GetLoan(ctx, *lp.LoanID)
		if err != nil {
			return fmt.Errorf("get loan: %w", err)
		}
		return s.loanEvent(ctx, q, coreevents.LoanPenalty, l, lp.Amount, "")
	case LoanPostRepayment:
		return s.applyRepayment(ctx, q, lp)
	case LoanPostWriteOff:
		if _, err := q.WriteOffLoan(ctx, coredb.WriteOffLoanParams{ID: *lp.LoanID, WrittenOffBy: lp.CreatedBy}); err != nil {
			return fmt.Errorf("write off: %w", err)
		}
	}
	return nil
}

// applyRepayment applies a posted repayment to the instalments it paid,
// lowers the future ones for what it prepaid, and closes a loan paid off.
func (s *Service) applyRepayment(ctx context.Context, q *coredb.Queries, lp coredb.LoanPosting) error {
	var alloc allocation
	if err := json.Unmarshal(lp.Allocation, &alloc); err != nil {
		return fmt.Errorf("allocation: %w", err)
	}
	for _, line := range alloc.Lines {
		if err := q.PayInstalment(ctx, coredb.PayInstalmentParams{
			LoanID: *lp.LoanID, Number: line.Number, Penalty: line.Penalty, Interest: line.Interest, Principal: line.Principal,
		}); err != nil {
			return fmt.Errorf("pay instalment: %w", err)
		}
	}
	l, err := q.GetLoanForUpdate(ctx, *lp.LoanID)
	if err != nil {
		return fmt.Errorf("lock loan: %w", err)
	}
	if alloc.Prepay > 0 {
		if err := s.reschedule(ctx, q, l, alloc.Prepay); err != nil {
			return err
		}
	}
	rows, err := q.LoanInstalments(ctx, l.ID)
	if err != nil {
		return fmt.Errorf("instalments: %w", err)
	}
	if err := s.loanEvent(ctx, q, coreevents.LoanRepaid, l, lp.Amount, ""); err != nil {
		return err
	}
	for _, r := range rows {
		if r.Status != "paid" {
			return s.refreshArrears(ctx, q, l, rows, BusinessDate(s.Now()))
		}
	}
	if l.Status != LoanActive {
		return nil
	}
	if l, err = q.CloseLoan(ctx, l.ID); err != nil {
		return fmt.Errorf("close loan: %w", err)
	}
	return s.loanEvent(ctx, q, coreevents.LoanPaidOff, l, l.Principal, "")
}

// reschedule lowers a loan's future instalments, those whose interest
// isn't charged yet, for prepaid principal: what's left is spread over the
// same months, so each instalment falls. All of it: they're all paid.
func (s *Service) reschedule(ctx context.Context, q *coredb.Queries, l coredb.Loan, prepaid int64) error {
	rows, err := q.LoanInstalments(ctx, l.ID)
	if err != nil {
		return fmt.Errorf("instalments: %w", err)
	}
	var future []coredb.LoanInstalment
	var left int64
	for _, r := range rows {
		if !r.InterestCharged && r.Status == "due" {
			future = append(future, r)
			left += r.Principal - r.PaidPrincipal
		}
	}
	if len(future) == 0 {
		return nil
	}
	left -= prepaid
	sched := Schedule(left, l.AnnualRateBps, len(future), future[0].DueDate)
	for i, r := range future {
		principal, interest := r.PaidPrincipal, int64(0)
		if left > 0 {
			principal, interest = r.PaidPrincipal+sched[i].Principal, sched[i].Interest
		}
		if err := q.RescheduleInstalment(ctx, coredb.RescheduleInstalmentParams{
			LoanID: l.ID, Number: r.Number, Principal: principal, Interest: interest,
		}); err != nil {
			return fmt.Errorf("reschedule: %w", err)
		}
	}
	if left > 0 {
		return q.SetLoanInstalment(ctx, coredb.SetLoanInstalmentParams{ID: l.ID, Instalment: sched[0].Payment})
	}
	return nil
}

// refreshArrears sets how many days a loan is behind as of today, from its
// oldest instalment due and unpaid, and the class that puts it in.
func (s *Service) refreshArrears(
	ctx context.Context, q *coredb.Queries, l coredb.Loan, rows []coredb.LoanInstalment, today time.Time,
) error {
	if l.Status != LoanActive {
		return nil
	}
	days := 0
	for _, r := range rows {
		if r.Status == "due" && r.InterestCharged && !r.DueDate.After(today) {
			days = DaysBetween(r.DueDate, today)
			break
		}
	}
	class, err := q.ClassFor(ctx, int32(days))
	if err != nil {
		return fmt.Errorf("class for %d days: %w", days, err)
	}
	return q.SetLoanArrears(ctx, coredb.SetLoanArrearsParams{ID: l.ID, DaysInArrears: int32(days), Classification: class})
}

// loanEvent tells a borrower about their loan.
func (s *Service) loanEvent(ctx context.Context, q *coredb.Queries, typ string, l coredb.Loan, amount int64, due string) error {
	c, err := q.GetCustomer(ctx, l.CustomerID)
	if err != nil {
		return fmt.Errorf("get customer: %w", err)
	}
	p, err := q.GetLoanProduct(ctx, l.ProductID)
	if err != nil {
		return fmt.Errorf("get loan product: %w", err)
	}
	b, err := s.ledger.Balances(ctx, l.LedgerAccountID)
	if err != nil {
		return err
	}
	return enqueue(ctx, q, typ, l.ID, coreevents.Loan{
		ID: l.ID, Number: LoanNumber(l.Seq), UserID: c.UserID, FirstName: c.FirstName, ProductName: p.Name,
		Currency: p.Currency, Amount: amount, Instalment: l.Instalment, DueDate: due, Outstanding: b[l.LedgerAccountID],
	})
}

// retryLoanPostings finishes loan postings left posting.
func (s *Service) retryLoanPostings(ctx context.Context) (int, error) {
	stuck, err := s.q.StuckLoanPostings(ctx, s.Now().Add(-retryAfter))
	if err != nil {
		return 0, fmt.Errorf("stuck loan postings: %w", err)
	}
	done := 0
	for _, lp := range stuck {
		got, err := s.postLoan(ctx, lp)
		if err != nil && !isFinal(err) {
			return done, err
		}
		if got.Status != "posting" {
			done++
		}
	}
	return done, nil
}
