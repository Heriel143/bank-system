package core

import (
	"net/http"

	"github.com/Heriel143/bank-system/backend/internal/platform/httpx"
)

// registerPayments adds the routes for payments out of the bank, over TIPS
// and to billers, and for the customer's own limits.
func (h *Handler) registerPayments(mux *http.ServeMux) {
	mine := func(f httpx.HandlerFunc) http.Handler { return h.customer.Require(f) }
	moves := func(f httpx.HandlerFunc) http.Handler { return h.customer.Require(h.confirmed(f)) }
	mux.Handle("GET /v1/tips/institutions", mine(h.institutions))
	mux.Handle("POST /v1/tips/lookup", mine(h.lookupTIPS))
	mux.Handle("POST /v1/accounts/{id}/tips", moves(h.payTIPS))
	mux.Handle("GET /v1/gepg/{control}", mine(h.gepgBill))
	mux.Handle("GET /v1/billers", mine(h.billers))
	mux.Handle("POST /v1/billers/{code}/lookup", mine(h.lookupBiller))
	mux.Handle("POST /v1/accounts/{id}/bills", moves(h.payBill))
	mux.Handle("GET /v1/payments", mine(h.myPayments))
	mux.Handle("GET /v1/payments/{id}", mine(h.myPayment))
	mux.Handle("GET /v1/accounts/{id}/limits", mine(h.limits))
	mux.Handle("PUT /v1/accounts/{id}/limits", mine(h.setLimit))
	h.registerCardless(mux)
	h.registerStandingOrders(mux)
	h.registerRequests(mux)
	h.registerCards(mux)
}

func (h *Handler) institutions(w http.ResponseWriter, r *http.Request) error {
	list, err := h.svc.Institutions(r.Context())
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"institutions": list})
	return nil
}

func (h *Handler) lookupTIPS(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Institution string `json:"institution"`
		Account     string `json:"account"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	p, err := h.svc.LookupTIPS(r.Context(), req.Institution, req.Account)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, p)
	return nil
}

func (h *Handler) payTIPS(w http.ResponseWriter, r *http.Request) error {
	from, err := pathID(r, "id", ErrAccountNotFound)
	if err != nil {
		return err
	}
	var req struct {
		Institution string `json:"institution"`
		Account     string `json:"account"`
		Amount      int64  `json:"amount"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	return h.pay(w, r, PaymentRequest{FromAccountID: from, Kind: PaymentTIPS, Institution: req.Institution,
		Account: req.Account, Amount: req.Amount})
}

func (h *Handler) payBill(w http.ResponseWriter, r *http.Request) error {
	from, err := pathID(r, "id", ErrAccountNotFound)
	if err != nil {
		return err
	}
	var req struct {
		ControlNumber string `json:"control_number"` // a GePG bill
		Biller        string `json:"biller"`         // or a biller, and a reference
		Reference     string `json:"reference"`
		Amount        int64  `json:"amount"` // GePG: 0 is the amount due
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	p := PaymentRequest{FromAccountID: from, Kind: PaymentBiller, Biller: req.Biller, Reference: req.Reference,
		ControlNumber: req.ControlNumber, Amount: req.Amount}
	if req.ControlNumber != "" {
		p.Kind = PaymentGePG
	}
	return h.pay(w, r, p)
}

// pay makes a payment: 201 when it's settled, sent or given back; 202 while
// it's still on its way.
func (h *Handler) pay(w http.ResponseWriter, r *http.Request, req PaymentRequest) error {
	req.ClientKey = r.Header.Get("Idempotency-Key")
	p, err := h.svc.Pay(r.Context(), caller(r).ID, req)
	if err != nil {
		return err
	}
	status := http.StatusCreated
	if p.Status == PaymentPosting || p.Status == PaymentSending || p.Status == PaymentRefunding {
		status = http.StatusAccepted
	}
	httpx.WriteJSON(w, r, status, p)
	return nil
}

func (h *Handler) gepgBill(w http.ResponseWriter, r *http.Request) error {
	b, err := h.svc.GePGBill(r.Context(), r.PathValue("control"))
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, b)
	return nil
}

func (h *Handler) billers(w http.ResponseWriter, r *http.Request) error {
	list, err := h.svc.Billers(r.Context())
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"billers": list})
	return nil
}

func (h *Handler) lookupBiller(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Reference string `json:"reference"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	p, err := h.svc.LookupBiller(r.Context(), r.PathValue("code"), req.Reference)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, p)
	return nil
}

func (h *Handler) myPayments(w http.ResponseWriter, r *http.Request) error {
	limit, err := httpx.QueryInt(r, "limit", DefaultPageSize)
	if err != nil {
		return err
	}
	p, err := h.svc.MyPayments(r.Context(), caller(r).ID, r.URL.Query().Get("cursor"), limit)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, p)
	return nil
}

func (h *Handler) myPayment(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrPaymentNotFound)
	if err != nil {
		return err
	}
	p, err := h.svc.MyPayment(r.Context(), caller(r).ID, id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, p)
	return nil
}

func (h *Handler) limits(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrAccountNotFound)
	if err != nil {
		return err
	}
	list, err := h.svc.Limits(r.Context(), caller(r).ID, id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string][]Limit{"limits": list})
	return nil
}

// setLimit changes one channel's limit. Raising it needs a confirm token,
// like a payment; lowering it never does.
func (h *Handler) setLimit(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrAccountNotFound)
	if err != nil {
		return err
	}
	var req struct {
		Channel string `json:"channel"`
		Limit   int64  `json:"limit"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	list, err := h.svc.SetLimit(r.Context(), caller(r).ID, id, req.Channel, req.Limit, func() error { return h.checkConfirm(r) })
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string][]Limit{"limits": list})
	return nil
}
