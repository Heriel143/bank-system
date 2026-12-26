package core

import (
	"encoding/json"
	"math/big"
	"time"
)

// Loan arithmetic: reducing balance, equal monthly instalments. Pure
// functions, in exact rationals, rounded to whole minor units only at the
// end of each step, so a schedule always repays exactly what was lent.

// monthlyRate is an annual rate in basis points, as a monthly fraction:
// 1,800 bps is 18% a year, 1.5% a month.
func monthlyRate(annualBps int32) *big.Rat {
	return big.NewRat(int64(annualBps), 10_000*12)
}

// roundRat rounds a non-negative rational to the nearest whole number, half up.
func roundRat(r *big.Rat) int64 {
	num := new(big.Int).Mul(r.Num(), big.NewInt(2))
	num.Add(num, r.Denom())
	den := new(big.Int).Mul(r.Denom(), big.NewInt(2))
	return new(big.Int).Quo(num, den).Int64()
}

// Instalment is the equal monthly payment that repays principal over n
// months at annualBps: P·r·(1+r)^n / ((1+r)^n − 1), or P/n at no interest.
func Instalment(principal int64, annualBps int32, n int) int64 {
	if n <= 0 || principal <= 0 {
		return 0
	}
	if annualBps <= 0 {
		return (principal + int64(n) - 1) / int64(n) // rounded up: never short
	}
	r := monthlyRate(annualBps)
	onePlus := new(big.Rat).Add(big.NewRat(1, 1), r)
	pow := big.NewRat(1, 1)
	for range n {
		pow.Mul(pow, onePlus)
	}
	top := new(big.Rat).Mul(new(big.Rat).SetInt64(principal), r)
	top.Mul(top, pow)
	bottom := new(big.Rat).Sub(pow, big.NewRat(1, 1))
	return roundRat(new(big.Rat).Quo(top, bottom))
}

// MonthlyInterest is a month's interest on balance at annualBps, rounded.
func MonthlyInterest(balance int64, annualBps int32) int64 {
	if balance <= 0 || annualBps <= 0 {
		return 0
	}
	return roundRat(new(big.Rat).Mul(new(big.Rat).SetInt64(balance), monthlyRate(annualBps)))
}

// ScheduledInstalment is one line of a repayment schedule.
type ScheduledInstalment struct {
	Number    int       `json:"number"`
	DueDate   time.Time `json:"due_date"` // a business date
	Principal int64     `json:"principal"`
	Interest  int64     `json:"interest"`
	Payment   int64     `json:"payment"`
	Balance   int64     `json:"balance"` // principal still owed after it
}

// MarshalJSON writes the due date as YYYY-MM-DD, as a loan's schedule has it.
func (i ScheduledInstalment) MarshalJSON() ([]byte, error) {
	type plain ScheduledInstalment
	return json.Marshal(struct {
		plain
		DueDate string `json:"due_date"`
	}{plain(i), i.DueDate.Format(time.DateOnly)})
}

// AddMonths is date plus n months, kept within the month: 31 January plus
// one month is 28 or 29 February, never 3 March as time.AddDate would say.
func AddMonths(date time.Time, n int) time.Time {
	y, m, d := date.Date()
	first := time.Date(y, m+time.Month(n), 1, 0, 0, 0, 0, date.Location())
	last := first.AddDate(0, 1, -1).Day()
	return time.Date(first.Year(), first.Month(), min(d, last), 0, 0, 0, 0, date.Location())
}

// Schedule repays principal over n monthly instalments at annualBps, the
// first due on firstDue and each a month after. Interest each month is on
// the principal still owed; the last instalment takes whatever rounding
// left, so the principal parts add up to principal exactly.
func Schedule(principal int64, annualBps int32, n int, firstDue time.Time) []ScheduledInstalment {
	if n <= 0 || principal <= 0 {
		return nil
	}
	payment := Instalment(principal, annualBps, n)
	balance := principal
	out := make([]ScheduledInstalment, 0, n)
	for i := 1; i <= n; i++ {
		interest := MonthlyInterest(balance, annualBps)
		part := payment - interest
		if i == n || part > balance {
			part = balance
		}
		balance -= part
		out = append(out, ScheduledInstalment{
			Number: i, DueDate: AddMonths(firstDue, i-1), Principal: part, Interest: interest,
			Payment: part + interest, Balance: balance,
		})
	}
	return out
}

