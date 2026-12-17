package core

import (
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"

	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/Heriel143/bank-system/backend/internal/platform/httpx"
	"github.com/google/uuid"
)

// maxUploadBytes is a document, and room for the form around it.
const maxUploadBytes = MaxDocumentBytes + 64<<10

// Handler serves the core API over HTTP.
type Handler struct {
	svc      *Service
	customer *authn.Verifier // customers' access tokens
	staff    *authn.Verifier // staff access tokens

	// Confirm tokens on payments: see RequireConfirm. nil checks none.
	confirm       *authn.Verifier
	confirmations Confirmations
}

// NewHandler returns a Handler that serves svc, checking customers' tokens
// with customer and staff tokens with staff.
func NewHandler(svc *Service, customer, staff *authn.Verifier) *Handler {
	return &Handler{svc: svc, customer: customer, staff: staff}
}

// Register adds the core API's routes to mux. Every route needs a token: a
// customer's under /v1/branches and /v1/customers, a staff member's under
// /v1/staff, with the roles each action needs.
func (h *Handler) Register(mux *http.ServeMux) {
	mine := func(f httpx.HandlerFunc) http.Handler { return h.customer.Require(f) }
	mux.Handle("GET /v1/branches", mine(h.openBranches))
	mux.Handle("POST /v1/customers/me", mine(h.createProfile))
	mux.Handle("GET /v1/customers/me", mine(h.myProfile))
	mux.Handle("PATCH /v1/customers/me", mine(h.updateProfile))
	mux.Handle("POST /v1/customers/me/documents", mine(h.uploadDocument))
	mux.Handle("GET /v1/customers/me/documents", mine(h.myDocuments))
	mux.Handle("POST /v1/customers/me/kyc/submit", mine(h.submitKYC))

	staff := func(f httpx.HandlerFunc, roles ...string) http.Handler {
		if len(roles) == 0 {
			return h.staff.Require(f) // any member of staff
		}
		return httpx.Chain(f, h.staff.Require, authn.RequireAnyRole(roles...))
	}
	mux.Handle("GET /v1/staff/branches", staff(h.allBranches))
	mux.Handle("POST /v1/staff/branches", staff(h.createBranch, authn.RoleAdmin))
	mux.Handle("PATCH /v1/staff/branches/{id}", staff(h.updateBranch, authn.RoleAdmin))

	mux.Handle("GET /v1/staff/customers", staff(h.listCustomers))
	mux.Handle("GET /v1/staff/customers/{id}", staff(h.customerView))
	mux.Handle("GET /v1/staff/customers/{id}/documents/{doc}",
		staff(h.document, authn.RoleKYCOfficer, authn.RoleBranchManager, authn.RoleAdmin))
	for _, a := range []action{actionApprove, actionReject, actionMoreInfo} {
		mux.Handle("POST /v1/staff/customers/{id}/kyc/"+string(a), staff(h.decide(a), authn.RoleKYCOfficer))
	}
	mux.Handle("POST /v1/staff/customers/{id}/suspend",
		staff(h.changeStatus(h.svc.Suspend), authn.RoleBranchManager, authn.RoleAdmin))
	mux.Handle("POST /v1/staff/customers/{id}/reactivate",
		staff(h.changeStatus(h.svc.Reactivate), authn.RoleBranchManager, authn.RoleAdmin))
	h.registerAccounts(mux)
	h.registerMoney(mux)
	h.registerPayments(mux)
	h.registerLoans(mux)
}

// caller returns who sent the request, as Require found them.
func caller(r *http.Request) authn.User {
	user, _ := authn.FromContext(r.Context())
	return user
}

// pathID reads the {name} part of the path as a UUID; anything else is notFound.
func pathID(r *http.Request, name string, notFound error) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue(name))
	if err != nil {
		return uuid.Nil, notFound
	}
	return id, nil
}

func (h *Handler) openBranches(w http.ResponseWriter, r *http.Request) error {
	return h.branches(w, r, true)
}

func (h *Handler) allBranches(w http.ResponseWriter, r *http.Request) error {
	return h.branches(w, r, false)
}

func (h *Handler) branches(w http.ResponseWriter, r *http.Request, openOnly bool) error {
	list, err := h.svc.Branches(r.Context(), openOnly)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string][]Branch{"branches": list})
	return nil
}

func (h *Handler) createBranch(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Code string `json:"code"`
		BranchDetails
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	b, err := h.svc.CreateBranch(r.Context(), caller(r).ID, req.Code, req.BranchDetails)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusCreated, b)
	return nil
}

