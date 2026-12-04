package core

import (
	"errors"
	"testing"
	"time"
)

func TestDailyInterest(t *testing.T) {
	tests := []struct {
		balance int64
		rate    int32
		want    int64 // millionths of a minor unit
	}{
		{100_000_000, 300, 8_219_178_082}, // TSh 1,000,000 at 3%: TSh 82.19 a day
		{1_000_000, 300, 82_191_780},      // TSh 10,000: TSh 0.82
		{1, 300, 82},                      // a cent: a sliver, but not nothing
		{0, 300, 0},
		{-5_000, 300, 0}, // overdrawn earns nothing
		{100_000_000, 0, 0},
		{1_000_000_000_000, 10_000, 1_000_000_000_000 * 10_000 * 100 / 365}, // TSh 10bn at 100%: no overflow
	}
	for _, tt := range tests {
		if got := DailyInterestMicro(tt.balance, tt.rate); got != tt.want {
			t.Errorf("DailyInterestMicro(%d, %d) = %d, want %d", tt.balance, tt.rate, got, tt.want)
		}
	}
}

func TestSplitInterest(t *testing.T) {
	tests := []struct {
		accrued, carried            int64
		gross, tax, net, carriedOut int64
	}{
		// 30 days of TSh 1,000,000 at 3%: TSh 2,465.75 gross, TSh 246.57 tax.
		{30 * 8_219_178_082, 0, 246_575, 24_657, 221_918, 342_460},
		// 30 days of TSh 100,000: TSh 246.57.
		{30 * 821_917_808, 0, 24_657, 2_465, 22_192, 534_240},
		{999_999, 0, 0, 0, 0, 999_999}, // under a cent: all carried
		{999_999, 1, 1, 0, 1, 0},       // the carried sliver makes a cent; 10% of 1 rounds down
		{10_000_000, 0, 10, 1, 9, 0},
		{0, 0, 0, 0, 0, 0},
	}
	for _, tt := range tests {
		gross, tax, net, carried := SplitInterest(tt.accrued, tt.carried)
		if gross != tt.gross || tax != tt.tax || net != tt.net || carried != tt.carriedOut {
			t.Errorf("SplitInterest(%d, %d) = %d, %d, %d, %d; want %d, %d, %d, %d",
				tt.accrued, tt.carried, gross, tax, net, carried, tt.gross, tt.tax, tt.net, tt.carriedOut)
		}
		if gross != net+tax {
			t.Errorf("gross %d != net %d + tax %d", gross, net, tax)
		}
	}
}

func TestBusinessDates(t *testing.T) {
	// 21:30 UTC on the 31st is 00:30 on the 1st in Dar es Salaam.
	at := time.Date(2026, 12, 31, 21, 30, 0, 0, time.UTC)
	if got := BusinessDate(at); got != time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC) {
		t.Errorf("BusinessDate(%s) = %s", at, got)
	}
	if got := MonthStart(at); got != time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC) {
		t.Errorf("MonthStart(%s) = %s", at, got)
	}
	if got := endOfDay(time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)); !got.Equal(time.Date(2026, 12, 31, 21, 0, 0, 0, time.UTC)) {
		t.Errorf("endOfDay = %s, want 21:00 UTC", got)
	}
}

func TestFormatMoney(t *testing.T) {
	for in, want := range map[[2]any]string{
		{int64(125_000_000), "TZS"}: "TSh 1,250,000.00",
		{int64(-2_050), "USD"}:      "USD -20.50",
		{int64(0), "TZS"}:           "TSh 0.00",
		{int64(99), "TZS"}:          "TSh 0.99",
		{int64(100_000), "USD"}:     "USD 1,000.00",
	} {
		if got := FormatMoney(in[0].(int64), in[1].(string)); got != want {
			t.Errorf("FormatMoney(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestMaskedName(t *testing.T) {
	for in, want := range map[[2]string]string{
		{"Amina", "Juma"}:  "Amina J.",
		{"Émile", "Ölund"}: "Émile Ö.",
		{"Neema", ""}:      "Neema",
	} {
		if got := MaskedName(in[0], in[1]); got != want {
			t.Errorf("MaskedName(%q, %q) = %q, want %q", in[0], in[1], got, want)
		}
	}
}

func TestParseMonth(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, EAT)
	from, to, err := parseMonth("2026-11", now)
	if err != nil || !from.Equal(time.Date(2026, 11, 1, 0, 0, 0, 0, EAT)) || !to.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, EAT)) {
		t.Errorf("November: %s to %s, %v", from, to, err)
	}
	if _, to, err := parseMonth("2026-12", now); err != nil || !to.Equal(now) {
		t.Errorf("this month runs to now: %s, %v", to, err)
	}
	for _, bad := range []string{"2027-01", "2026-13", "Nov 2026", ""} {
		if _, _, err := parseMonth(bad, now); !errors.Is(err, ErrBadMonth) {
			t.Errorf("parseMonth(%q): err = %v, want ErrBadMonth", bad, err)
		}
	}
}
