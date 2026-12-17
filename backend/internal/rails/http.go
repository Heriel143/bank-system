package rails

import (
	_ "embed"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/platform/httpx"
	"github.com/Heriel143/bank-system/backend/internal/platform/mtls"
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

	// For people: issue a bill, see what was paid. Simulated data only.
	mux.Handle("GET /dev/gepg", httpx.HandlerFunc(h.devPage))
	mux.Handle("POST /dev/gepg", httpx.HandlerFunc(h.devIssueForm))
	mux.Handle("GET /dev/gepg/bills", httpx.HandlerFunc(h.devBills))
	mux.Handle("POST /dev/gepg/bills", httpx.HandlerFunc(h.devIssue))
	mux.Handle("GET /dev/totals", httpx.HandlerFunc(h.totals))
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
	"tsh": func(minor int64) string { return tsh(minor) },
	"day": func(t time.Time) string { return t.Format("2 Jan 2006") },
}).Parse(devHTML))

func (h *Handler) devPage(w http.ResponseWriter, r *http.Request) error {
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
	return devTemplate.Execute(w, map[string]any{"Bills": bills, "Totals": totals})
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
