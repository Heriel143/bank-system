package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Heriel143/bank-system/backend/internal/core/coredb"
	"github.com/Heriel143/bank-system/backend/internal/core/coreevents"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/audit"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Standing orders: a transfer, a TIPS payment or a bill, paid again and
// again. The customer confirms with the PIN once, when setting it up; each
// morning a job pays the orders due, as them, under a key for the order and
// the date. Three failures in a row pause an order.

const (
	OrderTransfer = "transfer"
	OrderTIPS     = "tips"
	OrderBiller   = "biller"

	OrderActive    = "active"
	OrderPaused    = "paused"
	OrderEnded     = "ended"
	OrderCancelled = "cancelled"

	Weekly  = "weekly"
	Monthly = "monthly"

	// MaxStandingOrders is how many live (active or paused) orders a
	// customer may have.
	MaxStandingOrders = 20
	// OrderFailuresToPause is how many failures in a row pause an order.
	OrderFailuresToPause = 3

	RunPaid   = "paid"
	RunHeld   = "held" // a transfer held for a reviewer: it may still go
	RunFailed = "failed"
)

var (
	ErrOrderNotFound     = fmt.Errorf("standing order %w", apperr.ErrNotFound)
	ErrTooManyOrders     = apperr.NewRule("too_many_orders", "you have 20 standing orders already: cancel one first")
	ErrOrderStatus       = apperr.NewRule("order_status", "this standing order can't change that way now")
	ErrOrderGePG         = apperr.FieldError("kind", "invalid_kind", "must be transfer, tips or biller: a GePG bill is paid once")
	ErrOrderEndsTooSoon  = apperr.FieldError("end_date", "before_start", "must be on or after the start date")
	ErrOrderStartsInPast = apperr.FieldError("start_date", "in_past", "can't be before today")
)

