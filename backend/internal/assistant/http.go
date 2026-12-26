package assistant

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/Heriel143/bank-system/backend/internal/platform/httpx"
	"github.com/google/uuid"
)

// Handler serves the assistant's API: the customer's chat under
// /v1/assistant, and the support queue under /v1/staff/support.
type Handler struct {
	svc      *Service
	customer *authn.Verifier
	staff    *authn.Verifier
}

// NewHandler returns a Handler for svc, checking customers' tokens with
// customer and staff tokens with staff.
func NewHandler(svc *Service, customer, staff *authn.Verifier) *Handler {
	return &Handler{svc: svc, customer: customer, staff: staff}
}

// Roles that may read and answer support cases.
var supportRoles = []string{authn.RoleAdmin, authn.RoleBranchManager}

func (h *Handler) Register(mux *http.ServeMux) {
	mine := func(f httpx.HandlerFunc) http.Handler { return h.customer.Require(f) }
	mux.Handle("POST /v1/assistant/conversations", mine(h.start))
	mux.Handle("GET /v1/assistant/conversations/current", mine(h.current))
	mux.Handle("POST /v1/assistant/conversations/{id}/messages", mine(h.send))
	mux.Handle("POST /v1/assistant/conversations/{id}/person", mine(h.person))
	mux.Handle("POST /v1/assistant/conversations/{id}/end", mine(h.end))
	mux.Handle("DELETE /v1/assistant/conversations/{id}", mine(h.close))

	staff := func(f httpx.HandlerFunc) http.Handler {
		return httpx.Chain(f, h.staff.Require, authn.RequireAnyRole(supportRoles...))
	}
	mux.Handle("GET /v1/staff/support/cases", staff(h.cases))
	mux.Handle("GET /v1/staff/support/cases/{id}", staff(h.caseOne))
	mux.Handle("POST /v1/staff/support/cases/{id}/replies", staff(h.reply))
	mux.Handle("POST /v1/staff/support/cases/{id}/close", staff(h.closeCase))
}

func token(r *http.Request) string {
	v := r.Header.Get("Authorization")
	if len(v) > 7 && strings.EqualFold(v[:7], "Bearer ") {
		return strings.TrimSpace(v[7:])
	}
	return ""
}

func pathID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return uuid.Nil, apperr.ErrNotFound
	}
	return id, nil
}

func who(r *http.Request) uuid.UUID {
	id, _ := authn.UserID(r.Context())
	return id
}

func (h *Handler) start(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Locale string `json:"locale"`
	}
	if r.ContentLength != 0 {
		if err := httpx.DecodeJSON(w, r, &in); err != nil {
			return err
		}
	}
	v, err := h.svc.Start(r.Context(), who(r), token(r), in.Locale)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, v)
	return nil
}

func (h *Handler) current(w http.ResponseWriter, r *http.Request) error {
	v, err := h.svc.Current(r.Context(), who(r))
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, v)
	return nil
}

// send answers with server-sent events: one per piece of the answer, then
// done. Errors before the first event are JSON, like any other.
func (h *Handler) send(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct {
		Text string `json:"text"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	flusher, _ := w.(http.Flusher)
	rc := http.NewResponseController(w)
	started := false
	begin := func() {
		if started {
			return
		}
		started = true
		hd := w.Header()
		hd.Set("Content-Type", "text/event-stream")
		hd.Set("Cache-Control", "no-store")
		hd.Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)
		// The answer can take a while: no write deadline cuts it short.
		_ = rc.SetWriteDeadline(time.Time{})
	}
	sink := func(event string, data any) {
		begin()
		b, _ := json.Marshal(data)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
		if flusher != nil {
			flusher.Flush()
		} else {
			_ = rc.Flush()
		}
	}
	err = h.svc.Send(r.Context(), who(r), token(r), id, in.Text, r.Header.Get("Idempotency-Key"), sink)
	if err == nil {
		return nil
	}
	if !started {
		return err
	}
	// Mid-answer: the error is an event too.
	code := "internal"
	var ce *apperr.ConflictError
	if errors.As(err, &ce) {
		code = ce.Code
	}
	sink("error", map[string]string{"code": code})
	return nil
}

func (h *Handler) person(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct {
		Note string `json:"note"`
	}
	if r.ContentLength != 0 {
		if err := httpx.DecodeJSON(w, r, &in); err != nil {
			return err
		}
	}
	v, err := h.svc.AskPerson(r.Context(), who(r), id, in.Note)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, v)
	return nil
}

func (h *Handler) end(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	v, err := h.svc.EndPerson(r.Context(), who(r), id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, v)
	return nil
}

func (h *Handler) close(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := h.svc.Close(r.Context(), who(r), id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *Handler) cases(w http.ResponseWriter, r *http.Request) error {
	limit, err := httpx.QueryInt(r, "limit", 50)
	if err != nil {
		return err
	}
	cs, err := h.svc.Cases(r.Context(), r.URL.Query().Get("status"), limit)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"cases": cs})
	return nil
}

func staffUser(r *http.Request) authn.User {
	u, _ := authn.FromContext(r.Context())
	return u
}

func (h *Handler) caseOne(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	c, err := h.svc.Case(r.Context(), staffUser(r), id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, c)
	return nil
}

func (h *Handler) reply(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct {
		Text string `json:"text"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	c, err := h.svc.Reply(r.Context(), staffUser(r), token(r), id, in.Text)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, c)
	return nil
}

func (h *Handler) closeCase(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	c, err := h.svc.CloseCase(r.Context(), staffUser(r), id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, c)
	return nil
}
