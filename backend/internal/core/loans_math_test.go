package core

import (
	"testing"
	"time"
)

func date(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func TestInstalment(t *testing.T) {
	tests := []struct {
		principal int64
		bps       int32
		n         int
		want      int64
	}{
		// TSh 1,000,000 at 18% over 12 months: TSh 91,679.99, the textbook figure.
		{100_000_000, 1_800, 12, 9_167_999},
		// TSh 5,000,000 at 21% over 24 months: TSh 256,928.25.
		{500_000_000, 2_100, 24, 25_692_825},
		{100_000_000, 0, 12, 8_333_334}, // no interest: rounded up, never short
		{100_000_000, 1_800, 1, 101_500_000},
		{0, 1_800, 12, 0},
	}
	for _, tt := range tests {
		if got := Instalment(tt.principal, tt.bps, tt.n); got != tt.want {
			t.Errorf("Instalment(%d, %d, %d) = %d, want %d", tt.principal, tt.bps, tt.n, got, tt.want)
		}
	}
}

func TestSchedule(t *testing.T) {
	for _, tc := range []struct {
		principal int64
		bps       int32
		n         int
	}{
		{100_000_000, 1_800, 12}, {500_000_000, 2_100, 36}, {5_000_000, 2_400, 6}, {100_000_000, 0, 7}, {999_999, 1_800, 24},
	} {
		s := Schedule(tc.principal, tc.bps, tc.n, date(2027, 1, 31))
		if len(s) != tc.n {
			t.Fatalf("%v: %d lines", tc, len(s))
		}
		var principal int64
		for i, l := range s {
			principal += l.Principal
			if l.Payment != l.Principal+l.Interest || l.Principal < 0 || l.Interest < 0 {
				t.Errorf("%v line %d: %+v", tc, i+1, l)
			}
			// Interest falls as the principal falls.
			if i > 0 && l.Interest > s[i-1].Interest {
				t.Errorf("%v: interest rose at line %d: %d > %d", tc, i+1, l.Interest, s[i-1].Interest)
			}
			// Every payment but the last is the same; the last differs by rounding only.
			if i < tc.n-1 && l.Payment != s[0].Payment {
				t.Errorf("%v line %d: payment %d, want %d", tc, i+1, l.Payment, s[0].Payment)
			}
		}
		if principal != tc.principal || s[tc.n-1].Balance != 0 {
			t.Errorf("%v: repays %d of %d, ends at %d", tc, principal, tc.principal, s[tc.n-1].Balance)
		}
		if last := s[tc.n-1].Payment - s[0].Payment; last > int64(tc.n) || last < -int64(tc.n) {
			t.Errorf("%v: last payment off by %d", tc, last)
		}
	}
	// Due dates stay at the end of the month: never spill into the next.
	s := Schedule(100_000_000, 1_800, 4, date(2027, 1, 31))
	want := []time.Time{date(2027, 1, 31), date(2027, 2, 28), date(2027, 3, 31), date(2027, 4, 30)}
	for i := range want {
		if !s[i].DueDate.Equal(want[i]) {
			t.Errorf("due date %d: %s, want %s", i+1, s[i].DueDate.Format(time.DateOnly), want[i].Format(time.DateOnly))
		}
	}
	// First month at 18% on TSh 1,000,000: TSh 15,000 interest.
	if s[0].Interest != 1_500_000 {
		t.Errorf("first month's interest: %d", s[0].Interest)
	}
}

func TestAddMonths(t *testing.T) {
	for _, tt := range []struct {
		from, want time.Time
		n          int
	}{
		{date(2027, 1, 31), date(2027, 2, 28), 1},
		{date(2028, 1, 31), date(2028, 2, 29), 1}, // a leap year
		{date(2027, 1, 15), date(2027, 2, 15), 1},
		{date(2027, 11, 30), date(2028, 2, 29), 3},
		{date(2027, 12, 31), date(2028, 12, 31), 12},
	} {
		if got := AddMonths(tt.from, tt.n); !got.Equal(tt.want) {
			t.Errorf("AddMonths(%s, %d) = %s, want %s", tt.from.Format(time.DateOnly), tt.n, got.Format(time.DateOnly), tt.want.Format(time.DateOnly))
		}
	}
}

func TestAllocate(t *testing.T) {
	owed := []Owed{{Penalty: 100, Interest: 1_000, Principal: 5_000}, {Penalty: 50, Interest: 900, Principal: 5_100}}
	tests := []struct {
		amount   int64
		applied  []Owed
		leftover int64
	}{
		// Penalties first, then interest, oldest first, then principal.
		{120, []Owed{{100, 0, 0}, {20, 0, 0}}, 0},
		{1_500, []Owed{{100, 1_000, 0}, {50, 350, 0}}, 0},
		{3_000, []Owed{{100, 1_000, 950}, {50, 900, 0}}, 0},
		{20_000, []Owed{{100, 1_000, 5_000}, {50, 900, 5_100}}, 7_850},
		{0, []Owed{{}, {}}, 0},
	}
	for _, tt := range tests {
		a := Allocate(tt.amount, owed)
		if a.Leftover != tt.leftover || a.Applied[0] != tt.applied[0] || a.Applied[1] != tt.applied[1] {
			t.Errorf("Allocate(%d) = %+v, leftover %d; want %+v, %d", tt.amount, a.Applied, a.Leftover, tt.applied, tt.leftover)
		}
	}
}

func TestAccruedInterestAndPenalty(t *testing.T) {
	// 10 days on TSh 1,000,000 at 18%: TSh 4,931.51.
	if got := AccruedInterest(100_000_000, 1_800, 10); got != 493_151 {
		t.Errorf("accrued: %d", got)
	}
	if AccruedInterest(100_000_000, 1_800, 0) != 0 || AccruedInterest(0, 1_800, 10) != 0 {
		t.Error("nothing accrues on no days or no balance")
	}
	// 2% a month on TSh 91,680 overdue: TSh 1,833.60.
	if got := Penalty(9_168_000, 200); got != 183_360 {
		t.Errorf("penalty: %d", got)
	}
}

func TestClassifyAndProvision(t *testing.T) {
	for days, want := range map[int]string{
		0: ClassCurrent, 30: ClassCurrent, 31: ClassEspeciallyMentioned, 90: ClassEspeciallyMentioned,
		91: ClassSubstandard, 180: ClassSubstandard, 181: ClassDoubtful, 360: ClassDoubtful, 361: ClassLoss, 2000: ClassLoss,
	} {
		if got := Classify(days); got != want {
			t.Errorf("Classify(%d) = %s, want %s", days, got, want)
		}
	}
	if got := Provision(100_000_000, DefaultProvisionBps[ClassSubstandard]); got != 25_000_000 {
		t.Errorf("a quarter of TSh 1,000,000: %d", got)
	}
	if got := Provision(100_000_000, DefaultProvisionBps[ClassLoss]); got != 100_000_000 {
		t.Errorf("all of it: %d", got)
	}
}
