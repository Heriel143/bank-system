package core

import (
	"bytes"
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/Heriel143/bank-system/backend/internal/platform/httpx"
	"github.com/google/uuid"
)

// registerMoney adds the routes for transfers, beneficiaries, interest and
// fees, statements, dormant accounts and the scheduled jobs.
func (h *Handler) registerMoney(mux *http.ServeMux) {
	mine := func(f httpx.HandlerFunc) http.Handler { return h.customer.Require(f) }
	mux.Handle("POST /v1/accounts/{id}/transfers", h.customer.Require(h.confirmed(httpx.HandlerFunc(h.sendTransfer))))
	mux.Handle("GET /v1/transfers", mine(h.myTransfers))
	mux.Handle("GET /v1/accounts/lookup", mine(h.lookupRecipient))
	mux.Handle("GET /v1/beneficiaries", mine(h.beneficiaries))
	mux.Handle("POST /v1/beneficiaries", mine(h.addBeneficiary))
	mux.Handle("DELETE /v1/beneficiaries/{id}", mine(h.deleteBeneficiary))
	mux.Handle("GET /v1/accounts/{id}/charges", mine(h.myCharges))
	mux.Handle("GET /v1/accounts/{id}/statement", mine(h.myStatement))

	staff := func(f httpx.HandlerFunc, roles ...string) http.Handler {
		if len(roles) == 0 {
			return h.staff.Require(f)
		}
		return httpx.Chain(f, h.staff.Require, authn.RequireAnyRole(roles...))
	}
	mux.Handle("GET /v1/staff/transfers/reviews", staff(h.transferReviews, authn.RoleReviewer))
	mux.Handle("POST /v1/staff/transfers/{id}/approve", staff(h.approveTransfer, authn.RoleReviewer))
	mux.Handle("POST /v1/staff/transfers/{id}/reject", staff(h.rejectTransfer, authn.RoleReviewer))
	mux.Handle("GET /v1/staff/accounts/dormant", staff(h.dormantAccounts))
	mux.Handle("POST /v1/staff/accounts/{id}/reactivate", staff(h.changeAccount(h.svc.ReactivateAccount), authn.RoleBranchManager))
	mux.Handle("GET /v1/staff/accounts/{id}/charges", staff(h.staffCharges))
	mux.Handle("GET /v1/staff/accounts/{id}/statement", staff(h.staffStatement))
	mux.Handle("GET /v1/staff/jobs", staff(h.jobRuns, authn.RoleAdmin))
	mux.Handle("POST /v1/staff/jobs/{name}/run", staff(h.runJob, authn.RoleAdmin))
}

func (h *Handler) sendTransfer(w http.ResponseWriter, r *http.Request) error {
	from, err := pathID(r, "id", ErrAccountNotFound)
	if err != nil {
		return err
	}
	var req struct {
		ToAccountNumber string     `json:"to_account_number"`
		Amount          int64      `json:"amount"` // minor units
		Note            string     `json:"note"`
		RequestID       *uuid.UUID `json:"request_id"` // paying a money request
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	t, err := h.svc.SendTransfer(r.Context(), caller(r).ID, TransferRequest{
		FromAccountID: from, ToAccountNumber: req.ToAccountNumber, Amount: req.Amount, Note: req.Note,
		ClientKey: r.Header.Get("Idempotency-Key"), RequestID: req.RequestID,
	})
	if err != nil {
		return err
	}
	// Done: 201. Held for a reviewer, or still on its way: 202.
	status := http.StatusCreated
	if t.Status != TransferPosted {
		status = http.StatusAccepted
	}
	httpx.WriteJSON(w, r, status, t)
	return nil
}

func (h *Handler) myTransfers(w http.ResponseWriter, r *http.Request) error {
	limit, err := httpx.QueryInt(r, "limit", DefaultPageSize)
	if err != nil {
		return err
	}
	p, err := h.svc.MyTransfers(r.Context(), caller(r).ID, r.URL.Query().Get("cursor"), limit)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, p)
	return nil
}

func (h *Handler) lookupRecipient(w http.ResponseWriter, r *http.Request) error {
	rc, err := h.svc.LookupRecipient(r.Context(), caller(r).ID, r.URL.Query().Get("number"))
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, rc)
	return nil
}

func (h *Handler) beneficiaries(w http.ResponseWriter, r *http.Request) error {
	list, err := h.svc.Beneficiaries(r.Context(), caller(r).ID)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string][]Beneficiary{"beneficiaries": list})
	return nil
}

