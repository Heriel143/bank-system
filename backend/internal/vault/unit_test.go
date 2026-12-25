package vault

import (
	"strings"
	"testing"
)

func TestLuhn(t *testing.T) {
	for pan, want := range map[string]bool{
		"4111111111111111": true, // the well-known test number
		"4111111111111112": false,
		"79927398713":      false, // too short for a card
		"983401000000000x": false,
		"":                 false,
	} {
		if got := Luhn(pan); got != want {
			t.Errorf("Luhn(%q) = %v", pan, got)
		}
	}
	for range 200 {
		pan, err := newPAN(BINVirtual)
		if err != nil {
			t.Fatal(err)
		}
		if len(pan) != 16 || !strings.HasPrefix(pan, BINVirtual) || !Luhn(pan) {
			t.Fatalf("newPAN = %q", pan)
		}
	}
}

func TestCheckPIN(t *testing.T) {
	for pin, ok := range map[string]bool{
		"2580": true, "1357": true, "1111": false, "1234": false, "4321": false,
		"123": false, "12345": false, "12a4": false,
	} {
		if err := checkPIN(pin); (err == nil) != ok {
			t.Errorf("checkPIN(%q) = %v", pin, err)
		}
	}
}

func TestCVV(t *testing.T) {
	a := &Service{cvk: []byte("one key, at least thirty-two bytes long")}
	b := &Service{cvk: []byte("another key, also thirty-two bytes long")}
	cvv := a.CVV("9834010000000007", 12, 2029)
	if len(cvv) != 3 || cvv != a.CVV("9834010000000007", 12, 2029) {
		t.Fatalf("CVV = %q: three digits, the same every time", cvv)
	}
	same := 0
	for m := 1; m <= 12; m++ {
		if a.CVV("9834010000000007", m, 2029) == b.CVV("9834010000000007", m, 2029) {
			same++
		}
	}
	if same > 2 {
		t.Fatalf("two keys agreed on %d of 12 CVVs", same)
	}
}