// StandingOrder is a standing order, as the API shows it.
type StandingOrder struct {
	ID            uuid.UUID  `json:"id"`
	FromAccountID uuid.UUID  `json:"from_account_id"`
	FromNumber    string     `json:"from_account_number,omitempty"`
	Kind          string     `json:"kind"`
	Target        string     `json:"target"`
	TargetName    string     `json:"target_name,omitempty"`
	Reference     string     `json:"reference,omitempty"`
	PayeeName     string     `json:"payee_name"`
	Amount        int64      `json:"amount"`
	Currency      string     `json:"currency"`
	Note          string     `json:"note,omitempty"`
	Frequency     string     `json:"frequency"`
	Day           int        `json:"day"`
	StartDate     string     `json:"start_date"`
	EndDate       *string    `json:"end_date,omitempty"`
	NextRun       string     `json:"next_run"`
	Status        string     `json:"status"`
	Failures      int        `json:"failures"`
	LastRunAt     *time.Time `json:"last_run_at,omitempty"`
	LastResult    string     `json:"last_result,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	Runs          []OrderRun `json:"runs,omitempty"`
}

// OrderRun is what happened on one date an order was due.
type OrderRun struct {
	Date       string     `json:"date"`
	Result     string     `json:"result"` // paid, held or failed
	TransferID *uuid.UUID `json:"transfer_id,omitempty"`
	PaymentID  *uuid.UUID `json:"payment_id,omitempty"`
	Reason     string     `json:"reason,omitempty"`
}

const dateLayout = "2006-01-02"

func toStandingOrder(o coredb.StandingOrder) StandingOrder {
	out := StandingOrder{
		ID: o.ID, FromAccountID: o.FromAccountID, Kind: o.Kind, Target: o.Target, TargetName: o.TargetName,
		Reference: o.Reference, PayeeName: o.PayeeName, Amount: o.Amount, Currency: o.Currency, Note: o.Note,
		Frequency: o.Frequency, Day: int(o.Day), StartDate: o.StartDate.Format(dateLayout),
		NextRun: o.NextRun.Format(dateLayout), Status: o.Status, Failures: int(o.Failures),
		LastRunAt: o.LastRunAt, LastResult: o.LastResult, CreatedAt: o.CreatedAt,
	}
	if o.EndDate.Valid {
		d := o.EndDate.Time.Format(dateLayout)
		out.EndDate = &d
	}
	return out
}

// isoDay is Monday 1 to Sunday 7.
func isoDay(t time.Time) int { return (int(t.Weekday())+6)%7 + 1 }

// nextDue is the first date on or after from that the order is due.
func nextDue(frequency string, day int, from time.Time) time.Time {
	from = time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC)
	if frequency == Weekly {
		return from.AddDate(0, 0, (day-isoDay(from)+7)%7)
	}
	d := time.Date(from.Year(), from.Month(), day, 0, 0, 0, 0, time.UTC)
	if d.Before(from) {
		d = d.AddDate(0, 1, 0)
	}
	return d
}

// StandingOrderRequest is a new standing order.
type StandingOrderRequest struct {
	FromAccountID   uuid.UUID
	Kind            string
	ToAccountNumber string // transfer
	Institution     string // tips
	Account         string // tips
	Biller          string // biller
	Reference       string // biller
	Amount          int64
	Note            string
	Frequency       string
	Day             int
	StartDate       string // 2026-12-25
	EndDate         string // optional
	ClientKey       string
}

// CreateStandingOrder sets up a standing order, after asking the network
// who the payee is. The same client key again returns the first order.
func (s *Service) CreateStandingOrder(ctx context.Context, userID uuid.UUID, r StandingOrderRequest) (StandingOrder, error) {
	if r.ClientKey == "" || len(r.ClientKey) > 100 {
		return StandingOrder{}, ErrMissingClientKey
	}
	r.Note = strings.TrimSpace(r.Note)
	today := BusinessDate(s.Now())
	var v apperr.ValidationError
	switch r.Kind {
	case OrderTransfer, OrderTIPS, OrderBiller:
	case PaymentGePG:
		return StandingOrder{}, ErrOrderGePG
	default:
		v.AddCode("kind", "invalid_kind", "must be transfer, tips or biller")
	}
	if r.Amount <= 0 {
		v.AddCode("amount", "invalid_amount", "must be more than zero, in minor units")
	}
	if utf8.RuneCountInString(r.Note) > 140 {
		v.AddCode("note", "too_long", "must be at most 140 characters long")
	}
	switch {
	case r.Frequency == Weekly && (r.Day < 1 || r.Day > 7):
		v.AddCode("day", "invalid_day", "must be 1, Monday, to 7, Sunday")
	case r.Frequency == Monthly && (r.Day < 1 || r.Day > 28):
		v.AddCode("day", "invalid_day", "must be 1 to 28")
	case r.Frequency != Weekly && r.Frequency != Monthly:
		v.AddCode("frequency", "invalid_frequency", "must be weekly or monthly")
	}
	start, err := time.Parse(dateLayout, r.StartDate)
	if err != nil {
		v.AddCode("start_date", "invalid_date", "must be a date like 2026-12-25")
	} else if start.Before(today) {
		return StandingOrder{}, ErrOrderStartsInPast
	}
	var end pgtype.Date
	if r.EndDate != "" {
		e, err := time.Parse(dateLayout, r.EndDate)
		switch {
		case err != nil:
			v.AddCode("end_date", "invalid_date", "must be a date like 2027-12-25")
		case !start.IsZero() && e.Before(start):
			return StandingOrder{}, ErrOrderEndsTooSoon
		default:
			end = pgtype.Date{Time: e, Valid: true}
		}
	}
	if err := v.Err(); err != nil {
		return StandingOrder{}, err
	}
	me, err := s.MyProfile(ctx, userID)
	if err != nil {
		return StandingOrder{}, err
	}
	if prior, err := s.q.GetStandingOrderByKey(ctx, coredb.GetStandingOrderByKeyParams{CustomerID: me.ID, ClientKey: r.ClientKey}); err == nil {
		return toStandingOrder(prior), nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return StandingOrder{}, fmt.Errorf("order by key: %w", err)
	}
	from, err := s.q.GetAccount(ctx, r.FromAccountID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && from.CustomerID != me.ID) {
		return StandingOrder{}, ErrAccountNotFound
	}
	if err != nil {
		return StandingOrder{}, fmt.Errorf("get account: %w", err)
	}
	if from.Status != AccountActive {
		return StandingOrder{}, ErrAccountNotActive
	}
	product, err := s.q.GetProduct(ctx, from.ProductID)
	if err != nil {
		return StandingOrder{}, fmt.Errorf("get product: %w", err)
	}
	if r.Amount > product.DailyTransferLimit {
		return StandingOrder{}, ErrTransferLimit
	}

	// Who is paid, as the network says: the order keeps it.
	p := coredb.InsertStandingOrderParams{
		CustomerID: me.ID, UserID: userID, ClientKey: r.ClientKey, FromAccountID: from.ID, Kind: r.Kind,
		Amount: r.Amount, Currency: from.Currency, Note: r.Note, Frequency: r.Frequency, Day: int16(r.Day),
		StartDate: start, EndDate: end, NextRun: nextDue(r.Frequency, r.Day, start),
	}
	switch r.Kind {
	case OrderTransfer:
		to, err := s.LookupRecipient(ctx, userID, r.ToAccountNumber)
		if err != nil {
			return StandingOrder{}, err
		}
		if to.AccountNumber == from.AccountNumber {
			return StandingOrder{}, apperr.FieldError("to_account_number", "same_account", "can't be the account it's paid from")
		}
		if to.Currency != from.Currency {
			return StandingOrder{}, apperr.FieldError("to_account_number", "currency_mismatch", "must be in the same currency")
		}
		p.Target, p.PayeeName = to.AccountNumber, to.Name
	case OrderTIPS, OrderBiller:
		if from.Currency != "TZS" || (r.Kind == OrderTIPS && product.TipsFee == nil) || (r.Kind == OrderBiller && product.BillFee == nil) {
			return StandingOrder{}, ErrNotOffered
		}
		if r.Kind == OrderTIPS {
			who, err := s.LookupTIPS(ctx, r.Institution, r.Account)
			if err != nil {
				return StandingOrder{}, err
			}
			p.Target, p.TargetName, p.Reference, p.PayeeName = who.Institution, who.InstitutionName, who.Account, who.Name
		} else {
			who, err := s.LookupBiller(ctx, r.Biller, r.Reference)
			if err != nil {
				return StandingOrder{}, err
			}
			p.Target, p.Reference, p.PayeeName = who.Biller, who.Reference, who.Name
			p.TargetName = who.Biller
			if list, err := s.Billers(ctx); err == nil {
				for _, b := range list {
					if b.Code == who.Biller {
						p.TargetName = b.Name
					}
				}
			}
		}
	}
	if end.Valid && p.NextRun.After(end.Time) {
		return StandingOrder{}, apperr.FieldError("end_date", "never_due", "ends before the first date it would pay")
	}

	var o coredb.StandingOrder
	err = s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		n, err := q.CountLiveStandingOrders(ctx, me.ID)
		if err != nil {
			return fmt.Errorf("count orders: %w", err)
		}
		if n >= MaxStandingOrders {
			return ErrTooManyOrders
		}
		o, err = q.InsertStandingOrder(ctx, p)
		if uniqueViolation(err) == "standing_orders_customer_id_client_key_key" {
			return errSameKeyRace
		}
		if err != nil {
			return fmt.Errorf("insert order: %w", err)
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor: userID.String(), Action: "standing_order.create", Target: o.ID.String(),
			Details: map[string]any{"kind": o.Kind, "target": o.Target, "reference": o.Reference, "amount": o.Amount,
				"frequency": o.Frequency, "day": o.Day, "start": r.StartDate, "end": r.EndDate},
		})
	})
	if errors.Is(err, errSameKeyRace) {
		return s.CreateStandingOrder(ctx, userID, r)
	}
	if err != nil {
		return StandingOrder{}, err
	}
	return s.orderView(ctx, o, false)
}

// orderView is an order as the API shows it, with its last runs if asked.
func (s *Service) orderView(ctx context.Context, o coredb.StandingOrder, runs bool) (StandingOrder, error) {
	out := toStandingOrder(o)
	if a, err := s.q.GetAccount(ctx, o.FromAccountID); err == nil {
		out.FromNumber = a.AccountNumber
	}
	if runs {
		rows, err := s.q.StandingOrderRuns(ctx, o.ID)
		if err != nil {
			return StandingOrder{}, fmt.Errorf("order runs: %w", err)
		}
		out.Runs = make([]OrderRun, len(rows))
		for i, r := range rows {
			out.Runs[i] = OrderRun{Date: r.RunDate.Format(dateLayout), Result: r.Result, TransferID: r.TransferID,
				PaymentID: r.PaymentID, Reason: r.Reason}
		}
	}
	return out, nil
}

// MyStandingOrders lists the customer's orders: live ones first.
func (s *Service) MyStandingOrders(ctx context.Context, userID uuid.UUID) ([]StandingOrder, error) {
	me, err := s.MyProfile(ctx, userID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.CustomerStandingOrders(ctx, me.ID)
	if err != nil {
		return nil, fmt.Errorf("orders: %w", err)
	}
	out := make([]StandingOrder, 0, len(rows))
	for _, o := range rows {
		v, err := s.orderView(ctx, o, false)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func (s *Service) myOrder(ctx context.Context, userID, id uuid.UUID) (coredb.StandingOrder, error) {
	me, err := s.MyProfile(ctx, userID)
	if err != nil {
		return coredb.StandingOrder{}, err
	}
	o, err := s.q.GetStandingOrder(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && o.CustomerID != me.ID) {
		return coredb.StandingOrder{}, ErrOrderNotFound
	}
	if err != nil {
		return coredb.StandingOrder{}, fmt.Errorf("get order: %w", err)
	}
	return o, nil
}

// MyStandingOrder is one order, with its last runs.
func (s *Service) MyStandingOrder(ctx context.Context, userID, id uuid.UUID) (StandingOrder, error) {
	o, err := s.myOrder(ctx, userID, id)
	if err != nil {
		return StandingOrder{}, err
	}
	return s.orderView(ctx, o, true)
}

// SetStandingOrderStatus pauses, resumes or cancels an order. A resumed
// order pays next on its first date from today: missed dates are not
// caught up.
func (s *Service) SetStandingOrderStatus(ctx context.Context, userID, id uuid.UUID, status string) (StandingOrder, error) {
	o, err := s.myOrder(ctx, userID, id)
	if err != nil {
		return StandingOrder{}, err
	}
	var from []string
	switch status {
	case OrderPaused:
		from = []string{OrderActive}
	case OrderActive:
		from = []string{OrderPaused}
	case OrderCancelled:
		from = []string{OrderActive, OrderPaused}
	default:
		return StandingOrder{}, apperr.FieldError("status", "invalid_status", "must be active, paused or cancelled")
	}
	next := nextDue(o.Frequency, int(o.Day), BusinessDate(s.Now()))
	if o.StartDate.After(next) {
		next = nextDue(o.Frequency, int(o.Day), o.StartDate)
	}
	err = s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		o, err = q.SetStandingOrderStatus(ctx, coredb.SetStandingOrderStatusParams{ID: id, Status: status, NextRun: next, FromStatuses: from})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrOrderStatus
		}
		if err != nil {
			return fmt.Errorf("set order status: %w", err)
		}
		// Resumed past its end: it has nothing left to pay.
		if status == OrderActive && o.EndDate.Valid && o.NextRun.After(o.EndDate.Time) {
			if o, err = q.SetStandingOrderStatus(ctx, coredb.SetStandingOrderStatusParams{ID: id, Status: OrderEnded,
				NextRun: o.NextRun, FromStatuses: []string{OrderActive}}); err != nil {
				return fmt.Errorf("end order: %w", err)
			}
		}
		return audit.Record(ctx, tx, audit.Event{Actor: userID.String(), Action: "standing_order." + status, Target: id.String()})
	})
	if err != nil {
		return StandingOrder{}, err
	}
	return s.orderView(ctx, o, false)
}

// StandingOrdersRun is what a run of the job did.
type StandingOrdersRun struct {
	Date   string `json:"date"`
	Paid   int    `json:"paid"`
	Held   int    `json:"held"`
	Failed int    `json:"failed"`
	Paused int    `json:"paused"`
	Ended  int    `json:"ended"`
}

// RunStandingOrders pays every active order due on or before the business
// date of at. A date missed while the job didn't run is paid late, once;
// dates before it are not caught up.
func (s *Service) RunStandingOrders(ctx context.Context, at time.Time) (StandingOrdersRun, error) {
	today := BusinessDate(at)
	sum := StandingOrdersRun{Date: today.Format(dateLayout)}
	due, err := s.q.DueStandingOrders(ctx, today)
	if err != nil {
		return sum, fmt.Errorf("due orders: %w", err)
	}
	for _, o := range due {
		if err := s.runOrder(ctx, o, today, &sum); err != nil {
			// The bank, not the order: it stays due, for the next run.
			slog.WarnContext(ctx, "standing order will be tried again", "order", o.ID, "err", err)
		}
	}
	return sum, nil
}

// orderFailure is why an order's payment was refused, as a stable code, or
// "" for an error that says nothing about the order, like the database.
func orderFailure(err error) string {
	var rule *apperr.RuleError
	var valid *apperr.ValidationError
	switch {
	case errors.As(err, &rule):
		return rule.Code
	case errors.As(err, &valid):
		for _, c := range valid.Codes {
			return c
		}
		return "invalid"
	case errors.Is(err, apperr.ErrNotFound):
		return "payee_gone"
	case errors.Is(err, apperr.ErrConflict):
		return "conflict"
	}
	return ""
}

func (s *Service) runOrder(ctx context.Context, o coredb.StandingOrder, today time.Time, sum *StandingOrdersRun) error {
	key := "so:" + o.ID.String() + ":" + o.NextRun.Format(dateLayout)
	run := coredb.InsertStandingOrderRunParams{OrderID: o.ID, RunDate: o.NextRun, Result: RunPaid}
	var err error
	switch o.Kind {
	case OrderTransfer:
		var t Transfer
		t, err = s.SendTransfer(ctx, o.UserID, TransferRequest{FromAccountID: o.FromAccountID, ToAccountNumber: o.Target,
			Amount: o.Amount, Note: o.Note, ClientKey: key})
		if err == nil {
			run.TransferID = &t.ID
			if t.Status == TransferPendingReview {
				run.Result = RunHeld
			}
		}
	default:
		req := PaymentRequest{FromAccountID: o.FromAccountID, Kind: PaymentTIPS, Institution: o.Target,
			Account: o.Reference, Amount: o.Amount, ClientKey: key}
		if o.Kind == OrderBiller {
			req = PaymentRequest{FromAccountID: o.FromAccountID, Kind: PaymentBiller, Biller: o.Target,
				Reference: o.Reference, Amount: o.Amount, ClientKey: key}
		}
		var p Payment
		p, err = s.Pay(ctx, o.UserID, req)
		if err == nil {
			run.PaymentID = &p.ID
		}
	}
	if err != nil {
		run.Reason = orderFailure(err)
		if run.Reason == "" {
			return err
		}
		run.Result = RunFailed
	}

	// The next date: the next one due, or today's if dates were missed.
	next := nextDue(o.Frequency, int(o.Day), o.NextRun.AddDate(0, 0, 1))
	if next.Before(today) {
		next = nextDue(o.Frequency, int(o.Day), today)
	}
	failures, status, typ := int32(0), OrderActive, coreevents.StandingOrderRan
	if run.Result == RunFailed {
		failures, typ = o.Failures+1, coreevents.StandingOrderFailed
		if failures >= OrderFailuresToPause {
			status, typ = OrderPaused, coreevents.StandingOrderPaused
		}
	}
	if status == OrderActive && o.EndDate.Valid && next.After(o.EndDate.Time) {
		status = OrderEnded
	}
	return s.inTx(ctx, func(_ pgx.Tx, q *coredb.Queries) error {
		if _, err := q.InsertStandingOrderRun(ctx, run); errors.Is(err, pgx.ErrNoRows) {
			return nil // another replica ran it
		} else if err != nil {
			return fmt.Errorf("record run: %w", err)
		}
		done, err := q.AdvanceStandingOrder(ctx, coredb.AdvanceStandingOrderParams{ID: o.ID, Ran: o.NextRun, NextRun: next,
			Failures: failures, Status: status, LastResult: run.Result})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // paused or cancelled meanwhile
		}
		if err != nil {
			return fmt.Errorf("advance order: %w", err)
		}
		switch {
		case run.Result == RunPaid:
			sum.Paid++
		case run.Result == RunHeld:
			sum.Held++
		default:
			sum.Failed++
		}
		if status == OrderPaused {
			sum.Paused++
		}
		if status == OrderEnded {
			sum.Ended++
		}
		return s.orderEvent(ctx, q, typ, done, run)
	})
}

func (s *Service) orderEvent(ctx context.Context, q *coredb.Queries, typ string, o coredb.StandingOrder,
	run coredb.InsertStandingOrderRunParams) error {
	a, err := q.GetAccount(ctx, o.FromAccountID)
	if err != nil {
		return fmt.Errorf("get account: %w", err)
	}
	return enqueue(ctx, q, typ, o.ID, coreevents.StandingOrder{
		ID: o.ID, UserID: o.UserID, AccountID: a.ID, AccountNumber: a.AccountNumber, Kind: o.Kind,
		PayeeName: o.PayeeName, TargetName: o.TargetName, Amount: o.Amount, Currency: o.Currency,
		RunDate: run.RunDate.Format(dateLayout), Result: run.Result, Reason: run.Reason,
		NextRun: o.NextRun.Format(dateLayout), Status: o.Status,
	})
}
