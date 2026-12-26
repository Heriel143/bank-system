package core

import (
	"context"
	"net/http"

	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/Heriel143/bank-system/backend/internal/platform/httpx"
	"github.com/google/uuid"
)

// registerAccounts adds the routes for accounts, tills, cash and approvals.
func (h *Handler) registerAccounts(mux *http.ServeMux) {
	mine := func(f httpx.HandlerFunc) http.Handler { return h.customer.Require(f) }
	mux.Handle("GET /v1/products", mine(h.products))
	mux.Handle("GET /v1/accounts", mine(h.myAccounts))
	mux.Handle("POST /v1/accounts", mine(h.openMyAccount))
	mux.Handle("GET /v1/accounts/{id}", mine(h.myAccount))
	mux.Handle("GET /v1/accounts/{id}/transactions", mine(h.myHistory))

	staff := func(f httpx.HandlerFunc, roles ...string) http.Handler {
		if len(roles) == 0 {
			return h.staff.Require(f)
		}
		return httpx.Chain(f, h.staff.Require, authn.RequireAnyRole(roles...))
	}
	const (
		teller  = authn.RoleTeller
		manager = authn.RoleBranchManager
		admin   = authn.RoleAdmin
	)
	mux.Handle("GET /v1/staff/products", staff(h.products))
	mux.Handle("GET /v1/staff/dashboard", staff(h.dashboard))
	mux.Handle("GET /v1/staff/customers/{id}/accounts", staff(h.customerAccounts))
	mux.Handle("POST /v1/staff/customers/{id}/accounts", staff(h.openAccountFor, teller, manager))
	mux.Handle("GET /v1/staff/accounts", staff(h.accountByNumber))
	mux.Handle("GET /v1/staff/accounts/{id}", staff(h.staffAccount))
	mux.Handle("GET /v1/staff/accounts/{id}/transactions", staff(h.staffHistory))
	mux.Handle("POST /v1/staff/accounts/{id}/freeze", staff(h.changeAccount(h.svc.FreezeAccount), manager))
	mux.Handle("POST /v1/staff/accounts/{id}/unfreeze", staff(h.changeAccount(h.svc.UnfreezeAccount), manager))
	mux.Handle("POST /v1/staff/accounts/{id}/close", staff(h.changeAccount(h.svc.CloseAccount), manager))

	mux.Handle("GET /v1/staff/tills", staff(h.myTills, teller))
	mux.Handle("POST /v1/staff/tills", staff(h.openTill, teller))
	mux.Handle("GET /v1/staff/tills/closed", staff(h.closedTills, teller, manager, admin))
	mux.Handle("POST /v1/staff/tills/float", staff(h.tillTransfer(h.svc.RequestFloat), teller))
	mux.Handle("POST /v1/staff/tills/return", staff(h.tillTransfer(h.svc.ReturnCash), teller))
	mux.Handle("POST /v1/staff/tills/{id}/close", staff(h.closeTill, teller))
	mux.Handle("GET /v1/staff/tills/{id}/transactions", staff(h.tillTransactions, teller, manager))
	mux.Handle("POST /v1/staff/cash/deposit", staff(h.cash(h.svc.Deposit), teller))
	mux.Handle("POST /v1/staff/cash/withdrawal", staff(h.cash(h.svc.Withdraw), teller))

	mux.Handle("GET /v1/staff/approvals", staff(h.approvals, manager))
	mux.Handle("POST /v1/staff/approvals/{id}/approve", staff(h.approve, manager))
	mux.Handle("POST /v1/staff/approvals/{id}/reject", staff(h.reject, manager))
	mux.Handle("GET /v1/staff/vaults", staff(h.vaults, manager, admin))
	mux.Handle("POST /v1/staff/vaults/cash-in", staff(h.vaultCashIn, manager, admin))
}

func (h *Handler) products(w http.ResponseWriter, r *http.Request) error {
	list, err := h.svc.Products(r.Context())
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string][]Product{"products": list})
	return nil
}

func (h *Handler) myAccounts(w http.ResponseWriter, r *http.Request) error {
	list, err := h.svc.MyAccounts(r.Context(), caller(r).ID)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string][]Account{"accounts": list})
	return nil
}

type openAccountRequest struct {
	ProductID uuid.UUID `json:"product_id"`
}

func (h *Handler) openMyAccount(w http.ResponseWriter, r *http.Request) error {
	var req openAccountRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	a, err := h.svc.OpenMyAccount(r.Context(), caller(r).ID, req.ProductID)
	if err != nil {
		return err
	}
	w.Header().Set("Location", "/v1/accounts/"+a.ID.String())
	httpx.WriteJSON(w, r, http.StatusCreated, a)
	return nil
}

func (h *Handler) myAccount(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrAccountNotFound)
	if err != nil {
		return err
	}
	a, err := h.svc.MyAccount(r.Context(), caller(r).ID, id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, a)
	return nil
}

func (h *Handler) myHistory(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrAccountNotFound)
	if err != nil {
		return err
	}
	limit, err := httpx.QueryInt(r, "limit", DefaultPageSize)
	if err != nil {
		return err
	}
	p, err := h.svc.MyAccountHistory(r.Context(), caller(r).ID, id, r.URL.Query().Get("cursor"), limit)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, p)
	return nil
}

func (h *Handler) dashboard(w http.ResponseWriter, r *http.Request) error {
	d, err := h.svc.Dashboard(r.Context(), caller(r))
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, d)
	return nil
}

