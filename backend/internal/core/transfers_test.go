package core_test

import (
	"errors"
	"testing"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/core"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/google/uuid"
)

// funded opens an account of product for a new active customer at the day's
// branch, with amount in it from the teller.
func (d branchDay) funded(t *testing.T, product string, amount int64) (core.Customer, core.Account) {
	t.Helper()
	c := d.e.active(t, d.branch)
	a, err := d.e.svc.OpenMyAccount(t.Context(), c.UserID, d.e.product(t, product).ID)
	if err != nil {
		t.Fatalf("open %s: %v", product, err)
	}
	if amount > 0 {
		if ct, err := d.e.svc.Deposit(t.Context(), d.teller, core.CashRequest{AccountID: a.ID, Amount: amount}); err != nil || ct.Status != core.CashPosted {
			t.Fatalf("fund: %+v, %v", ct, err)
		}
	}
	return c, a
}

func send(t *testing.T, e env, user uuid.UUID, from uuid.UUID, to string, amount int64) (core.Transfer, error) {
	t.Helper()
	return e.svc.SendTransfer(t.Context(), user, core.TransferRequest{
		FromAccountID: from, ToAccountNumber: to, Amount: amount, ClientKey: uuid.NewString(),
	})
}

func isField(err error, field, code string) bool {
	v, ok := errors.AsType[*apperr.ValidationError](err)
	return ok && v.Codes[field] == code
}

