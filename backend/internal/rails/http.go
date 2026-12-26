package rails

import (
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/httpx"
	"github.com/Heriel143/bank-system/backend/internal/platform/mtls"
	"rsc.io/qr"
)

// Handler serves the rails: to core, over mTLS, and a page for people
// running demos, to issue GePG bills.
type Handler struct{ s *Service }

// NewHandler returns a Handler for s.
func NewHandler(s *Service) *Handler { return &Handler{s: s} }

// The API's JSON shapes; railsclient mirrors them.
type (
	lookupRequest struct {
		Institution string `json:"institution"`
		Account     string `json:"account"`
	}
	lookupResponse struct {
		Name    string `json:"name"`
		Account string `json:"account"` // as the rail writes it: a phone as 255…
	}
	creditRequest struct {
		Ref         string `json:"ref"`
		Institution string `json:"institution"`
		Account     string `json:"account"`
		Amount      int64  `json:"amount"`
	}
	payBillRequest struct {
		Ref    string `json:"ref"`
		Amount int64  `json:"amount"`
	}
	billerLookupRequest struct {
		Reference string `json:"reference"`
	}
	billerLookupResponse struct {
		Name      string `json:"name"`
		Reference string `json:"reference"`
	}
	payBillerRequest struct {
		Ref       string `json:"ref"`
		Reference string `json:"reference"`
		Amount    int64  `json:"amount"`
	}
)

// Register adds the routes to mux. The API answers only core.
func (h *Handler) Register(mux *http.ServeMux) {
	core := func(f httpx.HandlerFunc) http.Handler { return mtls.Allow("core")(f) }
	mux.Handle("GET /v1/tips/institutions", core(h.institutions))
	mux.Handle("POST /v1/tips/lookup", core(h.lookup))
	mux.Handle("POST /v1/tips/credit", core(h.credit))
	mux.Handle("GET /v1/gepg/bills/{control}", core(h.bill))
	mux.Handle("POST /v1/gepg/bills/{control}/pay", core(h.payBill))
	mux.Handle("GET /v1/billers", core(h.billers))
	mux.Handle("POST /v1/billers/{code}/lookup", core(h.billerLookup))
	mux.Handle("POST /v1/billers/{code}/pay", core(h.payBiller))
	mux.Handle("GET /v1/totals", core(h.totals))
	mux.Handle("GET /v1/agents", core(h.agents))

	// For people: issue a bill, see what was paid. Simulated data only.
	mux.Handle("GET /dev/gepg", httpx.HandlerFunc(h.devPage))
	mux.Handle("POST /dev/gepg", httpx.HandlerFunc(h.devIssueForm))
	mux.Handle("GET /dev/gepg/bills", httpx.HandlerFunc(h.devBills))
	mux.Handle("POST /dev/gepg/bills", httpx.HandlerFunc(h.devIssue))
	mux.Handle("GET /dev/totals", httpx.HandlerFunc(h.totals))
	// An agent or ATM paying a cash code out: the form, and JSON for scripts.
	mux.Handle("POST /dev/cash", httpx.HandlerFunc(h.devPayOutForm))
	mux.Handle("POST /dev/payouts", httpx.HandlerFunc(h.devPayOut))
	mux.Handle("GET /dev/agents", httpx.HandlerFunc(h.agents))
	// A shop taking a card: the form, and JSON for scripts.
	mux.Handle("GET /dev/card-shops", httpx.HandlerFunc(h.cardShops))
	mux.Handle("POST /dev/card", httpx.HandlerFunc(h.devCardForm))
	mux.Handle("POST /dev/card/{ref}/{action}", httpx.HandlerFunc(h.devCardActionForm))
	mux.Handle("POST /dev/cards/pay", httpx.HandlerFunc(h.devCardPay))
	mux.Handle("POST /dev/cards/{ref}/{action}", httpx.HandlerFunc(h.devCardAction))
	mux.Handle("GET /dev/cards", httpx.HandlerFunc(h.devCards))
	// Merchant QR codes: a PNG to scan, or the payload as text.
	mux.Handle("GET /dev/qr/{file}", httpx.HandlerFunc(h.devQR))
}

func (h *Handler) institutions(w http.ResponseWriter, r *http.Request) error {
	list, err := h.s.Institutions(r.Context())
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"institutions": list})
	return nil
}

func (h *Handler) lookup(w http.ResponseWriter, r *http.Request) error {
	var req lookupRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	name, acct, err := h.s.Lookup(r.Context(), req.Institution, req.Account)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, lookupResponse{Name: name, Account: acct})
	return nil
}

