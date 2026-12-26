package core_test

import (
	"errors"
	"testing"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/core"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/google/uuid"
)

// tzs is an amount in shillings, in minor units.
func tzs(shillings int64) int64 { return shillings * 100 }

// branchDay is a branch at the start of a day: a vault with cash, a teller
// with a till holding a float, and two managers.
type branchDay struct {
	e        env
	branch   uuid.UUID
	teller   authn.User
	manager  authn.User
	manager2 authn.User
	till     core.Till
}

func newBranchDay(t *testing.T, e env) branchDay {
	t.Helper()
	branch := e.newBranch(t).ID
	d := branchDay{
		e: e, branch: branch,
		teller:   atBranch(branch, authn.RoleTeller),
		manager:  atBranch(branch, authn.RoleBranchManager),
		manager2: atBranch(branch, authn.RoleBranchManager),
	}
	if ct, err := e.svc.VaultCashIn(t.Context(), d.manager, branch, "TZS", tzs(20_000_000), "opening cash"); err != nil || ct.Status != core.CashPosted {
		t.Fatalf("vault cash in: %+v, %v", ct, err)
	}
	till, err := e.svc.OpenTill(t.Context(), d.teller, "TZS")
	if err != nil {
		t.Fatalf("open till: %v", err)
	}
	d.till = till
	float, err := e.svc.RequestFloat(t.Context(), d.teller, "TZS", tzs(10_000_000), "")
	if err != nil || float.Status != core.CashPending {
		t.Fatalf("float: %+v, %v", float, err)
	}
	if ct, err := e.svc.Approve(t.Context(), d.manager, float.ID); err != nil || ct.Status != core.CashPosted {
		t.Fatalf("approve float: %+v, %v", ct, err)
	}
	return d
}

func (d branchDay) tillBalance(t *testing.T) int64 {
	t.Helper()
	tills, err := d.e.svc.MyTills(t.Context(), d.teller)
	if err != nil || len(tills) != 1 {
		t.Fatalf("my tills: %+v, %v", tills, err)
	}
	return *tills[0].Balance
}

func (d branchDay) vaultBalance(t *testing.T) int64 {
	t.Helper()
	vaults, err := d.e.svc.Vaults(t.Context(), d.manager)
	if err != nil || len(vaults) != 1 {
		t.Fatalf("vaults: %+v, %v", vaults, err)
	}
	return vaults[0].Balance
}

func (d branchDay) balance(t *testing.T, user, account uuid.UUID) int64 {
	t.Helper()
	a, err := d.e.svc.MyAccount(t.Context(), user, account)
	if err != nil {
		t.Fatal(err)
	}
	return *a.Balance
}

func TestCashAtTheCounter(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	d := newBranchDay(t, e)
	if d.tillBalance(t) != tzs(10_000_000) || d.vaultBalance(t) != tzs(10_000_000) {
		t.Fatalf("start of day: till %d, vault %d", d.tillBalance(t), d.vaultBalance(t))
	}
	c := e.active(t, d.branch)
	savings, err := e.svc.OpenMyAccount(t.Context(), c.UserID, e.product(t, "SAV-TZS").ID)
	if err != nil {
		t.Fatal(err)
	}
	cash := func(amount int64) core.CashRequest { return core.CashRequest{AccountID: savings.ID, Amount: amount} }

	// TSh 8,000,000 in: the till and the account both go up.
	if ct, err := e.svc.Deposit(t.Context(), d.teller, cash(tzs(8_000_000))); err != nil || ct.Status != core.CashPosted {
		t.Fatalf("deposit: %+v, %v", ct, err)
	}
	if d.balance(t, c.UserID, savings.ID) != tzs(8_000_000) || d.tillBalance(t) != tzs(18_000_000) {
		t.Errorf("after deposit: account %d, till %d", d.balance(t, c.UserID, savings.ID), d.tillBalance(t))
	}

	// TSh 500,000 out: under the approval threshold, so it posts at once.
	if ct, err := e.svc.Withdraw(t.Context(), d.teller, cash(tzs(500_000))); err != nil || ct.Status != core.CashPosted {
		t.Fatalf("small withdrawal: %+v, %v", ct, err)
	}
	// TSh 1,500,000 more passes the savings account's TSh 2,000,000 daily limit? No: 2,000,000 exactly is fine.
	if ct, err := e.svc.Withdraw(t.Context(), d.teller, cash(tzs(1_500_000))); err != nil || ct.Status != core.CashPosted {
		t.Fatalf("up to the daily limit: %+v, %v", ct, err)
	}
	if _, err := e.svc.Withdraw(t.Context(), d.teller, cash(tzs(1))); !errors.Is(err, core.ErrDailyLimit) {
		t.Errorf("past the daily limit: err = %v, want ErrDailyLimit", err)
	}
	if got := d.balance(t, c.UserID, savings.ID); got != tzs(6_000_000) {
		t.Errorf("after withdrawals: %d, want %d", got, tzs(6_000_000))
	}

	// Someone else's deposit: elsewhere, a teller can't even find the account.
	other := atBranch(e.newBranch(t).ID, authn.RoleTeller)
	if _, err := e.svc.Deposit(t.Context(), other, cash(100)); !errors.Is(err, core.ErrAccountNotFound) {
		t.Errorf("another branch's teller: err = %v, want ErrAccountNotFound", err)
	}
	// A teller with no till open in the currency can't take cash.
	if _, err := e.svc.Deposit(t.Context(), atBranch(d.branch, authn.RoleTeller), cash(100)); !errors.Is(err, core.ErrNoOpenTill) {
		t.Errorf("no till: err = %v, want ErrNoOpenTill", err)
	}
	if _, err := e.svc.Deposit(t.Context(), headOffice(authn.RoleTeller), cash(100)); !errors.Is(err, core.ErrHeadOffice) {
		t.Errorf("head office: err = %v, want ErrHeadOffice", err)
	}

	// History, newest first, with the descriptions the customer reads.
	h, err := e.svc.MyAccountHistory(t.Context(), c.UserID, savings.ID, "", 10)
	if err != nil || len(h.Entries) != 3 || h.Entries[2].Description == "" || h.Entries[2].Direction != "credit" {
		t.Errorf("history: %+v, %v", h, err)
	}
}

