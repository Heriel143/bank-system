package core

import (
	"context"
	"net/http"
	"strconv"

	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/Heriel143/bank-system/backend/internal/platform/httpx"
	"github.com/google/uuid"
)

// registerLoans adds the routes for loans: products, quotes and
// applications; review and disbursement; repayments; the loan book.
func (h *Handler) registerLoans(mux *http.ServeMux) {
	mine := func(f httpx.HandlerFunc) http.Handler { return h.customer.Require(f) }
	mux.Handle("GET /v1/loan-products", mine(h.loanProducts))
	mux.Handle("GET /v1/loans/quote", mine(h.quoteLoan))
	mux.Handle("POST /v1/loans/applications", mine(h.applyForLoan))
	mux.Handle("POST /v1/loans/applications/{id}/cancel", mine(h.cancelApplication))
	mux.Handle("GET /v1/loans", mine(h.myLoans))
	mux.Handle("GET /v1/loans/{id}", mine(h.myLoan))
	mux.Handle("GET /v1/loans/{id}/payoff", mine(h.myPayoff))
	mux.Handle("POST /v1/loans/{id}/repayments", h.customer.Require(h.confirmed(httpx.HandlerFunc(h.repayMyLoan))))

	staff := func(f httpx.HandlerFunc, roles ...string) http.Handler {
		if len(roles) == 0 {
			return h.staff.Require(f)
		}
		return httpx.Chain(f, h.staff.Require, authn.RequireAnyRole(roles...))
	}
	lending := []string{authn.RoleLoanOfficer, authn.RoleBranchManager, authn.RoleAdmin}
	deciders := []string{authn.RoleLoanOfficer, authn.RoleBranchManager}
	mux.Handle("GET /v1/staff/loans/products", staff(h.loanProducts))
	mux.Handle("GET /v1/staff/loans/quote", staff(h.quoteLoan))
	mux.Handle("GET /v1/staff/loan-applications", staff(h.loanApplications, lending...))
	mux.Handle("GET /v1/staff/loan-applications/{id}", staff(h.loanApplication, lending...))
	mux.Handle("POST /v1/staff/loan-applications/{id}/recommend", staff(h.reviewLoan(h.svc.RecommendLoan), authn.RoleLoanOfficer))
	mux.Handle("POST /v1/staff/loan-applications/{id}/decline", staff(h.reviewLoan(h.svc.DeclineLoan), authn.RoleLoanOfficer))
	mux.Handle("POST /v1/staff/loan-applications/{id}/approve", staff(h.reviewLoan(h.svc.ApproveLoan), deciders...))
	mux.Handle("POST /v1/staff/loan-applications/{id}/reject", staff(h.reviewLoan(h.svc.RejectLoan), deciders...))
	mux.Handle("POST /v1/staff/loan-applications/{id}/disburse", staff(h.disburseLoan, deciders...))
	mux.Handle("POST /v1/staff/customers/{id}/loans/applications", staff(h.applyForCustomer, authn.RoleLoanOfficer))
	mux.Handle("GET /v1/staff/customers/{id}/loans", staff(h.customerLoans))
	mux.Handle("GET /v1/staff/loans", staff(h.loanBook))
	mux.Handle("GET /v1/staff/loans/portfolio", staff(h.loanPortfolio, lending...))
	mux.Handle("GET /v1/staff/loans/{id}", staff(h.staffLoan))
	mux.Handle("GET /v1/staff/loans/{id}/payoff", staff(h.staffPayoff))
	mux.Handle("POST /v1/staff/loans/{id}/repayments", staff(h.repayAtCounter, authn.RoleTeller))
	mux.Handle("POST /v1/staff/loans/{id}/write-off", staff(h.proposeWriteOff, authn.RoleBranchManager))
	mux.Handle("POST /v1/staff/loans/{id}/write-off/confirm", staff(h.confirmWriteOff, authn.RoleAdmin))
}

