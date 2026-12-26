package notification

import (
	"strings"
	"testing"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/assistant/assistantevents"
	"github.com/Heriel143/bank-system/backend/internal/auth/authevents"
	"github.com/Heriel143/bank-system/backend/internal/core/coreevents"
	"github.com/Heriel143/bank-system/backend/internal/platform/events"
	"github.com/google/uuid"
)

func TestTSh(t *testing.T) {
	for _, c := range []struct {
		amount int64
		ccy    string
		want   string
	}{
		{2500000, "TZS", "TSh 25,000"},
		{214055, "TZS", "TSh 2,140.55"},
		{18336000, "TZS", "TSh 183,360"},
		{100, "TZS", "TSh 1"},
		{1500, "USD", "15 USD"},
		{-123456789, "TZS", "TSh −1,234,567.89"},
	} {
		if got := tsh(c.amount, c.ccy); got != c.want {
			t.Errorf("tsh(%d, %s) = %q, want %q", c.amount, c.ccy, got, c.want)
		}
	}
}

func TestDaysUntil(t *testing.T) {
	at := time.Date(2026, 12, 14, 5, 0, 0, 0, time.UTC) // 08:00 in Dar es Salaam
	if got := daysUntil("2027-01-04", at); got != 21 {
		t.Errorf("days = %d, want 21", got)
	}
	if got := daysUntil("2026-12-15", at); got != 1 {
		t.Errorf("tomorrow = %d", got)
	}
	if got, sw := dayMonth("2027-01-04", false), dayMonth("2027-01-04", true); got != "4 Jan" || sw != "4 Januari" {
		t.Errorf("dayMonth = %q, %q", got, sw)
	}
}

