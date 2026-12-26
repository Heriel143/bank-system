package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/Heriel143/bank-system/backend/internal/core/coredb"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/httpx"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ErrNoMatch means the details fit no customer. It says nothing about which
// detail was wrong.
var ErrNoMatch = fmt.Errorf("no customer matches %w", apperr.ErrNotFound)

// Identity is the customer some details belong to: for the auth service.
type Identity struct {
	UserID    uuid.UUID `json:"user_id"`
	FirstName string    `json:"first_name"`
	Phone     string    `json:"phone"`
}

// Identify finds the customer whose account this is, if the phone on their
// record and the name they give match too. The name is "first last", or
// with the middle name, in any case, with any spacing.
func (s *Service) Identify(ctx context.Context, name, accountNumber, phone string) (Identity, error) {
	row, err := s.q.IdentifyByAccount(ctx, coredb.IdentifyByAccountParams{
		AccountNumber: strings.ReplaceAll(strings.TrimSpace(accountNumber), " ", ""),
		Phone:         NormalizePhone(phone),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Identity{}, ErrNoMatch
	}
	if err != nil {
		return Identity{}, fmt.Errorf("identify: %w", err)
	}
	given := foldName(name)
	short := foldName(row.FirstName + " " + row.LastName)
	full := foldName(row.FirstName + " " + row.MiddleName + " " + row.LastName)
	if given != short && given != full {
		return Identity{}, ErrNoMatch
	}
	return Identity{UserID: row.UserID, FirstName: row.FirstName, Phone: row.Phone}, nil
}

// foldName lowers a name's case, and squeezes its spaces.
func foldName(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(s)), " ")
}

type identifyRequest struct {
	Name          string `json:"name"`
	AccountNumber string `json:"account_number"`
	Phone         string `json:"phone"`
}

// RegisterInternal adds the routes for our own services to mux: only the
// auth service may ask who an account belongs to.
func (h *Handler) RegisterInternal(mux *http.ServeMux) {
	mux.Handle("POST /internal/customers/identify", httpx.HandlerFunc(h.identify))
}

func (h *Handler) identify(w http.ResponseWriter, r *http.Request) error {
	var req identifyRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	id, err := h.svc.Identify(r.Context(), req.Name, req.AccountNumber, req.Phone)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, id)
	return nil
}
