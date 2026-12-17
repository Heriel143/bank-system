package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Heriel143/bank-system/backend/internal/core/coredb"
	"github.com/Heriel143/bank-system/backend/internal/core/coreevents"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/audit"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Asking another BOT customer for money. Asking moves nothing, so it takes
// no PIN; the payer pays with an ordinary transfer naming the request,
// which takes theirs.

const (
	RequestPending   = "pending"
	RequestPaying    = "paying" // a transfer has it, and hasn't posted yet
	RequestPaid      = "paid"
	RequestDeclined  = "declined"
	RequestCancelled = "cancelled"
	RequestExpired   = "expired"

	requestLife        = 7 * 24 * time.Hour
	maxPendingRequests = 10
)

var (
	ErrRequestNotFound   = fmt.Errorf("request %w", apperr.ErrNotFound)
	ErrRequestNotPending = apperr.NewRule("request_not_pending", "this request can't be paid or changed now")
	ErrTooManyRequests   = apperr.NewRule("too_many_requests", "you have 10 requests waiting already: cancel one first")
	ErrRequestYourself   = apperr.FieldError("payer_account_number", "same_customer", "ask someone else: this account is yours")
)

// MoneyRequest is a request, as the customer looking at it sees it.
type MoneyRequest struct {
	ID        uuid.UUID  `json:"id"`
	Direction string     `json:"direction"` // incoming: asked of you; outgoing: you asked
	Status    string     `json:"status"`
	Amount    int64      `json:"amount"`
	Currency  string     `json:"currency"`
	Note      string     `json:"note,omitempty"`
	Name      string     `json:"name"`                 // the other side, masked: Grace M.
	ToAccount string     `json:"to_account_number"`    // where it is paid into
	AccountID *uuid.UUID `json:"account_id,omitempty"` // the requester's own account, for them
	Transfer  *uuid.UUID `json:"transfer_id,omitempty"`
	ExpiresAt time.Time  `json:"expires_at"`
	CreatedAt time.Time  `json:"created_at"`
}

// NewMoneyRequest asks the owner of PayerAccountNumber to pay AccountID.
type NewMoneyRequest struct {
	AccountID          uuid.UUID
	PayerAccountNumber string
	Amount             int64
	Note               string
}

// RequestMoney asks another customer to pay one of the user's accounts.
func (s *Service) RequestMoney(ctx context.Context, userID uuid.UUID, r NewMoneyRequest) (MoneyRequest, error) {
	r.Note = strings.TrimSpace(r.Note)
	r.PayerAccountNumber = strings.ReplaceAll(strings.TrimSpace(r.PayerAccountNumber), " ", "")
	var v apperr.ValidationError
	if r.Amount <= 0 {
		v.AddCode("amount", "invalid_amount", "must be more than zero, in minor units")
	}
	if utf8.RuneCountInString(r.Note) > 140 {
		v.AddCode("note", "too_long", "must be at most 140 characters long")
	}
	if !ValidAccountNumber(r.PayerAccountNumber) {
		v.AddCode("payer_account_number", "invalid_account_number", "must be a 13-digit account number")
	}
	if err := v.Err(); err != nil {
		return MoneyRequest{}, err
	}
	me, err := s.MyProfile(ctx, userID)
	if err != nil {
		return MoneyRequest{}, err
	}
	into, err := s.q.GetAccount(ctx, r.AccountID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && into.CustomerID != me.ID) {
		return MoneyRequest{}, ErrAccountNotFound
	}
	if err != nil {
		return MoneyRequest{}, fmt.Errorf("get account: %w", err)
	}
	if into.Status != AccountActive && into.Status != AccountDormant {
		return MoneyRequest{}, ErrAccountNotActive
	}
	payer, err := s.q.GetAccountByNumber(ctx, r.PayerAccountNumber)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && payer.Status != AccountActive && payer.Status != AccountDormant) {
		return MoneyRequest{}, apperr.FieldError("payer_account_number", "recipient_not_found", "no open account in this bank has this number")
	}
	if err != nil {
		return MoneyRequest{}, fmt.Errorf("get payer: %w", err)
	}
	switch {
	case payer.CustomerID == me.ID:
		return MoneyRequest{}, ErrRequestYourself
	case payer.Currency != into.Currency:
		return MoneyRequest{}, apperr.FieldError("payer_account_number", "currency_mismatch", "both accounts must be in the same currency")
	}
	var m coredb.MoneyRequest
	err = s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		// One at a time per customer, so ten is ten.
		if _, err := q.GetCustomerForUpdate(ctx, me.ID); err != nil {
			return fmt.Errorf("lock customer: %w", err)
		}
		n, err := q.CountPendingMoneyRequests(ctx, me.ID)
		if err != nil {
			return fmt.Errorf("count requests: %w", err)
		}
		if n >= maxPendingRequests {
			return ErrTooManyRequests
		}
		m, err = q.InsertMoneyRequest(ctx, coredb.InsertMoneyRequestParams{
			RequesterCustomerID: me.ID, ToAccountID: into.ID, PayerCustomerID: payer.CustomerID,
			Amount: r.Amount, Currency: into.Currency, Note: r.Note, ExpiresAt: s.Now().Add(requestLife),
		})
		if err != nil {
			return fmt.Errorf("insert request: %w", err)
		}
		if err := enqueue(ctx, q, coreevents.RequestMade, m.ID, s.requestEvent(ctx, q, m)); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor: userID.String(), Action: "request.create", Target: m.ID.String(),
			Details: map[string]any{"into": into.ID, "payer": payer.CustomerID, "amount": r.Amount, "currency": into.Currency},
		})
	})
	if err != nil {
		return MoneyRequest{}, err
	}
	return s.describeRequest(ctx, m, me.ID), nil
}

