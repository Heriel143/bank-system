package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestRedact(t *testing.T) {
	for _, tc := range []struct {
		in, want string
		secret   bool
	}{
		{"Why was TSh 183,360 taken on 4 Dec?", "Why was TSh 183,360 taken on 4 Dec?", false},
		{"my PIN is 4821", "my PIN is [PIN]", true},
		{"PIN: 4821 please", "PIN: [PIN] please", true},
		{"nenosiri langu ni 1357", "nenosiri langu ni [PIN]", true},
		{"4821", "[PIN]", true},
		{" 123456 ", "[PIN]", true},
		{"my card 4111 1111 1111 1111 was declined", "my card [card number] was declined", true},
		{"card 9834019586678719", "card [card number]", true},
		{"account 0010000000025", "account 0010000000025", false}, // fails Luhn: an account number, not a card
		{"GePG control 991234567890", "GePG control 991234567890", false},
		{"I paid 5000 at the shop", "I paid 5000 at the shop", false},
		{"my card PIN is blocked", "my card PIN is blocked", false},
	} {
		got := redact(tc.in)
		if got.Text != tc.want || got.Secret != tc.secret {
			t.Errorf("redact(%q) = %q, %v; want %q, %v", tc.in, got.Text, got.Secret, tc.want, tc.secret)
		}
	}
}

func TestCheckReply(t *testing.T) {
	for _, tc := range []struct {
		reply string
		ok    bool
	}{
		{"That was your loan instalment of TSh 183,360.00.", true},
		{"Please never share your PIN with anyone, not even BOT.", true},
		{"Don't send your PIN to anyone.", true},
		{"To confirm, please send me your PIN.", false},
		{"Kindly enter your card number and CVV here.", false},
		{"Tafadhali nitumie PIN yako.", false},
		{"Usishiriki PIN yako na mtu yeyote.", true},
		{"Your card is 4111 1111 1111 1111.", false},
	} {
		got, ok := checkReply(tc.reply, "en")
		if ok != tc.ok {
			t.Errorf("checkReply(%q) ok = %v, want %v (got %q)", tc.reply, ok, tc.ok, got)
		}
		if !ok && got != fallback("en") {
			t.Errorf("checkReply(%q) = %q, want the fallback", tc.reply, got)
		}
	}
}

func TestMoney(t *testing.T) {
	for _, tc := range []struct {
		minor int64
		cur   string
		want  string
	}{
		{18336000, "TZS", "TSh 183,360.00"},
		{500000, "TZS", "TSh 5,000.00"},
		{1529, "TZS", "TSh 15.29"},
		{0, "", "TSh 0.00"},
		{1000, "USD", "USD 10.00"},
		{-250, "TZS", "-TSh 2.50"},
		{123456789012, "TZS", "TSh 1,234,567,890.12"},
	} {
		if got := Money(tc.minor, tc.cur); got != tc.want {
			t.Errorf("Money(%d, %q) = %q, want %q", tc.minor, tc.cur, got, tc.want)
		}
	}
}

func TestForModel(t *testing.T) {
	var in map[string]any
	_ = json.Unmarshal([]byte(`{
		"accounts": [{"id": "a1", "balance": 1522129, "currency": "TZS", "number": "0010000000025", "opened_at": null}],
		"card": {"amount": 1000, "currency": "USD", "shop_amount": 1000, "shop_currency": "USD", "captured": 2563000},
		"loan": {"annual_rate_bps": 1800, "instalment": 18336000, "postings": [1, 2], "term_months": 12, "number": "LN1"}
	}`), &in)
	out, _ := json.Marshal(forModel(in))
	got := string(out)
	for _, want := range []string{
		`"balance":"TSh 15,221.29"`, `"number":"0010000000025"`, `"shop_amount":"USD 10.00"`,
		`"annual_rate_percent":18`, `"instalment":"TSh 183,360.00"`, `"term_months":12`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("forModel: no %s in %s", want, got)
		}
	}
	for _, not := range []string{"postings", "opened_at"} {
		if strings.Contains(got, not) {
			t.Errorf("forModel kept %s: %s", not, got)
		}
	}
}

func TestShowAndSuggestOnlyWhatWasSeen(t *testing.T) {
	tr := newTurn(nil, "", "en", nil)
	tr.remember("loan", map[string]any{"id": "L1", "number": "LN0000001"})
	tr.remember("card", map[string]any{"id": "C1"}, map[string]any{"id": "C2"})

	if _, err := runShow(context.Background(), tr, map[string]any{"kind": "loan", "id": "L1"}); err != nil {
		t.Fatalf("show a loan it looked up: %v", err)
	}
	if _, err := runShow(context.Background(), tr, map[string]any{"kind": "loan", "id": "L-other"}); err == nil {
		t.Error("showed a loan it never looked up")
	}
	if _, err := runShow(context.Background(), tr, map[string]any{"kind": "loan", "id": "L1"}); err != nil || len(tr.cards) != 1 {
		t.Errorf("showing it twice: %v, %d cards", err, len(tr.cards))
	}
	if tr.cards[0].Data["number"] != "LN0000001" {
		t.Errorf("card data = %v, want core's", tr.cards[0].Data)
	}

	if _, err := runSuggest(context.Background(), tr, map[string]any{"action": "pay_loan", "id": "made-up"}); err != nil {
		t.Errorf("pay_loan with the only loan: %v", err)
	} else if tr.actions[0].Target != "L1" {
		t.Errorf("pay_loan target = %q, want the only loan", tr.actions[0].Target)
	}
	if _, err := runSuggest(context.Background(), tr, map[string]any{"action": "freeze_card", "id": "C9"}); err == nil {
		t.Error("froze a card it never looked up, with two to choose from")
	}
	if _, err := runSuggest(context.Background(), tr, map[string]any{"action": "freeze_card", "id": "C2"}); err != nil {
		t.Errorf("freeze_card C2: %v", err)
	}
	if _, err := runSuggest(context.Background(), tr, map[string]any{"action": "wire_money_abroad"}); err == nil {
		t.Error("suggested an action that doesn't exist")
	}
	if _, err := runSuggest(context.Background(), tr, map[string]any{"action": "talk_to_person"}); err != nil {
		t.Errorf("talk_to_person: %v", err)
	}
	if len(tr.actions) != 3 {
		t.Errorf("actions = %v", tr.actions)
	}
}

func TestCoreClientOnlyReads(t *testing.T) {
	c := NewCoreClient("http://core.invalid")
	if _, err := c.do(context.Background(), http.MethodPost, "t", "/v1/cards", nil); !errors.Is(err, errNotGet) {
		t.Errorf("POST: %v, want errNotGet", err)
	}
	for _, p := range []string{"/v1/staff/customers", "/internal/cards/authorize", "/v1/../internal/x", "v1/accounts"} {
		if _, err := c.Get(context.Background(), "t", p, nil); err == nil || !strings.Contains(err.Error(), "not a customer route") {
			t.Errorf("GET %s: %v, want refused", p, err)
		}
	}
}

func TestHelpHasBothLanguages(t *testing.T) {
	for topic, a := range help {
		if a.en == "" || a.sw == "" {
			t.Errorf("help %s: missing a language", topic)
		}
	}
}
