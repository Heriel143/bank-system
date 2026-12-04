package core_test

import (
	"errors"
	"testing"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/core"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/google/uuid"
)

// loanProduct returns the loan product with code.
func (e env) loanProduct(t *testing.T, code string) core.LoanProduct {
	t.Helper()
	list, err := e.svc.LoanProducts(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range list {
		if p.Code == code {
			return p
		}
	}
	t.Fatalf("no loan product %s in %+v", code, list)
	return core.LoanProduct{}
}

// lending is a branch's day with loan officers, and a borrower with a
// current account.
type lending struct {
	branchDay
	officer, officer2 authn.User
	borrower          core.Customer
	account           core.Account
	salary            core.LoanProduct
}

func newLending(t *testing.T, e env, deposit int64) lending {
	t.Helper()
	d := newBranchDay(t, e)
	c, a := d.funded(t, "CUR-TZS", deposit)
	return lending{
		branchDay: d,
		officer:   atBranch(d.branch, authn.RoleLoanOfficer),
		officer2:  atBranch(d.branch, authn.RoleLoanOfficer),
		borrower:  c, account: a,
		salary: e.loanProduct(t, "LN-SALARY"),
	}
}

func (l lending) request(amount int64, months int) core.LoanRequest {
	return core.LoanRequest{
		ProductID: l.salary.ID, Amount: amount, TermMonths: months, Purpose: "School fees",
		MonthlyIncome: tzs(800_000), RepaymentAccountID: l.account.ID,
	}
}

// disbursed takes a loan from application to disbursement, approved by
// another officer.
func (l lending) disbursed(t *testing.T, amount int64, months int) core.Loan {
	t.Helper()
	ctx := t.Context()
	app, err := l.e.svc.ApplyForLoan(ctx, l.borrower.UserID, l.request(amount, months))
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if _, err := l.e.svc.RecommendLoan(ctx, l.officer, app.ID, "Payslips checked"); err != nil {
		t.Fatalf("recommend: %v", err)
	}
	approver := l.officer2
	if amount > l.salary.ApprovalLimit {
		approver = l.manager
	}
	if _, err := l.e.svc.ApproveLoan(ctx, approver, app.ID, ""); err != nil {
		t.Fatalf("approve: %v", err)
	}
	loan, err := l.e.svc.DisburseLoan(ctx, l.officer, app.ID)
	if err != nil || loan.Status != core.LoanActive {
		t.Fatalf("disburse: %+v, %v", loan, err)
	}
	return loan
}

func TestLoanApplicationToDisbursement(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	l := newLending(t, e, tzs(10_000))
	ctx := t.Context()

	q, err := e.svc.QuoteLoan(ctx, l.salary.ID, tzs(1_000_000), 12)
	if err != nil || q.Instalment != 9_167_999 || q.Fee != tzs(10_000) || q.NetDisbursed != tzs(990_000) ||
		len(q.Schedule) != 12 || q.TotalRepaid != q.Amount+q.TotalInterest {
		t.Fatalf("quote: %+v, %v", q, err)
	}
	if _, err := e.svc.QuoteLoan(ctx, l.salary.ID, tzs(50_000), 12); !isField(err, "amount", "out_of_range") {
		t.Errorf("below the minimum: %v", err)
	}
	if _, err := e.svc.QuoteLoan(ctx, l.salary.ID, tzs(1_000_000), 36); !isField(err, "term_months", "out_of_range") {
		t.Errorf("too long: %v", err)
	}

	// Someone else's account can't repay this loan.
	_, other := l.funded(t, "CUR-TZS", 0)
	bad := l.request(tzs(1_000_000), 12)
	bad.RepaymentAccountID = other.ID
	if _, err := e.svc.ApplyForLoan(ctx, l.borrower.UserID, bad); !isField(err, "repayment_account_id", "not_found") {
		t.Errorf("someone else's account: %v", err)
	}

	// Within 40% of income: affordable. Not: flagged, still received.
	app, err := e.svc.ApplyForLoan(ctx, l.borrower.UserID, l.request(tzs(1_000_000), 12))
	if err != nil || app.Status != core.AppSubmitted || !app.Affordable || app.Instalment != 9_167_999 ||
		app.Channel != "app" || app.Number == "" {
		t.Fatalf("apply: %+v, %v", app, err)
	}
	stretched := l.request(tzs(3_000_000), 6)
	stretched.MonthlyIncome = tzs(400_000)
	if a, err := e.svc.ApplyForLoan(ctx, l.borrower.UserID, stretched); err != nil || a.Affordable {
		t.Errorf("unaffordable: %+v, %v", a, err)
	} else if _, err := e.svc.CancelMyApplication(ctx, l.borrower.UserID, a.ID); err != nil {
		t.Errorf("cancel: %v", err)
	}

	// The officer who recommends can't approve; another can.
	if _, err := e.svc.ApproveLoan(ctx, l.officer, app.ID, ""); !isRule(err, "invalid_application_status") {
		t.Errorf("approve before a recommendation: %v", err)
	}
	if _, err := e.svc.RecommendLoan(ctx, l.officer, app.ID, "Payslips checked"); err != nil {
		t.Fatalf("recommend: %v", err)
	}
	if _, err := e.svc.ApproveLoan(ctx, l.officer, app.ID, ""); !errors.Is(err, core.ErrRecommenderApproves) {
		t.Errorf("the recommender approves: %v", err)
	}
	if _, err := e.svc.ApproveLoan(ctx, atBranch(uuid.New(), authn.RoleLoanOfficer), app.ID, ""); !errors.Is(err, core.ErrApplicationNotFound) {
		t.Errorf("another branch approves: %v", err)
	}
	if a, err := e.svc.ApproveLoan(ctx, l.officer2, app.ID, "Fine"); err != nil || a.Status != core.AppApproved {
		t.Fatalf("approve: %+v, %v", a, err)
	}
	if _, err := e.svc.CancelMyApplication(ctx, l.borrower.UserID, app.ID); !isRule(err, "invalid_application_status") {
		t.Errorf("cancel once approved: %v", err)
	}

	// Disbursed: the money, less the fee, in the account; the loan owed in full.
	feesBefore := bookBalance(t, e, core.BookIncome, "fee_income")
	loan, err := e.svc.DisburseLoan(ctx, l.officer, app.ID)
	if err != nil {
		t.Fatalf("disburse: %v", err)
	}
	today := core.BusinessDate(time.Now())
	if loan.Status != core.LoanActive || loan.Outstanding != tzs(1_000_000) || loan.Fee != tzs(10_000) ||
		len(loan.Schedule) != 12 || loan.NextDue == nil ||
		loan.NextDue.DueDate != core.AddMonths(today, 1).Format(time.DateOnly) || loan.Classification != core.ClassCurrent {
		t.Fatalf("loan: %+v", loan)
	}
	if got := l.balance(t, l.borrower.UserID, l.account.ID); got != tzs(10_000)+tzs(990_000) {
		t.Errorf("borrower's balance: %d", got)
	}
	if got := bookBalance(t, e, core.BookIncome, "fee_income") - feesBefore; got < tzs(10_000) {
		t.Errorf("fee income: %d", got) // at least: other tests disburse at the same time
	}
	// The borrower's history: the loan in, the fee out, each in its own words.
	hist, err := e.svc.MyAccountHistory(ctx, l.borrower.UserID, l.account.ID, "", 10)
	if err != nil || len(hist.Entries) < 3 || hist.Entries[0].Amount != tzs(10_000) || hist.Entries[0].Direction != "debit" ||
		hist.Entries[0].Description != "Loan "+loan.Number+" processing fee" || hist.Entries[1].Amount != tzs(1_000_000) ||
		hist.Entries[1].Description != "Loan "+loan.Number+" disbursement" {
		t.Errorf("history: %+v, %v", hist, err)
	}
	if _, err := e.svc.DisburseLoan(ctx, l.officer, app.ID); !isRule(err, "invalid_application_status") {
		t.Errorf("disburse twice: %v", err)
	}
	mine, err := e.svc.MyLoanList(ctx, l.borrower.UserID)
	if err != nil || len(mine.Loans) != 1 || len(mine.Applications) != 2 || mine.Applications[1].LoanID == nil ||
		*mine.Applications[1].LoanID != loan.ID {
		t.Errorf("my loans: %+v, %v", mine, err)
	}
	if _, err := e.svc.MyLoan(ctx, uuid.New(), loan.ID); err == nil {
		t.Error("someone else sees the loan")
	}
}

func TestLoanApprovalLimitAndDecline(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	l := newLending(t, e, tzs(10_000))
	ctx := t.Context()

	// Above TSh 5,000,000, only a branch manager approves.
	big := l.request(tzs(6_000_000), 24)
	big.MonthlyIncome = tzs(2_000_000)
	app, err := e.svc.ApplyForCustomer(ctx, l.officer, l.borrower.ID, big)
	if err != nil || app.Channel != "branch" {
		t.Fatalf("apply at the branch: %+v, %v", app, err)
	}
	if _, err := e.svc.RecommendLoan(ctx, l.officer, app.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.ApproveLoan(ctx, l.officer2, app.ID, ""); !errors.Is(err, core.ErrAboveApprovalLimit) {
		t.Errorf("an officer approves above the limit: %v", err)
	}
	if a, err := e.svc.ApproveLoan(ctx, l.manager, app.ID, ""); err != nil || a.Status != core.AppApproved {
		t.Errorf("a manager approves: %+v, %v", a, err)
	}

	// Declined, with a reason; rejected, with a reason.
	app2, err := e.svc.ApplyForLoan(ctx, l.borrower.UserID, l.request(tzs(500_000), 6))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.DeclineLoan(ctx, l.officer, app2.ID, " "); !isField(err, "reason", "required") {
		t.Errorf("decline without a reason: %v", err)
	}
	if a, err := e.svc.DeclineLoan(ctx, l.officer, app2.ID, "Income not verified"); err != nil || a.Status != core.AppDeclined ||
		a.RecommendReason != "Income not verified" {
		t.Errorf("decline: %+v, %v", a, err)
	}
	app3, err := e.svc.ApplyForLoan(ctx, l.borrower.UserID, l.request(tzs(500_000), 6))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.RecommendLoan(ctx, l.officer, app3.ID, ""); err != nil {
		t.Fatal(err)
	}
	if a, err := e.svc.RejectLoan(ctx, l.manager, app3.ID, "Too many loans"); err != nil || a.Status != core.AppRejected {
		t.Errorf("reject: %+v, %v", a, err)
	}
	queue, err := e.svc.LoanApplications(ctx, l.officer, core.AppApproved)
	if err != nil || len(queue) != 1 || queue[0].ID != app.ID || queue[0].CustomerName == "" {
		t.Errorf("the approved queue: %+v, %v", queue, err)
	}
}

// bookBalance is what one of the bank's own accounts holds now.
func bookBalance(t *testing.T, e env, kind core.Book, name string) int64 {
	t.Helper()
	id, err := e.ledger.OpenBookAccount(t.Context(), kind, name, "TZS")
	if err != nil {
		t.Fatal(err)
	}
	b, err := e.ledger.Balances(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return b[id]
}

func TestLoanPrepayment(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	l := newLending(t, e, tzs(100_000))
	ctx := t.Context()
	loan := l.disbursed(t, tzs(1_000_000), 12)

	// Half of it back the same day: every instalment falls, over the same months.
	if _, err := e.svc.RepayMyLoan(ctx, l.borrower.UserID, loan.ID, tzs(500_000), uuid.NewString()); err != nil {
		t.Fatalf("prepay: %v", err)
	}
	got, err := e.svc.MyLoan(ctx, l.borrower.UserID, loan.ID)
	if err != nil {
		t.Fatal(err)
	}
	var principal int64
	for _, line := range got.Schedule {
		principal += line.Principal
	}
	if got.Outstanding != tzs(500_000) || principal != tzs(500_000) || len(got.Schedule) != 12 ||
		got.Instalment != core.Instalment(tzs(500_000), l.salary.AnnualRateBps, 12) {
		t.Errorf("after prepaying half: outstanding %d, principal %d, instalment %d", got.Outstanding, principal, got.Instalment)
	}
	payoff, err := e.svc.MyLoanPayoff(ctx, l.borrower.UserID, loan.ID)
	if err != nil || payoff.Amount != tzs(500_000) || payoff.AccruedInterest != 0 {
		t.Fatalf("payoff the same day: %+v, %v", payoff, err)
	}
	if _, err := e.svc.RepayMyLoan(ctx, l.borrower.UserID, loan.ID, payoff.Amount, uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.svc.MyLoan(ctx, l.borrower.UserID, loan.ID); got.Status != core.LoanClosed {
		t.Errorf("paid off: %s", got.Status)
	}
}