func (h *Handler) updateBranch(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrBranchNotFound)
	if err != nil {
		return err
	}
	var req struct {
		BranchDetails
		Status string `json:"status"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	b, err := h.svc.UpdateBranch(r.Context(), caller(r).ID, id, req.BranchDetails, req.Status)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, b)
	return nil
}

func (h *Handler) createProfile(w http.ResponseWriter, r *http.Request) error {
	var req CustomerDetails
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	c, err := h.svc.CreateProfile(r.Context(), caller(r).ID, req)
	if err != nil {
		return err
	}
	w.Header().Set("Location", "/v1/customers/me")
	httpx.WriteJSON(w, r, http.StatusCreated, c)
	return nil
}

// myProfile returns the customer's profile, with the latest KYC decision.
func (h *Handler) myProfile(w http.ResponseWriter, r *http.Request) error {
	c, err := h.svc.MyProfileWithReview(r.Context(), caller(r).ID)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, c)
	return nil
}

// updateProfile replaces every detail: the app sends the whole form back.
func (h *Handler) updateProfile(w http.ResponseWriter, r *http.Request) error {
	var req CustomerDetails
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	c, err := h.svc.UpdateMyProfile(r.Context(), caller(r).ID, req)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, c)
	return nil
}

// uploadDocument takes a multipart form with two fields: type, the kind of
// document, and file, its bytes.
func (h *Handler) uploadDocument(w http.ResponseWriter, r *http.Request) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	mr, err := r.MultipartReader()
	if err != nil {
		return httpx.NewError(http.StatusBadRequest, "bad_request",
			"send the document as multipart/form-data, with the fields type and file")
	}
	var docType string
	var data []byte
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return uploadError(err)
		}
		switch part.FormName() {
		case "type":
			b, err := io.ReadAll(io.LimitReader(part, 64))
			if err != nil {
				return uploadError(err)
			}
			docType = string(b)
		case "file":
			if data, err = readAll(part); err != nil {
				return uploadError(err)
			}
		}
		part.Close()
	}
	if data == nil {
		return httpx.NewError(http.StatusBadRequest, "bad_request", "the form has no file field")
	}
	doc, err := h.svc.UploadDocument(r.Context(), caller(r).ID, docType, data)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusCreated, doc)
	return nil
}

// uploadError turns a problem reading the form into what a client can act on.
func uploadError(err error) error {
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok || errors.Is(err, ErrDocumentTooLarge) {
		return httpx.NewError(http.StatusRequestEntityTooLarge, "document_too_large",
			"a document can be at most 5 MiB")
	}
	if errors.Is(err, multipart.ErrMessageTooLarge) {
		return httpx.NewError(http.StatusRequestEntityTooLarge, "too_large", "the form is too large")
	}
	return httpx.NewError(http.StatusBadRequest, "bad_request", "the form could not be read: "+err.Error())
}

func (h *Handler) myDocuments(w http.ResponseWriter, r *http.Request) error {
	docs, err := h.svc.MyDocuments(r.Context(), caller(r).ID)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string][]Document{"documents": docs})
	return nil
}

func (h *Handler) submitKYC(w http.ResponseWriter, r *http.Request) error {
	c, err := h.svc.SubmitKYC(r.Context(), caller(r).ID)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, c)
	return nil
}

func (h *Handler) listCustomers(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	limit, err := httpx.QueryInt(r, "limit", DefaultPageSize)
	if err != nil {
		return err
	}
	f := CustomerFilter{Status: q.Get("status"), Query: q.Get("q"), Cursor: q.Get("cursor"), Limit: limit}
	if b := q.Get("branch"); b != "" {
		id, err := uuid.Parse(b)
		if err != nil {
			return httpx.NewError(http.StatusBadRequest, "bad_request", "branch must be a branch's ID")
		}
		f.BranchID = &id
	}
	p, err := h.svc.ListCustomers(r.Context(), caller(r), f)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, p)
	return nil
}

func (h *Handler) customerView(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrCustomerNotFound)
	if err != nil {
		return err
	}
	v, err := h.svc.CustomerView(r.Context(), caller(r), id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, v)
	return nil
}

// document sends a customer's document, for staff to look at in the browser.
// Nothing caches it, and the browser may not guess another type for it.
func (h *Handler) document(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", ErrCustomerNotFound)
	if err != nil {
		return err
	}
	docID, err := pathID(r, "doc", ErrDocumentNotFound)
	if err != nil {
		return err
	}
	doc, f, err := h.svc.OpenDocument(r.Context(), caller(r), id, docID)
	if err != nil {
		return err
	}
	defer f.Close()
	w.Header().Set("Content-Type", doc.ContentType)
	w.Header().Set("Content-Length", strconv.Itoa(int(doc.SizeBytes)))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", "inline")
	w.WriteHeader(http.StatusOK)
	io.Copy(w, f) // headers are sent: a failure now can only cut the body short
	return nil
}

func (h *Handler) decide(a action) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r, "id", ErrCustomerNotFound)
		if err != nil {
			return err
		}
		var req struct {
			Reason     string `json:"reason"`
			RiskRating string `json:"risk_rating"`
		}
		if err := httpx.DecodeJSON(w, r, &req); err != nil {
			return err
		}
		c, err := h.svc.DecideKYC(r.Context(), caller(r), id,
			Decision{Action: string(a), Reason: req.Reason, RiskRating: req.RiskRating})
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, r, http.StatusOK, c)
		return nil
	}
}

// changeStatus serves a status change that needs only a reason: suspend, or
// reactivate.
func (h *Handler) changeStatus(
	change func(ctx context.Context, staff authn.User, id uuid.UUID, reason string) (Customer, error),
) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r, "id", ErrCustomerNotFound)
		if err != nil {
			return err
		}
		var req struct {
			Reason string `json:"reason"`
		}
		if err := httpx.DecodeJSON(w, r, &req); err != nil {
			return err
		}
		c, err := change(r.Context(), caller(r), id, req.Reason)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, r, http.StatusOK, c)
		return nil
	}
}
