package core

import (
	"context"
	"net/http"

	"github.com/Heriel143/bank-system/backend/internal/platform/httpx"
	"github.com/google/uuid"
)

// registerRequests adds money requests. None takes the PIN: asking,
// declining and cancelling move nothing. Paying one is a transfer, which
// does.
func (h *Handler) registerRequests(mux *http.ServeMux) {
	mine := func(f httpx.HandlerFunc) http.Handler { return h.customer.Require(f) }
	mux.Handle("POST /v1/requests", mine(h.requestMoney))
	mux.Handle("GET /v1/requests", mine(h.myRequests))
	mux.Handle("GET /v1/requests/{id}", mine(h.myRequest))
	mux.Handle("POST /v1/requests/{id}/decline", mine(h.declineRequest))
	mux.Handle("DELETE /v1/requests/{id}", mine(h.cancelRequest))
}

func (h *Handler) requestMoney(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		AccountID          uuid.UUID `json:"account_id"`           // to be paid into
		PayerAccountNumber string    `json:"payer_account_number"` // who is asked
		Amount             int64     `json:"amount"`
		Note               string    `json:"note"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	m, err := h.svc.RequestMoney(r.Context(), caller(r).ID, NewMoneyRequest{
		AccountID: req.AccountID, PayerAccountNumber: req.PayerAccountNumber, Amount: req.Amount, Note: req.Note,
	})
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusCreated, m)
	return nil
}

func (h *Handler) myRequests(w http.ResponseWriter, r *http.Request) error {
	list, err := h.svc.MyRequests(r.Context(), caller(r).ID)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"requests": list})
	return nil
}

func (h *Handler) myRequest(w http.ResponseWriter, r *http.Request) error {
	return h.oneRequest(w, r, h.svc.MyRequest)
}

func (h *Handler) declineRequest(w http.ResponseWriter, r *http.Request) error {
	return h.oneRequest(w, r, h.svc.DeclineRequest)
}

func (h *Handler) cancelRequest(w http.ResponseWriter, r *http.Request) error {
	return h.oneRequest(w, r, h.svc.CancelRequest)
}

func (h *Handler) oneRequest(
	w http.ResponseWriter, r *http.Request, do func(ctx context.Context, user, id uuid.UUID) (MoneyRequest, error),
) error {
	id, err := pathID(r, "id", ErrRequestNotFound)
	if err != nil {
		return err
	}
	m, err := do(r.Context(), caller(r).ID, id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, m)
	return nil
}
