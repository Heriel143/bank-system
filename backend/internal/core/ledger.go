package core

import (
	"context"
	"errors"
	"fmt"
	"time"

	walletv1 "github.com/Heriel143/bank-system/backend/gen/wallet/v1"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/google/uuid"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// The ledger, as core sees it: the wallet service holds every account's
// money, and core asks it to open accounts and move money. Core decides who
// may do what; the ledger keeps the books balanced and refuses overdrafts.

// Ledger is the wallet service's ledger API.
type Ledger interface {
	OpenCustomerAccount(ctx context.Context, owner uuid.UUID, name, currency string) (uuid.UUID, error)
	// OpenCashAccount returns the cash account with name, opening it the first time.
	OpenCashAccount(ctx context.Context, name, currency string) (uuid.UUID, error)
	Post(ctx context.Context, p Posting) (uuid.UUID, error)
	Balances(ctx context.Context, ids ...uuid.UUID) (map[uuid.UUID]int64, error)
	Entries(ctx context.Context, account uuid.UUID, cursor string, limit int) (EntryPage, error)
	SetFrozen(ctx context.Context, account uuid.UUID, frozen bool) error
}

// Posting is one movement of money: from one ledger account to another, in
// one currency, under core's own ID for it.
type Posting struct {
	Key         string
	Description string
	Debit       uuid.UUID // the account whose balance the money raises, as its kind defines it
	Credit      uuid.UUID
	Amount      int64
	Currency    string
	Floors      map[uuid.UUID]int64 // accounts that must keep at least this much
}

// Entry is a line in an account's history.
type Entry struct {
	ID          int64     `json:"id"`
	Description string    `json:"description"`
	Direction   string    `json:"direction"` // credit: money in, for a customer's account
	Amount      int64     `json:"amount"`
	Currency    string    `json:"currency"`
	At          time.Time `json:"at"`
}

// EntryPage is a page of an account's history, newest first.
type EntryPage struct {
	Entries    []Entry `json:"entries"`
	NextCursor string  `json:"next_cursor,omitempty"`
}

// Errors the ledger can return that core's callers act on.
var (
	ErrInsufficientFunds = apperr.NewRule("insufficient_funds",
		"not enough money: the account, or the till, can't cover this")
	ErrLedgerFrozen = apperr.NewRule("account_frozen", "this account is frozen in the ledger")
)

// errLedgerUnavailable is a ledger that didn't answer: the posting may or
// may not have happened, so it's retried, under the same key.
var errLedgerUnavailable = errors.New("ledger unavailable")

// GRPCLedger is the Ledger, over gRPC.
type GRPCLedger struct {
	client walletv1.LedgerServiceClient
}

// NewGRPCLedger returns a Ledger that calls client.
func NewGRPCLedger(client walletv1.LedgerServiceClient) *GRPCLedger {
	return &GRPCLedger{client: client}
}

func (l *GRPCLedger) OpenCustomerAccount(ctx context.Context, owner uuid.UUID, name, currency string) (uuid.UUID, error) {
	resp, err := l.client.CreateAccount(ctx, &walletv1.CreateAccountRequest{
		Type: walletv1.AccountType_ACCOUNT_TYPE_CUSTOMER, OwnerId: owner.String(), Name: name, Currency: currency,
	})
	if err != nil {
		return uuid.Nil, ledgerError(err)
	}
	return uuid.Parse(resp.GetAccount().GetId())
}

func (l *GRPCLedger) OpenCashAccount(ctx context.Context, name, currency string) (uuid.UUID, error) {
	resp, err := l.client.CreateAccount(ctx, &walletv1.CreateAccountRequest{
		Type: walletv1.AccountType_ACCOUNT_TYPE_CASH, Name: name, Currency: currency,
	})
	if err != nil {
		return uuid.Nil, ledgerError(err)
	}
	return uuid.Parse(resp.GetAccount().GetId())
}

func (l *GRPCLedger) Post(ctx context.Context, p Posting) (uuid.UUID, error) {
	money := &walletv1.Money{AmountMinor: p.Amount, Currency: p.Currency}
	req := &walletv1.PostRequest{
		IdempotencyKey: p.Key,
		Description:    p.Description,
		Postings: []*walletv1.Posting{
			{AccountId: p.Debit.String(), Direction: walletv1.Direction_DIRECTION_DEBIT, Amount: money},
			{AccountId: p.Credit.String(), Direction: walletv1.Direction_DIRECTION_CREDIT, Amount: money},
		},
	}
	for id, min := range p.Floors {
		req.Floors = append(req.Floors, &walletv1.BalanceFloor{AccountId: id.String(), MinMinor: min})
	}
	resp, err := l.client.Post(ctx, req)
	if err != nil {
		return uuid.Nil, ledgerError(err)
	}
	return uuid.Parse(resp.GetTransactionId())
}

func (l *GRPCLedger) Balances(ctx context.Context, ids ...uuid.UUID) (map[uuid.UUID]int64, error) {
	balances := make(map[uuid.UUID]int64, len(ids))
	for start := 0; start < len(ids); start += 100 {
		req := &walletv1.GetBalancesRequest{}
		for _, id := range ids[start:min(start+100, len(ids))] {
			req.AccountIds = append(req.AccountIds, id.String())
		}
		resp, err := l.client.GetBalances(ctx, req)
		if err != nil {
			return nil, ledgerError(err)
		}
		for _, b := range resp.GetBalances() {
			id, err := uuid.Parse(b.GetAccountId())
			if err != nil {
				return nil, fmt.Errorf("ledger balance: %w", err)
			}
			balances[id] = b.GetBalance().GetAmountMinor()
		}
	}
	return balances, nil
}

func (l *GRPCLedger) Entries(ctx context.Context, account uuid.UUID, cursor string, limit int) (EntryPage, error) {
	resp, err := l.client.ListEntries(ctx, &walletv1.ListEntriesRequest{
		AccountId: account.String(), PageToken: cursor, PageSize: int32(limit),
	})
	if err != nil {
		return EntryPage{}, ledgerError(err)
	}
	p := EntryPage{Entries: make([]Entry, 0, len(resp.GetEntries())), NextCursor: resp.GetNextPageToken()}
	for _, e := range resp.GetEntries() {
		d := "credit"
		if e.GetDirection() == walletv1.Direction_DIRECTION_DEBIT {
			d = "debit"
		}
		p.Entries = append(p.Entries, Entry{
			ID: e.GetId(), Description: e.GetDescription(), Direction: d,
			Amount: e.GetAmount().GetAmountMinor(), Currency: e.GetAmount().GetCurrency(), At: e.GetCreateTime().AsTime(),
		})
	}
	return p, nil
}

func (l *GRPCLedger) SetFrozen(ctx context.Context, account uuid.UUID, frozen bool) error {
	_, err := l.client.SetFrozen(ctx, &walletv1.SetFrozenRequest{AccountId: account.String(), Frozen: frozen})
	return ledgerError(err)
}

// ledgerError turns the ledger's statuses into core's errors. Refusals are
// final; a ledger out of reach is errLedgerUnavailable, to retry.
func ledgerError(err error) error {
	if err == nil {
		return nil
	}
	s := status.Convert(err)
	switch s.Code() {
	case codes.FailedPrecondition:
		for _, d := range s.Details() {
			if info, ok := d.(*errdetails.ErrorInfo); ok {
				switch info.GetReason() {
				case "insufficient_funds":
					return ErrInsufficientFunds
				case "wallet_frozen":
					return ErrLedgerFrozen
				}
				return &apperr.RuleError{Code: info.GetReason(), Message: s.Message()}
			}
		}
		return &apperr.RuleError{Code: "ledger_refused", Message: s.Message()}
	case codes.InvalidArgument:
		return fmt.Errorf("ledger refused the request: %s", s.Message()) // our bug: a 500
	case codes.NotFound:
		return fmt.Errorf("ledger: %w: %s", apperr.ErrNotFound, s.Message())
	case codes.Unavailable, codes.DeadlineExceeded, codes.Aborted, codes.Canceled:
		return fmt.Errorf("%w: %s", errLedgerUnavailable, s.Message())
	}
	return fmt.Errorf("ledger: %s: %s", s.Code(), s.Message())
}

// isFinal says whether a posting error is the ledger's answer, not a
// failure to reach it: a final refusal fails the cash transaction, anything
// else leaves it to be retried.
func isFinal(err error) bool {
	_, rule := errors.AsType[*apperr.RuleError](err)
	return rule || errors.Is(err, apperr.ErrNotFound)
}
