package notification

import (
	"strings"
	"testing"

	"github.com/Heriel143/bank-system/backend/internal/core/coreevents"
	"github.com/Heriel143/bank-system/backend/internal/platform/events"
	"github.com/google/uuid"
)

// Every KYC event becomes an email to the customer's login, and the ones
// with a reason pass it on.
func TestComposeKYC(t *testing.T) {
	c := coreevents.Customer{
		ID: uuid.New(), UserID: uuid.New(), CustomerNumber: "CUS0000042", FirstName: "Neema",
		Reason: "The ID photo is blurred.",
	}
	for _, typ := range []string{coreevents.KYCSubmitted, coreevents.KYCApproved, coreevents.KYCRejected, coreevents.KYCMoreInfo} {
		evt, err := events.New(typ, c.ID, c)
		if err != nil {
			t.Fatal(err)
		}
		m, ok, err := compose(evt)
		if err != nil || !ok {
			t.Fatalf("%s: ok = %v, err = %v", typ, ok, err)
		}
		if m.UserID != c.UserID || m.Subject == "" || !strings.Contains(m.Body, "Neema") || !strings.Contains(m.Body, "CUS0000042") {
			t.Errorf("%s: %+v", typ, m)
		}
		withReason := typ == coreevents.KYCRejected || typ == coreevents.KYCMoreInfo
		if strings.Contains(m.Body, c.Reason) != withReason {
			t.Errorf("%s: reason in body = %v, want %v", typ, !withReason, withReason)
		}
	}
}

// Account and cash events are emailed too, with the account number masked.
func TestComposeAccountAndCash(t *testing.T) {
	acc := coreevents.Account{ID: uuid.New(), Number: "0020000012344", UserID: uuid.New(), FirstName: "Neema",
		ProductName: "Savings Account", Currency: "TZS"}
	opened, _ := events.New(coreevents.AccountOpened, acc.ID, acc)
	m, ok, err := compose(opened)
	if err != nil || !ok || m.UserID != acc.UserID || !strings.Contains(m.Body, acc.Number) {
		t.Errorf("account opened: %+v, %v, %v", m, ok, err)
	}
	for _, typ := range []string{coreevents.CashDeposited, coreevents.CashWithdrawn} {
		evt, _ := events.New(typ, acc.ID, coreevents.Cash{TransactionID: uuid.New(), Account: acc, Amount: 125000000, BranchName: "Main Branch"})
		m, ok, err := compose(evt)
		if err != nil || !ok || !strings.Contains(m.Subject, "1250000.00 TZS") || !strings.Contains(m.Body, "****2344") ||
			strings.Contains(m.Body, acc.Number) {
			t.Errorf("%s: %+v, %v, %v", typ, m, ok, err)
		}
	}
}

// Transfers email both sides, but a move between one's own accounts only
// once; interest and fees email the account's owner.
func TestComposeTransfersAndCharges(t *testing.T) {
	from := coreevents.Party{AccountID: uuid.New(), AccountNumber: "0010000000017", UserID: uuid.New(), FirstName: "Amina", MaskedName: "Amina J."}
	to := coreevents.Party{AccountID: uuid.New(), AccountNumber: "0020000000032", UserID: uuid.New(), FirstName: "Grace", MaskedName: "Grace M."}
	tr := coreevents.Transfer{ID: uuid.New(), From: from, To: to, Amount: 5_000_000, Fee: 50_000, Currency: "TZS"}
	for typ, wantUser := range map[string]uuid.UUID{
		coreevents.TransferSent: from.UserID, coreevents.TransferReceived: to.UserID,
		coreevents.TransferHeld: from.UserID, coreevents.TransferRejected: from.UserID,
	} {
		evt, _ := events.New(typ, tr.ID, tr)
		m, ok, err := compose(evt)
		if err != nil || !ok || m.UserID != wantUser || strings.Contains(m.Body, to.AccountNumber) {
			t.Errorf("%s: %+v, %v, %v", typ, m, ok, err)
		}
	}
	own := tr
	own.To = coreevents.Party{AccountID: uuid.New(), AccountNumber: "0010000000025", UserID: from.UserID, FirstName: "Amina"}
	evt, _ := events.New(coreevents.TransferReceived, own.ID, own)
	if _, ok, _ := compose(evt); ok {
		t.Error("received email for a move between one's own accounts")
	}

	acc := coreevents.Account{ID: uuid.New(), Number: "0010000000017", UserID: uuid.New(), FirstName: "Amina", ProductName: "Savings Account", Currency: "TZS"}
	paid, _ := events.New(coreevents.InterestPaid, acc.ID, coreevents.Charge{ID: uuid.New(), Account: acc, Period: "2026-12", Gross: 246_575, Tax: 24_657, Net: 221_918})
	if m, ok, err := compose(paid); err != nil || !ok || !strings.Contains(m.Subject, "2219.18 TZS") || !strings.Contains(m.Body, "246.57 TZS") {
		t.Errorf("interest: %+v, %v, %v", m, ok, err)
	}
	unpaid, _ := events.New(coreevents.FeeCharged, acc.ID, coreevents.Charge{ID: uuid.New(), Account: acc, Period: "2026-12", Gross: 200_000, Net: 200_000, Unpaid: true})
	if m, ok, _ := compose(unpaid); !ok || !strings.Contains(m.Subject, "couldn't be paid") {
		t.Errorf("unpaid fee: %+v", m)
	}

	loan := coreevents.Loan{ID: uuid.New(), Number: "LN0000007", UserID: uuid.New(), FirstName: "Amina",
		ProductName: "Salary Loan", Currency: "TZS", Amount: 9_168_000, Instalment: 9_168_000, DueDate: "2027-01-31",
		Outstanding: 50_000_000, Reason: "Income not verified"}
	for typ, want := range map[string]string{
		coreevents.LoanApplied: "LN0000007", coreevents.LoanApproved: "approved", coreevents.LoanDeclined: "Income not verified",
		coreevents.LoanDisbursed: "91680.00 TZS a month", coreevents.LoanDueSoon: "2027-01-31", coreevents.LoanRepaid: "500000.00 TZS",
		coreevents.LoanOverdue: "late penalty", coreevents.LoanPenalty: "past due", coreevents.LoanPaidOff: "fully repaid",
	} {
		evt, _ := events.New(typ, loan.ID, loan)
		if m, ok, err := compose(evt); err != nil || !ok || m.UserID != loan.UserID || !strings.Contains(m.Body, want) {
			t.Errorf("%s: %+v, %v, %v", typ, m, ok, err)
		}
	}
}