func TestLargeWithdrawalNeedsAnotherManager(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	d := newBranchDay(t, e)
	c := e.active(t, d.branch)
	current, err := e.svc.OpenMyAccount(t.Context(), c.UserID, e.product(t, "CUR-TZS").ID)
	if err != nil {
		t.Fatal(err)
	}
	e.svc.Deposit(t.Context(), d.teller, core.CashRequest{AccountID: current.ID, Amount: tzs(9_000_000)})

	// TSh 6,000,000 is over the TSh 5,000,000 threshold: it waits.
	big, err := e.svc.Withdraw(t.Context(), d.teller, core.CashRequest{AccountID: current.ID, Amount: tzs(6_000_000)})
	if err != nil || big.Status != core.CashPending {
		t.Fatalf("large withdrawal: %+v, %v", big, err)
	}
	if got := d.balance(t, c.UserID, current.ID); got != tzs(9_000_000) {
		t.Errorf("before approval, the account holds %d", got)
	}
	// The till can't close while it waits.
	if _, err := e.svc.CloseTill(t.Context(), d.teller, d.till.ID, 0); !errors.Is(err, core.ErrTillBusy) {
		t.Errorf("close with a pending withdrawal: err = %v, want ErrTillBusy", err)
	}
	pending, err := e.svc.PendingApprovals(t.Context(), d.manager)
	if err != nil || len(pending) != 1 || pending[0].ID != big.ID {
		t.Fatalf("pending: %+v, %v", pending, err)
	}
	if pending[0].AccountNumber != current.AccountNumber {
		t.Errorf("pending account number = %q, want %q", pending[0].AccountNumber, current.AccountNumber)
	}
	// A manager elsewhere doesn't see it.
	if _, err := e.svc.Approve(t.Context(), atBranch(e.newBranch(t).ID, authn.RoleBranchManager), big.ID); !errors.Is(err, core.ErrCashNotFound) {
		t.Errorf("another branch's manager: err = %v, want ErrCashNotFound", err)
	}
	// Nobody approves what they started: a manager who also tells.
	both := atBranch(d.branch, authn.RoleTeller, authn.RoleBranchManager)
	e.svc.OpenTill(t.Context(), both, "TZS")
	e.svc.RequestFloat(t.Context(), both, "TZS", tzs(1), "")
	mine, _ := e.svc.PendingApprovals(t.Context(), both)
	for _, p := range mine {
		if p.MakerStaffID == both.ID {
			if _, err := e.svc.Approve(t.Context(), both, p.ID); !errors.Is(err, core.ErrOwnApproval) {
				t.Errorf("approve your own: err = %v, want ErrOwnApproval", err)
			}
		}
	}

	if ct, err := e.svc.Approve(t.Context(), d.manager2, big.ID); err != nil || ct.Status != core.CashPosted || *ct.CheckerStaffID != d.manager2.ID {
		t.Fatalf("approve: %+v, %v", ct, err)
	}
	if got := d.balance(t, c.UserID, current.ID); got != tzs(3_000_000) {
		t.Errorf("after approval, the account holds %d", got)
	}
	if _, err := e.svc.Approve(t.Context(), d.manager, big.ID); !errors.Is(err, core.ErrNotPending) {
		t.Errorf("approve twice: err = %v, want ErrNotPending", err)
	}

	// A rejection needs a reason, and moves nothing: the float the
	// manager-teller asked for, rejected by another manager.
	for _, p := range mine {
		if p.MakerStaffID != both.ID {
			continue
		}
		if _, err := e.svc.Reject(t.Context(), d.manager, p.ID, ""); err == nil {
			t.Error("reject without a reason: no error")
		}
		if ct, err := e.svc.Reject(t.Context(), d.manager, p.ID, "No float needed today"); err != nil || ct.Status != core.CashRejected {
			t.Errorf("reject: %+v, %v", ct, err)
		}
	}
	if pending, _ := e.svc.PendingApprovals(t.Context(), d.manager); len(pending) != 0 {
		t.Errorf("left pending: %+v", pending)
	}
}

