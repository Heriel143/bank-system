package core_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/core"
	"github.com/Heriel143/bank-system/backend/internal/rails/railsclient"
	"github.com/google/uuid"
)

// fakeRails is the outside world, in memory: a wallet, a bank, two bills
// and two billers. Accounts ending 000 don't exist; ones ending 999 are
// closed, so the rail refuses them. down makes it unreachable.
type fakeRails struct {
	down  atomic.Bool
	mu    sync.Mutex
	paid  map[string]int64 // by reference: what each payment took
	calls atomic.Int32     // payments asked for, retries included
	bills map[string]*railsclient.Bill
}

func newFakeRails() *fakeRails {
	due := time.Now().AddDate(0, 1, 0)
	return &fakeRails{paid: map[string]int64{}, bills: map[string]*railsclient.Bill{
		"991234567890": {ControlNumber: "991234567890", Institution: "Dar es Salaam City Council", Description: "Business licence",
			Payer: "Neema Mushi", Amount: 15_000_000, Due: 15_000_000, Currency: "TZS", PayType: "exact", PayBy: due, Status: "open"},
		"991234567892": {ControlNumber: "991234567892", Institution: "Muhimbili National Hospital", Description: "Hospital bill",
			Payer: "Neema Mushi", Amount: 8_750_000, Due: 8_750_000, Currency: "TZS", PayType: "partial", PayBy: due, Status: "open"},
	}}
}

var errDown = errors.New("connection refused")

func refused(status int, code string) error {
	return &railsclient.Refused{Status: status, Code: code, Message: code}
}

func (f *fakeRails) Institutions(context.Context) ([]railsclient.Institution, error) {
	if f.down.Load() {
		return nil, errDown
	}
	return []railsclient.Institution{{Code: "MPESA", Kind: "wallet", Name: "M-Pesa"}, {Code: "NMB", Kind: "bank", Name: "NMB Bank"}}, nil
}

func (f *fakeRails) Lookup(_ context.Context, institution, account string) (string, string, error) {
	if f.down.Load() {
		return "", "", errDown
	}
	acct := strings.ReplaceAll(account, " ", "")
	if institution == "MPESA" && strings.HasPrefix(acct, "0") {
		acct = "255" + acct[1:]
	}
	if strings.HasSuffix(acct, "000") {
		return "", "", refused(http.StatusNotFound, "not_found")
	}
	return "Neema Lyimo", acct, nil
}