func (h *Handler) customerAccounts(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrCustomerNotFound)
	if err != nil {
		return err
	}
	list, err := h.svc.AccountsFor(r.Context(), caller(r), id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string][]Account{"accounts": list})
	return nil
}

func (h *Handler) openAccountFor(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrCustomerNotFound)
	if err != nil {
		return err
	}
	var req openAccountRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	a, err := h.svc.OpenAccountFor(r.Context(), caller(r), id, req.ProductID)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusCreated, a)
	return nil
}

// accountByNumber finds an account by ?number=, for a teller at the counter.
func (h *Handler) accountByNumber(w http.ResponseWriter, r *http.Request) error {
	a, err := h.svc.AccountByNumber(r.Context(), caller(r), r.URL.Query().Get("number"))
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, a)
	return nil
}

func (h *Handler) staffAccount(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrAccountNotFound)
	if err != nil {
		return err
	}
	a, err := h.svc.AccountForStaff(r.Context(), caller(r), id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, a)
	return nil
}

func (h *Handler) staffHistory(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrAccountNotFound)
	if err != nil {
		return err
	}
	limit, err := httpx.QueryInt(r, "limit", DefaultPageSize)
	if err != nil {
		return err
	}
	p, err := h.svc.AccountHistoryForStaff(r.Context(), caller(r), id, r.URL.Query().Get("cursor"), limit)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, p)
	return nil
}

func (h *Handler) changeAccount(
	change func(ctx context.Context, staff authn.User, id uuid.UUID, reason string) (Account, error),
) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r, "id", ErrAccountNotFound)
		if err != nil {
			return err
		}
		var req struct {
			Reason string `json:"reason"`
		}
		if err := httpx.DecodeJSON(w, r, &req); err != nil {
			return err
		}
		a, err := change(r.Context(), caller(r), id, req.Reason)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, r, http.StatusOK, a)
		return nil
	}
}

func (h *Handler) myTills(w http.ResponseWriter, r *http.Request) error {
	list, err := h.svc.MyTills(r.Context(), caller(r))
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string][]Till{"tills": list})
	return nil
}

func (h *Handler) closedTills(w http.ResponseWriter, r *http.Request) error {
	list, err := h.svc.ClosedTills(r.Context(), caller(r))
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string][]Till{"tills": list})
	return nil
}

func (h *Handler) openTill(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Currency string `json:"currency"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	t, err := h.svc.OpenTill(r.Context(), caller(r), req.Currency)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusCreated, t)
	return nil
}

type moneyRequest struct {
	Currency string `json:"currency"`
	Amount   int64  `json:"amount"` // minor units
	Note     string `json:"note"`
}

func (h *Handler) tillTransfer(
	move func(ctx context.Context, teller authn.User, currency string, amount int64, note string) (CashTransaction, error),
) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		var req moneyRequest
		if err := httpx.DecodeJSON(w, r, &req); err != nil {
			return err
		}
		ct, err := move(r.Context(), caller(r), req.Currency, req.Amount, req.Note)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, r, http.StatusCreated, ct)
		return nil
	}
}

func (h *Handler) closeTill(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrTillNotFound)
	if err != nil {
		return err
	}
	var req struct {
		CountedAmount int64 `json:"counted_amount"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	t, err := h.svc.CloseTill(r.Context(), caller(r), id, req.CountedAmount)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, t)
	return nil
}

func (h *Handler) tillTransactions(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrTillNotFound)
	if err != nil {
		return err
	}
	list, err := h.svc.TillTransactions(r.Context(), caller(r), id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string][]CashTransaction{"transactions": list})
	return nil
}

// cash serves a deposit or a withdrawal at the counter. A movement waiting
// for approval answers 202; one in the ledger, 201.
func (h *Handler) cash(
	move func(ctx context.Context, teller authn.User, req CashRequest) (CashTransaction, error),
) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		var req struct {
			AccountID uuid.UUID `json:"account_id"`
			Amount    int64     `json:"amount"`
			Note      string    `json:"note"`
		}
		if err := httpx.DecodeJSON(w, r, &req); err != nil {
			return err
		}
		ct, err := move(r.Context(), caller(r), CashRequest{AccountID: req.AccountID, Amount: req.Amount, Note: req.Note})
		if err != nil {
			return err
		}
		status := http.StatusCreated
		if ct.Status != CashPosted {
			status = http.StatusAccepted
		}
		httpx.WriteJSON(w, r, status, ct)
		return nil
	}
}

func (h *Handler) approvals(w http.ResponseWriter, r *http.Request) error {
	list, err := h.svc.PendingApprovals(r.Context(), caller(r))
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string][]CashTransaction{"approvals": list})
	return nil
}

func (h *Handler) approve(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrCashNotFound)
	if err != nil {
		return err
	}
	ct, err := h.svc.Approve(r.Context(), caller(r), id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, ct)
	return nil
}

func (h *Handler) reject(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrCashNotFound)
	if err != nil {
		return err
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	ct, err := h.svc.Reject(r.Context(), caller(r), id, req.Reason)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, ct)
	return nil
}

func (h *Handler) vaults(w http.ResponseWriter, r *http.Request) error {
	list, err := h.svc.Vaults(r.Context(), caller(r))
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string][]Vault{"vaults": list})
	return nil
}

func (h *Handler) vaultCashIn(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		BranchID uuid.UUID `json:"branch_id"`
		moneyRequest
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	ct, err := h.svc.VaultCashIn(r.Context(), caller(r), req.BranchID, req.Currency, req.Amount, req.Note)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusCreated, ct)
	return nil
}
