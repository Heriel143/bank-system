package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/core/coredb"
	"github.com/Heriel143/bank-system/backend/internal/core/coreevents"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Interest, fees and dormancy: the bank's daily and monthly work.
//
// Savings accounts accrue interest every day, on the balance at the end of
// the day in Dar es Salaam, in millionths of a minor unit, so nothing is lost
// to rounding. At month-end the month's interest is paid: rounded down to a
// whole minor unit, the rest carried to the next month, with 10% withheld as
// tax. Current accounts pay a monthly fee, if they can. Each charge is a row
// first, then a posting under the row's ID, retried like cash.

// EAT is Tanzania's time: UTC+3, all year.
var EAT = time.FixedZone("EAT", 3*60*60)

// WithholdingTaxPercent is the tax withheld from interest paid to residents.
const WithholdingTaxPercent = 10

// maxAccrualDays is how far back a late run catches up.
const maxAccrualDays = 62

// BusinessDate is the day t falls on in Dar es Salaam, as midnight UTC of
// that date: the form Postgres's date type round-trips.
func BusinessDate(t time.Time) time.Time {
	y, m, d := t.In(EAT).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// endOfDay is the moment a business date ends: midnight in Dar es Salaam.
func endOfDay(date time.Time) time.Time {
	y, m, d := date.Date()
	return time.Date(y, m, d+1, 0, 0, 0, 0, EAT)
}

// DailyInterestMicro is a day's interest on balance at rate_bps a year, in
// millionths of a minor unit: balance × rate / 10,000 / 365 × 1,000,000.
// Integer arithmetic, rounded down; a negative balance earns nothing.
func DailyInterestMicro(balance int64, rateBps int32) int64 {
	if balance <= 0 || rateBps <= 0 {
		return 0
	}
	return balance * int64(rateBps) * 100 / 365
}

// SplitInterest turns a month's accrual, with last month's carried fraction,
// into what's paid: gross whole minor units, the tax withheld from them, and
// the fraction carried to next month.
func SplitInterest(accruedMicro, carriedMicro int64) (gross, tax, net, carried int64) {
	total := accruedMicro + carriedMicro
	gross, carried = total/1_000_000, total%1_000_000
	tax = gross * WithholdingTaxPercent / 100
	return gross, tax, gross - tax, carried
}

// AccrualSummary is what an accrual run did.
type AccrualSummary struct {
	Accounts int   `json:"accounts"`
	Days     int   `json:"days"`
	Micro    int64 `json:"accrued_micro"`
}

// AccrueInterest accrues interest on every savings account for each business
// date before through's, since its last accrual: a late run catches up, and
// a second run finds nothing to do.
func (s *Service) AccrueInterest(ctx context.Context, through time.Time) (AccrualSummary, error) {
	today := BusinessDate(through)
	accounts, err := s.q.AccrualCandidates(ctx)
	if err != nil {
		return AccrualSummary{}, fmt.Errorf("accrual candidates: %w", err)
	}
	var sum AccrualSummary
	for _, a := range accounts {
		day := a.NextDate
		if earliest := today.AddDate(0, 0, -maxAccrualDays); day.Before(earliest) {
			day = earliest
		}
		counted := false
		for ; day.Before(today); day = day.AddDate(0, 0, 1) {
			b, err := s.ledger.BalancesAt(ctx, endOfDay(day), a.LedgerAccountID)
			if err != nil {
				return sum, err
			}
			micro := DailyInterestMicro(b[a.LedgerAccountID], a.InterestRateBps)
			err = s.q.InsertAccrual(ctx, coredb.InsertAccrualParams{
				AccountID: a.ID, BusinessDate: day, Balance: b[a.LedgerAccountID],
				RateBps: a.InterestRateBps, AccruedMicro: micro,
			})
			if err != nil {
				return sum, fmt.Errorf("insert accrual: %w", err)
			}
			sum.Days++
			sum.Micro += micro
			counted = true
		}
		if counted {
			sum.Accounts++
		}
	}
	return sum, nil
}

// Kinds of month-end charge.
const (
	ChargeInterest   = "interest"
	ChargeMonthlyFee = "monthly_fee"
)

// A charge's status.
const (
	ChargePosting = "posting"
	ChargePosted  = "posted"
	ChargeUnpaid  = "unpaid"
	ChargeFailed  = "failed"
	ChargeSkipped = "skipped"
)

// MonthEndSummary is what a month-end run did.
type MonthEndSummary struct {
	Period          string `json:"period"`
	InterestPaid    int    `json:"interest_paid"`
	InterestSkipped int    `json:"interest_skipped"`
	FeesCharged     int    `json:"fees_charged"`
	FeesUnpaid      int    `json:"fees_unpaid"`
	AlreadyDone     int    `json:"already_done"`
	// The loan loss allowance, set for the month.
	Provisioning *ProvisionSummary `json:"provisioning,omitempty"`
}

// MonthStart is the first day of t's month, in Dar es Salaam.
func MonthStart(t time.Time) time.Time {
	d := BusinessDate(t)
	return time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// MonthEnd pays the interest and charges the fees for the month starting
// at period. Each account's charge happens once, however often it runs.
func (s *Service) MonthEnd(ctx context.Context, period time.Time) (MonthEndSummary, error) {
	period = MonthStart(period)
	sum := MonthEndSummary{Period: period.Format("2006-01")}

	interest, err := s.q.InterestCandidates(ctx, period)
	if err != nil {
		return sum, fmt.Errorf("interest candidates: %w", err)
	}
	for _, a := range interest {
		gross, tax, net, carried := SplitInterest(a.AccruedMicro, a.CarriedMicro)
		status := ChargePosting
		if gross == 0 {
			status = ChargeSkipped
		}
		ch, err := s.q.InsertCharge(ctx, coredb.InsertChargeParams{
			AccountID: a.ID, Period: period, Kind: ChargeInterest, Gross: gross, Tax: tax, Net: net,
			CarriedMicro: carried, Status: status,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			sum.AlreadyDone++
			continue
		}
		if err != nil {
			return sum, fmt.Errorf("insert interest charge: %w", err)
		}
		if status == ChargeSkipped {
			sum.InterestSkipped++
			continue
		}
		if ch, err = s.postCharge(ctx, ch); err != nil && !isFinal(err) {
			return sum, err
		}
		if ch.Status == ChargePosted {
			sum.InterestPaid++
		}
	}

	fees, err := s.q.FeeCandidates(ctx, period)
	if err != nil {
		return sum, fmt.Errorf("fee candidates: %w", err)
	}
	for _, a := range fees {
		ch, err := s.q.InsertCharge(ctx, coredb.InsertChargeParams{
			AccountID: a.ID, Period: period, Kind: ChargeMonthlyFee, Gross: a.MonthlyFee, Net: a.MonthlyFee,
			Status: ChargePosting,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			sum.AlreadyDone++
			continue
		}
		if err != nil {
			return sum, fmt.Errorf("insert fee charge: %w", err)
		}
		ch, err = s.postCharge(ctx, ch)
		if err != nil && !isFinal(err) {
			return sum, err
		}
		switch ch.Status {
		case ChargePosted:
			sum.FeesCharged++
		case ChargeUnpaid:
			sum.FeesUnpaid++
		}
	}
	prov, err := s.ProvisionLoans(ctx, period)
	sum.Provisioning = &prov
	return sum, err
}

// postCharge sends a month-end charge to the ledger.
//   - Interest: the bank's interest expense pays the customer the gross, and
//     the tax goes from the customer to the tax the bank owes the state.
//   - A monthly fee: from the customer to the bank's fee income, never below
//     zero: an account that can't pay is marked unpaid, and owes nothing.
func (s *Service) postCharge(ctx context.Context, ch coredb.AccountCharge) (coredb.AccountCharge, error) {
	a, err := s.q.GetAccount(ctx, ch.AccountID)
	if err != nil {
		return ch, fmt.Errorf("get account: %w", err)
	}
	month := ch.Period.Format("January 2006")
	p := Posting{Key: ch.ID.String(), Currency: a.Currency, Floors: map[uuid.UUID]int64{}}
	switch ch.Kind {
	case ChargeInterest:
		expense, err := s.bookAccount(ctx, BookExpense, "interest_expense", a.Currency)
		if err != nil {
			return ch, err
		}
		p.Description = "Interest for " + month
		p.Debit, p.Credit, p.Amount = expense, a.LedgerAccountID, ch.Gross
		if ch.Tax > 0 {
			tax, err := s.bookAccount(ctx, BookLiability, "withholding_tax", a.Currency)
			if err != nil {
				return ch, err
			}
			withheld := fmt.Sprintf("Withholding tax (%d%%) on interest for %s", WithholdingTaxPercent, month)
			p.Extra = []Leg{
				{Account: a.LedgerAccountID, Debit: true, Amount: ch.Tax, Memo: withheld},
				{Account: tax, Amount: ch.Tax, Memo: withheld},
			}
		}
	case ChargeMonthlyFee:
		income, err := s.bookAccount(ctx, BookIncome, "fee_income", a.Currency)
		if err != nil {
			return ch, err
		}
		p.Description = "Monthly fee for " + month
		p.Debit, p.Credit, p.Amount = a.LedgerAccountID, income, ch.Gross
		p.Floors[a.LedgerAccountID] = 0
	default:
		return ch, fmt.Errorf("charge %s: unknown kind %q", ch.ID, ch.Kind)
	}
	ledgerTx, postErr := s.ledger.Post(ctx, p)
	if postErr != nil && !isFinal(postErr) {
		slog.WarnContext(ctx, "charge posting will be retried", "charge", ch.ID, "err", postErr)
		return ch, nil
	}
	var done coredb.AccountCharge
	err = s.inTx(ctx, func(_ pgx.Tx, q *coredb.Queries) error {
		var err error
		switch {
		case postErr == nil:
			done, err = q.MarkChargePosted(ctx, coredb.MarkChargePostedParams{ID: ch.ID, LedgerTxID: &ledgerTx})
		case ch.Kind == ChargeMonthlyFee && errors.Is(postErr, ErrInsufficientFunds):
			done, err = q.MarkChargeUnpaid(ctx, coredb.MarkChargeUnpaidParams{ID: ch.ID, FailureReason: reason(postErr)})
		default:
			done, err = q.MarkChargeFailed(ctx, coredb.MarkChargeFailedParams{ID: ch.ID, FailureReason: reason(postErr)})
		}
		if errors.Is(err, pgx.ErrNoRows) {
			done, err = q.GetCharge(ctx, ch.ID) // a retry finished it first
			return err
		}
		if err != nil || done.Status == ChargeFailed {
			return err
		}
		return s.chargeEvent(ctx, q, done, a)
	})
	if err != nil {
		return ch, err
	}
	if done.Status == ChargeFailed {
		return done, postErr
	}
	return done, nil
}

// chargeEvent tells the customer about interest paid, or a fee.
func (s *Service) chargeEvent(ctx context.Context, q *coredb.Queries, ch coredb.AccountCharge, a coredb.Account) error {
	c, err := q.GetCustomer(ctx, a.CustomerID)
	if err != nil {
		return fmt.Errorf("get customer: %w", err)
	}
	product, err := q.GetProduct(ctx, a.ProductID)
	if err != nil {
		return fmt.Errorf("get product: %w", err)
	}
	typ := coreevents.InterestPaid
	if ch.Kind == ChargeMonthlyFee {
		typ = coreevents.FeeCharged
	}
	return enqueue(ctx, q, typ, a.ID, coreevents.Charge{
		ID: ch.ID,
		Account: coreevents.Account{
			ID: a.ID, Number: a.AccountNumber, CustomerID: c.ID, UserID: c.UserID,
			FirstName: c.FirstName, ProductName: product.Name, Currency: a.Currency,
		},
		Period: ch.Period.Format("2006-01"), Gross: ch.Gross, Tax: ch.Tax, Net: ch.Net,
		Unpaid: ch.Status == ChargeUnpaid,
	})
}

// retryCharges finishes month-end charges left posting.
func (s *Service) retryCharges(ctx context.Context) (int, error) {
	stuck, err := s.q.StuckCharges(ctx, s.Now().Add(-retryAfter))
	if err != nil {
		return 0, fmt.Errorf("stuck charges: %w", err)
	}
	done := 0
	for _, ch := range stuck {
		got, err := s.postCharge(ctx, ch)
		if err != nil && !isFinal(err) {
			return done, err
		}
		if got.Status != ChargePosting {
			done++
		}
	}
	return done, nil
}

// Charge is a month-end charge, as the API shows it.
type Charge struct {
	ID            uuid.UUID  `json:"id"`
	Period        string     `json:"period"` // YYYY-MM
	Kind          string     `json:"kind"`   // interest or monthly_fee
	Gross         int64      `json:"gross"`
	Tax           int64      `json:"tax"`
	Net           int64      `json:"net"`
	Status        string     `json:"status"`
	FailureReason string     `json:"failure_reason,omitempty"`
	PostedAt      *time.Time `json:"posted_at,omitempty"`
}

func (s *Service) charges(ctx context.Context, account uuid.UUID) ([]Charge, error) {
	rows, err := s.q.AccountCharges(ctx, account)
	if err != nil {
		return nil, fmt.Errorf("account charges: %w", err)
	}
	list := make([]Charge, len(rows))
	for i, r := range rows {
		list[i] = Charge{ID: r.ID, Period: r.Period.Format("2006-01"), Kind: r.Kind, Gross: r.Gross, Tax: r.Tax,
			Net: r.Net, Status: r.Status, FailureReason: r.FailureReason, PostedAt: r.PostedAt}
	}
	return list, nil
}

// MyAccountCharges returns the interest and fees of one of the user's accounts.
func (s *Service) MyAccountCharges(ctx context.Context, userID, id uuid.UUID) ([]Charge, error) {
	if _, err := s.MyAccount(ctx, userID, id); err != nil {
		return nil, err
	}
	return s.charges(ctx, id)
}

// DormantAfter is how long an account may go without the customer moving
// money before it's dormant.
const DormantAfter = 365 * 24 * time.Hour

// MarkDormant makes accounts dormant that nobody has moved money from in
// DormantAfter. It returns how many.
func (s *Service) MarkDormant(ctx context.Context, now time.Time) (int, error) {
	ids, err := s.q.GoDormant(ctx, now.Add(-DormantAfter))
	if err != nil {
		return 0, fmt.Errorf("go dormant: %w", err)
	}
	return len(ids), nil
}
