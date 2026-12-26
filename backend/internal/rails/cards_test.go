package rails_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/rails"
)

// issuer is the bank, as the network sees it: approves cards ending 0001,
// declines the rest, and remembers what it was asked.
type issuer struct {
	mu       sync.Mutex
	asked    []rails.Authorize
	captured map[string]int64
	reversed map[string]bool
	refunds  map[string]int64
}

func newIssuer() *issuer {
	return &issuer{captured: map[string]int64{}, reversed: map[string]bool{}, refunds: map[string]int64{}}
}

func (b *issuer) Authorize(_ context.Context, r rails.Authorize) (rails.Authorized, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.asked = append(b.asked, r)
	if r.PAN[len(r.PAN)-4:] != "0001" {
		return rails.Authorized{Reason: "insufficient_funds", Last4: r.PAN[len(r.PAN)-4:]}, nil
	}
	return rails.Authorized{Approved: true, Amount: r.Amount, Currency: "TZS", Last4: "0001"}, nil
}

func (b *issuer) Capture(_ context.Context, ref string, amount int64) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.reversed[ref] {
		return &apperr.RuleError{Code: "not_held", Message: "not held"}
	}
	b.captured[ref] = amount
	return nil
}

func (b *issuer) Reverse(_ context.Context, ref string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reversed[ref] = true
	return nil
}

func (b *issuer) Refund(_ context.Context, ref, refundRef string, amount int64) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.refunds[refundRef] += amount
	return nil
}

func TestCardNetwork(t *testing.T) {
	t.Parallel()
	bank := newIssuer()
	s := newService(t, 0).WithIssuer(bank)
	ctx := context.Background()

	shops, err := s.CardShops(ctx)
	if err != nil || len(shops) != 4 {
		t.Fatalf("shops = %+v, %v", shops, err)
	}
	no := false
	pay := func(shop, entry, pan string, amount int64) (rails.CardTxn, error) {
		return s.PayByCard(ctx, rails.TakeCard{Shop: shop, Entry: entry, PAN: pan, ExpMonth: 12, ExpYear: 2029,
			CVV: "123", Amount: amount, AutoSettle: &no})
	}
	// Approved, and asked with the shop's details; the number not kept.
	got, err := pay("SHOP-ZANZI", "", "9834 0100 0000 0001", 6_450_000)
	if err != nil || got.Status != "approved" || got.Last4 != "0001" || got.Entry != "online" || got.Currency != "TZS" {
		t.Fatalf("pay = %+v, %v", got, err)
	}
	if a := bank.asked[0]; a.PAN != "9834010000000001" || a.Merchant != "Zanzi Online Store" || a.Country != "TZ" || a.NetworkRef != got.NetworkRef {
		t.Fatalf("asked = %+v", a)
	}
	// Declined: recorded, with why.
	if d, err := pay("SHOP-ZANZI", "", "9834010000000002", 1_000); err != nil || d.Status != "declined" || d.Reason != "insufficient_funds" {
		t.Fatalf("decline = %+v, %v", d, err)
	}
	// A shop takes cards its own way.
	if _, err := pay("SHOP-ZANZI", "chip", "9834010000000001", 1_000); !errors.Is(err, rails.ErrEntry) {
		t.Errorf("chip online: %v", err)
	}
	if _, err := pay("SHOP-NOPE", "", "9834010000000001", 1_000); !errors.Is(err, rails.ErrUnknownShop) {
		t.Errorf("unknown shop: %v", err)
	}
	// Abroad, in dollars.
	if usd, err := pay("SHOP-SAFARI", "", "9834010000000001", 1_000); err != nil || usd.Currency != "USD" {
		t.Errorf("abroad = %+v, %v", usd, err)
	}

	// Settled for less, then refunded in two goes.
	if _, err := s.SettleCard(ctx, got.NetworkRef, 7_000_000); !errors.Is(err, rails.ErrSettleAmount) {
		t.Errorf("settle more: %v", err)
	}
	st, err := s.SettleCard(ctx, got.NetworkRef, 6_000_000)
	if err != nil || st.Status != "settled" || st.Settled != 6_000_000 || bank.captured[got.NetworkRef] != 6_000_000 {
		t.Fatalf("settle = %+v, %v", st, err)
	}
	if _, err := s.ReverseCard(ctx, got.NetworkRef); !errors.Is(err, rails.ErrNotApproved) {
		t.Errorf("reverse settled: %v", err)
	}
	if r, err := s.RefundCard(ctx, got.NetworkRef, 2_000_000); err != nil || r.Refunded != 2_000_000 {
		t.Fatalf("refund = %+v, %v", r, err)
	}
	if r, err := s.RefundCard(ctx, got.NetworkRef, 0); err != nil || r.Refunded != 6_000_000 {
		t.Fatalf("refund the rest = %+v, %v", r, err)
	}
	if bank.refunds[got.NetworkRef+"-R1"] != 2_000_000 || bank.refunds[got.NetworkRef+"-R2"] != 4_000_000 {
		t.Errorf("refunds asked = %v", bank.refunds)
	}

	// Reversed.
	held, _ := pay("SHOP-ZANZI", "", "9834010000000001", 500_000)
	if r, err := s.ReverseCard(ctx, held.NetworkRef); err != nil || r.Status != "reversed" || !bank.reversed[held.NetworkRef] {
		t.Fatalf("reverse = %+v, %v", r, err)
	}
	// An ATM settles at once.
	if atm, err := pay("SHOP-ATM", "", "9834020000000001", 4_000_000); err != nil || atm.Status != "settled" || atm.Entry != "atm" {
		t.Fatalf("atm = %+v, %v", atm, err)
	}

	// The network settles in batches: approved payments older than 10 minutes.
	yes := true
	auto, err := s.PayByCard(ctx, rails.TakeCard{Shop: "SHOP-PLAZA", PAN: "9834020000000001", ExpMonth: 12, ExpYear: 2029,
		Amount: 1_000_000, AutoSettle: &yes})
	if err != nil || auto.Entry != "contactless" {
		t.Fatalf("tap = %+v, %v", auto, err)
	}
	later := newService(t, 0).WithIssuer(bank)
	later.WithClock(func() time.Time { return time.Now().Add(rails.AutoSettleAfter + time.Minute) })
	if n, err := later.SettleDue(ctx); err != nil || n < 1 || bank.captured[auto.NetworkRef] != 1_000_000 {
		t.Fatalf("settle due: %d, %v", n, err)
	}
	if n, _ := later.SettleDue(ctx); n != 0 {
		t.Errorf("settled twice: %d", n)
	}
}
