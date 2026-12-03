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