func TestTransfers(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	d := newBranchDay(t, e)
	amina, current := d.funded(t, "CUR-TZS", tzs(500_000))
	savings, err := e.svc.OpenMyAccount(t.Context(), amina.UserID, e.product(t, "SAV-TZS").ID)
	if err != nil {
		t.Fatal(err)
	}
	baraka, theirs := d.funded(t, "CUR-TZS", 0)

	// To her own savings: no fee.
	tr, err := send(t, e, amina.UserID, current.ID, savings.AccountNumber, tzs(100_000))
	if err != nil || tr.Status != core.TransferPosted || tr.Fee != 0 || tr.Direction != "sent" {
		t.Fatalf("to own savings: %+v, %v", tr, err)
	}
	// To Baraka: the current account's TSh 500 fee. She sees his name masked
	// (every test customer is Neema Mushi).
	tr, err = send(t, e, amina.UserID, current.ID, theirs.AccountNumber, tzs(50_000))
	if err != nil || tr.Status != core.TransferPosted || tr.Fee != tzs(500) || tr.ToName != "Neema M." {
		t.Fatalf("to Baraka: %+v, %v", tr, err)
	}
	if got := d.balance(t, amina.UserID, current.ID); got != tzs(500_000-100_000-50_000-500) {
		t.Errorf("Amina's current account: %d", got)
	}
	if got := d.balance(t, baraka.UserID, theirs.ID); got != tzs(50_000) {
		t.Errorf("Baraka's account: %d", got)
	}
	// Each side reads its own line, and the fee is a line of its own.
	his, err := e.svc.MyAccountHistory(t.Context(), baraka.UserID, theirs.ID, "", 10)
	if err != nil || len(his.Entries) != 1 || his.Entries[0].Description != "Transfer from "+current.AccountNumber+" (Neema M.)" {
		t.Errorf("Baraka's history: %+v, %v", his.Entries, err)
	}
	hers, err := e.svc.MyAccountHistory(t.Context(), amina.UserID, current.ID, "", 10)
	if err != nil || len(hers.Entries) < 2 || hers.Entries[0].Description != "Transfer fee: to "+theirs.AccountNumber ||
		hers.Entries[1].Description != "Transfer to "+theirs.AccountNumber+" (Neema M.)" {
		t.Errorf("Amina's history: %+v, %v", hers.Entries, err)
	}

	// The same key twice: one transfer. The same key for another amount: refused.
	key := uuid.NewString()
	req := core.TransferRequest{FromAccountID: current.ID, ToAccountNumber: theirs.AccountNumber, Amount: tzs(1_000), ClientKey: key}
	first, err := e.svc.SendTransfer(t.Context(), amina.UserID, req)
	if err != nil {
		t.Fatal(err)
	}
	again, err := e.svc.SendTransfer(t.Context(), amina.UserID, req)
	if err != nil || again.ID != first.ID {
		t.Errorf("same key again: %s, %v; want %s", again.ID, err, first.ID)
	}
	req.Amount++
	if _, err := e.svc.SendTransfer(t.Context(), amina.UserID, req); !errors.Is(err, core.ErrKeyReused) {
		t.Errorf("same key, another amount: err = %v, want ErrKeyReused", err)
	}
	if got := d.balance(t, baraka.UserID, theirs.ID); got != tzs(51_000) {
		t.Errorf("after the repeated key, Baraka has %d: one transfer, not two", got)
	}

	// What's refused, and why.
	usd, err := e.svc.OpenMyAccount(t.Context(), baraka.UserID, e.product(t, "CUR-USD").ID)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name  string
		to    string
		amt   int64
		check func(error) bool
	}{
		{"more than she has", theirs.AccountNumber, tzs(10_000_000), func(err error) bool { return errors.Is(err, core.ErrInsufficientFunds) }},
		{"another currency", usd.AccountNumber, tzs(1_000), func(err error) bool { return isField(err, "to_account_number", "currency_mismatch") }},
		{"herself", current.AccountNumber, tzs(1_000), func(err error) bool { return isField(err, "to_account_number", "same_account") }},
		{"nobody", core.AccountNumber(1, 999_999_999), tzs(1_000), func(err error) bool { return isField(err, "to_account_number", "recipient_not_found") }},
		{"not a number", "12345", tzs(1_000), func(err error) bool { return isField(err, "to_account_number", "invalid_account_number") }},
		{"nothing", theirs.AccountNumber, 0, func(err error) bool { return isField(err, "amount", "invalid_amount") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := send(t, e, amina.UserID, current.ID, tt.to, tt.amt); !tt.check(err) {
				t.Errorf("err = %v", err)
			}
		})
	}
	// Someone else's account isn't hers to send from.
	if _, err := send(t, e, baraka.UserID, current.ID, theirs.AccountNumber, 100); !errors.Is(err, core.ErrAccountNotFound) {
		t.Errorf("from someone else's account: err = %v", err)
	}
	// No key, no transfer.
	if _, err := e.svc.SendTransfer(t.Context(), amina.UserID, core.TransferRequest{
		FromAccountID: current.ID, ToAccountNumber: theirs.AccountNumber, Amount: 100,
	}); !isField(err, "idempotency_key", "required") {
		t.Errorf("no key: err = %v", err)
	}
	// A frozen recipient can't receive.
	if _, err := e.svc.FreezeAccount(t.Context(), d.manager, theirs.ID, "Court order"); err != nil {
		t.Fatal(err)
	}
	if _, err := send(t, e, amina.UserID, current.ID, theirs.AccountNumber, tzs(100)); !isRule(err, "recipient_unavailable") {
		t.Errorf("to a frozen account: err = %v", err)
	}
	e.svc.UnfreezeAccount(t.Context(), d.manager, theirs.ID, "Lifted")

	// Recipient check, and saved recipients.
	rc, err := e.svc.LookupRecipient(t.Context(), amina.UserID, theirs.AccountNumber)
	if err != nil || rc.Name != "Neema M." || rc.Own || rc.Currency != "TZS" {
		t.Errorf("lookup: %+v, %v", rc, err)
	}
	b, err := e.svc.AddBeneficiary(t.Context(), amina.UserID, theirs.AccountNumber, "Baraka's shop")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.AddBeneficiary(t.Context(), amina.UserID, theirs.AccountNumber, "Again"); !errors.Is(err, core.ErrBeneficiaryExists) {
		t.Errorf("save twice: err = %v", err)
	}
	if list, err := e.svc.Beneficiaries(t.Context(), amina.UserID); err != nil || len(list) != 1 || list[0].Name != "Neema M." {
		t.Errorf("beneficiaries: %+v, %v", list, err)
	}
	if err := e.svc.DeleteBeneficiary(t.Context(), baraka.UserID, b.ID); !errors.Is(err, core.ErrBeneficiaryNotFound) {
		t.Errorf("someone else deletes it: err = %v", err)
	}
	if err := e.svc.DeleteBeneficiary(t.Context(), amina.UserID, b.ID); err != nil {
		t.Errorf("delete: %v", err)
	}

	// Savings: TSh 5,000,000 a day may leave, and TSh 10,000 must stay.
	_, sav := d.funded(t, "SAV-TZS", 0)
	owner := mustOwner(t, e, sav)
	e.svc.Deposit(t.Context(), d.teller, core.CashRequest{AccountID: sav.ID, Amount: tzs(4_050_000)})
	ownCurrent, err := e.svc.OpenMyAccount(t.Context(), owner, e.product(t, "CUR-TZS").ID)
	if err != nil {
		t.Fatal(err)
	}
	if tr, err := send(t, e, owner, sav.ID, ownCurrent.AccountNumber, tzs(4_000_000)); err != nil || tr.Status != core.TransferPosted {
		t.Fatalf("TSh 4M to her own current account: %+v, %v", tr, err)
	}
	// TSh 50,000 left: TSh 45,000 more would leave TSh 5,000, under the minimum.
	if _, err := send(t, e, owner, sav.ID, ownCurrent.AccountNumber, tzs(45_000)); !errors.Is(err, core.ErrBelowMinBalance) {
		t.Errorf("below the minimum balance: err = %v, want ErrBelowMinBalance", err)
	}
	// With more in, TSh 1,000,000 brings the day to TSh 5,000,000 exactly: fine.
	// One shilling more is past the limit.
	e.svc.Deposit(t.Context(), d.teller, core.CashRequest{AccountID: sav.ID, Amount: tzs(2_000_000)})
	if tr, err := send(t, e, owner, sav.ID, ownCurrent.AccountNumber, tzs(1_000_000)); err != nil || tr.Status != core.TransferPosted {
		t.Errorf("up to the daily limit: %+v, %v", tr, err)
	}
	if _, err := send(t, e, owner, sav.ID, ownCurrent.AccountNumber, tzs(1)); !errors.Is(err, core.ErrTransferLimit) {
		t.Errorf("past the daily limit: err = %v, want ErrTransferLimit", err)
	}

	// Each sees their own side: Baraka sees what he received, without her fee.
	page, err := e.svc.MyTransfers(t.Context(), baraka.UserID, "", 10)
	if err != nil || len(page.Transfers) != 2 || page.Transfers[0].Direction != "received" || page.Transfers[0].Fee != 0 {
		t.Errorf("Baraka's transfers: %+v, %v", page.Transfers, err)
	}
}