func (h *Handler) credit(w http.ResponseWriter, r *http.Request) error {
	var req creditRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	if err := checkRef(req.Ref); err != nil {
		return err
	}
	rc, err := h.s.CreditTIPS(r.Context(), req.Ref, req.Institution, req.Account, req.Amount)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, rc)
	return nil
}

func (h *Handler) bill(w http.ResponseWriter, r *http.Request) error {
	b, err := h.s.Bill(r.Context(), r.PathValue("control"))
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, b)
	return nil
}

func (h *Handler) payBill(w http.ResponseWriter, r *http.Request) error {
	var req payBillRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	if err := checkRef(req.Ref); err != nil {
		return err
	}
	rc, err := h.s.PayBill(r.Context(), req.Ref, r.PathValue("control"), req.Amount)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, rc)
	return nil
}

func (h *Handler) billers(w http.ResponseWriter, r *http.Request) error {
	list, err := h.s.Billers(r.Context())
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"billers": list})
	return nil
}

func (h *Handler) billerLookup(w http.ResponseWriter, r *http.Request) error {
	var req billerLookupRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	name, ref, err := h.s.LookupBiller(r.Context(), r.PathValue("code"), req.Reference)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, billerLookupResponse{Name: name, Reference: ref})
	return nil
}

func (h *Handler) payBiller(w http.ResponseWriter, r *http.Request) error {
	var req payBillerRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	if err := checkRef(req.Ref); err != nil {
		return err
	}
	rc, err := h.s.PayBiller(r.Context(), req.Ref, r.PathValue("code"), req.Reference, req.Amount)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, rc)
	return nil
}

func (h *Handler) agents(w http.ResponseWriter, r *http.Request) error {
	list, err := h.s.Agents(r.Context(), r.URL.Query().Get("q"))
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string][]Agent{"agents": list})
	return nil
}