// Every event the app's inbox shows has a kind, and a title and body in both
// languages; the wallet product's events show nothing.
func TestNotesInBothLanguages(t *testing.T) {
	user, other := uuid.New(), uuid.New()
	acc := coreevents.Account{ID: uuid.New(), Number: "0010000000025", UserID: user, FirstName: "Baraka",
		ProductName: "Current Account", Currency: "TZS"}
	transfer := coreevents.Transfer{ID: uuid.New(), Amount: 1000000, Fee: 100000, Currency: "TZS",
		From: coreevents.Party{AccountID: acc.ID, AccountNumber: acc.Number, UserID: user, MaskedName: "Baraka K."},
		To:   coreevents.Party{AccountID: uuid.New(), AccountNumber: "0010000000017", UserID: other, MaskedName: "Amina J."}}
	loan := coreevents.Loan{ID: uuid.New(), Number: "LN0000001", UserID: user, ProductName: "Salary Loan",
		Currency: "TZS", Amount: 18336000, Instalment: 18336000, DueDate: "2027-01-04", Outstanding: 50000000,
		Reason: "Income too low"}
	order := coreevents.StandingOrder{ID: uuid.New(), UserID: user, AccountID: acc.ID, AccountNumber: acc.Number,
		Kind: "transfer", PayeeName: "Grace M.", Amount: 5000000, Currency: "TZS", RunDate: "2026-12-25",
		Result: "failed", Reason: "insufficient_funds", NextRun: "2027-01-25", Status: "active"}
	phone := authevents.Phone{UserID: user, DeviceID: uuid.New(), DeviceName: "Pixel 7", Reason: "wrong_pins"}
	data := map[string]any{
		coreevents.TransferSent: transfer, coreevents.TransferReceived: transfer,
		coreevents.TransferHeld: transfer, coreevents.TransferRejected: transfer,
		coreevents.CashDeposited: coreevents.Cash{Account: acc, Amount: 500000, BranchName: "Head Office"},
		coreevents.CashWithdrawn: coreevents.Cash{Account: acc, Amount: 500000, BranchName: "Head Office"},
		coreevents.InterestPaid:  coreevents.Charge{Account: acc, Period: "2026-11", Gross: 250000, Tax: 25000, Net: 225000},
		coreevents.FeeCharged:    coreevents.Charge{Account: acc, Period: "2026-11", Gross: 200000, Unpaid: true},
		coreevents.AccountOpened: acc,
		coreevents.PaymentSent: coreevents.Payment{ID: uuid.New(), Account: acc, Kind: "tips", Target: "MPESA",
			TargetName: "M-Pesa", Reference: "255754123456", PayeeName: "Neema Lyimo", Amount: 5000000, Fee: 100000,
			Currency: "TZS", Receipt: "TIPS123456789012"},
		coreevents.PaymentRefunded: coreevents.Payment{ID: uuid.New(), Account: acc, Kind: "biller", Target: "DAWASA",
			TargetName: "DAWASA", Reference: "12345678", Amount: 3000000, Currency: "TZS", Reason: "declined"},
		coreevents.WithdrawalUsed: coreevents.Withdrawal{ID: uuid.New(), Account: acc, Place: "agent", Amount: 10000000,
			Fee: 100000, Currency: "TZS", UsedBy: "Mama Upendo Shop", Status: "used"},
		coreevents.WithdrawalReturned: coreevents.Withdrawal{ID: uuid.New(), Account: acc, Place: "atm", Amount: 5000000,
			Fee: 100000, Currency: "TZS", Status: "expired"},
		coreevents.WithdrawalCodesLocked: coreevents.CodesLocked{UserID: user, FirstName: "Baraka", Cancelled: 2},
		coreevents.CardReady:             coreevents.Card{ID: uuid.New(), Account: acc, Kind: "physical", Last4: "7703", Branch: "Main Branch"},
		coreevents.CardPINBlocked:        coreevents.Card{ID: uuid.New(), Account: acc, Kind: "physical", Last4: "7703"},
		coreevents.StandingOrderRan:      order,
		coreevents.StandingOrderFailed:   order,
		coreevents.StandingOrderPaused:   order,
		coreevents.KYCSubmitted:          coreevents.Customer{UserID: user}, coreevents.KYCApproved: coreevents.Customer{UserID: user},
		coreevents.KYCMoreInfo: coreevents.Customer{UserID: user, Reason: "A clearer photo"},
		coreevents.KYCRejected: coreevents.Customer{UserID: user, Reason: "Not readable"},
	}
	for _, typ := range []string{coreevents.LoanApplied, coreevents.LoanApproved, coreevents.LoanDeclined,
		coreevents.LoanDisbursed, coreevents.LoanDueSoon, coreevents.LoanRepaid, coreevents.LoanOverdue,
		coreevents.LoanPenalty, coreevents.LoanPaidOff} {
		data[typ] = loan
	}
	for _, typ := range []string{coreevents.RequestMade, coreevents.RequestPaid, coreevents.RequestDeclined} {
		data[typ] = coreevents.MoneyRequest{ID: uuid.New(), Amount: 2000000, Currency: "TZS", Status: "pending",
			Requester: coreevents.Person{UserID: user, MaskedName: "Grace M."},
			Payer:     coreevents.Person{UserID: user, MaskedName: "Baraka K."}}
	}
	for _, typ := range []string{coreevents.CardAuthorized, coreevents.CardDeclined, coreevents.CardReleased, coreevents.CardRefunded} {
		data[typ] = coreevents.CardPayment{ID: uuid.New(), CardID: uuid.New(), Account: acc, Last4: "4821",
			Merchant: "Zanzi Online Store", Country: "TZ", Amount: 6450000, Currency: "TZS", Entry: "online", Reason: "abroad_off"}
	}
	for _, typ := range []string{authevents.PhoneTrusted, authevents.PhoneUntrusted, authevents.PINReset,
		authevents.PINChanged, authevents.BiometricOn} {
		data[typ] = phone
	}
	data[assistantevents.CaseOpened] = assistantevents.Case{CaseID: uuid.New(), CustomerID: user}
	data[assistantevents.Replied] = assistantevents.Case{CaseID: uuid.New(), CustomerID: user, StaffName: "Neema", Preview: "Hello Baraka, that was a TIPS transfer."}
	for typ, d := range data {
		evt, err := events.New(typ, uuid.New(), d)
		if err != nil {
			t.Fatal(err)
		}
		n, err := note(evt)
		if err != nil || n == nil {
			t.Errorf("%s: note = %v, %v", typ, n, err)
			continue
		}
		if n.Kind == "" || n.Title == "" || n.Body == "" || n.TitleSw == "" || n.BodySw == "" ||
			n.Title == n.TitleSw || strings.Contains(n.Body+n.BodySw, "0.00") {
			t.Errorf("%s: %+v", typ, n)
		}
		m, ok, err := compose(evt)
		if err != nil || !ok || m.UserID == uuid.Nil || m.Note == nil {
			t.Errorf("%s: compose = %+v, %v, %v", typ, m, ok, err)
		}
	}
	// Money in: the sender's name, the amount as the app writes it.
	evt, _ := events.New(coreevents.TransferReceived, uuid.New(), transfer)
	if n, _ := note(evt); n.Title != "Money in from Baraka K." || n.Body != "TSh 10,000 to ****0017." {
		t.Errorf("money in = %+v", n)
	}
	// Only a new phone and a reset PIN are emailed; the rest are inbox only.
	for typ, email := range map[string]bool{authevents.PhoneTrusted: true, authevents.PINReset: true,
		authevents.PINChanged: false, authevents.BiometricOn: false} {
		evt, _ := events.New(typ, uuid.New(), phone)
		if m, _, _ := compose(evt); (m.Subject != "") != email {
			t.Errorf("%s: subject %q", typ, m.Subject)
		}
	}
}