// MyRequests lists what the user asked for and what was asked of them.
func (s *Service) MyRequests(ctx context.Context, userID uuid.UUID) ([]MoneyRequest, error) {
	me, err := s.MyProfile(ctx, userID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.CustomerMoneyRequests(ctx, coredb.CustomerMoneyRequestsParams{CustomerID: me.ID, RowLimit: 100})
	if err != nil {
		return nil, fmt.Errorf("requests: %w", err)
	}
	out := make([]MoneyRequest, 0, len(rows))
	for _, m := range rows {
		out = append(out, s.describeRequest(ctx, m, me.ID))
	}
	return out, nil
}

// MyRequest is one request, asked by or of the user.
func (s *Service) MyRequest(ctx context.Context, userID, id uuid.UUID) (MoneyRequest, error) {
	me, m, err := s.myRequest(ctx, userID, id)
	if err != nil {
		return MoneyRequest{}, err
	}
	return s.describeRequest(ctx, m, me), nil
}

func (s *Service) myRequest(ctx context.Context, userID, id uuid.UUID) (uuid.UUID, coredb.MoneyRequest, error) {
	me, err := s.MyProfile(ctx, userID)
	if err != nil {
		return uuid.Nil, coredb.MoneyRequest{}, err
	}
	m, err := s.q.GetMoneyRequest(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && m.RequesterCustomerID != me.ID && m.PayerCustomerID != me.ID) {
		return uuid.Nil, coredb.MoneyRequest{}, ErrRequestNotFound
	}
	if err != nil {
		return uuid.Nil, coredb.MoneyRequest{}, fmt.Errorf("get request: %w", err)
	}
	return me.ID, m, nil
}

// DeclineRequest is the payer saying no.
func (s *Service) DeclineRequest(ctx context.Context, userID, id uuid.UUID) (MoneyRequest, error) {
	return s.closeRequest(ctx, userID, id, RequestDeclined)
}

// CancelRequest is the requester taking it back.
func (s *Service) CancelRequest(ctx context.Context, userID, id uuid.UUID) (MoneyRequest, error) {
	return s.closeRequest(ctx, userID, id, RequestCancelled)
}

func (s *Service) closeRequest(ctx context.Context, userID, id uuid.UUID, to string) (MoneyRequest, error) {
	me, m, err := s.myRequest(ctx, userID, id)
	if err != nil {
		return MoneyRequest{}, err
	}
	// Only the payer declines; only the requester cancels.
	if (to == RequestDeclined && m.PayerCustomerID != me) || (to == RequestCancelled && m.RequesterCustomerID != me) {
		return MoneyRequest{}, ErrRequestNotFound
	}
	err = s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		m, err = q.SetMoneyRequestStatus(ctx, coredb.SetMoneyRequestStatusParams{ID: id, Status: to})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrRequestNotPending
		}
		if err != nil {
			return fmt.Errorf("close request: %w", err)
		}
		if to == RequestDeclined {
			if err := enqueue(ctx, q, coreevents.RequestDeclined, m.ID, s.requestEvent(ctx, q, m)); err != nil {
				return err
			}
		}
		return audit.Record(ctx, tx, audit.Event{Actor: userID.String(), Action: "request." + map[string]string{
			RequestDeclined: "decline", RequestCancelled: "cancel"}[to], Target: id.String()})
	})
	if err != nil {
		return MoneyRequest{}, err
	}
	return s.describeRequest(ctx, m, me), nil
}

