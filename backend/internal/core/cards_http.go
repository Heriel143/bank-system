package core

import (
	"net/http"

	"github.com/Heriel143/bank-system/backend/internal/platform/httpx"
	"github.com/google/uuid"
)

// registerCards adds the customer's card routes.
func (h *Handler) registerCards(mux *http.ServeMux) {
	mine := func(f httpx.HandlerFunc) http.Handler { return h.customer.Require(f) }
	moves := func(f httpx.HandlerFunc) http.Handler { return h.customer.Require(h.confirmed(f)) }
	mux.Handle("GET /v1/cards", mine(h.myCards))
	mux.Handle("POST /v1/cards", moves(h.newCard))
	mux.Handle("GET /v1/cards/{id}", mine(h.myCard))
	// Switching things off needs no PIN; switching them on does, asked inside.
	mux.Handle("PATCH /v1/cards/{id}", mine(h.setCardControls))
	mux.Handle("POST /v1/cards/{id}/reveal", moves(h.revealCard))
	mux.Handle("POST /v1/cards/{id}/activate", moves(h.activateCard))
	mux.Handle("PUT /v1/cards/{id}/pin", moves(h.setCardPIN))
	mux.Handle("POST /v1/cards/{id}/replace", moves(h.replaceCard))
	// Cancelling only stops money leaving: no PIN.
	mux.Handle("DELETE /v1/cards/{id}", mine(h.cancelCard))
}

func (h *Handler) myCards(w http.ResponseWriter, r *http.Request) error {
	list, err := h.svc.MyCards(r.Context(), caller(r).ID)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string][]Card{"cards": list})
	return nil
}

func (h *Handler) newCard(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		AccountID uuid.UUID  `json:"account_id"`
		Kind      string     `json:"kind"`
		BranchID  *uuid.UUID `json:"branch_id"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	c, err := h.svc.IssueCard(r.Context(), caller(r).ID, NewCardRequest{
		AccountID: req.AccountID, Kind: req.Kind, BranchID: req.BranchID, ClientKey: r.Header.Get("Idempotency-Key"),
	})
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusCreated, c)
	return nil
}

func (h *Handler) myCard(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrCardNotFound)
	if err != nil {
		return err
	}
	c, err := h.svc.CardView(r.Context(), caller(r).ID, id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, c)
	return nil
}

func (h *Handler) setCardControls(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrCardNotFound)
	if err != nil {
		return err
	}
	var req CardControls
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	c, err := h.svc.SetCardControls(r.Context(), caller(r).ID, id, req, func() error { return h.checkConfirm(r) })
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, c)
	return nil
}

func (h *Handler) revealCard(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrCardNotFound)
	if err != nil {
		return err
	}
	d, err := h.svc.RevealCard(r.Context(), caller(r).ID, id)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, r, http.StatusOK, d)
	return nil
}

func (h *Handler) activateCard(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrCardNotFound)
	if err != nil {
		return err
	}
	var req struct {
		Last4 string `json:"last4"`
		PIN   string `json:"pin"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	c, err := h.svc.ActivateCard(r.Context(), caller(r).ID, id, req.Last4, req.PIN)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, c)
	return nil
}

func (h *Handler) setCardPIN(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrCardNotFound)
	if err != nil {
		return err
	}
	var req struct {
		PIN string `json:"pin"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	c, err := h.svc.SetCardPIN(r.Context(), caller(r).ID, id, req.PIN)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, c)
	return nil
}

func (h *Handler) replaceCard(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrCardNotFound)
	if err != nil {
		return err
	}
	key := r.Header.Get("Idempotency-Key")
	if key == "" || len(key) > 100 {
		return ErrMissingClientKey
	}
	c, err := h.svc.ReplaceCard(r.Context(), caller(r).ID, id, key)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusCreated, c)
	return nil
}

func (h *Handler) cancelCard(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrCardNotFound)
	if err != nil {
		return err
	}
	c, err := h.svc.CancelCard(r.Context(), caller(r).ID, id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, c)
	return nil
}

// registerCardNetwork adds the card network's routes, for the internal port.
func (h *Handler) registerCardNetwork(mux *http.ServeMux) {
	mux.Handle("POST /internal/cards/authorize", httpx.HandlerFunc(h.authorizeCard))
	mux.Handle("POST /internal/cards/{ref}/capture", httpx.HandlerFunc(h.captureCard))
	mux.Handle("POST /internal/cards/{ref}/reverse", httpx.HandlerFunc(h.reverseCard))
	mux.Handle("POST /internal/cards/{ref}/refund", httpx.HandlerFunc(h.refundCard))
}

func (h *Handler) authorizeCard(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		NetworkRef string `json:"network_ref"`
		PAN        string `json:"pan"`
		ExpMonth   int    `json:"exp_month"`
		ExpYear    int    `json:"exp_year"`
		CVV        string `json:"cvv"`
		PIN        string `json:"pin"`
		MerchantID string `json:"merchant_id"`
		Merchant   string `json:"merchant"`
		Country    string `json:"country"`
		Entry      string `json:"entry"`
		Amount     int64  `json:"amount"`
		Currency   string `json:"currency"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	a, err := h.svc.AuthorizeCard(r.Context(), CardAuthRequest(req))
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, a)
	return nil
}

func (h *Handler) captureCard(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Amount int64 `json:"amount"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	p, err := h.svc.CaptureCard(r.Context(), r.PathValue("ref"), req.Amount)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, p)
	return nil
}

func (h *Handler) reverseCard(w http.ResponseWriter, r *http.Request) error {
	p, err := h.svc.ReverseCard(r.Context(), r.PathValue("ref"))
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, p)
	return nil
}

func (h *Handler) refundCard(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		RefundRef string `json:"refund_ref"`
		Amount    int64  `json:"amount"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	p, err := h.svc.RefundCard(r.Context(), r.PathValue("ref"), req.RefundRef, req.Amount)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, p)
	return nil
}