func TestTransferReview(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	d := newBranchDay(t, e)
	amina, current := d.funded(t, "CUR-TZS", tzs(9_000_000))
	_, theirs := d.funded(t, "CUR-TZS", 0)
	reviewer := headOffice(authn.RoleReviewer)

	// TSh 6,000,000 is over USD 2,000, to someone she has never paid: held.
	held, err := send(t, e, amina.UserID, current.ID, theirs.AccountNumber, tzs(6_000_000))
	if err != nil || held.Status != core.TransferPendingReview {
		t.Fatalf("large transfer: %+v, %v", held, err)
	}
	// She learns it's held, never which rules held it.
	if len(held.RiskReasons) != 0 || held.ReviewerStaffID != nil {
		t.Errorf("the customer sees the risk rules: %+v", held)
	}
	if got := d.balance(t, amina.UserID, current.ID); got != tzs(9_000_000) {
		t.Errorf("held, nothing moves: %d", got)
	}
	reviews, err := e.svc.TransferReviews(t.Context())
	found := false
	for _, r := range reviews {
		found = found || (r.ID == held.ID && len(r.RiskReasons) > 0) // staff see the reasons
	}
	if err != nil || !found {
		t.Fatalf("reviews: %v, found %v", err, found)
	}
	approved, err := e.svc.ApproveTransfer(t.Context(), reviewer, held.ID, "Called her: buying a car")
	if err != nil || approved.Status != core.TransferPosted || *approved.ReviewerStaffID != reviewer.ID {
		t.Fatalf("approve: %+v, %v", approved, err)
	}
	if got := d.balance(t, amina.UserID, current.ID); got != tzs(9_000_000-6_000_000-500) {
		t.Errorf("after approval: %d", got)
	}
	if _, err := e.svc.ApproveTransfer(t.Context(), reviewer, held.ID, ""); !errors.Is(err, core.ErrNotUnderReview) {
		t.Errorf("approve twice: err = %v", err)
	}

	// Now she's paid him before, so a smaller sum to him goes straight through;
	// another large one waits, and is rejected, with a reason.
	held2, err := send(t, e, amina.UserID, current.ID, theirs.AccountNumber, tzs(2_900_000))
	if err != nil || held2.Status != core.TransferPendingReview {
		t.Fatalf("second large transfer: %+v, %v", held2, err)
	}
	if _, err := e.svc.RejectTransfer(t.Context(), reviewer, held2.ID, ""); err == nil {
		t.Error("reject without a reason: no error")
	}
	rejected, err := e.svc.RejectTransfer(t.Context(), reviewer, held2.ID, "Couldn't reach her")
	if err != nil || rejected.Status != core.TransferRejected || rejected.DecisionReason != "Couldn't reach her" {
		t.Errorf("reject: %+v, %v", rejected, err)
	}
	// In her history: the rejection's reason, written for her, but not who decided, nor the rules.
	mine, err := e.svc.MyTransfers(t.Context(), amina.UserID, "", 10)
	if err != nil || len(mine.Transfers) == 0 {
		t.Fatal(err)
	}
	for _, tr := range mine.Transfers {
		if len(tr.RiskReasons) != 0 || tr.ReviewerStaffID != nil {
			t.Errorf("her history shows the review: %+v", tr)
		}
		if tr.ID == held2.ID && tr.DecisionReason != "Couldn't reach her" {
			t.Errorf("her rejected transfer lost its reason: %+v", tr)
		}
	}
	if got := d.balance(t, amina.UserID, current.ID); got != tzs(2_999_500) {
		t.Errorf("after rejection: %d", got)
	}
}