// Owed is what one instalment still has unpaid, by part.
type Owed struct {
	Penalty, Interest, Principal int64
}

// Allocation is how a payment is spread: by instalment, in the order given,
// with what's left over to prepay principal.
type Allocation struct {
	Applied  []Owed
	Leftover int64
}

// Allocate spreads amount over what instalments owe: every penalty first,
// oldest first, then every interest, then every principal. Penalties and
// interest are cleared before principal, so arrears stop growing first.
func Allocate(amount int64, owed []Owed) Allocation {
	a := Allocation{Applied: make([]Owed, len(owed))}
	take := func(want int64) int64 {
		got := min(want, amount)
		amount -= got
		return got
	}
	for i := range owed {
		a.Applied[i].Penalty = take(owed[i].Penalty)
	}
	for i := range owed {
		a.Applied[i].Interest = take(owed[i].Interest)
	}
	for i := range owed {
		a.Applied[i].Principal = take(owed[i].Principal)
	}
	a.Leftover = amount
	return a
}

// AccruedInterest is interest on balance for days, at annualBps, on
// actual/365: what a payoff adds for the days since the last due date.
func AccruedInterest(balance int64, annualBps int32, days int) int64 {
	if balance <= 0 || annualBps <= 0 || days <= 0 {
		return 0
	}
	r := big.NewRat(int64(annualBps)*int64(days), 10_000*365)
	return roundRat(r.Mul(r, new(big.Rat).SetInt64(balance)))
}

// Penalty is a month's late penalty on an overdue amount, at penaltyBps.
func Penalty(overdue int64, penaltyBps int32) int64 {
	if overdue <= 0 || penaltyBps <= 0 {
		return 0
	}
	return roundRat(big.NewRat(overdue*int64(penaltyBps), 10_000))
}

// Loan classifications, by days in arrears, in the spirit of the Bank of
// Tanzania's: the further behind, the more of the loan the bank provides for.
const (
	ClassCurrent             = "current"              // 0–30 days
	ClassEspeciallyMentioned = "especially_mentioned" // 31–90
	ClassSubstandard         = "substandard"          // 91–180
	ClassDoubtful            = "doubtful"             // 181–360
	ClassLoss                = "loss"                 // over 360
)

// Classify names a loan's class from its days in arrears.
func Classify(daysInArrears int) string {
	switch {
	case daysInArrears <= 30:
		return ClassCurrent
	case daysInArrears <= 90:
		return ClassEspeciallyMentioned
	case daysInArrears <= 180:
		return ClassSubstandard
	case daysInArrears <= 360:
		return ClassDoubtful
	}
	return ClassLoss
}

// DefaultProvisionBps are the provision rates by class, illustrative of the
// approach: the database's loan_classes table holds the ones in use.
var DefaultProvisionBps = map[string]int32{
	ClassCurrent: 100, ClassEspeciallyMentioned: 500, ClassSubstandard: 2_500, ClassDoubtful: 5_000, ClassLoss: 10_000,
}

// Provision is what a class's rate sets aside for an outstanding amount.
func Provision(outstanding int64, rateBps int32) int64 {
	if outstanding <= 0 || rateBps <= 0 {
		return 0
	}
	return roundRat(big.NewRat(outstanding*int64(rateBps), 10_000))
}

// DaysBetween counts whole business days from one date to another; zero
// or less when to isn't after from.
func DaysBetween(from, to time.Time) int {
	return int(BusinessDate(to).Sub(BusinessDate(from)).Hours() / 24)
}
