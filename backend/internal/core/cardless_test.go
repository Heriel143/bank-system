package core_test

import (
	"bytes"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/core"
	"github.com/google/uuid"
)

// cardless is a code, made the way the app makes one.
func cardless(t *testing.T, e env, user, account uuid.UUID, place string, amount int64) (core.Withdrawal, error) {
	t.Helper()
	return e.svc.CardlessWithdraw(t.Context(), user, core.WithdrawalRequest{
		AccountID: account, Place: place, Amount: amount, ClientKey: uuid.NewString(),
	})
}

// One test for every code: the cardless withdrawals account is shared, and
// must end where it began. No other test makes codes.
func TestCardless(t *testing.T) {
	t.Parallel()
	e, _ := payEnv(t)
	e.svc.WithCardlessKey([]byte("a key for the tests, 32 bytes long."))
	d := newBranchDay(t, e)
	c, a := d.funded(t, "SAV-TZS", tzs(500_000))
	held := func() int64 {
		t.Helper()
		id, err := e.ledger.OpenBookAccount(t.Context(), core.BookLiability, "cardless_withdrawals", "TZS")
		if err != nil {
			t.Fatal(err)
		}
		b, err := e.ledger.Balances(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		return b[id]
	}
	heldBefore := held()
	balance := func() int64 { return d.balance(t, c.UserID, a.ID) }
	redeem := func(phone, code string, amount int64) (core.Withdrawal, error) {
		return e.svc.RedeemCode(t.Context(), core.RedeemRequest{Phone: phone, Code: code, Amount: amount,
			Agent: "AG-001", AgentName: "Mama Upendo Shop"})
	}

	// A code: the amount and the savings account's TSh 1,000 fee are held.
	req := core.WithdrawalRequest{AccountID: a.ID, Place: core.PlaceAgent, Amount: tzs(100_000), ClientKey: uuid.NewString()}
	w, err := e.svc.CardlessWithdraw(t.Context(), c.UserID, req)
	if err != nil || w.Status != core.CodeOpen || len(w.Code) != 6 || w.Fee != tzs(1_000) {
		t.Fatalf("code = %+v, %v", w, err)
	}
	if !w.ExpiresAt.After(time.Now().Add(29*time.Minute)) || w.ExpiresAt.After(time.Now().Add(31*time.Minute)) {
		t.Errorf("expires %v", w.ExpiresAt)
	}
	if got := balance(); got != tzs(500_000-101_000) {
		t.Errorf("balance = %d", got)
	}
	// Kept only as a hash: the code is nowhere in the row.
	var hash []byte
	e.admin.QueryRow(t.Context(), `SELECT code_hash FROM withdrawals WHERE id = $1`, w.ID).Scan(&hash)
	if len(hash) != 32 || bytes.Contains(hash, []byte(w.Code)) {
		t.Errorf("code_hash = %x", hash)
	}
	// The same key again: the same code, but not shown again.
	again, err := e.svc.CardlessWithdraw(t.Context(), c.UserID, req)
	if err != nil || again.ID != w.ID || again.Code != "" {
		t.Errorf("again = %+v, %v", again, err)
	}

	// Amounts an agent or ATM can't pay.
	for _, tt := range []struct {
		place  string
		amount int64
		code   string
	}{
		{core.PlaceAgent, tzs(1_500) + 50, "amount_step"},
		{core.PlaceATM, tzs(15_000), "amount_step"},
		{core.PlaceAgent, tzs(2_000_000), "cash_range"},
		{"bank", tzs(10_000), "invalid_place"},
	} {
		field := "amount"
		if tt.code == "invalid_place" {
			field = "place"
		}
		if _, err := cardless(t, e, c.UserID, a.ID, tt.place, tt.amount); !isField(err, field, tt.code) {
			t.Errorf("%s %d: %v", tt.place, tt.amount, err)
		}
	}

	// The wrong amount, or the wrong code: the same refusal.
	wrong := "000001"
	if w.Code == wrong {
		wrong = "000002"
	}
	if _, err := redeem(c.Phone, w.Code, tzs(50_000)); !isRule(err, "code_refused") {
		t.Errorf("wrong amount: %v", err)
	}
	if _, err := redeem(c.Phone, wrong, tzs(100_000)); !isRule(err, "code_refused") {
		t.Errorf("wrong code: %v", err)
	}
	// The phone as people say it, with the code and amount: paid out.
	local := "0" + c.Phone[4:]
	paid, err := redeem(local, w.Code, tzs(100_000))
	if err != nil || paid.Status != core.CodeUsed || paid.PayTo != "Neema M." || paid.UsedBy != "Mama Upendo Shop" {
		t.Fatalf("redeem = %+v, %v", paid, err)
	}
	if got := balance(); got != tzs(500_000-101_000) {
		t.Errorf("after the payout, balance = %d", got)
	}
	if _, err := redeem(c.Phone, w.Code, tzs(100_000)); !isRule(err, "code_refused") {
		t.Errorf("a code twice: %v", err)
	}

	// Cancelled: everything back, fee too.
	w2, err := cardless(t, e, c.UserID, a.ID, core.PlaceATM, tzs(50_000))
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.svc.CancelCode(t.Context(), c.UserID, w2.ID)
	if err != nil || got.Status != core.CodeCancelled {
		t.Fatalf("cancel = %+v, %v", got, err)
	}
	if _, err := e.svc.CancelCode(t.Context(), c.UserID, w2.ID); !isRule(err, "code_not_open") {
		t.Errorf("cancel twice: %v", err)
	}
	other := e.active(t, d.branch)
	if _, err := e.svc.CancelCode(t.Context(), other.UserID, w2.ID); !errors.Is(err, core.ErrWithdrawalNotFound) {
		t.Errorf("someone else's code: %v", err)
	}
	if got := balance(); got != tzs(500_000-101_000) {
		t.Errorf("after the cancel, balance = %d", got)
	}

	// Not used in time: given back, and no good after.
	w3, err := cardless(t, e, c.UserID, a.ID, core.PlaceAgent, tzs(20_000))
	if err != nil {
		t.Fatal(err)
	}
	n, err := e.svc.ExpireCodes(t.Context(), time.Now().Add(core.CodeLife+time.Minute))
	if err != nil || n["expired"] < 1 {
		t.Fatalf("expire = %v, %v", n, err)
	}
	if _, err := redeem(c.Phone, w3.Code, tzs(20_000)); !isRule(err, "code_refused") {
		t.Errorf("an expired code: %v", err)
	}
	if got := balance(); got != tzs(500_000-101_000) {
		t.Errorf("after the expiry, balance = %d", got)
	}

	// A payout and a cancel at once: one of them wins, and the money moves once.
	w4, err := cardless(t, e, c.UserID, a.ID, core.PlaceAgent, tzs(10_000))
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var redeemErr, cancelErr error
	wg.Go(func() { _, redeemErr = redeem(c.Phone, w4.Code, tzs(10_000)) })
	wg.Go(func() { _, cancelErr = e.svc.CancelCode(t.Context(), c.UserID, w4.ID) })
	wg.Wait()
	switch {
	case redeemErr == nil && cancelErr != nil:
		if got := balance(); got != tzs(500_000-101_000-11_000) {
			t.Errorf("paid out: balance = %d", got)
		}
	case cancelErr == nil && redeemErr != nil:
		if got := balance(); got != tzs(500_000-101_000) {
			t.Errorf("cancelled: balance = %d", got)
		}
	default:
		t.Fatalf("both or neither: redeem %v, cancel %v", redeemErr, cancelErr)
	}
	start := balance()

	// No more than three waiting.
	var codes []core.Withdrawal
	for range 3 {
		w, err := cardless(t, e, c.UserID, a.ID, core.PlaceAgent, tzs(1_000))
		if err != nil {
			t.Fatal(err)
		}
		codes = append(codes, w)
	}
	if _, err := cardless(t, e, c.UserID, a.ID, core.PlaceAgent, tzs(1_000)); !isRule(err, "too_many_cash_codes") {
		t.Errorf("a fourth: %v", err)
	}
	// Five wrong codes for the phone: its codes are all given back, and
	// the customer hears why.
	for i := range core.MaxCodeMisses {
		guess := "13579" + string(rune('0'+i))
		for _, w := range codes {
			if w.Code == guess {
				guess = "24680" + string(rune('0'+i))
			}
		}
		if _, err := redeem(c.Phone, guess, tzs(1_000)); !isRule(err, "code_refused") {
			t.Fatalf("guess %d: %v", i, err)
		}
	}
	if _, err := redeem(c.Phone, codes[0].Code, tzs(1_000)); !isRule(err, "code_refused") {
		t.Errorf("after the lock, the right code: %v", err)
	}
	if got := balance(); got != start {
		t.Errorf("after the lock, balance = %d, want %d", got, start)
	}
	var locked int
	e.admin.QueryRow(t.Context(), `SELECT count(*) FROM outbox WHERE subject = 'core.events.withdrawal.codes_locked.v1'
		AND payload->>'aggregate_id' = $1`, c.ID.String()).Scan(&locked)
	if locked != 1 {
		t.Errorf("codes_locked events: %d", locked)
	}

	// The customer's own cash limit.
	if _, err := e.svc.SetLimit(t.Context(), c.UserID, a.ID, core.ChannelCash, tzs(5_000), func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := cardless(t, e, c.UserID, a.ID, core.PlaceAgent, tzs(10_000)); !isRule(err, "own_limit") {
		t.Errorf("past my own limit: %v", err)
	}
	limits, err := e.svc.Limits(t.Context(), c.UserID, a.ID)
	if err != nil || limits[len(limits)-1].Channel != core.ChannelCash || limits[len(limits)-1].Limit != tzs(5_000) {
		t.Errorf("limits = %+v, %v", limits, err)
	}

	// Every code settled: nothing left held.
	if got := held(); got != heldBefore {
		t.Errorf("cardless withdrawals held %d, began with %d", got, heldBefore)
	}
	list, err := e.svc.MyCodes(t.Context(), c.UserID)
	if err != nil || len(list) < 7 || list[0].Code != "" {
		t.Errorf("my codes = %d, %v", len(list), err)
	}
}

func TestCardlessNotInUSD(t *testing.T) {
	t.Parallel()
	e, _ := payEnv(t)
	e.svc.WithCardlessKey([]byte("a key for the tests, 32 bytes long."))
	d := newBranchDay(t, e)
	c := e.active(t, d.branch)
	a, err := e.svc.OpenMyAccount(t.Context(), c.UserID, e.product(t, "SAV-USD").ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cardless(t, e, c.UserID, a.ID, core.PlaceAgent, 100_000); !isRule(err, "not_offered") {
		t.Errorf("USD: %v", err)
	}
	agents, err := e.svc.Agents(t.Context(), "kariakoo")
	if err != nil || len(agents) != 1 || agents[0].ID != "AG-001" {
		t.Errorf("agents = %+v, %v", agents, err)
	}
}