// A transfer whose answer is lost stays posting; the retry finishes it once.
func TestRetryLostTransfer(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	d := newBranchDay(t, e)
	amina, current := d.funded(t, "CUR-TZS", tzs(100_000))
	baraka, theirs := d.funded(t, "CUR-TZS", 0)

	e.ledger.dropAnswers.Store(1)
	tr, err := send(t, e, amina.UserID, current.ID, theirs.AccountNumber, tzs(10_000))
	if err != nil || tr.Status != core.TransferPosting {
		t.Fatalf("lost answer: %+v, %v", tr, err)
	}
	e.svc.Now = func() time.Time { return time.Now().Add(time.Minute) }
	if n, err := e.svc.RetryPostings(t.Context()); err != nil || n < 1 {
		t.Fatalf("retry: %d, %v", n, err)
	}
	if got := d.balance(t, baraka.UserID, theirs.ID); got != tzs(10_000) {
		t.Errorf("after the retry, Baraka has %d, want exactly one transfer", got)
	}
}

// mustOwner returns the user who owns an account.
func mustOwner(t *testing.T, e env, a core.Account) uuid.UUID {
	t.Helper()
	var user uuid.UUID
	if err := e.admin.QueryRow(t.Context(),
		"SELECT c.user_id FROM customers c JOIN accounts a ON a.customer_id = c.id WHERE a.id = $1", a.ID).Scan(&user); err != nil {
		t.Fatal(err)
	}
	return user
}

// Two conflicts, two codes: a client tells them apart without guessing.
func TestConflictCodes(t *testing.T) {
	for err, code := range map[error]string{core.ErrKeyReused: "idempotency_key_reused", core.ErrBeneficiaryExists: "beneficiary_exists"} {
		var c *apperr.ConflictError
		if !errors.As(err, &c) || c.Code != code || !errors.Is(err, apperr.ErrConflict) {
			t.Errorf("%v: code %v, want %s, and a conflict", err, c, code)
		}
	}
}
