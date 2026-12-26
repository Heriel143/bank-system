package rails

import "testing"

func TestPhone(t *testing.T) {
	for in, want := range map[string]string{
		"0754123456": "255754123456", "+255 754 123 456": "255754123456", "754123456": "255754123456",
		"255754123456": "255754123456", "0654-123-456": "255654123456",
		"0254123456": "", "12345": "", "2557541234567": "", "abc": "",
	} {
		got, ok := Phone(in)
		if got != want || ok != (want != "") {
			t.Errorf("Phone(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
}

func TestControlNumber(t *testing.T) {
	if c, ok := ControlNumber("991 234 567 890"); !ok || c != "991234567890" {
		t.Errorf("spaced: %q %v", c, ok)
	}
	for _, bad := range []string{"981234567890", "99123456789", "9912345678901", "99123456789x"} {
		if _, ok := ControlNumber(bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestTSh(t *testing.T) {
	for minor, want := range map[int64]string{15000000: "TSh 150,000", 100: "TSh 1", 12345: "TSh 123.45", 0: "TSh 0"} {
		if got := tsh(minor); got != want {
			t.Errorf("tsh(%d) = %q, want %q", minor, got, want)
		}
	}
}

func TestStableMadeUpValues(t *testing.T) {
	// Made twice from the same reference, on purpose: they must match.
	first, again := digits(hash("token", "r1"), 20), digits(hash("token", "r1"), 20)
	if first != again || len(digits(hash("x"), 20)) != 20 {
		t.Fatal("tokens must be 20 digits, the same for the same reference")
	}
	name, nameAgain := personNames(hash("MPESA", "255700111222")), personNames(hash("MPESA", "255700111222"))
	if name != nameAgain {
		t.Fatal("made-up names must be stable")
	}
	if receipt("TIPS", "a", 12) == receipt("TIPS", "b", 12) {
		t.Fatal("receipts must differ by reference")
	}
}

func TestDeclines(t *testing.T) {
	s := &Service{failRate: 0}
	if s.declines("r", "255754123999") != ErrAccountClosed.Code {
		t.Error("an account ending 999 is closed")
	}
	if s.declines("r", "255754123456") != "" {
		t.Error("no failures at rate 0")
	}
	s.failRate = 1
	if s.declines("r", "255754123456") != ErrDeclined.Code {
		t.Error("everything fails at rate 1")
	}
	s.failRate = 0.5
	n := 0
	for i := range 1000 {
		if s.declines(string(rune('a'+i%26))+string(rune(i)), "1") != "" {
			n++
		}
	}
	if n < 400 || n > 600 {
		t.Errorf("rate 0.5 declined %d of 1000", n)
	}
}