func (f *fakeRails) pay(ref string, amount int64, acct string) (railsclient.Receipt, error) {
	f.calls.Add(1)
	if f.down.Load() {
		return railsclient.Receipt{}, errDown
	}
	if strings.HasSuffix(acct, "999") {
		return railsclient.Receipt{}, refused(http.StatusUnprocessableEntity, "account_closed")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.paid[ref]; !ok {
		f.paid[ref] = amount
	}
	return railsclient.Receipt{Ref: ref, Receipt: "RC" + ref[:8], Name: "Neema Lyimo"}, nil
}

func (f *fakeRails) CreditTIPS(_ context.Context, ref, _, account string, amount int64) (railsclient.Receipt, error) {
	return f.pay(ref, amount, account)
}

func (f *fakeRails) Bill(_ context.Context, control string) (railsclient.Bill, error) {
	if f.down.Load() {
		return railsclient.Bill{}, errDown
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	b, ok := f.bills[control]
	if !ok {
		return railsclient.Bill{}, refused(http.StatusNotFound, "not_found")
	}
	return *b, nil
}

func (f *fakeRails) PayBill(_ context.Context, ref, control string, amount int64) (railsclient.Receipt, error) {
	rc, err := f.pay(ref, amount, control)
	if err == nil {
		f.mu.Lock()
		b := f.bills[control]
		b.Paid += amount
		b.Due -= amount
		if b.Due == 0 {
			b.Status = "paid"
		}
		f.mu.Unlock()
	}
	return rc, err
}

func (f *fakeRails) Billers(context.Context) ([]railsclient.Biller, error) {
	if f.down.Load() {
		return nil, errDown
	}
	return []railsclient.Biller{
		{Code: "LUKU", Category: "electricity", Name: "TANESCO LUKU", RefLabel: "Meter number", MinAmount: 100_000, MaxAmount: 100_000_000, GivesToken: true},
		{Code: "DAWASA", Category: "water", Name: "DAWASA", RefLabel: "Customer number", MinAmount: 100_000, MaxAmount: 100_000_000},
	}, nil
}

func (f *fakeRails) LookupBiller(_ context.Context, _, reference string) (string, string, error) {
	if f.down.Load() {
		return "", "", errDown
	}
	if strings.HasSuffix(reference, "000") {
		return "", "", refused(http.StatusNotFound, "not_found")
	}
	return "Neema Mushi", reference, nil
}

func (f *fakeRails) PayBiller(_ context.Context, ref, code, reference string, amount int64) (railsclient.Receipt, error) {
	rc, err := f.pay(ref, amount, reference)
	if err == nil && code == "LUKU" {
		rc.Token = "12345678901234567890"
	}
	return rc, err
}

func (f *fakeRails) Agents(_ context.Context, q string) ([]railsclient.Agent, error) {
	if f.down.Load() {
		return nil, errDown
	}
	all := []railsclient.Agent{
		{ID: "AG-001", Kind: "agent", Name: "Mama Upendo Shop", Area: "Kariakoo", Region: "Dar es Salaam"},
		{ID: "ATM-01", Kind: "atm", Name: "BOT ATM, Samora Avenue", Area: "Posta", Region: "Dar es Salaam"},
	}
	var out []railsclient.Agent
	for _, a := range all {
		if q == "" || strings.Contains(strings.ToLower(a.Name+" "+a.Area), strings.ToLower(q)) {
			out = append(out, a)
		}
	}
	return out, nil
}

func (f *fakeRails) took(ref uuid.UUID) (int64, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n, ok := f.paid[ref.String()]
	return n, ok
}

// payEnv is an env whose payments go to a fake rails.
func payEnv(t *testing.T) (env, *fakeRails) {
	e := newEnv(t)
	rails := newFakeRails()
	e.svc.WithRails(rails)
	return e, rails
}

func payTIPS(t *testing.T, e env, user, from uuid.UUID, account string, amount int64) (core.Payment, error) {
	t.Helper()
	return e.svc.Pay(t.Context(), user, core.PaymentRequest{FromAccountID: from, Kind: core.PaymentTIPS,
		Institution: "MPESA", Account: account, Amount: amount, ClientKey: uuid.NewString()})
}

func TestPayTIPS(t *testing.T) {
	t.Parallel()
	e, rails := payEnv(t)
	d := newBranchDay(t, e)
	c, a := d.funded(t, "CUR-TZS", tzs(500_000))

	who, err := e.svc.LookupTIPS(t.Context(), "mpesa", "0754 123 456")
	if err != nil || who.Name != "Neema Lyimo" || who.Account != "255754123456" || who.InstitutionName != "M-Pesa" {
		t.Fatalf("lookup = %+v, %v", who, err)
	}
	if _, err := e.svc.LookupTIPS(t.Context(), "MPESA", "0754123000"); !isField(err, "account", "payee_not_found") {
		t.Fatalf("no such phone: %v", err)
	}
	if _, err := e.svc.LookupTIPS(t.Context(), "XX", "0754123456"); !isField(err, "institution", "unknown_institution") {
		t.Fatalf("no such wallet: %v", err)
	}

	req := core.PaymentRequest{FromAccountID: a.ID, Kind: core.PaymentTIPS, Institution: "MPESA",
		Account: "0754123456", Amount: tzs(50_000), ClientKey: uuid.NewString()}
	p, err := e.svc.Pay(t.Context(), c.UserID, req)
	// The current account's TSh 1,000 TIPS fee.
	if err != nil || p.Status != core.PaymentSent || p.Fee != tzs(1_000) || p.Receipt == "" || p.PayeeName != "Neema Lyimo" {
		t.Fatalf("pay = %+v, %v", p, err)
	}
	if got := d.balance(t, c.UserID, a.ID); got != tzs(500_000-50_000-1_000) {
		t.Errorf("balance = %d", got)
	}
	if n, ok := rails.took(p.ID); !ok || n != tzs(50_000) {
		t.Errorf("the rail took %d", n)
	}
	// The same key: the same payment, and the rail isn't asked again.
	calls := rails.calls.Load()
	again, err := e.svc.Pay(t.Context(), c.UserID, req)
	if err != nil || again.ID != p.ID || rails.calls.Load() != calls {
		t.Fatalf("retry = %+v, %v", again, err)
	}
	req.Amount++
	if _, err := e.svc.Pay(t.Context(), c.UserID, req); !errors.Is(err, core.ErrKeyReused) {
		t.Fatalf("same key, other amount: %v", err)
	}

	// The statement says who was paid, and the fee apart.
	h, err := e.svc.MyAccountHistory(t.Context(), c.UserID, a.ID, "", 10)
	if err != nil || len(h.Entries) < 2 || h.Entries[0].Description != "TIPS fee: M-Pesa" ||
		h.Entries[1].Description != "TIPS to Neema Lyimo, M-Pesa 255754123456" {
		t.Errorf("history = %+v, %v", h.Entries, err)
	}
	// In the payments list, and as a receipt.
	list, err := e.svc.MyPayments(t.Context(), c.UserID, "", 10)
	if err != nil || len(list.Payments) != 1 || list.Payments[0].FromNumber != a.AccountNumber {
		t.Errorf("payments = %+v, %v", list, err)
	}
	if got, err := e.svc.MyPayment(t.Context(), c.UserID, p.ID); err != nil || got.Receipt != p.Receipt {
		t.Errorf("receipt = %+v, %v", got, err)
	}
	other := e.active(t, d.branch)
	if _, err := e.svc.MyPayment(t.Context(), other.UserID, p.ID); !errors.Is(err, core.ErrPaymentNotFound) {
		t.Errorf("someone else's payment: %v", err)
	}

	// The customer hears of it.
	var subject string
	e.admin.QueryRow(t.Context(), `SELECT subject FROM outbox WHERE payload->>'aggregate_id' = $1`, p.ID.String()).Scan(&subject)
	if subject != "core.events.payment.sent.v1" {
		t.Errorf("outbox: %q", subject)
	}
}

func TestPaymentsNotOfferedInUSD(t *testing.T) {
	t.Parallel()
	e, _ := payEnv(t)
	d := newBranchDay(t, e)
	c := e.active(t, d.branch)
	a, err := e.svc.OpenMyAccount(t.Context(), c.UserID, e.product(t, "SAV-USD").ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := payTIPS(t, e, c.UserID, a.ID, "0754123456", 1000); !isRule(err, "not_offered") {
		t.Fatalf("USD: %v", err)
	}
}

// The rail says no: the money comes back, fee and all.
func TestPaymentRefused(t *testing.T) {
	t.Parallel()
	e, _ := payEnv(t)
	d := newBranchDay(t, e)
	c, a := d.funded(t, "SAV-TZS", tzs(100_000))

	p, err := payTIPS(t, e, c.UserID, a.ID, "0754123999", tzs(20_000))
	if err != nil || p.Status != core.PaymentRefunded || p.FailureReason != "account_closed" || p.FinishedAt == nil {
		t.Fatalf("pay = %+v, %v", p, err)
	}
	if got := d.balance(t, c.UserID, a.ID); got != tzs(100_000) {
		t.Errorf("balance after the refund = %d, want all of it back", got)
	}
	h, _ := e.svc.MyAccountHistory(t.Context(), c.UserID, a.ID, "", 10)
	if len(h.Entries) < 4 || h.Entries[1].Description != "Returned: TIPS to Neema Lyimo, M-Pesa 255754123999" {
		t.Errorf("history = %+v", h.Entries)
	}
	var subject string
	e.admin.QueryRow(t.Context(), `SELECT subject FROM outbox WHERE payload->>'aggregate_id' = $1`, p.ID.String()).Scan(&subject)
	if subject != "core.events.payment.refunded.v1" {
		t.Errorf("outbox: %q", subject)
	}
	// Refused money doesn't count against today's limits.
	limits, err := e.svc.Limits(t.Context(), c.UserID, a.ID)
	if err != nil || limits[1].Channel != core.ChannelTIPS || limits[1].Used != 0 {
		t.Errorf("limits = %+v, %v", limits, err)
	}
}

// No answer from the rail: the money is out, and the payment waits; the
// retry finishes it, and the rail takes it once.
func TestPaymentRailDown(t *testing.T) {
	t.Parallel()
	e, rails := payEnv(t)
	d := newBranchDay(t, e)
	c, a := d.funded(t, "CUR-TZS", tzs(100_000))

	// Looking up while it's down says so.
	rails.down.Store(true)
	if _, err := e.svc.LookupTIPS(t.Context(), "MPESA", "0754123456"); err == nil || !strings.Contains(err.Error(), "can't be reached") {
		t.Fatalf("lookup while down: %v", err)
	}
	rails.down.Store(false)
	if _, err := e.svc.LookupTIPS(t.Context(), "MPESA", "0754123456"); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	p, err := e.svc.Pay(ctx, c.UserID, core.PaymentRequest{FromAccountID: a.ID, Kind: core.PaymentBiller, Biller: "DAWASA",
		Reference: "12345678", Amount: tzs(30_000), ClientKey: uuid.NewString()})
	if err != nil || p.Status != core.PaymentSent || p.Fee != tzs(300) || p.Token != "" {
		t.Fatalf("water = %+v, %v", p, err)
	}
	rails.down.Store(true)
	_, err = e.svc.Pay(ctx, c.UserID, core.PaymentRequest{FromAccountID: a.ID, Kind: core.PaymentBiller, Biller: "DAWASA",
		Reference: "12345678", Amount: tzs(10_000), ClientKey: uuid.NewString()})
	if err == nil {
		t.Fatal("a payment while the rail is down from the start is refused: its payee can't be checked")
	}

	// Down after the lookup: simulate by sending through a rail that drops
	// the payment call only.
	flaky := &dropPay{fakeRails: rails}
	rails.down.Store(false)
	e.svc.WithRails(flaky)
	flaky.drop.Store(true)
	p, err = e.svc.Pay(ctx, c.UserID, core.PaymentRequest{FromAccountID: a.ID, Kind: core.PaymentBiller, Biller: "LUKU",
		Reference: "04123456789", Amount: tzs(20_000), ClientKey: uuid.NewString()})
	if err != nil || p.Status != core.PaymentSending {
		t.Fatalf("no answer = %+v, %v", p, err)
	}
	if got := d.balance(t, c.UserID, a.ID); got != tzs(100_000-30_000-300-20_000-300) {
		t.Errorf("the money is out while it waits: %d", got)
	}
	flaky.drop.Store(false)
	e.svc.Now = func() time.Time { return time.Now().Add(time.Minute) }
	if _, err := e.svc.RetryPostings(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := e.svc.MyPayment(ctx, c.UserID, p.ID)
	if err != nil || got.Status != core.PaymentSent || got.Token == "" {
		t.Fatalf("after the retry = %+v, %v", got, err)
	}
	if n, ok := rails.took(p.ID); !ok || n != tzs(20_000) {
		t.Errorf("the rail took %d", n)
	}
}

// dropPay is a rail that loses its answers to payments, while drop is set.
type dropPay struct {
	*fakeRails
	drop atomic.Bool
}

func (d *dropPay) PayBiller(ctx context.Context, ref, code, reference string, amount int64) (railsclient.Receipt, error) {
	if d.drop.Load() {
		return railsclient.Receipt{}, errDown
	}
	return d.fakeRails.PayBiller(ctx, ref, code, reference, amount)
}

func TestPayGePG(t *testing.T) {
	t.Parallel()
	e, rails := payEnv(t)
	d := newBranchDay(t, e)
	c, a := d.funded(t, "CUR-TZS", tzs(500_000))
	gepg := func(control string, amount int64) (core.Payment, error) {
		return e.svc.Pay(t.Context(), c.UserID, core.PaymentRequest{FromAccountID: a.ID, Kind: core.PaymentGePG,
			ControlNumber: control, Amount: amount, ClientKey: uuid.NewString()})
	}

	if _, err := e.svc.GePGBill(t.Context(), "990000000000"); !isField(err, "control_number", "bill_not_found") {
		t.Fatalf("no such bill: %v", err)
	}
	if _, err := gepg("991234567890", tzs(100_000)); !isField(err, "amount", "bill_amount") {
		t.Fatalf("part of an exact bill: %v", err)
	}
	// No amount: the bill's.
	p, err := gepg("991 234 567 890", 0)
	if err != nil || p.Status != core.PaymentSent || p.Amount != tzs(150_000) || p.Fee != tzs(300) || p.Target != "991234567890" {
		t.Fatalf("exact = %+v, %v", p, err)
	}
	if _, err := gepg("991234567890", 0); !isRule(err, "bill_paid") {
		t.Fatalf("paid twice: %v", err)
	}
	h, _ := e.svc.MyAccountHistory(t.Context(), c.UserID, a.ID, "", 10)
	if len(h.Entries) < 2 || h.Entries[1].Description != "GePG 991234567890: Dar es Salaam City Council, Business licence" {
		t.Errorf("history = %+v", h.Entries)
	}

	if _, err := gepg("991234567892", tzs(90_000)); !isField(err, "amount", "more_than_due") {
		t.Fatalf("more than due: %v", err)
	}
	if p, err := gepg("991234567892", tzs(50_000)); err != nil || p.Status != core.PaymentSent {
		t.Fatalf("partial = %+v, %v", p, err)
	}
	if b, _ := rails.Bill(t.Context(), "991234567892"); b.Due != tzs(37_500) {
		t.Errorf("still due = %d", b.Due)
	}
}

func TestLimits(t *testing.T) {
	t.Parallel()
	e, _ := payEnv(t)
	d := newBranchDay(t, e)
	c, a := d.funded(t, "SAV-TZS", tzs(1_000_000))
	_, other := d.funded(t, "SAV-TZS", 0)
	asked := 0
	confirm := func() error { asked++; return nil }

	limits, err := e.svc.Limits(t.Context(), c.UserID, a.ID)
	// Savings pay out cash too, within the daily withdrawal limit.
	// And cards, within TSh 1,000,000 until she says otherwise.
	if err != nil || len(limits) != 5 || limits[0].Channel != core.ChannelTransfer || limits[0].Max != tzs(5_000_000) ||
		limits[2].Limit != tzs(5_000_000) || limits[2].Own || limits[3].Channel != core.ChannelCash ||
		limits[3].Max != tzs(2_000_000) || limits[4].Channel != core.ChannelCard || limits[4].Limit != tzs(1_000_000) ||
		limits[4].Max != tzs(5_000_000) {
		t.Fatalf("limits = %+v, %v", limits, err)
	}
	// Lowering: no PIN.
	limits, err = e.svc.SetLimit(t.Context(), c.UserID, a.ID, core.ChannelTIPS, tzs(30_000), confirm)
	if err != nil || asked != 0 || limits[1].Limit != tzs(30_000) || !limits[1].Own {
		t.Fatalf("lower = %+v, %v, asked %d", limits, err, asked)
	}
	if _, err := payTIPS(t, e, c.UserID, a.ID, "0754123456", tzs(20_000)); err != nil {
		t.Fatal(err)
	}
	if _, err := payTIPS(t, e, c.UserID, a.ID, "0754123456", tzs(20_000)); !isRule(err, "own_limit") {
		t.Fatalf("over her own limit: %v", err)
	}
	// Other channels have their own: a transfer still goes.
	if _, err := send(t, e, c.UserID, a.ID, other.AccountNumber, tzs(20_000)); err != nil {
		t.Fatalf("transfer: %v", err)
	}
	// Raising: the PIN, every time.
	if _, err := e.svc.SetLimit(t.Context(), c.UserID, a.ID, core.ChannelTIPS, tzs(100_000), func() error { return core.ErrConfirmRequired }); !errors.Is(err, core.ErrConfirmRequired) {
		t.Fatalf("raise without the PIN: %v", err)
	}
	if _, err := e.svc.SetLimit(t.Context(), c.UserID, a.ID, core.ChannelTIPS, tzs(100_000), confirm); err != nil || asked != 1 {
		t.Fatalf("raise: %v, asked %d", err, asked)
	}
	if _, err := e.svc.SetLimit(t.Context(), c.UserID, a.ID, core.ChannelTIPS, tzs(6_000_000), confirm); !isField(err, "limit", "above_max") {
		t.Fatalf("above the product's: %v", err)
	}
	if _, err := e.svc.SetLimit(t.Context(), c.UserID, a.ID, "crypto", 1, confirm); !isField(err, "channel", "invalid_channel") {
		t.Fatalf("no such channel: %v", err)
	}
	// Her transfer limit holds too.
	if _, err := e.svc.SetLimit(t.Context(), c.UserID, a.ID, core.ChannelTransfer, tzs(25_000), confirm); err != nil {
		t.Fatal(err)
	}
	if _, err := send(t, e, c.UserID, a.ID, other.AccountNumber, tzs(10_000)); !isRule(err, "own_limit") {
		t.Fatalf("transfer over her own limit: %v", err)
	}
	limits, _ = e.svc.Limits(t.Context(), c.UserID, a.ID)
	if limits[0].Used != tzs(20_000) || limits[1].Used != tzs(20_000) {
		t.Errorf("used = %+v", limits)
	}
	// Someone else's account: not found.
	stranger := e.active(t, d.branch)
	if _, err := e.svc.Limits(t.Context(), stranger.UserID, a.ID); !errors.Is(err, core.ErrAccountNotFound) {
		t.Errorf("someone else's limits: %v", err)
	}
}

// Transfers, TIPS and bills share the product's daily limit.
func TestPaymentsShareTheDailyLimit(t *testing.T) {
	t.Parallel()
	e, _ := payEnv(t)
	d := newBranchDay(t, e)
	c, a := d.funded(t, "SAV-TZS", tzs(9_000_000))
	_, other := d.funded(t, "SAV-TZS", 0)
	if _, err := send(t, e, c.UserID, a.ID, other.AccountNumber, tzs(1_000_000)); err != nil {
		t.Fatal(err)
	}
	// Under the review threshold, to a payee paid before: TSh 1M a time.
	for range 3 {
		if _, err := payTIPS(t, e, c.UserID, a.ID, "0754123456", tzs(1_000_000)); err != nil && !isRule(err, "payment_review") {
			t.Fatal(err)
		}
	}
	limits, _ := e.svc.Limits(t.Context(), c.UserID, a.ID)
	spent := limits[0].Used + limits[1].Used + limits[2].Used
	if _, err := payTIPS(t, e, c.UserID, a.ID, "0754123456", tzs(5_000_000)-spent+1); !isRule(err, "transfer_limit") {
		t.Fatalf("past the product's limit, together: %v (spent %d)", err, spent)
	}
}