func TestMinimumBalance(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	d := newBranchDay(t, e)
	c := e.active(t, d.branch)
	savings, _ := e.svc.OpenMyAccount(t.Context(), c.UserID, e.product(t, "SAV-TZS").ID)
	e.svc.Deposit(t.Context(), d.teller, core.CashRequest{AccountID: savings.ID, Amount: tzs(50_000)})

	// Savings keep TSh 10,000: 45,000 out is too much, 40,000 is fine.
	if _, err := e.svc.Withdraw(t.Context(), d.teller, core.CashRequest{AccountID: savings.ID, Amount: tzs(45_000)}); !errors.Is(err, core.ErrBelowMinBalance) {
		t.Errorf("below the minimum: err = %v, want ErrBelowMinBalance", err)
	}
	if _, err := e.svc.Withdraw(t.Context(), d.teller, core.CashRequest{AccountID: savings.ID, Amount: tzs(60_000)}); !errors.Is(err, core.ErrInsufficientFunds) {
		t.Errorf("more than it holds: err = %v, want ErrInsufficientFunds", err)
	}
	if ct, err := e.svc.Withdraw(t.Context(), d.teller, core.CashRequest{AccountID: savings.ID, Amount: tzs(40_000)}); err != nil || ct.Status != core.CashPosted {
		t.Errorf("down to the minimum: %+v, %v", ct, err)
	}
}

func TestCloseTillWithShortage(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	d := newBranchDay(t, e)
	c := e.active(t, d.branch)
	a, _ := e.svc.OpenMyAccount(t.Context(), c.UserID, e.product(t, "CUR-TZS").ID)
	e.svc.Deposit(t.Context(), d.teller, core.CashRequest{AccountID: a.ID, Amount: tzs(250_000)})
	expected := d.tillBalance(t) // the float and the deposit

	// The teller counts TSh 1,000 less than the ledger says.
	till, err := e.svc.CloseTill(t.Context(), d.teller, d.till.ID, expected-tzs(1_000))
	if err != nil || till.Status != "closed" || *till.Variance != -tzs(1_000) || *till.ExpectedAmount != expected {
		t.Fatalf("close: %+v, %v", till, err)
	}
	// The till is empty, and the vault has what was counted back.
	b, err := e.ledger.Balances(t.Context(), ledgerOfTill(t, e, d.till.ID))
	if err != nil || b[ledgerOfTill(t, e, d.till.ID)] != 0 {
		t.Errorf("till after closing: %v, %v", b, err)
	}
	if got := d.vaultBalance(t); got != tzs(10_000_000)+expected-tzs(1_000) {
		t.Errorf("vault after closing: %d", got)
	}
	moves, err := e.svc.TillTransactions(t.Context(), d.manager, d.till.ID)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, m := range moves {
		if m.Status != core.CashPosted {
			t.Errorf("%s is %s", m.Kind, m.Status)
		}
		kinds = append(kinds, m.Kind)
	}
	if len(kinds) != 4 || kinds[2] != core.CashShortage || kinds[3] != core.CashTillToVault {
		t.Errorf("till's movements: %v", kinds)
	}
	if _, err := e.svc.CloseTill(t.Context(), d.teller, d.till.ID, 0); err == nil {
		t.Error("close twice: no error")
	}
	// A new shift opens a new till.
	if _, err := e.svc.OpenTill(t.Context(), d.teller, "TZS"); err != nil {
		t.Errorf("next shift: %v", err)
	}

	// The count stays to be seen: by the teller, and by their manager.
	for _, who := range []authn.User{d.teller, d.manager} {
		closed, err := e.svc.ClosedTills(t.Context(), who)
		if err != nil || len(closed) != 1 || closed[0].ID != d.till.ID || *closed[0].Variance != -tzs(1_000) {
			t.Errorf("closed tills for %v: %+v, %v", who.Roles, closed, err)
		}
	}
	// Not by another teller, or another branch's manager.
	for _, who := range []authn.User{
		atBranch(d.branch, authn.RoleTeller),
		atBranch(e.newBranch(t).ID, authn.RoleBranchManager),
	} {
		if closed, err := e.svc.ClosedTills(t.Context(), who); err != nil || len(closed) != 0 {
			t.Errorf("closed tills for an outsider %v: %+v, %v", who.Roles, closed, err)
		}
	}
}

