package rails_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/postgres"
	"github.com/Heriel143/bank-system/backend/internal/rails"
	"github.com/google/uuid"
)

// today is when the seeded bills are open: before every pay-by date but
// one, the market levy of 30 November 2026.
var today = time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)

func newService(t *testing.T, failRate float64) *rails.Service {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test")
	}
	pool, err := postgres.NewPool(context.Background(), postgresURL, 4)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return rails.New(pool, failRate, func() time.Time { return today })
}

func ref() string { return "test-" + uuid.NewString() }

func TestLookup(t *testing.T) {
	t.Parallel()
	s, ctx := newService(t, 0), context.Background()

	name, acct, err := s.Lookup(ctx, "MPESA", "0754 123 456")
	if err != nil || name != "Neema Lyimo" || acct != "255754123456" {
		t.Fatalf("seeded wallet = %q %q %v", name, acct, err)
	}
	if name, _, err := s.Lookup(ctx, "CRDB", "0152345678901"); err != nil || name != "Upendo Mrema" {
		t.Fatalf("seeded bank account = %q %v", name, err)
	}
	a, _, _ := s.Lookup(ctx, "AIRTEL", "0784555666")
	b, _, _ := s.Lookup(ctx, "AIRTEL", "+255784555666")
	if a == "" || a != b {
		t.Fatalf("made-up names must be stable: %q, %q", a, b)
	}
	if _, _, err := s.Lookup(ctx, "MPESA", "0754123000"); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("ending 000: %v", err)
	}
	if _, _, err := s.Lookup(ctx, "NOPE", "0754123456"); err != rails.ErrNoInstitution {
		t.Fatalf("unknown institution: %v", err)
	}
	if _, _, err := s.Lookup(ctx, "MERCHANT", "123456"); err != rails.ErrNoInstitution {
		t.Fatalf("merchants aren't on TIPS: %v", err)
	}
	if _, _, err := s.Lookup(ctx, "MPESA", "12345"); err != rails.ErrBadAccount {
		t.Fatalf("bad phone: %v", err)
	}
	list, err := s.Institutions(ctx)
	if err != nil || len(list) != 9 {
		t.Fatalf("institutions = %d, %v", len(list), err)
	}
}

func TestCreditTIPSIsIdempotent(t *testing.T) {
	t.Parallel()
	s, ctx := newService(t, 0), context.Background()
	r := ref()
	first, err := s.CreditTIPS(ctx, r, "MPESA", "0754123456", 5000000)
	if err != nil || first.Receipt == "" || first.Name != "Neema Lyimo" {
		t.Fatalf("credit = %+v, %v", first, err)
	}
	again, err := s.CreditTIPS(ctx, r, "MPESA", "+255754123456", 5000000)
	if err != nil || again.Receipt != first.Receipt {
		t.Fatalf("retry = %+v, %v; want the same receipt", again, err)
	}
	if _, err := s.CreditTIPS(ctx, r, "MPESA", "0754123456", 6000000); !errors.Is(err, apperr.ErrConflict) {
		t.Fatalf("same ref, other amount: %v", err)
	}
}

func TestRefusalsAreKept(t *testing.T) {
	t.Parallel()
	s, ctx := newService(t, 0), context.Background()
	r := ref()
	if _, err := s.CreditTIPS(ctx, r, "NMB", "20110034999", 100000); err != rails.ErrAccountClosed {
		t.Fatalf("closed account: %v", err)
	}
	if _, err := s.CreditTIPS(ctx, r, "NMB", "20110034999", 100000); err != rails.ErrAccountClosed {
		t.Fatalf("the same refusal again: %v", err)
	}

	failing := newService(t, 1)
	r = ref()
	if _, err := failing.CreditTIPS(ctx, r, "MPESA", "0754123456", 100000); err != rails.ErrDeclined {
		t.Fatalf("declined: %v", err)
	}
	// Even once the rail is healthy again, the answer to that reference stands.
	if _, err := s.CreditTIPS(ctx, r, "MPESA", "0754123456", 100000); err != rails.ErrDeclined {
		t.Fatalf("a recorded refusal stands: %v", err)
	}
}

