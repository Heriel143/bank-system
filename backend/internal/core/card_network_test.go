package core_test

import (
	"strings"
	"testing"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/core"
	"github.com/Heriel143/bank-system/backend/internal/fx"
	"github.com/google/uuid"
)

// One test for every card payment: the card holds account is shared, and
// must end where it began. No other test pays by card.
func TestCardPayments(t *testing.T) {
	t.Parallel()
	e, v := cardEnv(t)
	d := newBranchDay(t, e)
	c, a := d.funded(t, "SAV-TZS", tzs(500_000))
	book := func(name string) int64 {
		t.Helper()
		id, err := e.ledger.OpenBookAccount(t.Context(), core.BookLiability, name, "TZS")
		if err != nil {
			t.Fatal(err)
		}
		b, err := e.ledger.Balances(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		return b[id]
	}
	holdsBefore, networkBefore := book("card_holds"), book("card_settlement")
	balance := func() int64 { return d.balance(t, c.UserID, a.ID) }
	events := func(subject string, id uuid.UUID) int {
		var n int
		e.admin.QueryRow(t.Context(), `SELECT count(*) FROM outbox WHERE subject = $1 AND payload->>'aggregate_id' = $2`,
			"core.events.card."+subject+".v1", id.String()).Scan(&n)
		return n
	}

	card, err := newCard(t, e, c.UserID, a.ID, core.CardVirtual, nil)
	if err != nil {
		t.Fatal(err)
	}
	det, err := e.svc.RevealCard(t.Context(), c.UserID, card.ID)
	if err != nil {
		t.Fatal(err)
	}
	online := func(amount int64, opts ...func(*core.CardAuthRequest)) core.CardAuth {
		t.Helper()
		r := core.CardAuthRequest{NetworkRef: uuid.NewString(), PAN: det.PAN, ExpMonth: det.ExpMonth, ExpYear: det.ExpYear,
			CVV: det.CVV, MerchantID: "SHOP-ZANZI", Merchant: "Zanzi Online Store", Country: "TZ", Entry: core.EntryOnline,
			Amount: amount, Currency: "TZS"}
		for _, o := range opts {
			o(&r)
		}
		got, err := e.svc.AuthorizeCard(t.Context(), r)
		if err != nil {
			t.Fatalf("authorize %+v: %v", r, err)
		}
		return got
	}
	declined := func(got core.CardAuth, reason string) {
		t.Helper()
		if got.Approved || got.Reason != reason {
			t.Errorf("= %+v, want declined %s", got, reason)
		}
	}

	// Approved: the money held at once.
	ref := uuid.NewString()
	first := online(tzs(64_500), func(r *core.CardAuthRequest) { r.NetworkRef = ref })
	if !first.Approved || first.Status != core.CardHeld || first.Amount != tzs(64_500) || first.Last4 != card.Last4 {
		t.Fatalf("approve = %+v", first)
	}
	if balance() != tzs(435_500) || book("card_holds") != holdsBefore+tzs(64_500) || events("authorized", first.ID) != 1 {
		t.Fatalf("held: balance %d, holds %d", balance(), book("card_holds")-holdsBefore)
	}
	pending := func() []bool {
		t.Helper()
		h, err := e.svc.MyAccountHistory(t.Context(), c.UserID, a.ID, "", 50)
		if err != nil {
			t.Fatal(err)
		}
		var got []bool
		for _, en := range h.Entries {
			if strings.Contains(en.Description, "Zanzi") {
				got = append(got, en.Pending)
			}
		}
		return got
	}
	// On the statement, the hold says Pending until it settles.
	if got := pending(); len(got) != 1 || !got[0] {
		t.Errorf("held line pending = %v, want [true]", got)
	}
	// The network asks again: the same answer, nothing held twice.
	if again := online(tzs(64_500), func(r *core.CardAuthRequest) { r.NetworkRef = ref }); again.ID != first.ID || balance() != tzs(435_500) {
		t.Fatalf("again = %+v, balance %d", again, balance())
	}
	view, err := e.svc.CardView(t.Context(), c.UserID, card.ID)
	if err != nil || view.SpentToday != tzs(64_500) || len(view.Activity) != 1 || view.Activity[0].Status != core.CardHeld {
		t.Fatalf("view = %+v, %v", view, err)
	}
	// Settled for less: the rest comes back.
	if _, err := e.svc.CaptureCard(t.Context(), ref, tzs(70_000)); !isRule(err, "capture_too_much") {
		t.Errorf("capture more: %v", err)
	}
	p, err := e.svc.CaptureCard(t.Context(), ref, tzs(60_000))
	if err != nil || p.Status != core.CardSettled || p.Captured != tzs(60_000) || balance() != tzs(440_000) ||
		book("card_settlement") != networkBefore+tzs(60_000) || book("card_holds") != holdsBefore {
		t.Fatalf("capture = %+v, %v; balance %d", p, err, balance())
	}
	for _, p := range pending() {
		if p {
			t.Errorf("settled, still pending: %v", pending())
		}
	}
	if _, err := e.svc.ReverseCard(t.Context(), ref); !isRule(err, "not_held") {
		t.Errorf("reverse a settled one: %v", err)
	}
	// Refunds: up to what was settled, each once.
	refund := uuid.NewString()
	if r, err := e.svc.RefundCard(t.Context(), ref, refund, tzs(20_000)); err != nil || r.Status != core.CardRefunded || balance() != tzs(460_000) {
		t.Fatalf("refund = %+v, %v; balance %d", r, err, balance())
	} else if events("refunded", r.ID) != 1 {
		t.Error("no refund event")
	}
	if _, err := e.svc.RefundCard(t.Context(), ref, refund, tzs(20_000)); err != nil || balance() != tzs(460_000) {
		t.Errorf("the same refund again: %v, balance %d", err, balance())
	}
	if _, err := e.svc.RefundCard(t.Context(), ref, uuid.NewString(), tzs(50_000)); !isRule(err, "refund_too_much") {
		t.Errorf("refund more than settled: %v", err)
	}

	// Declines, with why: nothing moves.
	declined(online(tzs(1_000), func(r *core.CardAuthRequest) { r.CVV = "000" }), "cvv_wrong")
	declined(online(tzs(1_000), func(r *core.CardAuthRequest) { r.CVV = "" }), "cvv_wrong")
	declined(online(tzs(1_000), func(r *core.CardAuthRequest) { r.ExpYear++ }), "expiry_wrong")
	declined(online(tzs(1_000), func(r *core.CardAuthRequest) { r.PAN = "4111111111111111" }), "card_unknown")
	declined(online(tzs(1_000), func(r *core.CardAuthRequest) { r.Entry, r.CVV = core.EntryChip, "" }), "virtual_online_only")
	if d := online(tzs(1_000), func(r *core.CardAuthRequest) { r.CVV = "000" }); events("declined", d.ID) != 1 {
		t.Error("a decline isn't told")
	}
	if balance() != tzs(460_000) {
		t.Fatalf("after the declines, balance %d", balance())
	}

	// Abroad: off by default; on, the shop's dollars in shillings, and 2.5%.
	safari := func(r *core.CardAuthRequest) {
		r.MerchantID, r.Merchant, r.Country, r.Currency, r.Amount = "SHOP-SAFARI", "Safari Gear Ltd", "KE", "USD", 1_000
	}
	declined(online(0, safari), "abroad_off")
	on, off := true, false
	if _, err := e.svc.SetCardControls(t.Context(), c.UserID, card.ID, core.CardControls{Abroad: &on}, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	rates, _ := fx.DevRates("development")
	rate, _ := rates.Rate(t.Context(), "USD", "TZS")
	base, _ := fx.Convert(1_000, "USD", "TZS", rate, fx.Up)
	fee := (base*250 + 9999) / 10000
	usd := online(0, safari)
	if !usd.Approved || usd.Amount != base+fee {
		t.Fatalf("abroad = %+v, want %d + %d", usd, base, fee)
	}
	before := balance()
	if p, err := e.svc.CaptureCard(t.Context(), mustRef(t, e, usd.ID), 1_000); err != nil || p.FxFee != fee || balance() != before {
		t.Fatalf("capture abroad = %+v, %v", p, err)
	}

	// Reversed by the network: all of it back.
	held := online(tzs(10_000))
	if p, err := e.svc.ReverseCard(t.Context(), mustRef(t, e, held.ID)); err != nil || p.Status != core.CardReleased || balance() != before {
		t.Fatalf("reverse = %+v, %v; balance %d", p, err, balance())
	} else if events("released", held.ID) != 1 {
		t.Error("no release event")
	}

	// Frozen.
	if _, err := e.svc.SetCardControls(t.Context(), c.UserID, card.ID, core.CardControls{Frozen: &on}, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	declined(online(tzs(1_000)), "card_frozen")
	if _, err := e.svc.SetCardControls(t.Context(), c.UserID, card.ID, core.CardControls{Frozen: &off, Online: &off}, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	declined(online(tzs(1_000)), "online_off")
	if _, err := e.svc.SetCardControls(t.Context(), c.UserID, card.ID, core.CardControls{Online: &on}, func() error { return nil }); err != nil {
		t.Fatal(err)
	}

	// Her own card limit, and her money.
	if _, err := e.svc.SetLimit(t.Context(), c.UserID, a.ID, core.ChannelCard, tzs(150_000), func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	declined(online(tzs(100_000)), "limit_exceeded")
	if _, err := e.svc.SetLimit(t.Context(), c.UserID, a.ID, core.ChannelCard, tzs(1_000_000), func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	pc, pa := d.funded(t, "SAV-TZS", tzs(10_000))
	poor, err := newCard(t, e, pc.UserID, pa.ID, core.CardVirtual, nil)
	if err != nil {
		t.Fatal(err)
	}
	pd, _ := e.svc.RevealCard(t.Context(), pc.UserID, poor.ID)
	declined(online(tzs(20_000), func(r *core.CardAuthRequest) {
		r.PAN, r.ExpMonth, r.ExpYear, r.CVV = pd.PAN, pd.ExpMonth, pd.ExpYear, pd.CVV
	}), "insufficient_funds")

	// Never settled: back after 7 days.
	stale := online(tzs(5_000))
	before = balance()
	if got, err := e.svc.ExpireCardHolds(t.Context(), time.Now().Add(6*24*time.Hour)); err != nil {
		t.Fatal(err)
	} else if got["released"] != 0 {
		t.Fatalf("released early: %v", got)
	}
	if _, err := e.svc.ExpireCardHolds(t.Context(), time.Now().Add(8*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if balance() != before+tzs(5_000) || events("released", stale.ID) != 1 {
		t.Fatalf("after expiry, balance %d, want %d", balance(), before+tzs(5_000))
	}

	// A physical card: the chip and an ATM ask for the PIN, a small tap doesn't.
	phys, err := newCard(t, e, c.UserID, a.ID, core.CardPhysical, &d.branch)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.DeliverCards(t.Context(), time.Now().AddDate(0, 0, 2)); err != nil {
		t.Fatal(err)
	}
	if phys, err = e.svc.ActivateCard(t.Context(), c.UserID, phys.ID, phys.Last4, "2580"); err != nil {
		t.Fatal(err)
	}
	pdet, _ := v.Reveal(t.Context(), mustToken(t, e, phys.ID))
	till := func(entry string, amount int64, pin string) core.CardAuth {
		return online(amount, func(r *core.CardAuthRequest) {
			r.PAN, r.ExpMonth, r.ExpYear, r.CVV, r.PIN, r.Entry = pdet.PAN, pdet.ExpMonth, pdet.ExpYear, "", pin, entry
			r.MerchantID, r.Merchant = "SHOP-PLAZA", "Shoppers Plaza Masaki"
		})
	}
	declined(till(core.EntryChip, tzs(10_000), ""), "pin_required")
	declined(till(core.EntryChip, tzs(10_000), "9999"), "pin_wrong")
	if ok := till(core.EntryChip, tzs(10_000), "2580"); !ok.Approved {
		t.Fatalf("chip = %+v", ok)
	}
	if ok := till(core.EntryContactless, tzs(50_000), ""); !ok.Approved {
		t.Fatalf("small tap = %+v", ok)
	}
	declined(till(core.EntryContactless, tzs(120_000), ""), "pin_required")
	before = balance()
	atm := till(core.EntryATM, tzs(40_000), "2580")
	if !atm.Approved || atm.Status != core.CardSettled || balance() != before-tzs(40_000) || events("authorized", atm.ID) != 1 {
		t.Fatalf("atm = %+v; balance %d", atm, balance())
	}
	// Three wrong PINs in a row: blocked, even the right one, and she hears.
	declined(till(core.EntryChip, tzs(1_000), "9999"), "pin_wrong")
	declined(till(core.EntryChip, tzs(1_000), "9999"), "pin_wrong")
	declined(till(core.EntryChip, tzs(1_000), "9999"), "pin_blocked")
	declined(till(core.EntryChip, tzs(1_000), "2580"), "pin_blocked")
	if got, _ := e.svc.MyCard(t.Context(), c.UserID, phys.ID); !got.PINBlocked || events("pin_blocked", phys.ID) != 1 {
		t.Fatalf("blocked: %+v", got)
	}
	if got, err := e.svc.SetCardPIN(t.Context(), c.UserID, phys.ID, "1357"); err != nil || got.PINBlocked {
		t.Fatalf("new PIN = %+v, %v", got, err)
	}
	if ok := till(core.EntryChip, tzs(1_000), "1357"); !ok.Approved {
		t.Fatalf("after the new PIN = %+v", ok)
	}

	// The ledger took the hold, but its answer was lost: the network heard
	// no, so the retry gives the money back, without a note.
	before = balance()
	e.ledger.dropAnswers.Store(1)
	lost := online(tzs(7_000))
	if lost.Approved || lost.Reason != "issuer_unavailable" || balance() != before-tzs(7_000) {
		t.Fatalf("lost answer = %+v; balance %d", lost, balance())
	}
	e.svc.Now = func() time.Time { return time.Now().Add(time.Minute) }
	if _, err := e.svc.RetryPostings(t.Context()); err != nil {
		t.Fatal(err)
	}
	e.svc.Now = time.Now
	var status, why string
	e.admin.QueryRow(t.Context(), `SELECT status, reason FROM card_payments WHERE id = $1`, lost.ID).Scan(&status, &why)
	if status != core.CardReleased || why != "not_confirmed" || balance() != before || events("released", lost.ID) != 0 {
		t.Fatalf("after the retry: %s %s, balance %d", status, why, balance())
	}

	// Settle what's left, so the holds account ends where it began.
	rows, err := e.admin.Query(t.Context(), `SELECT network_ref, shop_amount FROM card_payments WHERE status = 'held' AND customer_id = $1`, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	var open []struct {
		ref    string
		amount int64
	}
	for rows.Next() {
		var o struct {
			ref    string
			amount int64
		}
		rows.Scan(&o.ref, &o.amount)
		open = append(open, o)
	}
	rows.Close()
	for _, o := range open {
		if _, err := e.svc.CaptureCard(t.Context(), o.ref, o.amount); err != nil {
			t.Fatal(err)
		}
	}
	if got := book("card_holds"); got != holdsBefore {
		t.Errorf("card holds = %d, want %d", got, holdsBefore)
	}
}

func mustRef(t *testing.T, e env, id uuid.UUID) string {
	t.Helper()
	var ref string
	if err := e.admin.QueryRow(t.Context(), `SELECT network_ref FROM card_payments WHERE id = $1`, id).Scan(&ref); err != nil {
		t.Fatal(err)
	}
	return ref
}

func mustToken(t *testing.T, e env, id uuid.UUID) uuid.UUID {
	t.Helper()
	var tok uuid.UUID
	if err := e.admin.QueryRow(t.Context(), `SELECT vault_token FROM cards WHERE id = $1`, id).Scan(&tok); err != nil {
		t.Fatal(err)
	}
	return tok
}