// LUKU's note carries its token, in fours; GePG's its control number.
func TestPaymentNotes(t *testing.T) {
	acc := coreevents.Account{ID: uuid.New(), Number: "0010000000025", UserID: uuid.New(), Currency: "TZS"}
	n := paymentNote(coreevents.PaymentSent, coreevents.Payment{ID: uuid.New(), Account: acc, Kind: "biller",
		Target: "LUKU", TargetName: "TANESCO LUKU", Reference: "04123456789", Amount: 2000000, Currency: "TZS",
		Token: "12345678901234567890"})
	if n.Body != "TSh 20,000 for meter 04123456789. Token 1234 5678 9012 3456 7890." || n.Link[:8] != "payment:" {
		t.Errorf("LUKU: %+v", n)
	}
	n = paymentNote(coreevents.PaymentSent, coreevents.Payment{Account: acc, Kind: "gepg", Target: "991234567890",
		TargetName: "TRA", Amount: 15000000, Currency: "TZS", Receipt: "EC1234567890"})
	if n.Title != "Government bill paid" || n.BodySw != "TSh 150,000 kwa TRA, namba ya malipo 991234567890. Risiti EC1234567890." {
		t.Errorf("GePG: %+v", n)
	}
}

// A cash code's money back is the amount and the fee; only cash out is
// emailed.
func TestWithdrawalNotes(t *testing.T) {
	acc := coreevents.Account{ID: uuid.New(), Number: "0010000000025", UserID: uuid.New(), Currency: "TZS"}
	w := coreevents.Withdrawal{ID: uuid.New(), Account: acc, Amount: 10000000, Fee: 100000, Currency: "TZS", Status: "cancelled"}
	if n := withdrawalNote(coreevents.WithdrawalReturned, w); n.Title != "Cash code cancelled" ||
		n.Body != "TSh 101,000 is back in ****0025." {
		t.Errorf("cancelled: %+v", n)
	}
	evt, _ := events.New(coreevents.WithdrawalReturned, uuid.New(), w)
	if m, ok, err := compose(evt); err != nil || !ok || m.Subject != "" || m.Note == nil {
		t.Errorf("returned: %+v, %v, %v", m, ok, err)
	}
	w.Status, w.UsedBy = "used", "BOT ATM, Mlimani City"
	evt, _ = events.New(coreevents.WithdrawalUsed, uuid.New(), w)
	if m, _, _ := compose(evt); m.Subject != "100000.00 TZS withdrawn with a cash code" ||
		m.Note.Body != "TSh 100,000 from ****0025 at BOT ATM, Mlimani City. Not you? Call us." {
		t.Errorf("used: %+v %+v", m, m.Note)
	}
}

func TestOrderNotes(t *testing.T) {
	o := coreevents.StandingOrder{ID: uuid.New(), PayeeName: "Grace M.", Amount: 5000000, Currency: "TZS",
		Result: "failed", Reason: "insufficient_funds", NextRun: "2027-01-25", Status: "active"}
	if n := orderNote(coreevents.StandingOrderFailed, o); n.Body != "TSh 50,000 to Grace M.: not enough money. We'll try again on 25 Jan 2027." ||
		n.BodySw != "TSh 50,000 kwa Grace M.: pesa haitoshi. Tutajaribu tena tarehe 25 Januari 2027." ||
		n.Link != "standing-order:"+o.ID.String() {
		t.Errorf("failed: %+v", n)
	}
	o.Result, o.Status = "paid", "ended"
	if n := orderNote(coreevents.StandingOrderRan, o); n.Body != "TSh 50,000 to Grace M. That was the last one." {
		t.Errorf("last: %+v", n)
	}
}

