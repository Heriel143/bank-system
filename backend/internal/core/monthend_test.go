package core_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/core"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/google/uuid"
)

// These tests run one at a time, before the parallel ones start: month-end
// and dormancy look at every account in the database, and the bank's own
// books are checked to the cent.

// firstOfNextMonth is 00:30 on the 1st of next month in Dar es Salaam: when
// month-end runs.
func firstOfNextMonth() time.Time {
	m := core.MonthStart(time.Now()).AddDate(0, 1, 0)
	return time.Date(m.Year(), m.Month(), 1, 0, 30, 0, 0, core.EAT)
}

func TestMonthEnd(t *testing.T) {
	e := newEnv(t)
	d := newBranchDay(t, e)
	admin := headOffice(authn.RoleAdmin)
	saver, savings := d.funded(t, "SAV-TZS", tzs(1_000_000))
	poor, poorCurrent := d.funded(t, "CUR-TZS", tzs(1_000)) // under the TSh 2,000 fee
	rich, richCurrent := d.funded(t, "CUR-TZS", tzs(50_000))

	book := func(kind core.Book, name string) uuid.UUID {
		id, err := e.ledger.OpenBookAccount(t.Context(), kind, name, "TZS")
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	expense, tax, fees := book(core.BookExpense, "interest_expense"), book(core.BookLiability, "withholding_tax"),
		book(core.BookIncome, "fee_income")
	books := func() map[uuid.UUID]int64 {
		b, err := e.ledger.Balances(t.Context(), expense, tax, fees)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	before := books()

	// Interest accrues from today to the end of the month, on today's balance.
	asOf := firstOfNextMonth()
	if _, err := e.svc.RunJob(t.Context(), admin, core.JobAccrueInterest, &asOf); err != nil {
		t.Fatalf("accrue: %v", err)
	}
	days := int64(core.BusinessDate(asOf).Sub(core.BusinessDate(time.Now())).Hours() / 24)
	gross, wantTax, net, _ := core.SplitInterest(days*core.DailyInterestMicro(tzs(1_000_000), 300), 0)
	if gross == 0 {
		t.Fatalf("%d days of interest is nothing", days)
	}

	result, err := e.svc.RunJob(t.Context(), admin, core.JobMonthEnd, &asOf)
	if err != nil {
		t.Fatalf("month-end: %v", err)
	}
	sum := result.(core.MonthEndSummary)
	if sum.InterestPaid != 1 || sum.FeesCharged != 1 || sum.FeesUnpaid != 1 {
		t.Errorf("month-end: %+v", sum)
	}

	charges, err := e.svc.MyAccountCharges(t.Context(), saver.UserID, savings.ID)
	if err != nil || len(charges) != 1 || charges[0].Kind != core.ChargeInterest || charges[0].Gross != gross ||
		charges[0].Tax != wantTax || charges[0].Net != net || charges[0].Status != core.ChargePosted {
		t.Fatalf("interest: %+v, %v; want gross %d, tax %d", charges, err, gross, wantTax)
	}
	if got := d.balance(t, saver.UserID, savings.ID); got != tzs(1_000_000)+net {
		t.Errorf("saver: %d, want %d", got, tzs(1_000_000)+net)
	}
	if c, _ := e.svc.MyAccountCharges(t.Context(), poor.UserID, poorCurrent.ID); len(c) != 1 || c[0].Status != core.ChargeUnpaid {
		t.Errorf("a fee the account can't pay: %+v", c)
	}
	if got := d.balance(t, poor.UserID, poorCurrent.ID); got != tzs(1_000) {
		t.Errorf("an unpaid fee takes nothing: %d", got)
	}
	if got := d.balance(t, rich.UserID, richCurrent.ID); got != tzs(48_000) {
		t.Errorf("after the fee: %d", got)
	}
	after := books()
	if after[expense]-before[expense] != gross || after[tax]-before[tax] != wantTax || after[fees]-before[fees] != tzs(2_000) {
		t.Errorf("the bank's books moved by expense %d, tax %d, fees %d; want %d, %d, %d",
			after[expense]-before[expense], after[tax]-before[tax], after[fees]-before[fees], gross, wantTax, tzs(2_000))
	}

	// Again: nothing new.
	again, err := e.svc.RunJob(t.Context(), admin, core.JobMonthEnd, &asOf)
	if s := again.(core.MonthEndSummary); err != nil || s.AlreadyDone != 3 || s.InterestPaid+s.FeesCharged+s.FeesUnpaid != 0 {
		t.Errorf("month-end again: %+v, %v", again, err)
	}
	if got := d.balance(t, saver.UserID, savings.ID); got != tzs(1_000_000)+net {
		t.Errorf("after a second run, the saver has %d", got)
	}

	// Runs by hand are in the jobs' history, marked as such.
	runs, err := e.svc.JobRuns(t.Context())
	manual := 0
	for _, r := range runs {
		var sum struct {
			Manual bool `json:"manual"`
		}
		if r.Job == core.JobMonthEnd && r.Status == "succeeded" && json.Unmarshal(r.Summary, &sum) == nil && sum.Manual {
			manual++
		}
	}
	if err != nil || manual < 2 {
		t.Errorf("manual month-end runs in the history: %d, %v", manual, err)
	}

	// Outside development, no time travel.
	e.svc.TimeTravel = false
	if _, err := e.svc.RunJob(t.Context(), admin, core.JobMonthEnd, &asOf); !errors.Is(err, core.ErrNoTimeTravel) {
		t.Errorf("time travel in production: err = %v", err)
	}
	e.svc.TimeTravel = true

	// The month's statement: the deposit, the interest, the tax.
	month := core.BusinessDate(time.Now()).Format("2006-01")
	st, err := e.svc.MyStatement(t.Context(), saver.UserID, savings.ID, month)
	if err != nil {
		t.Fatal(err)
	}
	total := st.Opening
	for _, l := range st.Lines {
		total += l.Amount
	}
	if st.Opening != 0 || len(st.Lines) != 3 || total != st.Closing || st.Closing != tzs(1_000_000)+net ||
		st.MoneyIn != tzs(1_000_000)+gross || st.MoneyOut != wantTax || !strings.HasPrefix(st.Lines[1].Description, "Interest for ") ||
		!strings.HasPrefix(st.Lines[2].Description, "Withholding tax (10%) on interest for ") {
		t.Errorf("statement: %+v", st)
	}
	pdf, err := st.PDF()
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF-")) || len(pdf) < 2_000 {
		t.Errorf("pdf: %d bytes, %v", len(pdf), err)
	}
	var csv bytes.Buffer
	if err := st.WriteCSV(&csv); err != nil || !strings.Contains(csv.String(), "Closing balance") ||
		strings.Count(csv.String(), "\n") != 6 {
		t.Errorf("csv: %v\n%s", err, csv.String())
	}
	if _, err := e.svc.MyStatement(t.Context(), poor.UserID, savings.ID, month); !errors.Is(err, core.ErrAccountNotFound) {
		t.Errorf("someone else's statement: err = %v", err)
	}
}

func TestDormancy(t *testing.T) {
	e := newEnv(t)
	d := newBranchDay(t, e)
	sleeper, asleep := d.funded(t, "CUR-TZS", tzs(10_000))

	// A year and a day from now, every account here has been idle a year.
	if n, err := e.svc.MarkDormant(t.Context(), time.Now().Add(core.DormantAfter+24*time.Hour)); err != nil || n == 0 {
		t.Fatalf("mark dormant: %d, %v", n, err)
	}
	if _, err := send(t, e, sleeper.UserID, asleep.ID, core.AccountNumber(1, 1), tzs(100)); !isRule(err, "account_dormant") {
		t.Errorf("send from a dormant account: err = %v", err)
	}
	// It can still be paid.
	payer, from := d.funded(t, "CUR-TZS", tzs(5_000))
	if tr, err := send(t, e, payer.UserID, from.ID, asleep.AccountNumber, tzs(1_000)); err != nil || tr.Status != core.TransferPosted {
		t.Errorf("pay a dormant account: %+v, %v", tr, err)
	}
	list, err := e.svc.DormantAccounts(t.Context(), d.manager)
	found := false
	for _, a := range list {
		found = found || a.ID == asleep.ID
	}
	if err != nil || !found {
		t.Errorf("dormant list: %v, found %v", err, found)
	}
	if _, err := e.svc.ReactivateAccount(t.Context(), d.manager, from.ID, "Came in"); !isRule(err, "invalid_status_change") {
		t.Errorf("reactivate an active account: err = %v", err)
	}
	a, err := e.svc.ReactivateAccount(t.Context(), d.manager, asleep.ID, "Came in with her ID")
	if err != nil || a.Status != core.AccountActive {
		t.Fatalf("reactivate: %+v, %v", a, err)
	}
	if tr, err := send(t, e, sleeper.UserID, asleep.ID, from.AccountNumber, tzs(100)); err != nil || tr.Status != core.TransferPosted {
		t.Errorf("send after reactivation: %+v, %v", tr, err)
	}
}