func (h *Handler) loanProducts(w http.ResponseWriter, r *http.Request) error {
	list, err := h.svc.LoanProducts(r.Context())
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string][]LoanProduct{"products": list})
	return nil
}

func (h *Handler) quoteLoan(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	var v apperr.ValidationError
	product, err := uuid.Parse(q.Get("product"))
	if err != nil {
		v.AddCode("product", "required", "must be a loan product's id")
	}
	amount, err := strconv.ParseInt(q.Get("amount"), 10, 64)
	if err != nil {
		v.AddCode("amount", "required", "must be a whole number of minor units")
	}
	term, err := strconv.Atoi(q.Get("term"))
	if err != nil {
		v.AddCode("term", "required", "must be a whole number of months")
	}
	if err := v.Err(); err != nil {
		return err
	}
	quote, err := h.svc.QuoteLoan(r.Context(), product, amount, term)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, quote)
	return nil
}

// loanRequest is an application's body.
type loanRequest struct {
	ProductID          uuid.UUID `json:"product_id"`
	Amount             int64     `json:"amount"` // minor units
	TermMonths         int       `json:"term_months"`
	Purpose            string    `json:"purpose"`
	MonthlyIncome      int64     `json:"monthly_income"` // minor units
	RepaymentAccountID uuid.UUID `json:"repayment_account_id"`
}

func (l loanRequest) request() LoanRequest {
	return LoanRequest{ProductID: l.ProductID, Amount: l.Amount, TermMonths: l.TermMonths, Purpose: l.Purpose,
		MonthlyIncome: l.MonthlyIncome, RepaymentAccountID: l.RepaymentAccountID}
}

func (h *Handler) applyForLoan(w http.ResponseWriter, r *http.Request) error {
	var req loanRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	app, err := h.svc.ApplyForLoan(r.Context(), caller(r).ID, req.request())
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusCreated, app)
	return nil
}

func (h *Handler) applyForCustomer(w http.ResponseWriter, r *http.Request) error {
	customer, err := pathID(r, "id", ErrCustomerNotFound)
	if err != nil {
		return err
	}
	var req loanRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	app, err := h.svc.ApplyForCustomer(r.Context(), caller(r), customer, req.request())
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusCreated, app)
	return nil
}

func (h *Handler) cancelApplication(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrApplicationNotFound)
	if err != nil {
		return err
	}
	app, err := h.svc.CancelMyApplication(r.Context(), caller(r).ID, id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, app)
	return nil
}

func (h *Handler) myLoans(w http.ResponseWriter, r *http.Request) error {
	list, err := h.svc.MyLoanList(r.Context(), caller(r).ID)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, list)
	return nil
}

func (h *Handler) myLoan(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrLoanNotFound)
	if err != nil {
		return err
	}
	l, err := h.svc.MyLoan(r.Context(), caller(r).ID, id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, l)
	return nil
}

func (h *Handler) myPayoff(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrLoanNotFound)
	if err != nil {
		return err
	}
	p, err := h.svc.MyLoanPayoff(r.Context(), caller(r).ID, id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, p)
	return nil
}

// writeRepayment answers 201 for a repayment posted, 202 for one on its way.
func writeRepayment(w http.ResponseWriter, r *http.Request, rp Repayment) {
	status := http.StatusCreated
	if rp.Status != "posted" {
		status = http.StatusAccepted
	}
	httpx.WriteJSON(w, r, status, rp)
}

func (h *Handler) repayMyLoan(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrLoanNotFound)
	if err != nil {
		return err
	}
	var req struct {
		Amount int64 `json:"amount"` // minor units
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	rp, err := h.svc.RepayMyLoan(r.Context(), caller(r).ID, id, req.Amount, r.Header.Get("Idempotency-Key"))
	if err != nil {
		return err
	}
	writeRepayment(w, r, rp)
	return nil
}