func TestRequestNotes(t *testing.T) {
	m := coreevents.MoneyRequest{ID: uuid.New(), Amount: 2000000, Currency: "TZS", Note: "Lunch",
		Requester: coreevents.Person{MaskedName: "Grace M."}, Payer: coreevents.Person{MaskedName: "Baraka K."}}
	if n := requestNote(coreevents.RequestMade, m); n.Body != "Grace M. asks you for TSh 20,000: Lunch." ||
		n.BodySw != "Grace M. anakuomba TSh 20,000: Lunch." || n.Link != "request:"+m.ID.String() {
		t.Errorf("made: %+v", n)
	}
	if n := requestNote(coreevents.RequestPaid, m); n.Body != "Baraka K. paid your request for TSh 20,000." {
		t.Errorf("paid: %+v", n)
	}
	if n := requestNote(coreevents.RequestDeclined, m); n.Title != "Request declined" {
		t.Errorf("declined: %+v", n)
	}
}

// Card notes: the shop, the card, and in dollars too when the shop was.
func TestCardNotes(t *testing.T) {
	acc := coreevents.Account{ID: uuid.New(), Number: "0010000000017", UserID: uuid.New(), Currency: "TZS"}
	p := coreevents.CardPayment{ID: uuid.New(), CardID: uuid.New(), Account: acc, Last4: "4821", Merchant: "Zanzi Online Store",
		Country: "TZ", Amount: 6450000, Currency: "TZS", Entry: "online"}
	if n := cardPaymentNote(coreevents.CardAuthorized, p); n.Body != "TSh 64,500 at Zanzi Online Store, card •••• 4821. Not you? Freeze the card in Cards." ||
		n.Link != "card:"+p.CardID.String() {
		t.Errorf("authorized = %+v", n)
	}
	p.Merchant, p.Country, p.ShopAmount, p.ShopCurrency, p.Amount, p.Reason = "Safari Gear Ltd", "KE", 1000, "USD", 2563000, "abroad_off"
	if n := cardPaymentNote(coreevents.CardDeclined, p); n.Body != "TSh 25,630 (10 USD) at Safari Gear Ltd: use abroad is off." ||
		n.BodySw != "TSh 25,630 (10 USD) kwa Safari Gear Ltd: matumizi nje ya nchi yamezimwa." {
		t.Errorf("declined = %q / %q", n.Body, n.BodySw)
	}
	c := coreevents.Card{ID: uuid.New(), Account: acc, Last4: "7703"}
	evt, _ := events.New(coreevents.CardPINBlocked, uuid.New(), c)
	if m, _, _ := compose(evt); m.Subject == "" || m.Note.Kind != KindSecurity {
		t.Errorf("pin blocked = %+v", m)
	}
	evt, _ = events.New(coreevents.CardAuthorized, uuid.New(), p)
	if m, _, _ := compose(evt); m.Subject != "" {
		t.Errorf("card payments aren't emailed: %q", m.Subject)
	}
}

func TestSupportNotes(t *testing.T) {
	c := assistantevents.Case{CaseID: uuid.New(), CustomerID: uuid.New(), StaffName: "Neema", Preview: "Hello Baraka, that was a TIPS transfer."}
	n := supportNote(assistantevents.Replied, c)
	if n.Kind != KindSupport || n.Link != "support:"+c.CaseID.String() ||
		n.Body != "Neema from Kilele Bank: Hello Baraka, that was a TIPS transfer." ||
		n.BodySw != "Neema wa Kilele Bank: Hello Baraka, that was a TIPS transfer." {
		t.Errorf("replied = %+v", n)
	}
	evt, _ := events.New(assistantevents.Replied, c.CaseID, c)
	if m, ok, _ := compose(evt); !ok || m.Subject != "" || m.UserID != c.CustomerID {
		t.Errorf("support replies aren't emailed: %+v", m)
	}
}