// ExpireRequests closes requests nobody paid in a week.
func (s *Service) ExpireRequests(ctx context.Context, at time.Time) (map[string]int, error) {
	rows, err := s.q.ExpireMoneyRequests(ctx, at)
	if err != nil {
		return nil, fmt.Errorf("expire requests: %w", err)
	}
	return map[string]int{"expired": len(rows)}, nil
}

// checkRequest is a first look at the request a transfer means to pay, for
// a clear answer: the transfer claims it in its transaction.
func (s *Service) checkRequest(ctx context.Context, id, payer, into uuid.UUID, amount int64) error {
	m, err := s.q.GetMoneyRequest(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && m.PayerCustomerID != payer) {
		return ErrRequestNotFound
	}
	if err != nil {
		return fmt.Errorf("get request: %w", err)
	}
	if m.Status != RequestPending || !m.ExpiresAt.After(s.Now()) {
		return ErrRequestNotPending
	}
	if m.ToAccountID != into || m.Amount != amount {
		return apperr.NewRule("request_mismatch", "pay the request as it was asked: the same account and amount")
	}
	return nil
}

// settleRequest marks the request a posted transfer paid, if any.
func (s *Service) settleRequest(ctx context.Context, q *coredb.Queries, transfer uuid.UUID) error {
	m, err := q.SettleMoneyRequest(ctx, &transfer)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("settle request: %w", err)
	}
	return enqueue(ctx, q, coreevents.RequestPaid, m.ID, s.requestEvent(ctx, q, m))
}

// reopenRequest lets a request be paid again when its transfer didn't go.
func reopenRequest(ctx context.Context, q *coredb.Queries, transfer uuid.UUID) error {
	if _, err := q.ReopenMoneyRequest(ctx, &transfer); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("reopen request: %w", err)
	}
	return nil
}

func (s *Service) requestEvent(ctx context.Context, q *coredb.Queries, m coredb.MoneyRequest) coreevents.MoneyRequest {
	evt := coreevents.MoneyRequest{ID: m.ID, Amount: m.Amount, Currency: m.Currency, Note: m.Note, Status: m.Status}
	person := func(id uuid.UUID) coreevents.Person {
		c, err := q.GetCustomer(ctx, id)
		if err != nil {
			return coreevents.Person{}
		}
		return coreevents.Person{UserID: c.UserID, FirstName: c.FirstName, MaskedName: MaskedName(c.FirstName, c.LastName)}
	}
	evt.Requester, evt.Payer = person(m.RequesterCustomerID), person(m.PayerCustomerID)
	return evt
}

func (s *Service) describeRequest(ctx context.Context, m coredb.MoneyRequest, me uuid.UUID) MoneyRequest {
	out := MoneyRequest{
		ID: m.ID, Status: m.Status, Amount: m.Amount, Currency: m.Currency, Note: m.Note,
		Transfer: m.TransferID, ExpiresAt: m.ExpiresAt, CreatedAt: m.CreatedAt, Direction: "incoming",
	}
	if m.Status == RequestPending && !m.ExpiresAt.After(s.Now()) {
		out.Status = RequestExpired // the job hasn't got to it yet
	}
	other := m.RequesterCustomerID
	if m.RequesterCustomerID == me {
		out.Direction, other = "outgoing", m.PayerCustomerID
		out.AccountID = &m.ToAccountID
	}
	if c, err := s.q.GetCustomer(ctx, other); err == nil {
		out.Name = MaskedName(c.FirstName, c.LastName)
	}
	if a, err := s.q.GetAccount(ctx, m.ToAccountID); err == nil {
		out.ToAccount = a.AccountNumber
	}
	return out
}
