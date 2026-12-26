package core

import (
	"net/http"

	"github.com/Heriel143/bank-system/backend/internal/platform/httpx"
	"github.com/google/uuid"
)

// registerStandingOrders adds the customer's standing order routes. Setting
// one up takes the PIN, once, for every payment it will make; pausing,
// resuming and cancelling don't.
func (h *Handler) registerStandingOrders(mux *http.ServeMux) {
	mine := func(f httpx.HandlerFunc) http.Handler { return h.customer.Require(f) }
	moves := func(f httpx.HandlerFunc) http.Handler { return h.customer.Require(h.confirmed(f)) }
	mux.Handle("POST /v1/standing-orders", moves(h.createOrder))
	mux.Handle("GET /v1/standing-orders", mine(h.myOrders))
	mux.Handle("GET /v1/standing-orders/{id}", mine(h.myOrder))
	mux.Handle("PATCH /v1/standing-orders/{id}", mine(h.setOrderStatus))
	mux.Handle("DELETE /v1/standing-orders/{id}", mine(h.cancelOrder))
}

func (h *Handler) createOrder(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		FromAccountID   uuid.UUID `json:"from_account_id"`
		Kind            string    `json:"kind"`
		ToAccountNumber string    `json:"to_account_number"`
		Institution     string    `json:"institution"`
		Account         string    `json:"account"`
		Biller          string    `json:"biller"`
		Reference       string    `json:"reference"`
		Amount          int64     `json:"amount"`
		Note            string    `json:"note"`
		Frequency       string    `json:"frequency"`
		Day             int       `json:"day"`
		StartDate       string    `json:"start_date"`
		EndDate         string    `json:"end_date"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	o, err := h.svc.CreateStandingOrder(r.Context(), caller(r).ID, StandingOrderRequest{
		FromAccountID: req.FromAccountID, Kind: req.Kind, ToAccountNumber: req.ToAccountNumber,
		Institution: req.Institution, Account: req.Account, Biller: req.Biller, Reference: req.Reference,
		Amount: req.Amount, Note: req.Note, Frequency: req.Frequency, Day: req.Day,
		StartDate: req.StartDate, EndDate: req.EndDate, ClientKey: r.Header.Get("Idempotency-Key"),
	})
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusCreated, o)
	return nil
}

func (h *Handler) myOrders(w http.ResponseWriter, r *http.Request) error {
	list, err := h.svc.MyStandingOrders(r.Context(), caller(r).ID)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string][]StandingOrder{"standing_orders": list})
	return nil
}

func (h *Handler) myOrder(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrOrderNotFound)
	if err != nil {
		return err
	}
	o, err := h.svc.MyStandingOrder(r.Context(), caller(r).ID, id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, o)
	return nil
}

func (h *Handler) setOrderStatus(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrOrderNotFound)
	if err != nil {
		return err
	}
	var req struct {
		Status string `json:"status"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	o, err := h.svc.SetStandingOrderStatus(r.Context(), caller(r).ID, id, req.Status)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, o)
	return nil
}

func (h *Handler) cancelOrder(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrOrderNotFound)
	if err != nil {
		return err
	}
	o, err := h.svc.SetStandingOrderStatus(r.Context(), caller(r).ID, id, OrderCancelled)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, o)
	return nil
}