func TestGePG(t *testing.T) {
	t.Parallel()
	s, ctx := newService(t, 0), context.Background()

	// A new bill of each kind: the seeded ones are shared with other tests.
	exact, err := s.IssueBill(ctx, rails.NewBill{Institution: "TRA", Description: "Test", Payer: "Test", Amount: 1000000})
	if err != nil || exact.Status != "open" || exact.PayType != "exact" || len(exact.ControlNumber) != 12 {
		t.Fatalf("issue = %+v, %v", exact, err)
	}
	got, err := s.Bill(ctx, exact.ControlNumber[:3]+" "+exact.ControlNumber[3:])
	if err != nil || got.Due != 1000000 {
		t.Fatalf("lookup = %+v, %v", got, err)
	}
	if _, err := s.PayBill(ctx, ref(), exact.ControlNumber, 500000); err != rails.ErrWrongAmount {
		t.Fatalf("part of an exact bill: %v", err)
	}
	r := ref()
	rc, err := s.PayBill(ctx, r, exact.ControlNumber, 1000000)
	if err != nil || rc.Receipt == "" || rc.Name != "TRA" {
		t.Fatalf("pay = %+v, %v", rc, err)
	}
	if again, err := s.PayBill(ctx, r, exact.ControlNumber, 1000000); err != nil || again.Receipt != rc.Receipt {
		t.Fatalf("retry = %+v, %v", again, err)
	}
	if b, _ := s.Bill(ctx, exact.ControlNumber); b.Status != "paid" || b.Paid != 1000000 {
		t.Fatalf("after paying: %+v", b)
	}
	if _, err := s.PayBill(ctx, ref(), exact.ControlNumber, 1000000); err != rails.ErrBillPaid {
		t.Fatalf("paid twice: %v", err)
	}

	part, err := s.IssueBill(ctx, rails.NewBill{Institution: "MNH", Description: "Test", Payer: "Test", Amount: 1000000, PayType: "partial"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.PayBill(ctx, ref(), part.ControlNumber, 400000); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PayBill(ctx, ref(), part.ControlNumber, 700000); err != rails.ErrTooMuch {
		t.Fatalf("more than due: %v", err)
	}
	if b, _ := s.Bill(ctx, part.ControlNumber); b.Due != 600000 || b.Status != "open" {
		t.Fatalf("after part: %+v", b)
	}

	if b, err := s.Bill(ctx, "991234567897"); err != nil || b.Status != "expired" {
		t.Fatalf("the market levy is past due: %+v, %v", b, err)
	}
	if _, err := s.PayBill(ctx, ref(), "991234567897", 1500000); err != rails.ErrBillExpired {
		t.Fatalf("expired: %v", err)
	}
	if _, err := s.Bill(ctx, "990000000001"); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("no such bill: %v", err)
	}
}

func TestBillers(t *testing.T) {
	t.Parallel()
	s, ctx := newService(t, 0), context.Background()
	list, err := s.Billers(ctx)
	if err != nil || len(list) < 10 || list[0].Code != "LUKU" || !list[0].GivesToken {
		t.Fatalf("billers = %+v, %v", list, err)
	}
	if _, _, err := s.LookupBiller(ctx, "LUKU", "123"); err != rails.ErrBadReference {
		t.Fatalf("short meter: %v", err)
	}
	name, ref1, err := s.LookupBiller(ctx, "AIR_VODACOM", "0754 123 456")
	if err != nil || ref1 != "255754123456" || name == "" {
		t.Fatalf("airtime lookup = %q %q %v", name, ref1, err)
	}
	if name, _, _ := s.LookupBiller(ctx, "MERCHANT", "123456"); name != "Mama Ntilie Kitchen" {
		t.Fatalf("merchant = %q", name)
	}
	if _, err := s.PayBiller(ctx, ref(), "LUKU", "04123456789", 50000); err != rails.ErrBadAmount {
		t.Fatalf("under the minimum: %v", err)
	}
	r := ref()
	rc, err := s.PayBiller(ctx, r, "LUKU", "04123456789", 2000000)
	if err != nil || len(rc.Token) != 20 || rc.Receipt == "" {
		t.Fatalf("LUKU = %+v, %v", rc, err)
	}
	if again, _ := s.PayBiller(ctx, r, "LUKU", "04123456789", 2000000); again.Token != rc.Token {
		t.Fatal("a retry gets the same token")
	}
	if rc, err := s.PayBiller(ctx, ref(), "DAWASA", "12345678", 3000000); err != nil || rc.Token != "" {
		t.Fatalf("water = %+v, %v", rc, err)
	}
	totals, err := s.Totals(ctx)
	if err != nil || totals[rails.RailBiller] < 5000000 {
		t.Fatalf("totals = %v, %v", totals, err)
	}
}
