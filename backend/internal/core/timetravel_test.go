package core_test

import (
	"errors"
	"testing"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/core"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
)

// Loans as of days to come. These run one at a time, after month-end's and
// before the parallel tests: collections look at every active loan, and the
// accounts they leave behind would pay month-end's fees.

// collectAsOf runs the morning's collections as of 06:00 on date.
func collectAsOf(t *testing.T, e env, date time.Time) core.CollectionSummary {
	t.Helper()
	at := time.Date(date.Year(), date.Month(), date.Day(), 6, 0, 0, 0, core.EAT)
	res, err := e.svc.RunJob(t.Context(), headOffice(authn.RoleAdmin), core.JobLoanCollection, &at)
	if err != nil {
		t.Fatalf("collect as of %s: %v", date.Format(time.DateOnly), err)
	}
	return res.(core.CollectionSummary)
}

func dueDate(t *testing.T, loan core.Loan, n int) time.Time {
	t.Helper()
	d, err := time.Parse(time.DateOnly, loan.Schedule[n-1].DueDate)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestLoanCollectedToTheEnd(t *testing.T) {
	e := newEnv(t)
	l := newLending(t, e, tzs(200_000))
	ctx := t.Context()
	interestBefore := bookBalance(t, e, core.BookIncome, "interest_income")
	loan := l.disbursed(t, tzs(1_000_000), 12)
	start := l.balance(t, l.borrower.UserID, l.account.ID)
	var interest, repaid int64
	for _, line := range loan.Schedule {
		interest += line.Interest
		repaid += line.Payment
	}

	for n := 1; n <= 12; n++ {
		sum := collectAsOf(t, e, dueDate(t, loan, n))
		if sum.Collected < 1 {
			t.Fatalf("month %d: %+v", n, sum)
		}
		got, err := e.svc.MyLoan(ctx, l.borrower.UserID, loan.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Schedule[n-1].Status != "paid" || got.DaysInArrears != 0 {
			t.Fatalf("month %d: %+v", n, got.Schedule[n-1])
		}
		if n == 1 {
			// Again the same morning: nothing more.
			if again := collectAsOf(t, e, dueDate(t, loan, 1)); again.Collected != 0 || again.Interest != 0 {
				t.Errorf("a second run: %+v", again)
			}
		}
	}
	got, err := e.svc.MyLoan(ctx, l.borrower.UserID, loan.ID)
	if err != nil || got.Status != core.LoanClosed || got.Outstanding != 0 || got.ClosedAt == nil {
		t.Fatalf("after twelve months: %+v, %v", got, err)
	}
	if b := l.balance(t, l.borrower.UserID, l.account.ID); b != start-repaid {
		t.Errorf("the account paid %d, want %d", start-b, repaid)
	}
	if got := bookBalance(t, e, core.BookIncome, "interest_income") - interestBefore; got < interest {
		t.Errorf("interest income rose by %d, want at least %d", got, interest)
	}
}

func TestLoanArrearsPenaltiesAndPayoff(t *testing.T) {
	e := newEnv(t)
	l := newLending(t, e, 0)
	ctx := t.Context()
	loan := l.disbursed(t, tzs(1_000_000), 12)
	// Nothing can be collected from a frozen account.
	if _, err := e.svc.FreezeAccount(ctx, l.manager, l.account.ID, "Court order"); err != nil {
		t.Fatal(err)
	}
	due1 := dueDate(t, loan, 1)
	if sum := collectAsOf(t, e, due1); sum.Collected != 0 {
		t.Errorf("collected from a frozen account: %+v", sum)
	}
	got, _ := e.svc.MyLoan(ctx, l.borrower.UserID, loan.ID)
	if got.Overdue != loan.Schedule[0].Payment || got.Schedule[0].Penalty != 0 {
		t.Fatalf("on the due date: overdue %d, %+v", got.Overdue, got.Schedule[0])
	}

	// Within the grace days, no penalty; after them, one.
	collectAsOf(t, e, due1.AddDate(0, 0, 3))
	if got, _ = e.svc.MyLoan(ctx, l.borrower.UserID, loan.ID); got.Schedule[0].Penalty != 0 {
		t.Errorf("a penalty within the grace days: %+v", got.Schedule[0])
	}
	collectAsOf(t, e, due1.AddDate(0, 0, 4))
	penalty1 := core.Penalty(loan.Schedule[0].Payment, l.salary.PenaltyBps)
	if got, _ = e.svc.MyLoan(ctx, l.borrower.UserID, loan.ID); got.Schedule[0].Penalty != penalty1 ||
		got.DaysInArrears != 4 || got.Classification != core.ClassCurrent {
		t.Fatalf("after the grace days: %d days, %s, %+v", got.DaysInArrears, got.Classification, got.Schedule[0])
	}

	// Forty days on: another month's penalty on the first, one on the second.
	collectAsOf(t, e, due1.AddDate(0, 0, 40))
	got, _ = e.svc.MyLoan(ctx, l.borrower.UserID, loan.ID)
	penalty2 := core.Penalty(loan.Schedule[1].Payment, l.salary.PenaltyBps)
	if got.Schedule[0].Penalty != 2*penalty1 || got.Schedule[1].Penalty != penalty2 ||
		got.DaysInArrears != 40 || got.Classification != core.ClassEspeciallyMentioned {
		t.Fatalf("forty days late: %d days, %s, %+v", got.DaysInArrears, got.Classification, got.Schedule[:2])
	}
	if got.Outstanding != tzs(1_000_000)+loan.Schedule[0].Interest+loan.Schedule[1].Interest+2*penalty1+penalty2 {
		t.Errorf("outstanding %d", got.Outstanding)
	}

	// Paid in part: the penalties first, then the oldest interest.
	if _, err := e.svc.UnfreezeAccount(ctx, l.manager, l.account.ID, "Order lifted"); err != nil {
		t.Fatal(err)
	}
	part := 2*penalty1 + penalty2 + 1_000
	r, err := e.svc.RepayMyLoan(ctx, l.borrower.UserID, loan.ID, part, "repay-1")
	if err != nil || r.Status != "posted" {
		t.Fatalf("repay: %+v, %v", r, err)
	}
	got, _ = e.svc.MyLoan(ctx, l.borrower.UserID, loan.ID)
	if got.Schedule[0].PaidPenalty != 2*penalty1 || got.Schedule[1].PaidPenalty != penalty2 ||
		got.Schedule[0].PaidInterest != 1_000 || got.Schedule[1].PaidInterest != 0 {
		t.Errorf("allocation: %+v", got.Schedule[:2])
	}
	// The same key: the same repayment; for another amount, refused.
	if again, err := e.svc.RepayMyLoan(ctx, l.borrower.UserID, loan.ID, part, "repay-1"); err != nil || again.ID != r.ID {
		t.Errorf("the same key again: %+v, %v", again, err)
	}
	if _, err := e.svc.RepayMyLoan(ctx, l.borrower.UserID, loan.ID, part+1, "repay-1"); !errors.Is(err, core.ErrRepaymentKeyUsed) {
		t.Errorf("the key for another amount: %v", err)
	}

	// Cash at the counter, into the till.
	till := l.tillBalance(t)
	if r, err := e.svc.RepayAtCounter(ctx, l.teller, loan.ID, tzs(10_000)); err != nil || r.Status != "posted" || r.Source != "branch" {
		t.Fatalf("at the counter: %+v, %v", r, err)
	}
	if got := l.tillBalance(t) - till; got != tzs(10_000) {
		t.Errorf("the till took %d", got)
	}

	// Then all of it: more is refused; the payoff amount closes the loan.
	if ct, err := e.svc.Deposit(ctx, l.teller, core.CashRequest{AccountID: l.account.ID, Amount: tzs(300_000)}); err != nil || ct.Status != core.CashPosted {
		t.Fatalf("deposit: %+v, %v", ct, err)
	}
	payoff, err := e.svc.MyLoanPayoff(ctx, l.borrower.UserID, loan.ID)
	if err != nil || payoff.Amount <= 0 {
		t.Fatalf("payoff: %+v, %v", payoff, err)
	}
	if _, err := e.svc.RepayMyLoan(ctx, l.borrower.UserID, loan.ID, payoff.Amount+1, "repay-2"); !errors.Is(err, core.ErrMoreThanOwed) {
		t.Errorf("more than the payoff: %v", err)
	}
	if _, err := e.svc.RepayMyLoan(ctx, l.borrower.UserID, loan.ID, payoff.Amount, "repay-3"); err != nil {
		t.Fatalf("pay off: %v", err)
	}
	got, _ = e.svc.MyLoan(ctx, l.borrower.UserID, loan.ID)
	if got.Status != core.LoanClosed || got.Outstanding != 0 {
		t.Errorf("paid off: %s, outstanding %d", got.Status, got.Outstanding)
	}
	if _, err := e.svc.RepayMyLoan(ctx, l.borrower.UserID, loan.ID, 100, "repay-4"); !errors.Is(err, core.ErrLoanNotActive) {
		t.Errorf("repay a closed loan: %v", err)
	}
}

func TestLoanProvisioningAndWriteOff(t *testing.T) {
	e := newEnv(t)
	l := newLending(t, e, 0)
	ctx := t.Context()
	loan := l.disbursed(t, tzs(1_000_000), 12)
	if _, err := e.svc.FreezeAccount(ctx, l.manager, l.account.ID, "Absconded"); err != nil {
		t.Fatal(err)
	}
	due1 := dueDate(t, loan, 1)
	collectAsOf(t, e, due1.AddDate(0, 0, 100))
	got, _ := e.svc.MyLoan(ctx, l.borrower.UserID, loan.ID)
	if got.DaysInArrears != 100 || got.Classification != core.ClassSubstandard {
		t.Fatalf("a hundred days late: %d, %s", got.DaysInArrears, got.Classification)
	}

	// Month-end: the allowance is what the book requires.
	admin := headOffice(authn.RoleAdmin)
	period := core.MonthStart(due1.AddDate(0, 0, 100))
	sum, err := e.svc.ProvisionLoans(ctx, period)
	if err != nil || sum.AlreadyDone || sum.Required <= 0 || sum.Change != sum.Required-sum.Before {
		t.Fatalf("provision: %+v, %v", sum, err)
	}
	book, err := e.svc.LoanPortfolio(ctx, admin, nil)
	if err != nil || book.Allowance == nil || *book.Allowance != sum.Required || book.Provision != sum.Required ||
		book.ProvisionedFor != period.Format("2006-01") || book.PAR30 < got.Outstanding || book.PAR30Bps <= 0 {
		t.Fatalf("portfolio: %+v, %v; want allowance %d", book, err, sum.Required)
	}
	var substandard core.ClassBook
	for _, c := range book.Classes {
		if c.Classification == core.ClassSubstandard {
			substandard = c
		}
	}
	if substandard.Loans < 1 || substandard.Outstanding < got.Outstanding || substandard.ProvisionBps != 2_500 {
		t.Errorf("substandard: %+v", substandard)
	}
	if again, err := e.svc.ProvisionLoans(ctx, period); err != nil || !again.AlreadyDone {
		t.Errorf("provision again: %+v, %v", again, err)
	}
	branchBook, err := e.svc.LoanPortfolio(ctx, l.manager, nil)
	if err != nil || branchBook.Allowance != nil || branchBook.Loans != 1 || branchBook.Outstanding != got.Outstanding {
		t.Errorf("the branch's book: %+v, %v", branchBook, err)
	}

	// Over a year behind: loss, and written off by a manager and an admin.
	if _, err := e.svc.ProposeWriteOff(ctx, l.manager, loan.ID, "Gone"); !errors.Is(err, core.ErrNotLoss) {
		t.Errorf("write off a substandard loan: %v", err)
	}
	collectAsOf(t, e, due1.AddDate(0, 0, 400))
	got, _ = e.svc.MyLoan(ctx, l.borrower.UserID, loan.ID)
	if got.Classification != core.ClassLoss {
		t.Fatalf("four hundred days late: %d, %s", got.DaysInArrears, got.Classification)
	}
	if _, err := e.svc.ProposeWriteOff(ctx, l.officer, loan.ID, "Gone"); err == nil {
		t.Error("a loan officer proposes a write-off")
	}
	if _, err := e.svc.ConfirmWriteOff(ctx, admin, loan.ID); !errors.Is(err, core.ErrNoProposal) {
		t.Errorf("confirm without a proposal: %v", err)
	}
	both := atBranch(l.branch, authn.RoleBranchManager, authn.RoleAdmin)
	if _, err := e.svc.ProposeWriteOff(ctx, both, loan.ID, "Gone, after every effort"); err != nil {
		t.Fatalf("propose: %v", err)
	}
	if _, err := e.svc.ConfirmWriteOff(ctx, both, loan.ID); !errors.Is(err, core.ErrOwnProposal) {
		t.Errorf("confirm one's own proposal: %v", err)
	}
	before := bookBalance(t, e, core.BookLiability, "loan_loss_allowance")
	written, err := e.svc.ConfirmWriteOff(ctx, admin, loan.ID)
	if err != nil || written.Status != core.LoanWrittenOff || written.Outstanding != 0 || written.WrittenOffAt == nil ||
		written.Overdue != 0 || written.NextDue != nil {
		t.Fatalf("write off: %+v, %v", written, err)
	}
	if moved := before - bookBalance(t, e, core.BookLiability, "loan_loss_allowance"); moved != got.Outstanding {
		t.Errorf("the allowance paid %d, want %d", moved, got.Outstanding)
	}

	// The next month-end: the loan is out of the book.
	next, err := e.svc.ProvisionLoans(ctx, period.AddDate(0, 1, 0))
	if err != nil {
		t.Fatal(err)
	}
	if after := bookBalance(t, e, core.BookLiability, "loan_loss_allowance"); after != next.Required {
		t.Errorf("allowance %d, required %d", after, next.Required)
	}
}
