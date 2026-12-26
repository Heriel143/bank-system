package assistant

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// A small model doesn't always do as told. These put right what it gets
// wrong most, where the right thing is plain from the words alone.

// buttonWords are the app's own labels for each button, as the customer
// reads them.
var buttonWords = map[string]map[string]string{
	"open_loan":      {"en": "Open the loan", "sw": "Fungua mkopo"},
	"pay_loan":       {"en": "Repay the loan", "sw": "Lipa mkopo"},
	"open_card":      {"en": "Open the card", "sw": "Fungua kadi"},
	"freeze_card":    {"en": "Freeze my card", "sw": "Zuia kadi yangu"},
	"open_statement": {"en": "See the statement", "sw": "Angalia taarifa"},
	"set_limits":     {"en": "Set my limits", "sw": "Weka vikomo vyangu"},
	"send_money":     {"en": "Send money", "sw": "Tuma pesa"},
	"pay_bill":       {"en": "Pay a bill", "sw": "Lipa bili"},
	"withdraw":       {"en": "Withdraw cash", "sw": "Toa pesa"},
	"talk_to_person": {"en": "Talk to a person", "sw": "Ongea na mtu"},
}

// tapBelow is the answer when the model offered a button and then
// couldn't stop offering it.
var tapBelow = map[string]string{
	"en": "Tap the button below.",
	"sw": "Gusa kitufe hapa chini.",
}

// claimsFrozen is a reply saying a card is frozen now.
var claimsFrozen = regexp.MustCompile(`(?i)(i('ve| have) frozen|is now frozen|has been frozen|now (blocked|frozen)|sasa imezuiwa|imezuiwa sasa|nimeizuia|nimeifunga|sasa imefungwa|imefungwa sasa)`)

var freezeBelow = map[string]string{
	"en": "Tap Freeze my card below to freeze it at once. You can unfreeze it later in Cards, if you find it.",
	"sw": "Gusa Zuia kadi yangu hapa chini ili kuizuia mara moja. Ukiipata, unaweza kuifungua baadaye kwenye Kadi.",
}

// buttonName is a button's code name, written in a reply's text: the model
// naming the button instead of calling suggest.
var buttonName = regexp.MustCompile("[*`\"']*\\b(open_loan|pay_loan|open_card|freeze_card|open_statement|set_limits|send_money|pay_bill|withdraw|talk_to_person)\\b[*`\"']*")

// wantsPerson is a customer asking for a human, or reporting what a human
// should handle: theft, fraud, a hacked account.
var wantsPerson = regexp.MustCompile(`(?i)\b((talk|speak|chat)\s+(to|with)\s+(a\s+|an\s+|some)?(person|human|one|agent|staff|officer|manager)|real person|customer (care|service)|human agent|stole|stolen|fraud|scam|hacked|(ongea|kuongea|zungumza|kuzungumza)\s+na\s+(mtu|binadamu|mhudumu|afisa)|nataka\s+mtu|huduma kwa wateja|imeibiwa|wameiba|ameiba|wizi|utapeli|tapeli|udanganyifu)`)

// tidy puts a reply right before it's kept: a button named in the text
// becomes the button, its name the app's label; and a customer who asked
// for a person gets that button, whatever the model said.
func (t *turn) tidy(ctx context.Context, asked, text string) string {
	words := func(action string) string {
		if w := buttonWords[action][t.locale]; w != "" {
			return w
		}
		return buttonWords[action]["en"]
	}
	offer := func(action string) {
		before := len(t.actions)
		_, err := runSuggest(ctx, t, map[string]any{"action": action})
		if err == nil && len(t.actions) > before {
			t.trace = append(t.trace, traceStep{Tool: "suggest", Args: map[string]any{"action": action, "added": "by the server"}})
		}
	}
	text = buttonName.ReplaceAllStringFunc(text, func(m string) string {
		action := buttonName.FindStringSubmatch(m)[1]
		offer(action)
		return words(action)
	})
	_, buttons := lookups(asked)
	promised := len(t.actions) == 0 && claimsButton.MatchString(text)
	for _, in := range buttons {
		if in.action != "" && (in.always || promised) {
			offer(in.action)
		}
		// The one loan or card it's about, as a card, if the model showed none.
		if in.show != "" && len(t.cards) == 0 && len(t.seen[in.show]) == 1 {
			for id := range t.seen[in.show] {
				if _, err := runShow(ctx, t, map[string]any{"kind": in.show, "id": id}); err == nil {
					t.trace = append(t.trace, traceStep{Tool: "show", Args: map[string]any{"kind": in.show, "id": id, "added": "by the server"}})
				}
			}
		}
	}
	if wantsPerson.MatchString(asked) {
		offer("talk_to_person")
	}
	// It can't freeze a card, only offer the button: a reply saying it froze
	// one that isn't frozen says what the button does instead.
	for _, a := range t.actions {
		if a.Kind == "freeze_card" && claimsFrozen.MatchString(text) && t.seen["card"][a.Target]["frozen"] != true {
			text = freezeBelow[t.locale]
		}
	}
	return strings.TrimSpace(text)
}

