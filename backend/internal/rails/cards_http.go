package rails

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/httpx"
)

func (h *Handler) cardShops(w http.ResponseWriter, r *http.Request) error {
	list, err := h.s.CardShops(r.Context())
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"shops": list})
	return nil
}

// devCardPay is a shop taking a card, from JSON: for scripts. A decline is
// an answer too: 200, with approved false.
func (h *Handler) devCardPay(w http.ResponseWriter, r *http.Request) error {
	var req TakeCard
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	t, err := h.s.PayByCard(r.Context(), req)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, t)
	return nil
}

// devCardAction settles, reverses or refunds, from JSON: amount in minor
// units of the shop's currency, 0 for all.
func (h *Handler) devCardAction(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Amount int64 `json:"amount"`
	}
	if r.ContentLength != 0 {
		if err := httpx.DecodeJSON(w, r, &req); err != nil {
			return err
		}
	}
	t, err := h.cardAction(r, r.PathValue("action"), req.Amount)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, t)
	return nil
}

func (h *Handler) cardAction(r *http.Request, action string, amount int64) (CardTxn, error) {
	ref := r.PathValue("ref")
	switch action {
	case "settle":
		return h.s.SettleCard(r.Context(), ref, amount)
	case "reverse":
		return h.s.ReverseCard(r.Context(), ref)
	case "refund":
		return h.s.RefundCard(r.Context(), ref, amount)
	}
	return CardTxn{}, httpx.NewError(http.StatusNotFound, "not_found", "settle, reverse or refund")
}

func (h *Handler) devCards(w http.ResponseWriter, r *http.Request) error {
	list, err := h.s.RecentCardTxns(r.Context())
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"payments": list})
	return nil
}

// major is a form's amount, in major units, as minor units: 1,500.50 is 150050.
func major(s string) int64 {
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", "")
	whole, frac, _ := strings.Cut(s, ".")
	n, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0
	}
	frac = (frac + "00")[:2]
	c, _ := strconv.ParseInt(frac, 10, 64)
	return n*100 + c
}

// devCardForm is a shop taking a card from the dev page.
func (h *Handler) devCardForm(w http.ResponseWriter, r *http.Request) error {
	if err := r.ParseForm(); err != nil {
		return httpx.NewError(http.StatusBadRequest, "invalid_form", "the form didn't parse")
	}
	f := func(k string) string { return strings.TrimSpace(r.PostFormValue(k)) }
	form := map[string]string{"shop": f("shop"), "entry": f("entry"), "pan": f("pan"), "expiry": f("expiry"), "amount": f("amount"),
		"auto": f("auto")}
	mm, yy, _ := strings.Cut(form["expiry"], "/")
	month, _ := strconv.Atoi(strings.TrimSpace(mm))
	year, _ := strconv.Atoi(strings.TrimSpace(yy))
	if year > 0 && year < 100 {
		year += 2000
	}
	auto := form["auto"] != ""
	t, err := h.s.PayByCard(r.Context(), TakeCard{Shop: form["shop"], PAN: form["pan"], ExpMonth: month, ExpYear: year,
		CVV: f("cvv"), PIN: f("pin"), Entry: form["entry"], Amount: major(form["amount"]), AutoSettle: &auto})
	result := map[string]string{}
	switch {
	case err == nil && t.Status != "declined":
		result["card_ok"] = "Approved: " + money(t.Amount, t.Currency) + " on card •••• " + t.Last4 + "."
	case err == nil:
		result["card_error"] = "Declined: " + declineWords(t.Reason) + "."
	default:
		if msg, ok := cardRefusal(err); ok {
			result["card_error"] = msg
		} else {
			return err
		}
	}
	return h.render(w, r, form, result)
}

// devCardActionForm settles, reverses or refunds from the dev page.
func (h *Handler) devCardActionForm(w http.ResponseWriter, r *http.Request) error {
	if err := r.ParseForm(); err != nil {
		return httpx.NewError(http.StatusBadRequest, "invalid_form", "the form didn't parse")
	}
	action := r.PathValue("action")
	t, err := h.cardAction(r, action, major(r.PostFormValue("amount")))
	result := map[string]string{}
	switch {
	case err == nil:
		words := map[string]string{"settle": "Settled", "reverse": "Reversed", "refund": "Refunded"}[action]
		result["card_ok"] = words + ": " + t.ShopName + ", card •••• " + t.Last4 + "."
	default:
		if msg, ok := cardRefusal(err); ok {
			result["card_error"] = msg
		} else {
			return err
		}
	}
	return h.render(w, r, map[string]string{"auto": "on"}, result)
}

func cardRefusal(err error) (string, bool) {
	var rule *apperr.RuleError
	var v *apperr.ValidationError
	switch {
	case errors.As(err, &rule):
		return "The bank said no: " + rule.Message + ".", true
	case errors.As(err, &v):
		return "Check the form: " + v.Error() + ".", true
	case errors.Is(err, ErrNoBank):
		return "The bank can't be reached: try again.", true
	}
	return "", false
}

// declineWords is a decline reason, for the shop's screen.
func declineWords(reason string) string {
	if w, ok := map[string]string{
		"card_unknown":           "not a BOT card",
		"card_closed":            "the card is cancelled",
		"card_expired":           "the card has expired",
		"card_not_active":        "the card isn't switched on yet",
		"card_frozen":            "the card is frozen",
		"online_off":             "online payments are off on this card",
		"contactless_off":        "tap to pay is off on this card",
		"abroad_off":             "use abroad is off on this card",
		"virtual_online_only":    "a virtual card pays online only",
		"cvv_wrong":              "the security code is wrong",
		"expiry_wrong":           "the expiry date is wrong",
		"pin_required":           "enter the card PIN",
		"pin_wrong":              "wrong PIN",
		"pin_blocked":            "the PIN is blocked",
		"insufficient_funds":     "not enough money",
		"limit_exceeded":         "over the card's daily limit",
		"risk_declined":          "declined by the bank's checks",
		"currency_not_supported": "this currency isn't taken",
		"account_not_active":     "the account can't pay",
		"issuer_unavailable":     "the bank didn't answer in time",
	}[reason]; ok {
		return w
	}
	return reason
}

// money is an amount in its currency: TSh 150,000, or USD 12.50.
func money(minor int64, currency string) string {
	if currency == "" || currency == "TZS" {
		return tsh(minor)
	}
	s := strconv.FormatInt(minor/100, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return currency + " " + s + "." + strconv.FormatInt(100+minor%100, 10)[1:]
}
