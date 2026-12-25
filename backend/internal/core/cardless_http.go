package core

import (
	"net/http"

	"github.com/Heriel143/bank-system/backend/internal/platform/httpx"
)

// registerCardless adds the routes for cash without a card: the customer's
// codes, and the agents and ATMs that pay them out.
func (h *Handler) registerCardless(mux *http.ServeMux) {
	mine := func(f httpx.HandlerFunc) http.Handler { return h.customer.Require(f) }
	moves := func(f httpx.HandlerFunc) http.Handler { return h.customer.Require(h.confirmed(f)) }
	mux.Handle("POST /v1/accounts/{id}/withdrawals", moves(h.makeCode))
	mux.Handle("GET /v1/withdrawals", mine(h.myCodes))
	// Cancelling only gives money back: no PIN.
	mux.Handle("DELETE /v1/withdrawals/{id}", mine(h.cancelCode))
	mux.Handle("GET /v1/agents", mine(h.agents))
}

// RegisterRails adds the routes the outside world calls, for the internal
// port: an agent or ATM paying a code out.
func (h *Handler) RegisterRails(mux *http.ServeMux) {
	mux.Handle("POST /internal/withdrawals/redeem", httpx.HandlerFunc(h.redeemCode))
	h.registerCardNetwork(mux)
}

func (h *Handler) makeCode(w http.ResponseWriter, r *http.Request) error {
	from, err := pathID(r, "id", ErrAccountNotFound)
	if err != nil {
		return err
	}
	var req struct {
		Place  string `json:"place"`
		Amount int64  `json:"amount"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	wd, err := h.svc.CardlessWithdraw(r.Context(), caller(r).ID, WithdrawalRequest{
		AccountID: from, Place: req.Place, Amount: req.Amount, ClientKey: r.Header.Get("Idempotency-Key"),
	})
	if err != nil {
		return err
	}
	status := http.StatusCreated
	if wd.Status == CodeHolding {
		status = http.StatusAccepted
	}
	httpx.WriteJSON(w, r, status, wd)
	return nil
}

func (h *Handler) myCodes(w http.ResponseWriter, r *http.Request) error {
	list, err := h.svc.MyCodes(r.Context(), caller(r).ID)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string][]Withdrawal{"withdrawals": list})
	return nil
}

func (h *Handler) cancelCode(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrWithdrawalNotFound)
	if err != nil {
		return err
	}
	wd, err := h.svc.CancelCode(r.Context(), caller(r).ID, id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, wd)
	return nil
}

func (h *Handler) agents(w http.ResponseWriter, r *http.Request) error {
	list, err := h.svc.Agents(r.Context(), r.URL.Query().Get("q"))
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"agents": list})
	return nil
}

func (h *Handler) redeemCode(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Phone     string `json:"phone"`
		Code      string `json:"code"`
		Amount    int64  `json:"amount"`
		Agent     string `json:"agent"`
		AgentName string `json:"agent_name"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	wd, err := h.svc.RedeemCode(r.Context(), RedeemRequest{
		Phone: req.Phone, Code: req.Code, Amount: req.Amount, Agent: req.Agent, AgentName: req.AgentName,
	})
	if err != nil {
		return err
	}
	// Who the cash is for, as the agent may see it: a first name and initial.
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{
		"id": wd.ID, "amount": wd.Amount, "currency": wd.Currency, "status": wd.Status, "pay_to": wd.PayTo,
	})
	return nil
}
