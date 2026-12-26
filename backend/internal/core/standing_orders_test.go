package core_test

import (
	"errors"
	"testing"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/core"
	"github.com/google/uuid"
)

func day(s string) time.Time {
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return d
}

func TestNextDue(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		freq string
		day  int
		from string
		want string
	}{
		{core.Weekly, 1, "2026-12-17", "2026-12-21"}, // a Thursday: the next Monday
		{core.Weekly, 4, "2026-12-17", "2026-12-17"}, // Thursday itself
		{core.Weekly, 7, "2026-12-21", "2026-12-27"}, // Sunday is 7
		{core.Monthly, 25, "2026-12-17", "2026-12-25"},
		{core.Monthly, 5, "2026-12-17", "2027-01-05"}, // into next month, and year
		{core.Monthly, 17, "2026-12-17", "2026-12-17"},
		{core.Monthly, 28, "2027-02-01", "2027-02-28"},
	} {
		if got := core.NextDue(tt.freq, tt.day, day(tt.from)).Format("2006-01-02"); got != tt.want {
			t.Errorf("%s on %d from %s = %s, want %s", tt.freq, tt.day, tt.from, got, tt.want)
		}
	}
}

// One test runs the job, and not in parallel: it pays every order due in
// the database. It cancels what it leaves, so nothing stays due.
func TestStandingOrders(t *testing.T) {
	e, rails := payEnv(t)
	d := newBranchDay(t, e)
	c, a := d.funded(t, "CUR-TZS", tzs(100_000))
	_, to := d.funded(t, "SAV-TZS", 0)
	now := time.Now()
	today := core.BusinessDate(now)
	weekday := int((today.Weekday()+6)%7 + 1)
	week := func(n int) time.Time { return now.AddDate(0, 0, 7*n) }
	run := func(at time.Time) core.StandingOrdersRun {
		t.Helper()
		got, err := e.svc.RunJob(t.Context(), headOffice("admin"), core.JobStandingOrders, &at)
		if err != nil {
			t.Fatalf("run %s: %v", at, err)
		}
		return got.(core.StandingOrdersRun)
	}
	order := func(r core.StandingOrderRequest) (core.StandingOrder, error) {
		r.FromAccountID, r.ClientKey = a.ID, uuid.NewString()
		if r.Frequency == "" {
			r.Frequency, r.Day = core.Weekly, weekday
		}
		if r.StartDate == "" {
			r.StartDate = today.Format("2006-01-02")
		}
		return e.svc.CreateStandingOrder(t.Context(), c.UserID, r)
	}

	// Weekly, from today: due today, to Neema M.
	o, err := order(core.StandingOrderRequest{Kind: core.OrderTransfer, ToAccountNumber: to.AccountNumber,
		Amount: tzs(10_000), Note: "Rent"})
	if err != nil || o.NextRun != today.Format("2006-01-02") || o.PayeeName != "Neema M." || o.Status != core.OrderActive {
		t.Fatalf("order = %+v, %v", o, err)
	}
	sum := run(now)
	if sum.Paid < 1 {
		t.Errorf("run = %+v", sum)
	}
	if got := d.balance(t, c.UserID, a.ID); got != tzs(100_000-10_000-500) {
		t.Errorf("after one run, balance = %d", got)
	}
	// Again the same day: nothing is due, nothing moves.
	run(now)
	if got := d.balance(t, c.UserID, a.ID); got != tzs(100_000-10_000-500) {
		t.Errorf("a rerun moved money: %d", got)
	}
	got, err := e.svc.MyStandingOrder(t.Context(), c.UserID, o.ID)
	if err != nil || got.NextRun != today.AddDate(0, 0, 7).Format("2006-01-02") || len(got.Runs) != 1 ||
		got.Runs[0].Result != core.RunPaid || got.Runs[0].TransferID == nil {
		t.Fatalf("after a run = %+v, %v", got, err)
	}
	// A week on: paid again.
	run(week(1))
	if got := d.balance(t, c.UserID, a.ID); got != tzs(100_000-2*10_500) {
		t.Errorf("after two runs, balance = %d", got)
	}

	// Paused: not paid. Resumed: from the next date.
	if o, err = e.svc.SetStandingOrderStatus(t.Context(), c.UserID, o.ID, core.OrderPaused); err != nil || o.Status != core.OrderPaused {
		t.Fatalf("pause = %+v, %v", o, err)
	}
	run(week(2))
	if got := d.balance(t, c.UserID, a.ID); got != tzs(100_000-2*10_500) {
		t.Errorf("paused, yet paid: %d", got)
	}
	if _, err := e.svc.SetStandingOrderStatus(t.Context(), c.UserID, o.ID, core.OrderPaused); !isRule(err, "order_status") {
		t.Errorf("paused twice: %v", err)
	}
	if o, err = e.svc.SetStandingOrderStatus(t.Context(), c.UserID, o.ID, core.OrderActive); err != nil || o.Status != core.OrderActive {
		t.Fatalf("resume = %+v, %v", o, err)
	}
	other := e.active(t, d.branch)
	if _, err := e.svc.MyStandingOrder(t.Context(), other.UserID, o.ID); !errors.Is(err, core.ErrOrderNotFound) {
		t.Errorf("someone else's: %v", err)
	}
	if o, err = e.svc.SetStandingOrderStatus(t.Context(), c.UserID, o.ID, core.OrderCancelled); err != nil || o.Status != core.OrderCancelled {
		t.Fatalf("cancel = %+v, %v", o, err)
	}

	// More than the account has: refused three times, then paused.
	big, err := order(core.StandingOrderRequest{Kind: core.OrderTransfer, ToAccountNumber: to.AccountNumber, Amount: tzs(500_000)})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		run(week(i))
	}
	big, _ = e.svc.MyStandingOrder(t.Context(), c.UserID, big.ID)
	if big.Status != core.OrderPaused || big.Failures != 3 || len(big.Runs) != 3 || big.Runs[0].Reason != "insufficient_funds" {
		t.Errorf("after three failures = %+v", big)
	}
	var paused int
	e.admin.QueryRow(t.Context(), `SELECT count(*) FROM outbox WHERE subject = 'core.events.standing_order.paused.v1'
		AND payload->>'aggregate_id' = $1`, big.ID.String()).Scan(&paused)
	if paused != 1 {
		t.Errorf("paused events: %d", paused)
	}

	// A bill, monthly, ending after its first payment.
	first := core.NextDue(core.Monthly, 10, today)
	bill, err := order(core.StandingOrderRequest{Kind: core.OrderBiller, Biller: "LUKU", Reference: "04123456789",
		Amount: tzs(20_000), Frequency: core.Monthly, Day: 10, EndDate: first.Format("2006-01-02")})
	if err != nil || bill.NextRun != first.Format("2006-01-02") {
		t.Fatalf("bill order = %+v, %v", bill, err)
	}
	run(first.Add(5 * time.Hour))
	bill, _ = e.svc.MyStandingOrder(t.Context(), c.UserID, bill.ID)
	if bill.Status != core.OrderEnded || len(bill.Runs) != 1 || bill.Runs[0].PaymentID == nil {
		t.Errorf("after its one payment = %+v", bill)
	}
	if n, ok := rails.took(*bill.Runs[0].PaymentID); !ok || n != tzs(20_000) {
		t.Errorf("the biller took %d", n)
	}

	// What can't be an order.
	if _, err := order(core.StandingOrderRequest{Kind: core.PaymentGePG, Amount: 100}); !isField(err, "kind", "invalid_kind") {
		t.Errorf("GePG: %v", err)
	}
	if _, err := order(core.StandingOrderRequest{Kind: core.OrderTransfer, ToAccountNumber: to.AccountNumber, Amount: 100,
		StartDate: today.AddDate(0, 0, -1).Format("2006-01-02")}); !isField(err, "start_date", "in_past") {
		t.Errorf("from yesterday: %v", err)
	}
	if _, err := order(core.StandingOrderRequest{Kind: core.OrderTransfer, ToAccountNumber: a.AccountNumber, Amount: 100}); !isField(err, "to_account_number", "same_account") {
		t.Errorf("to itself: %v", err)
	}
	if _, err := order(core.StandingOrderRequest{Kind: core.OrderTransfer, ToAccountNumber: to.AccountNumber, Amount: 100,
		Frequency: core.Monthly, Day: 31}); !isField(err, "day", "invalid_day") {
		t.Errorf("the 31st: %v", err)
	}
	if _, err := order(core.StandingOrderRequest{Kind: core.OrderTIPS, Institution: "MPESA", Account: "0754123000",
		Amount: 100}); !isField(err, "account", "payee_not_found") {
		t.Errorf("no such phone: %v", err)
	}

	// Leave nothing due for anyone else.
	list, err := e.svc.MyStandingOrders(t.Context(), c.UserID)
	if err != nil || len(list) != 3 || list[0].Status != core.OrderPaused {
		t.Errorf("my orders = %+v, %v", list, err)
	}
	for _, o := range list {
		if o.Status == core.OrderActive || o.Status == core.OrderPaused {
			if _, err := e.svc.SetStandingOrderStatus(t.Context(), c.UserID, o.ID, core.OrderCancelled); err != nil {
				t.Error(err)
			}
		}
	}
}