// devPayOut pays a code out from JSON: for scripts.
func (h *Handler) devPayOut(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Agent  string `json:"agent"`
		Phone  string `json:"phone"`
		Code   string `json:"code"`
		Amount int64  `json:"amount"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	p, err := h.s.PayOut(r.Context(), req.Agent, req.Phone, req.Code, req.Amount)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, p)
	return nil
}

// devPayOutForm pays a code out from the dev page, in shillings, and shows
// the page again with the bank's answer.
func (h *Handler) devPayOutForm(w http.ResponseWriter, r *http.Request) error {
	if err := r.ParseForm(); err != nil {
		return httpx.NewError(http.StatusBadRequest, "invalid_form", "the form didn't parse")
	}
	amount, _ := strconv.ParseInt(strings.ReplaceAll(r.PostFormValue("amount"), ",", ""), 10, 64)
	form := map[string]string{"agent": r.PostFormValue("agent"), "phone": r.PostFormValue("phone")}
	p, err := h.s.PayOut(r.Context(), form["agent"], form["phone"], strings.TrimSpace(r.PostFormValue("code")), amount*100)
	result := map[string]string{}
	var rule *apperr.RuleError
	switch {
	case err == nil:
		result["ok"] = "Pay out " + tsh(p.Amount) + " to " + p.PayTo + "."
	case errors.As(err, &rule):
		result["error"] = "The bank said no: " + rule.Message + "."
	case errors.Is(err, ErrNoBank):
		result["error"] = "The bank can't be reached: try again."
	default:
		return err
	}
	return h.render(w, r, form, result)
}

// devQR draws a merchant's QR code: /dev/qr/123456.png, with ?amount= in
// shillings for a set amount; .txt is its payload.
func (h *Handler) devQR(w http.ResponseWriter, r *http.Request) error {
	file := r.PathValue("file")
	merchant, ext, _ := strings.Cut(file, ".")
	tsh, _ := strconv.ParseInt(strings.ReplaceAll(r.URL.Query().Get("amount"), ",", ""), 10, 64)
	if tsh < 0 || tsh > 5_000_000 {
		return httpx.NewError(http.StatusUnprocessableEntity, "invalid_input", "amount: shillings, up to 5,000,000")
	}
	name, ref, err := h.s.LookupBiller(r.Context(), "MERCHANT", merchant)
	if err != nil {
		return err
	}
	payload := MerchantQR(ref, name, "Dar es Salaam", tsh*100)
	w.Header().Set("Cache-Control", "no-store")
	switch ext {
	case "txt":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, err = w.Write([]byte(payload))
		return err
	case "png":
		code, err := qr.Encode(payload, qr.M)
		if err != nil {
			return fmt.Errorf("qr: %w", err)
		}
		code.Scale = 8
		w.Header().Set("Content-Type", "image/png")
		_, err = w.Write(code.PNG())
		return err
	}
	return httpx.NewError(http.StatusNotFound, "not_found", "ask for .png or .txt")
}

func (h *Handler) totals(w http.ResponseWriter, r *http.Request) error {
	t, err := h.s.Totals(r.Context())
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, t)
	return nil
}

func checkRef(ref string) error {
	if ref == "" || len(ref) > 100 {
		return httpx.NewError(http.StatusUnprocessableEntity, "invalid_input", "ref: the bank's reference, 1 to 100 characters")
	}
	return nil
}

// devIssue issues a bill from JSON: for scripts.
func (h *Handler) devIssue(w http.ResponseWriter, r *http.Request) error {
	var req NewBill
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	b, err := h.s.IssueBill(r.Context(), req)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusCreated, b)
	return nil
}

// devBills lists the bills issued most recently, for scripts.
func (h *Handler) devBills(w http.ResponseWriter, r *http.Request) error {
	bills, err := h.s.RecentBills(r.Context())
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string][]Bill{"bills": bills})
	return nil
}

// devIssueForm issues a bill from the dev page's form, in shillings.
func (h *Handler) devIssueForm(w http.ResponseWriter, r *http.Request) error {
	if err := r.ParseForm(); err != nil {
		return httpx.NewError(http.StatusBadRequest, "invalid_form", "the form didn't parse")
	}
	tsh, _ := strconv.ParseInt(strings.ReplaceAll(r.PostFormValue("amount"), ",", ""), 10, 64)
	days, _ := strconv.Atoi(r.PostFormValue("days"))
	if days <= 0 {
		days = 30
	}
	_, err := h.s.IssueBill(r.Context(), NewBill{
		Institution: r.PostFormValue("institution"), Description: r.PostFormValue("description"),
		Payer: r.PostFormValue("payer"), Amount: tsh * 100, PayType: r.PostFormValue("pay_type"),
		PayBy: h.s.now().AddDate(0, 0, days),
	})
	if err != nil {
		return err
	}
	http.Redirect(w, r, "/dev/gepg", http.StatusSeeOther)
	return nil
}

//go:embed dev.html
var devHTML string

var devTemplate = template.Must(template.New("dev").Funcs(template.FuncMap{
	"tsh":   func(minor int64) string { return tsh(minor) },
	"money": money,
	"list":  func(s ...string) []string { return s },
	"day":   func(t time.Time) string { return t.Format("2 Jan 2006") },
	"when":  func(t time.Time) string { return t.In(eat).Format("2 Jan 15:04") },
}).Parse(devHTML))

func (h *Handler) devPage(w http.ResponseWriter, r *http.Request) error {
	form := map[string]string{"agent": "AG-001", "auto": "on",
		"qr_merchant": r.URL.Query().Get("qr_merchant"), "qr_amount": r.URL.Query().Get("qr_amount")}
	return h.render(w, r, form, nil)
}

// render draws the dev page, with the cash form as it was sent and the
// bank's answer to it.
func (h *Handler) render(w http.ResponseWriter, r *http.Request, form, result map[string]string) error {
	agents, err := h.s.Agents(r.Context(), "")
	if err != nil {
		return err
	}
	payouts, err := h.s.RecentPayouts(r.Context())
	if err != nil {
		return err
	}
	bills, err := h.s.RecentBills(r.Context())
	if err != nil {
		return err
	}
	totals, err := h.s.Totals(r.Context())
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	shops, err := h.s.CardShops(r.Context())
	if err != nil {
		return err
	}
	cards, err := h.s.RecentCardTxns(r.Context())
	if err != nil {
		return err
	}
	return devTemplate.Execute(w, map[string]any{"Bills": bills, "Totals": totals, "Agents": agents,
		"Payouts": payouts, "Form": form, "Result": result, "Shops": shops, "Cards": cards})
}

// tsh is an amount in shillings, with thousands separators: TSh 150,000.
func tsh(minor int64) string {
	s := strconv.FormatInt(minor/100, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	if c := minor % 100; c != 0 {
		s += "." + strconv.FormatInt(100+c, 10)[1:]
	}
	return "TSh " + s
}
