package core_test

import (
	"errors"
	"testing"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/core"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/google/uuid"
)

func TestMoneyRequests(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	d := newBranchDay(t, e)
	grace, gAcc := d.funded(t, "SAV-TZS", 0)            // asks
	baraka, bAcc := d.funded(t, "CUR-TZS", tzs(50_000)) // pays
	ask := func(amount int64, payer string) (core.MoneyRequest, error) {
		return e.svc.RequestMoney(t.Context(), grace.UserID, core.NewMoneyRequest{
			AccountID: gAcc.ID, PayerAccountNumber: payer, Amount: amount, Note: "Lunch",
		})
	}
	pay := func(m core.MoneyRequest, amount int64) (core.Transfer, error) {
		return e.svc.SendTransfer(t.Context(), baraka.UserID, core.TransferRequest{
			FromAccountID: bAcc.ID, ToAccountNumber: m.ToAccount, Amount: amount, Note: m.Note,
			ClientKey: uuid.NewString(), RequestID: &m.ID,
		})
	}
	code := func(err error) string {
		var r *apperr.RuleError
		if errors.As(err, &r) {
			return r.Code
		}
		var v *apperr.ValidationError
		if errors.As(err, &v) {
			for _, c := range v.Codes {
				return c
			}
		}
		return ""
	}

	m, err := ask(tzs(20_000), bAcc.AccountNumber)
	if err != nil || m.Direction != "outgoing" || m.Status != core.RequestPending || m.ToAccount != gAcc.AccountNumber {
		t.Fatalf("ask = %+v, %v", m, err)
	}
	// Baraka sees it asked of him, by Grace, masked.
	list, err := e.svc.MyRequests(t.Context(), baraka.UserID)
	if err != nil || len(list) != 1 || list[0].Direction != "incoming" || list[0].Name == "" || list[0].AccountID != nil {
		t.Fatalf("baraka's = %+v, %v", list, err)
	}
	// The wrong amount isn't this request.
	if _, err := pay(m, tzs(10_000)); code(err) != "request_mismatch" {
		t.Errorf("wrong amount: %v", err)
	}
	tr, err := pay(m, tzs(20_000))
	if err != nil || tr.Status != core.TransferPosted {
		t.Fatalf("pay = %+v, %v", tr, err)
	}
	got, err := e.svc.MyRequest(t.Context(), grace.UserID, m.ID)
	if err != nil || got.Status != core.RequestPaid || got.Transfer == nil || *got.Transfer != tr.ID {
		t.Fatalf("after paying = %+v, %v", got, err)
	}
	if got := d.balance(t, grace.UserID, gAcc.ID); got != tzs(20_000) {
		t.Errorf("grace has %d", got)
	}
	// Paid once.
	if _, err := pay(m, tzs(20_000)); code(err) != "request_not_pending" {
		t.Errorf("paid twice: %v", err)
	}
	if _, err := e.svc.DeclineRequest(t.Context(), baraka.UserID, m.ID); code(err) != "request_not_pending" {
		t.Errorf("declined a paid one: %v", err)
	}

	// Declined by Baraka; Grace can't decline her own, nor Baraka cancel it.
	m2, _ := ask(tzs(5_000), bAcc.AccountNumber)
	if _, err := e.svc.DeclineRequest(t.Context(), grace.UserID, m2.ID); !errors.Is(err, core.ErrRequestNotFound) {
		t.Errorf("requester declined: %v", err)
	}
	if _, err := e.svc.CancelRequest(t.Context(), baraka.UserID, m2.ID); !errors.Is(err, core.ErrRequestNotFound) {
		t.Errorf("payer cancelled: %v", err)
	}
	if got, err := e.svc.DeclineRequest(t.Context(), baraka.UserID, m2.ID); err != nil || got.Status != core.RequestDeclined {
		t.Errorf("decline = %+v, %v", got, err)
	}
	if _, err := pay(m2, tzs(5_000)); code(err) != "request_not_pending" {
		t.Errorf("paid a declined one: %v", err)
	}
	// Cancelled by Grace.
	m3, _ := ask(tzs(5_000), bAcc.AccountNumber)
	if got, err := e.svc.CancelRequest(t.Context(), grace.UserID, m3.ID); err != nil || got.Status != core.RequestCancelled {
		t.Errorf("cancel = %+v, %v", got, err)
	}

	// Not of yourself, not of a number nobody has, not in dollars from shillings.
	if _, err := ask(tzs(1_000), gAcc.AccountNumber); code(err) != "same_customer" {
		t.Errorf("asked herself: %v", err)
	}
	if _, err := ask(tzs(1_000), "0010000009999"); code(err) != "recipient_not_found" && code(err) != "invalid_account_number" {
		t.Errorf("nobody's number: %v", err)
	}

	// Ten waiting at most.
	for i := range 10 {
		if _, err := ask(tzs(1_000), bAcc.AccountNumber); err != nil {
			t.Fatalf("ask %d: %v", i, err)
		}
	}
	if _, err := ask(tzs(1_000), bAcc.AccountNumber); !errors.Is(err, core.ErrTooManyRequests) {
		t.Errorf("an eleventh: %v", err)
	}
	// A week on, they're expired, and can't be paid.
	if _, err := e.svc.ExpireRequests(t.Context(), time.Now().Add(8*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	list, _ = e.svc.MyRequests(t.Context(), grace.UserID)
	for _, r := range list {
		if r.Status == core.RequestPending {
			t.Errorf("still pending after a week: %+v", r)
		}
	}
	if _, err := ask(tzs(1_000), bAcc.AccountNumber); err != nil {
		t.Errorf("room again after expiry: %v", err)
	}
}
