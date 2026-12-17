package notification

import (
	"net/http"
	"strconv"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/Heriel143/bank-system/backend/internal/platform/httpx"
	"github.com/google/uuid"
)

// Handler serves a customer's inbox: what the app shows behind the bell.
type Handler struct {
	store    *Store
	verifier *authn.Verifier
}

// NewHandler returns a Handler for customers whose tokens verifier checks.
func NewHandler(store *Store, verifier *authn.Verifier) *Handler {
	return &Handler{store: store, verifier: verifier}
}

// The inbox API's JSON shapes.
type (
	noteResponse struct {
		ID      uuid.UUID  `json:"id"`
		Kind    string     `json:"kind"`
		Title   string     `json:"title"`
		Body    string     `json:"body"`
		TitleSw string     `json:"title_sw"`
		BodySw  string     `json:"body_sw"`
		Link    string     `json:"link,omitempty"`
		At      time.Time  `json:"at"`
		ReadAt  *time.Time `json:"read_at"`
	}
	inboxResponse struct {
		Notifications []noteResponse `json:"notifications"`
		NextCursor    string         `json:"next_cursor,omitempty"`
	}
	readRequest struct {
		IDs []uuid.UUID `json:"ids"`
		All bool        `json:"all"`
	}
)

// Register adds the inbox routes to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mine := func(f httpx.HandlerFunc) http.Handler { return h.verifier.Require(f) }
	mux.Handle("GET /v1/notifications", mine(h.inbox))
	mux.Handle("GET /v1/notifications/unread-count", mine(h.unread))
	mux.Handle("POST /v1/notifications/read", mine(h.read))
}

func (h *Handler) inbox(w http.ResponseWriter, r *http.Request) error {
	userID, _ := authn.UserID(r.Context())
	q := r.URL.Query()
	limit := 0
	if s := q.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil {
			return apperr.FieldError("limit", "invalid", "must be a number")
		}
		limit = n
	}
	p, err := h.store.Inbox(r.Context(), userID, q.Get("kind"), q.Get("cursor"), limit)
	if err != nil {
		return err
	}
	out := inboxResponse{Notifications: make([]noteResponse, len(p.Items)), NextCursor: p.NextCursor}
	for i, it := range p.Items {
		n := it.Note
		out.Notifications[i] = noteResponse{ID: it.ID, Kind: n.Kind, Title: n.Title, Body: n.Body,
			TitleSw: n.TitleSw, BodySw: n.BodySw, Link: n.Link, At: it.At, ReadAt: it.ReadAt}
	}
	httpx.WriteJSON(w, r, http.StatusOK, out)
	return nil
}

func (h *Handler) unread(w http.ResponseWriter, r *http.Request) error {
	userID, _ := authn.UserID(r.Context())
	n, err := h.store.Unread(r.Context(), userID)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string]int64{"unread": n})
	return nil
}

func (h *Handler) read(w http.ResponseWriter, r *http.Request) error {
	var req readRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	if req.All == (len(req.IDs) > 0) {
		return apperr.FieldError("ids", "invalid", "give ids, or all: true, not both")
	}
	if len(req.IDs) > MaxInboxPage {
		return apperr.FieldError("ids", "invalid", "at most 100 at once")
	}
	userID, _ := authn.UserID(r.Context())
	ids := req.IDs
	if req.All {
		ids = nil
	}
	n, err := h.store.MarkRead(r.Context(), userID, ids)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string]int64{"marked": n})
	return nil
}