func ledgerOfTill(t *testing.T, e env, till uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := e.admin.QueryRow(t.Context(), "SELECT ledger_account_id FROM till_sessions WHERE id = $1", till).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestFreezeAndClose(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	d := newBranchDay(t, e)
	c := e.active(t, d.branch)
	a, _ := e.svc.OpenMyAccount(t.Context(), c.UserID, e.product(t, "CUR-TZS").ID)
	e.svc.Deposit(t.Context(), d.teller, core.CashRequest{AccountID: a.ID, Amount: tzs(10_000)})

	if _, err := e.svc.FreezeAccount(t.Context(), d.manager, a.ID, ""); err == nil {
		t.Error("freeze without a reason: no error")
	}
	frozen, err := e.svc.FreezeAccount(t.Context(), d.manager, a.ID, "Court order")
	if err != nil || frozen.Status != core.AccountFrozen {
		t.Fatalf("freeze: %+v, %v", frozen, err)
	}
	if _, err := e.svc.Deposit(t.Context(), d.teller, core.CashRequest{AccountID: a.ID, Amount: 100}); !isRule(err, "account_not_active") {
		t.Errorf("deposit into a frozen account: err = %v", err)
	}
	if _, err := e.svc.UnfreezeAccount(t.Context(), d.manager, a.ID, "Order lifted"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.CloseAccount(t.Context(), d.manager, a.ID, "Customer asked"); !errors.Is(err, core.ErrBalanceNotZero) {
		t.Errorf("close with money in it: err = %v, want ErrBalanceNotZero", err)
	}
	e.svc.Withdraw(t.Context(), d.teller, core.CashRequest{AccountID: a.ID, Amount: tzs(10_000)})
	closed, err := e.svc.CloseAccount(t.Context(), d.manager, a.ID, "Customer asked")
	if err != nil || closed.Status != core.AccountClosed || closed.ClosedAt == nil {
		t.Fatalf("close: %+v, %v", closed, err)
	}
	// Closed is final, and the customer may open that kind again.
	if _, err := e.svc.UnfreezeAccount(t.Context(), d.manager, a.ID, "oops"); !isRule(err, "invalid_status_change") {
		t.Errorf("reopen: err = %v", err)
	}
	if _, err := e.svc.OpenMyAccount(t.Context(), c.UserID, e.product(t, "CUR-TZS").ID); err != nil {
		t.Errorf("open again after closing: %v", err)
	}
	// A suspended customer moves no cash at all.
	a2, _ := e.svc.OpenMyAccount(t.Context(), c.UserID, e.product(t, "SAV-TZS").ID)
	e.svc.Suspend(t.Context(), d.manager, c.ID, "Fraud report")
	if _, err := e.svc.Deposit(t.Context(), d.teller, core.CashRequest{AccountID: a2.ID, Amount: 100}); !isRule(err, "customer_not_active") {
		t.Errorf("deposit for a suspended customer: err = %v", err)
	}
}

// A posting whose answer is lost stays posting, then the retry finishes it,
// and the ledger has it exactly once.
func TestRetryLostPosting(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	d := newBranchDay(t, e)
	c := e.active(t, d.branch)
	a, _ := e.svc.OpenMyAccount(t.Context(), c.UserID, e.product(t, "CUR-TZS").ID)

	e.ledger.dropAnswers.Store(1)
	ct, err := e.svc.Deposit(t.Context(), d.teller, core.CashRequest{AccountID: a.ID, Amount: tzs(70_000)})
	if err != nil || ct.Status != core.CashPosting {
		t.Fatalf("deposit with a lost answer: %+v, %v", ct, err)
	}
	// Not yet: it's too soon to retry.
	if n, err := e.svc.RetryPostings(t.Context()); err != nil || n != 0 {
		t.Errorf("retry too soon: %d, %v", n, err)
	}
	e.svc.Now = func() time.Time { return time.Now().Add(time.Minute) }
	if n, err := e.svc.RetryPostings(t.Context()); err != nil || n < 1 {
		t.Fatalf("retry: %d, %v", n, err)
	}
	if got := d.balance(t, c.UserID, a.ID); got != tzs(70_000) {
		t.Errorf("after the retry, the account holds %d, want exactly one deposit, %d", got, tzs(70_000))
	}
	var status string
	e.admin.QueryRow(t.Context(), "SELECT status FROM cash_transactions WHERE id = $1", ct.ID).Scan(&status)
	if status != core.CashPosted {
		t.Errorf("status after retry: %s", status)
	}
}
