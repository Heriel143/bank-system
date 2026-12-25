package vault

import (
	"errors"
	"net/http"

	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/httpx"
	"github.com/Heriel143/bank-system/backend/internal/platform/mtls"
	"github.com/google/uuid"
)

// Handler serves the vault to core, over mTLS, and to no one else.
type Handler struct{ s *Service }

// NewHandler returns a Handler for s.
func NewHandler(s *Service) *Handler { return &Handler{s: s} }

// PIN check results: a wrong PIN is an answer, not a failure.
const (
	PINOK          = "ok"
	PINWrong       = "wrong"
	PINBlocked     = "blocked"      // it already was
	PINJustBlocked = "just_blocked" // this try did it
	PINNotSet      = "not_set"
)

// The API's JSON shapes; vaultclient mirrors them.
type (
	issueRequest struct {
		Kind string `json:"kind"`
	}
	lookupRequest struct {
		PAN      string `json:"pan"`
		ExpMonth int    `json:"exp_month"`
		ExpYear  int    `json:"exp_year"`
		CVV      string `json:"cvv,omitempty"`
	}
	pinRequest struct {
		PIN string `json:"pin"`
	}
	pinResponse struct {
		Result string `json:"result"`
	}
)

// Register adds the routes to mux. Every one answers core alone.
func (h *Handler) Register(mux *http.ServeMux) {
	core := func(f httpx.HandlerFunc) http.Handler { return mtls.Allow("core")(f) }
	mux.Handle("POST /internal/v1/cards", core(h.issue))
	mux.Handle("POST /internal/v1/cards/{token}/reveal", core(h.reveal))
	mux.Handle("PUT /internal/v1/cards/{token}/pin", core(h.setPIN))
	mux.Handle("POST /internal/v1/cards/{token}/pin/verify", core(h.verifyPIN))
	mux.Handle("DELETE /internal/v1/cards/{token}", core(h.close))
	mux.Handle("POST /internal/v1/lookup", core(h.lookup))
}

func token(r *http.Request) (uuid.UUID, error) {
	t, err := uuid.Parse(r.PathValue("token"))
	if err != nil {
		return t, ErrUnknown
	}
	return t, nil
}

func (h *Handler) issue(w http.ResponseWriter, r *http.Request) error {
	var req issueRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	c, err := h.s.Issue(r.Context(), req.Kind)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusCreated, c)
	return nil
}

func (h *Handler) reveal(w http.ResponseWriter, r *http.Request) error {
	t, err := token(r)
	if err != nil {
		return err
	}
	d, err := h.s.Reveal(r.Context(), t)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, r, http.StatusOK, d)
	return nil
}

func (h *Handler) lookup(w http.ResponseWriter, r *http.Request) error {
	var req lookupRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	c, err := h.s.Lookup(r.Context(), req.PAN, req.ExpMonth, req.ExpYear, req.CVV)
	var rule *apperr.RuleError
	if errors.As(err, &rule) && c.Token != uuid.Nil {
		// The card is ours, but the details are wrong: core still wants to
		// know whose it is, to tell the owner.
		httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"card": c, "refused": rule.Code})
		return nil
	}
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"card": c})
	return nil
}

func (h *Handler) setPIN(w http.ResponseWriter, r *http.Request) error {
	t, err := token(r)
	if err != nil {
		return err
	}
	var req pinRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	if err := h.s.SetPIN(r.Context(), t, req.PIN); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *Handler) verifyPIN(w http.ResponseWriter, r *http.Request) error {
	t, err := token(r)
	if err != nil {
		return err
	}
	var req pinRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	blocked, err := h.s.VerifyPIN(r.Context(), t, req.PIN)
	res := PINOK
	switch {
	case err == nil:
	case blocked:
		res = PINJustBlocked
	case errors.Is(err, ErrPINBlocked):
		res = PINBlocked
	case errors.Is(err, ErrPINWrong):
		res = PINWrong
	case errors.Is(err, ErrNoPIN):
		res = PINNotSet
	default:
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, pinResponse{Result: res})
	return nil
}

func (h *Handler) close(w http.ResponseWriter, r *http.Request) error {
	t, err := token(r)
	if err != nil {
		return err
	}
	if err := h.s.Close(r.Context(), t); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