func (h *Handler) loanApplications(w http.ResponseWriter, r *http.Request) error {
	list, err := h.svc.LoanApplications(r.Context(), caller(r), r.URL.Query().Get("status"))
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string][]LoanApplication{"applications": list})
	return nil
}

func (h *Handler) loanApplication(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrApplicationNotFound)
	if err != nil {
		return err
	}
	app, err := h.svc.LoanApplicationForStaff(r.Context(), caller(r), id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, app)
	return nil
}

// reviewLoan handles a step of review, with the reason given for it.
func (h *Handler) reviewLoan(
	step func(context.Context, authn.User, uuid.UUID, string) (LoanApplication, error),
) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r, "id", ErrApplicationNotFound)
		if err != nil {
			return err
		}
		var req struct {
			Reason string `json:"reason"`
		}
		if r.ContentLength != 0 {
			if err := httpx.DecodeJSON(w, r, &req); err != nil {
				return err
			}
		}
		app, err := step(r.Context(), caller(r), id, req.Reason)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, r, http.StatusOK, app)
		return nil
	}
}

func (h *Handler) disburseLoan(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrApplicationNotFound)
	if err != nil {
		return err
	}
	l, err := h.svc.DisburseLoan(r.Context(), caller(r), id)
	if err != nil {
		return err
	}
	status := http.StatusCreated
	if l.Status != LoanActive {
		status = http.StatusAccepted // the ledger will have it shortly
	}
	httpx.WriteJSON(w, r, status, l)
	return nil
}

func (h *Handler) customerLoans(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrCustomerNotFound)
	if err != nil {
		return err
	}
	list, err := h.svc.CustomerLoansForStaff(r.Context(), caller(r), id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, list)
	return nil
}

func (h *Handler) loanBook(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	f := LoanFilter{Status: q.Get("status"), Classification: q.Get("classification")}
	if b := q.Get("branch"); b != "" {
		id, err := uuid.Parse(b)
		if err != nil {
			return apperr.FieldError("branch", "invalid", "must be a branch's id")
		}
		f.BranchID = &id
	}
	list, err := h.svc.Loans(r.Context(), caller(r), f)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string][]Loan{"loans": list})
	return nil
}

func (h *Handler) loanPortfolio(w http.ResponseWriter, r *http.Request) error {
	var branch *uuid.UUID
	if b := r.URL.Query().Get("branch"); b != "" {
		id, err := uuid.Parse(b)
		if err != nil {
			return apperr.FieldError("branch", "invalid", "must be a branch's id")
		}
		branch = &id
	}
	p, err := h.svc.LoanPortfolio(r.Context(), caller(r), branch)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, p)
	return nil
}

func (h *Handler) staffLoan(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrLoanNotFound)
	if err != nil {
		return err
	}
	l, err := h.svc.LoanForStaff(r.Context(), caller(r), id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, l)
	return nil
}

func (h *Handler) staffPayoff(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrLoanNotFound)
	if err != nil {
		return err
	}
	p, err := h.svc.LoanPayoffForStaff(r.Context(), caller(r), id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, p)
	return nil
}

func (h *Handler) repayAtCounter(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrLoanNotFound)
	if err != nil {
		return err
	}
	var req struct {
		Amount int64 `json:"amount"` // minor units
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	rp, err := h.svc.RepayAtCounter(r.Context(), caller(r), id, req.Amount)
	if err != nil {
		return err
	}
	writeRepayment(w, r, rp)
	return nil
}

func (h *Handler) proposeWriteOff(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrLoanNotFound)
	if err != nil {
		return err
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	l, err := h.svc.ProposeWriteOff(r.Context(), caller(r), id, req.Reason)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, l)
	return nil
}

func (h *Handler) confirmWriteOff(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrLoanNotFound)
	if err != nil {
		return err
	}
	l, err := h.svc.ConfirmWriteOff(r.Context(), caller(r), id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, l)
	return nil
}
