package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
)

// A Card is something the assistant shows in the chat: a loan, a card, a
// payment, a transaction or an account. Data is core's own JSON for it,
// fetched with the customer's token: never words the model wrote.
type Card struct {
	Kind string         `json:"kind"`
	ID   string         `json:"id"`
	Data map[string]any `json:"data"`
}

// An Action is a button the assistant suggests. The app opens its own
// screen for it, with the usual PIN: the assistant itself changes nothing.
type Action struct {
	Kind   string `json:"kind"`
	Target string `json:"target,omitempty"` // a loan's, card's or account's ID
}

// Actions the assistant may suggest, and what each needs as a target.
var actionTargets = map[string]string{
	"open_loan":      "loan",
	"pay_loan":       "loan",
	"open_card":      "card",
	"freeze_card":    "card",
	"open_statement": "account",
	"set_limits":     "account",
	"send_money":     "",
	"pay_bill":       "",
	"withdraw":       "",
	"talk_to_person": "",
}

// turn is one customer message's worth of tool calls: the token to read
// with, what was fetched (so show and suggest can only point at real data),
// and what to put in the chat.
type turn struct {
	token   string
	locale  string
	core    Core
	seen    map[string]map[string]map[string]any // kind → id → core's JSON
	cards   []Card
	actions []Action
	trace   []traceStep
	status  func(string)
}

type traceStep struct {
	Tool   string         `json:"tool"`
	Args   map[string]any `json:"args,omitempty"`
	Error  string         `json:"error,omitempty"`
	Millis int64          `json:"ms"`
}

func newTurn(core Core, token, locale string, status func(string)) *turn {
	if status == nil {
		status = func(string) {}
	}
	return &turn{core: core, token: token, locale: locale, seen: map[string]map[string]map[string]any{}, status: status}
}

// remember records objects fetched this turn, by kind and ID.
func (t *turn) remember(kind string, objs ...map[string]any) {
	m := t.seen[kind]
	if m == nil {
		m = map[string]map[string]any{}
		t.seen[kind] = m
	}
	for _, o := range objs {
		if id := idOf(o); id != "" {
			m[id] = cloneMap(o) // as core sent it: what the model reads is trimmed
		}
	}
}

func idOf(o map[string]any) string {
	switch v := o["id"].(type) {
	case string:
		return v
	case float64:
		return strconv.FormatInt(int64(v), 10)
	}
	return ""
}

// A tool the model may call.
type tool struct {
	Tool
	status map[string]string // en, sw: what the customer sees while it runs
	run    func(ctx context.Context, t *turn, args map[string]any) (any, error)
}

func obj(props map[string]any, required ...string) map[string]any {
	p := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		p["required"] = required
	}
	return p
}

func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

func enum(desc string, values ...string) map[string]any {
	return map[string]any{"type": "string", "description": desc, "enum": values}
}

var looking = map[string]map[string]string{
	"accounts":     {"en": "Looking at your accounts…", "sw": "Naangalia akaunti zako…"},
	"transactions": {"en": "Looking at your payments…", "sw": "Naangalia miamala yako…"},
	"loans":        {"en": "Looking at your loans…", "sw": "Naangalia mikopo yako…"},
	"cards":        {"en": "Looking at your cards…", "sw": "Naangalia kadi zako…"},
	"fees":         {"en": "Checking the fees…", "sw": "Naangalia ada…"},
	"help":         {"en": "Checking the help pages…", "sw": "Naangalia maelezo…"},
	"branches":     {"en": "Looking up branches…", "sw": "Natafuta matawi…"},
}