// An intent is what a customer's words plainly ask about: the tools that
// answer it, looked up before the model is asked, and the button that goes
// with it. A small model asked in Swahili often answers without looking;
// with the data already in front of it, it answers from the data.
type intent struct {
	re     *regexp.Regexp
	calls  []ToolCall
	action string
	always bool   // offer the button even if the model doesn't
	show   string // the kind to show as a card, when there's just one
}

func call(name string, args ...string) ToolCall {
	a := map[string]any{}
	for i := 0; i+1 < len(args); i += 2 {
		a[args[i]] = args[i+1]
	}
	return ToolCall{Name: name, Args: a}
}

var intents = []intent{
	{re: regexp.MustCompile(`(?i)((lost|lose|stolen|missing)\b.{0,25}\bcard|card\b.{0,25}\b(lost|stolen|missing)|freeze|(nimepoteza|imepotea|imeibiwa|kupoteza|kupotea|zuia|funga)\S*.{0,25}kadi|kadi\S*.{0,25}(imepotea|imeibiwa|nimepoteza|zuia|funga))`),
		calls: []ToolCall{call("cards")}, action: "freeze_card", always: true, show: "card"},
	{re: regexp.MustCompile(`(?i)(declin|rejected|refused|didn't go through|imekataliwa|kukataliwa|imekataa|haikupita|haikukubali)`),
		calls: []ToolCall{call("cards")}, action: "open_card", always: true, show: "card"},
	{re: regexp.MustCompile(`(?i)(\bcards?\b|\bkadi)`), calls: []ToolCall{call("cards")}, action: "open_card"},
	{re: regexp.MustCompile(`(?i)(\bbalance|how much (money )?(do i have|is (in|on))|\bsalio|\bakaunti)`), calls: []ToolCall{call("accounts")}, show: "account"},
	{re: regexp.MustCompile(`(?i)(\btaken\b|\bstole|stolen|unauthori[sz]ed|imeibiwa|wameiba|ameiba|deduct|\bcharged\b|debit|sent me|received|who (sent|paid)|transactions?|zilikatwa|kukatwa|imekatwa|zimekatwa|makato|miamala|muamala|alinitumia|nimetumiwa|imeingia|zimeingia)`),
		calls: []ToolCall{call("accounts"), call("transactions")}},
	{re: regexp.MustCompile(`(?i)(\bfees?\b|\bcosts?\b|how much (is|does|to)|\bada\b|gharama)`), calls: []ToolCall{call("fees")}},
	{re: regexp.MustCompile(`(?i)(\bloans?\b|instal+ment|\brepay|mkopo|mikopo|rejesho|marejesho)`), calls: []ToolCall{call("loans")}, action: "open_loan", show: "loan"},
	{re: regexp.MustCompile(`(?i)(\blimits?\b|kikomo|vikomo)`), calls: []ToolCall{call("accounts"), call("limits")}, action: "set_limits"},
	{re: regexp.MustCompile(`(?i)(\bbranch(es)?\b|\btawi|\bmatawi|opening hours|saa za kazi)`), calls: []ToolCall{call("branches")}},
	{re: regexp.MustCompile(`(?i)(gepg|control number|namba ya (malipo|kumbukumbu))`), calls: []ToolCall{call("help", "topic", "gepg")}, action: "pay_bill"},
	{re: regexp.MustCompile(`(?i)(cardless|without a card|cash code|bila kadi|kutoa pesa|toa pesa|withdraw)`), calls: []ToolCall{call("help", "topic", "cardless_withdrawal")}, action: "withdraw"},
	{re: regexp.MustCompile(`(?i)(standing order|maagizo ya kudumu|agizo la kudumu)`), calls: []ToolCall{call("help", "topic", "standing_orders")}},
	{re: regexp.MustCompile(`(?i)(fingerprint|alama ya kidole)`), calls: []ToolCall{call("help", "topic", "fingerprint")}},
	{re: regexp.MustCompile(`(?i)(send money|\bsend\b[^.?!]{0,30}\bto\b|transfer (money )?to|tuma pesa|kutuma pesa|tuma (tsh|shilingi)|nitumie .* pesa)`), action: "send_money", always: true},
}

// lookups is what a message's intents need looked up, each tool once, and
// the buttons that go with them.
func lookups(text string) (calls []ToolCall, buttons []intent) {
	seen := map[string]bool{}
	for _, in := range intents {
		if !in.re.MatchString(text) {
			continue
		}
		buttons = append(buttons, in)
		for _, c := range in.calls {
			key := c.Name + fmt.Sprint(c.Args)
			if !seen[key] && len(calls) < 4 {
				seen[key] = true
				calls = append(calls, c)
			}
		}
	}
	return calls, buttons
}

// claimsButton is a reply telling the customer to tap a button.
var claimsButton = regexp.MustCompile(`(?i)(button|tap .{0,20}below|kitufe|kibonye|buton|buteni|bofya|gusa)`)