func (h *Handler) addBeneficiary(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		AccountNumber string `json:"account_number"`
		Nickname      string `json:"nickname"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	b, err := h.svc.AddBeneficiary(r.Context(), caller(r).ID, req.AccountNumber, req.Nickname)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusCreated, b)
	return nil
}

func (h *Handler) deleteBeneficiary(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrBeneficiaryNotFound)
	if err != nil {
		return err
	}
	if err := h.svc.DeleteBeneficiary(r.Context(), caller(r).ID, id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *Handler) myCharges(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrAccountNotFound)
	if err != nil {
		return err
	}
	list, err := h.svc.MyAccountCharges(r.Context(), caller(r).ID, id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string][]Charge{"charges": list})
	return nil
}

func (h *Handler) staffCharges(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrAccountNotFound)
	if err != nil {
		return err
	}
	list, err := h.svc.AccountChargesForStaff(r.Context(), caller(r), id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string][]Charge{"charges": list})
	return nil
}

func (h *Handler) myStatement(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrAccountNotFound)
	if err != nil {
		return err
	}
	st, err := h.svc.MyStatement(r.Context(), caller(r).ID, id, r.URL.Query().Get("month"))
	if err != nil {
		return err
	}
	return writeStatement(w, r, st)
}

func (h *Handler) staffStatement(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrAccountNotFound)
	if err != nil {
		return err
	}
	st, err := h.svc.StatementForStaff(r.Context(), caller(r), id, r.URL.Query().Get("month"))
	if err != nil {
		return err
	}
	return writeStatement(w, r, st)
}

// writeStatement sends a statement as ?format=pdf (the default), csv or json.
// Nobody caches it: it's someone's money.
func writeStatement(w http.ResponseWriter, r *http.Request, st Statement) error {
	name := "statement-" + st.AccountNumber + "-" + st.Month
	w.Header().Set("Cache-Control", "no-store")
	switch r.URL.Query().Get("format") {
	case "", "pdf":
		body, err := st.PDF()
		if err != nil {
			return err
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.pdf"`)
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		w.Write(body)
	case "csv":
		var buf bytes.Buffer
		if err := st.WriteCSV(&buf); err != nil {
			return err
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.csv"`)
		w.Write(buf.Bytes())
	case "json":
		httpx.WriteJSON(w, r, http.StatusOK, st)
	default:
		return apperr.FieldError("format", "invalid_format", "must be pdf, csv or json")
	}
	return nil
}

func (h *Handler) transferReviews(w http.ResponseWriter, r *http.Request) error {
	list, err := h.svc.TransferReviews(r.Context())
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string][]Transfer{"transfers": list})
	return nil
}

func (h *Handler) approveTransfer(w http.ResponseWriter, r *http.Request) error {
	return h.decideTransfer(w, r, h.svc.ApproveTransfer)
}

func (h *Handler) rejectTransfer(w http.ResponseWriter, r *http.Request) error {
	return h.decideTransfer(w, r, h.svc.RejectTransfer)
}

func (h *Handler) decideTransfer(
	w http.ResponseWriter, r *http.Request,
	decide func(ctx context.Context, reviewer authn.User, id uuid.UUID, reason string) (Transfer, error),
) error {
	id, err := pathID(r, "id", ErrTransferNotFound)
	if err != nil {
		return err
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	t, err := decide(r.Context(), caller(r), id, req.Reason)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, t)
	return nil
}

func (h *Handler) dormantAccounts(w http.ResponseWriter, r *http.Request) error {
	list, err := h.svc.DormantAccounts(r.Context(), caller(r))
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string][]Account{"accounts": list})
	return nil
}

func (h *Handler) jobRuns(w http.ResponseWriter, r *http.Request) error {
	list, err := h.svc.JobRuns(r.Context())
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string][]JobRun{"runs": list})
	return nil
}

// runJob runs a scheduled job now: {"as_of": "2027-01-01T00:30:00+03:00"}
// runs it as of then, in development.
func (h *Handler) runJob(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		AsOf *time.Time `json:"as_of"`
	}
	if r.ContentLength != 0 {
		if err := httpx.DecodeJSON(w, r, &req); err != nil {
			return err
		}
	}
	result, err := h.svc.RunJob(r.Context(), caller(r), r.PathValue("name"), req.AsOf)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"job": r.PathValue("name"), "result": result})
	return nil
}