// tools is everything the model may call. Every one reads; none writes.
func tools() []tool {
	return []tool{
		{
			Tool:   Tool{Name: "accounts", Description: "The customer's accounts: number, product, balance and status. Use it first to learn account IDs.", Params: obj(map[string]any{})},
			status: looking["accounts"],
			run: func(ctx context.Context, t *turn, _ map[string]any) (any, error) {
				return t.list(ctx, "/v1/accounts", nil, "accounts", "account")
			},
		},
		{
			Tool: Tool{Name: "transactions", Description: "Money in and out of one account, newest first. Filter by dates (YYYY-MM-DD), a smallest amount in shillings, or words in the description. Use it to explain a payment or a charge.", Params: obj(map[string]any{
				"account":    str("the account's ID, from accounts; leave out for the first account"),
				"from":       str("earliest date, YYYY-MM-DD"),
				"to":         str("latest date, YYYY-MM-DD"),
				"min_amount": map[string]any{"type": "number", "description": "smallest amount, in shillings"},
				"text":       str("words to look for in the description"),
			})},
			status: looking["transactions"],
			run:    runTransactions,
		},
		{
			Tool:   Tool{Name: "charges", Description: "Monthly fees and interest charged on one account.", Params: obj(map[string]any{"account": str("the account's ID; leave out for the first account")})},
			status: looking["fees"],
			run: func(ctx context.Context, t *turn, args map[string]any) (any, error) {
				id, err := t.account(ctx, args)
				if err != nil {
					return nil, err
				}
				return t.list(ctx, "/v1/accounts/"+url.PathEscape(id)+"/charges", nil, "charges", "")
			},
		},
		{
			Tool:   Tool{Name: "limits", Description: "Daily limits on one account, per channel (transfers, bills, TIPS, cash, card): the limit, the most allowed, and how much is used today.", Params: obj(map[string]any{"account": str("the account's ID; leave out for the first account")})},
			status: looking["accounts"],
			run: func(ctx context.Context, t *turn, args map[string]any) (any, error) {
				id, err := t.account(ctx, args)
				if err != nil {
					return nil, err
				}
				return t.list(ctx, "/v1/accounts/"+url.PathEscape(id)+"/limits", nil, "limits", "")
			},
		},
		{
			Tool:   Tool{Name: "loans", Description: "The customer's loans and loan applications: status, outstanding, overdue, next instalment.", Params: obj(map[string]any{})},
			status: looking["loans"],
			run: func(ctx context.Context, t *turn, _ map[string]any) (any, error) {
				out, err := t.core.Get(ctx, t.token, "/v1/loans", nil)
				if err != nil {
					return nil, err
				}
				loans := objects(out["loans"])
				t.remember("loan", loans...)
				for _, l := range loans {
					delete(l, "schedule")
					delete(l, "postings")
				}
				return map[string]any{"loans": loans, "applications": objects(out["applications"])}, nil
			},
		},
		{
			Tool:   Tool{Name: "loan", Description: "One loan in full: its repayment schedule, what was paid and what is due.", Params: obj(map[string]any{"id": str("the loan's ID, from loans")}, "id")},
			status: looking["loans"],
			run: func(ctx context.Context, t *turn, args map[string]any) (any, error) {
				return t.one(ctx, "/v1/loans/", args, "loan")
			},
		},
		{
			Tool:   Tool{Name: "cards", Description: "The customer's bank cards: kind, last 4 digits, status, and the online, contactless and abroad switches.", Params: obj(map[string]any{})},
			status: looking["cards"],
			run: func(ctx context.Context, t *turn, _ map[string]any) (any, error) {
				return t.list(ctx, "/v1/cards", nil, "cards", "card")
			},
		},
		{
			Tool:   Tool{Name: "card", Description: "One card in full, with today's spending and its recent payments, including declined ones and why.", Params: obj(map[string]any{"id": str("the card's ID, from cards")}, "id")},
			status: looking["cards"],
			run: func(ctx context.Context, t *turn, args map[string]any) (any, error) {
				return t.one(ctx, "/v1/cards/", args, "card")
			},
		},
		{
			Tool:   Tool{Name: "payments", Description: "Bills, TIPS transfers to other banks and wallets, and GePG government payments made from the app, newest first.", Params: obj(map[string]any{"kind": enum("only this kind", "bill", "tips", "gepg")})},
			status: looking["transactions"],
			run: func(ctx context.Context, t *turn, args map[string]any) (any, error) {
				out, err := t.core.Get(ctx, t.token, "/v1/payments", url.Values{"limit": {"30"}})
				if err != nil {
					return nil, err
				}
				ps := objects(out["payments"])
				if k, _ := args["kind"].(string); k != "" {
					ps = slices.DeleteFunc(ps, func(p map[string]any) bool { return p["kind"] != k })
				}
				t.remember("payment", ps...)
				return map[string]any{"payments": ps}, nil
			},
		},
		{
			Tool:   Tool{Name: "withdrawals", Description: "Cardless cash withdrawals: codes waiting to be used at an agent or ATM, used ones, and expired ones.", Params: obj(map[string]any{})},
			status: looking["transactions"],
			run: func(ctx context.Context, t *turn, _ map[string]any) (any, error) {
				out, err := t.list(ctx, "/v1/withdrawals", nil, "withdrawals", "")
				if m, ok := out.(map[string]any); ok {
					for _, w := range objects(m["withdrawals"]) {
						delete(w, "code") // a live code is as good as cash
					}
				}
				return out, err
			},
		},
		{
			Tool:   Tool{Name: "standing_orders", Description: "Payments the customer set to repeat: to whom, how often, the next run and how the last one went.", Params: obj(map[string]any{})},
			status: looking["transactions"],
			run: func(ctx context.Context, t *turn, _ map[string]any) (any, error) {
				return t.list(ctx, "/v1/standing-orders", nil, "standing_orders", "")
			},
		},
		{
			Tool:   Tool{Name: "fees", Description: "The bank's fees today: per account product (transfer, bill, TIPS, cash withdrawal, card fees, minimum balance) and per loan product (rate, processing fee, penalty).", Params: obj(map[string]any{})},
			status: looking["fees"],
			run: func(ctx context.Context, t *turn, _ map[string]any) (any, error) {
				p, err := t.core.Get(ctx, t.token, "/v1/products", nil)
				if err != nil {
					return nil, err
				}
				lp, err := t.core.Get(ctx, t.token, "/v1/loan-products", nil)
				if err != nil {
					return nil, err
				}
				return map[string]any{"account_products": p["products"], "loan_products": lp["products"]}, nil
			},
		},
		{
			Tool:   Tool{Name: "branches", Description: "Kilele Bank's branches: name, address and opening hours.", Params: obj(map[string]any{})},
			status: looking["branches"],
			run: func(ctx context.Context, t *turn, _ map[string]any) (any, error) {
				return t.list(ctx, "/v1/branches", nil, "branches", "")
			},
		},
		{
			Tool:   Tool{Name: "help", Description: "How the app and the bank work, on one topic.", Params: obj(map[string]any{"topic": enum("the topic", helpTopics()...)}, "topic")},
			status: looking["help"],
			run: func(_ context.Context, t *turn, args map[string]any) (any, error) {
				topic, _ := args["topic"].(string)
				a, ok := help[topic]
				if !ok {
					return nil, fmt.Errorf("no help topic %q; topics: %s", topic, strings.Join(helpTopics(), ", "))
				}
				if t.locale == "sw" {
					return map[string]any{"topic": topic, "text": a.sw}, nil
				}
				return map[string]any{"topic": topic, "text": a.en}, nil
			},
		},
		{
			Tool: Tool{Name: "show", Description: "Show the customer one thing you looked up, as a card in the chat: a loan, card, payment, transaction or account. Only for IDs that a tool gave you in this answer.", Params: obj(map[string]any{
				"kind": enum("what it is", "loan", "card", "payment", "transaction", "account"),
				"id":   str("its ID, exactly as the tool gave it"),
			}, "kind", "id")},
			run: runShow,
		},
		{
			Tool: Tool{Name: "suggest", Description: "Offer the customer a button that opens a screen of the app where they can do something themselves: you can't do it for them. open_loan, pay_loan: a loan ID. open_card, freeze_card: a card ID. open_statement, set_limits: an account ID. send_money, pay_bill, withdraw, talk_to_person: no ID.", Params: obj(map[string]any{
				"action": enum("the button", sortedKeys(actionTargets)...),
				"id":     str("the loan's, card's or account's ID, if the action needs one"),
			}, "action")},
			run: runSuggest,
		},
	}
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// list gets a collection from core, remembers its items as kind (if kind
// isn't empty), and returns it as the model will read it.
func (t *turn) list(ctx context.Context, path string, q url.Values, key, kind string) (any, error) {
	out, err := t.core.Get(ctx, t.token, path, q)
	if err != nil {
		return nil, err
	}
	items := objects(out[key])
	if kind != "" {
		t.remember(kind, items...)
	}
	return map[string]any{key: items}, nil
}

// one gets one object by the ID in args, which must be one this turn has
// seen in a list: the model can't make up IDs to fish with.
func (t *turn) one(ctx context.Context, prefix string, args map[string]any, kind string) (any, error) {
	id, _ := args["id"].(string)
	if id == "" {
		return nil, errors.New("an id is needed")
	}
	out, err := t.core.Get(ctx, t.token, prefix+url.PathEscape(id), nil)
	if errors.Is(err, apperr.ErrNotFound) {
		return nil, fmt.Errorf("there is no %s %s", kind, id)
	}
	if err != nil {
		return nil, err
	}
	t.remember(kind, out)
	view := cloneMap(out)
	delete(view, "postings")
	return view, nil
}

// account is the account ID in args, or else the customer's first account.
func (t *turn) account(ctx context.Context, args map[string]any) (string, error) {
	if id, _ := args["account"].(string); id != "" {
		return id, nil
	}
	out, err := t.core.Get(ctx, t.token, "/v1/accounts", nil)
	if err != nil {
		return "", err
	}
	accounts := objects(out["accounts"])
	t.remember("account", accounts...)
	if len(accounts) == 0 {
		return "", errors.New("the customer has no account yet")
	}
	return idOf(accounts[0]), nil
}

func runTransactions(ctx context.Context, t *turn, args map[string]any) (any, error) {
	id, err := t.account(ctx, args)
	if err != nil {
		return nil, err
	}
	from, _ := time.Parse(time.DateOnly, fmt.Sprint(args["from"]))
	to, _ := time.Parse(time.DateOnly, fmt.Sprint(args["to"]))
	minAmount := int64(0)
	if v, ok := args["min_amount"].(float64); ok && v > 0 {
		minAmount = int64(math.Round(v * 100))
	}
	text := strings.ToLower(strings.TrimSpace(fmt.Sprint(args["text"])))
	if text == "<nil>" {
		text = ""
	}
	// Up to 5 pages of 50: enough to find a payment from a month or two ago.
	var found []map[string]any
	cursor := ""
	for page := 0; page < 5 && len(found) < 25; page++ {
		q := url.Values{"limit": {"50"}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		out, err := t.core.Get(ctx, t.token, "/v1/accounts/"+url.PathEscape(id)+"/transactions", q)
		if err != nil {
			return nil, err
		}
		entries := objects(out["entries"])
		past := false
		for _, e := range entries {
			at, _ := time.Parse(time.RFC3339, fmt.Sprint(e["at"]))
			day := at.In(eat).Truncate(24 * time.Hour)
			if !to.IsZero() && at.In(eat).After(to.Add(24*time.Hour)) {
				continue
			}
			if !from.IsZero() && day.Before(from) {
				past = true
				break
			}
			if amt, _ := e["amount"].(float64); int64(amt) < minAmount {
				continue
			}
			if text != "" && !strings.Contains(strings.ToLower(fmt.Sprint(e["description"])), text) {
				continue
			}
			e["account_id"] = id
			found = append(found, e)
		}
		next, _ := out["next_cursor"].(string)
		if past || next == "" {
			break
		}
		cursor = next
	}
	t.remember("transaction", found...)
	return map[string]any{"account_id": id, "transactions": found}, nil
}

// eat is East Africa Time, the bank's clock: dates are days in Tanzania.
var eat = time.FixedZone("EAT", 3*60*60)

func runShow(_ context.Context, t *turn, args map[string]any) (any, error) {
	kind, _ := args["kind"].(string)
	id := fmt.Sprint(args["id"])
	o, ok := t.seen[kind][id]
	if !ok {
		// Not something looked up in this answer: shown nowhere.
		return nil, fmt.Errorf("no %s %s was looked up in this answer: call a tool for it first", kind, id)
	}
	for _, c := range t.cards {
		if c.Kind == kind && c.ID == id {
			return map[string]any{"shown": true}, nil
		}
	}
	if len(t.cards) >= 3 {
		return nil, errors.New("three cards are enough for one answer")
	}
	data := cloneMap(o)
	delete(data, "postings")
	t.cards = append(t.cards, Card{Kind: kind, ID: id, Data: data})
	return map[string]any{"shown": true}, nil
}

func runSuggest(_ context.Context, t *turn, args map[string]any) (any, error) {
	action, _ := args["action"].(string)
	need, ok := actionTargets[action]
	if !ok {
		return nil, fmt.Errorf("no action %q", action)
	}
	a := Action{Kind: action}
	if need != "" {
		id, _ := args["id"].(string)
		if _, seen := t.seen[need][id]; !seen {
			// Fall back on the only one, if there is only one.
			if len(t.seen[need]) == 1 {
				for only := range t.seen[need] {
					id = only
				}
			} else {
				return nil, fmt.Errorf("%s needs the ID of a %s you looked up in this answer", action, need)
			}
		}
		a.Target = id
	}
	if slices.Contains(t.actions, a) {
		// A small model sometimes offers the same button again and again.
		return map[string]any{"offered": true, "note": "this button is already shown: now write your answer"}, nil
	}
	if len(t.actions) >= 3 {
		return nil, errors.New("three buttons are enough for one answer: now write your answer")
	}
	t.actions = append(t.actions, a)
	return map[string]any{"offered": true}, nil
}

// objects is v as a list of JSON objects: core's lists, decoded.
func objects(v any) []map[string]any {
	arr, _ := v.([]any)
	out := make([]map[string]any, 0, len(arr))
	for _, x := range arr {
		if m, ok := x.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func cloneMap(m map[string]any) map[string]any {
	b, _ := json.Marshal(m)
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	return out
}

// Keys whose whole numbers are money, in minor units (cents). The model reads
// them as the app writes them, "TSh 5,000.00", so it never has to divide.
var moneyKeys = map[string]bool{
	"amount": true, "balance": true, "fee": true, "gross": true, "net": true, "tax": true,
	"limit": true, "max": true, "used": true, "own": true,
	"interest": true, "owed": true, "paid_interest": true, "paid_penalty": true, "paid_principal": true,
	"payment": true, "penalty": true, "principal": true, "instalment": true, "outstanding": true,
	"overdue": true, "principal_outstanding": true, "spent_today": true, "daily_limit": true,
	"bill_fee": true, "card_fee": true, "cash_fee": true, "tips_fee": true, "transfer_fee": true,
	"min_balance": true, "daily_withdrawal_limit": true, "daily_transfer_limit": true, "monthly_fee": true,
	"captured": true, "refunded": true, "shop_amount": true, "max_amount": true, "min_amount": true,
	"available": true, "total": true, "payoff": true,
}

// Keys the model has no use for: they only cost context.
var dropKeys = map[string]bool{"postings": true, "trace_context": true, "client_key": true, "token": true}

// forModel is v as the model should read it: money as text in its currency,
// basis points as percentages, nothing it doesn't need, and long lists cut.
func forModel(v any) any {
	return shape(v, "TZS", 0)
}

func shape(v any, currency string, depth int) any {
	switch x := v.(type) {
	case map[string]any:
		cur := currency
		if c, ok := x["currency"].(string); ok && c != "" {
			cur = c
		}
		out := make(map[string]any, len(x))
		for k, val := range x {
			if dropKeys[k] || val == nil {
				continue
			}
			if n, ok := val.(float64); ok {
				switch {
				case moneyKeys[k]:
					c := cur
					if k == "shop_amount" {
						if sc, ok := x["shop_currency"].(string); ok {
							c = sc
						}
					}
					out[k] = Money(int64(n), c)
					continue
				case strings.HasSuffix(k, "_bps"):
					out[strings.TrimSuffix(k, "_bps")+"_percent"] = n / 100
					continue
				}
			}
			out[k] = shape(val, cur, depth+1)
		}
		return out
	case []any:
		n := len(x)
		if n > 25 {
			n = 25
		}
		out := make([]any, 0, n)
		for _, e := range x[:n] {
			out = append(out, shape(e, currency, depth+1))
		}
		return out
	case []map[string]any:
		arr := make([]any, len(x))
		for i, m := range x {
			arr[i] = m
		}
		return shape(arr, currency, depth)
	}
	return v
}

// Money writes minor units the way the app does: "TSh 5,000.00", "USD 10.00".
func Money(minor int64, currency string) string {
	sign := ""
	if minor < 0 {
		sign, minor = "-", -minor
	}
	whole, cents := minor/100, minor%100
	s := strconv.FormatInt(whole, 10)
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	symbol := currency + " "
	if currency == "TZS" || currency == "" {
		symbol = "TSh "
	}
	return fmt.Sprintf("%s%s%s.%02d", sign, symbol, b.String(), cents)
}
