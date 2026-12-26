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
	"google.golang.org/protobuf/types/known/timestamppb"
)

// The ledger, as core sees it: the wallet service holds every account's
// money, and core asks it to open accounts and move money. Core decides who
// may do what; the ledger keeps the books balanced and refuses overdrafts.

// Ledger is the wallet service's ledger API.
type Ledger interface {
	OpenCustomerAccount(ctx context.Context, owner uuid.UUID, name, currency string) (uuid.UUID, error)
	// OpenCashAccount returns the cash account with name, opening it the first time.
	OpenCashAccount(ctx context.Context, name, currency string) (uuid.UUID, error)
	// OpenBookAccount returns one of the bank's own accounts, of kind income,
	// expense or liability, opening it the first time.
	OpenBookAccount(ctx context.Context, kind Book, name, currency string) (uuid.UUID, error)
	Post(ctx context.Context, p Posting) (uuid.UUID, error)
	Balances(ctx context.Context, ids ...uuid.UUID) (map[uuid.UUID]int64, error)
	// BalancesAt is Balances at a moment: from the entries before it.
	BalancesAt(ctx context.Context, at time.Time, ids ...uuid.UUID) (map[uuid.UUID]int64, error)
	Statement(ctx context.Context, account uuid.UUID, from, to time.Time) (LedgerStatement, error)
	Entries(ctx context.Context, account uuid.UUID, cursor string, limit int) (EntryPage, error)
	SetFrozen(ctx context.Context, account uuid.UUID, frozen bool) error
}

// Posting is one movement of money: from one ledger account to another, in
// one currency, under core's own ID for it, with any extra legs that go
// with it, like a fee, or tax withheld.
type Posting struct {
	Key         string
	Description string
	Debit       uuid.UUID // the account whose balance the money raises, as its kind defines it
	Credit      uuid.UUID
	DebitMemo   string // what the debited side reads, instead of Description; "" for Description
	CreditMemo  string // what the credited side reads
	Amount      int64
	Currency    string
	Extra       []Leg               // more lines, in the same currency: they must balance too
	Floors      map[uuid.UUID]int64 // accounts that must keep at least this much
}

// Leg is one more line of a posting.
type Leg struct {
	Account uuid.UUID
	Debit   bool // false: a credit
	Amount  int64
	Memo    string // this line's own words; "" for the posting's Description
}

// Book is a kind of the bank's own account.
type Book int

const (
	BookIncome    Book = iota + 1 // what the bank earns: fees
	BookExpense                   // what it spends: interest it pays
	BookLiability                 // what it owes others: tax it withheld
	BookAsset                     // what others owe it: a loan
)

// LedgerStatement is a period of an account's history, from the ledger.
type LedgerStatement struct {
	Currency  string
	Opening   int64
	Closing   int64
	Lines     []StatementLine
	Truncated bool
}

// StatementLine is one line of a statement: money in is positive.
type StatementLine struct {
	Description string    `json:"description"`
	Amount      int64     `json:"amount"`
	Balance     int64     `json:"balance"`
	At          time.Time `json:"at"`
}

// Entry is a line in an account's history.
type Entry struct {
	ID          int64     `json:"id"`
	Description string    `json:"description"`
	Direction   string    `json:"direction"` // credit: money in, for a customer's account
	Amount      int64     `json:"amount"`
	Currency    string    `json:"currency"`
	At          time.Time `json:"at"`
	// Pending is a card payment the network hasn't settled yet: its hold.
	Pending bool `json:"pending,omitempty"`
	txID    string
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
			{AccountId: p.Debit.String(), Direction: walletv1.Direction_DIRECTION_DEBIT, Amount: money, Memo: p.DebitMemo},
			{AccountId: p.Credit.String(), Direction: walletv1.Direction_DIRECTION_CREDIT, Amount: money, Memo: p.CreditMemo},
		},
	}
	for _, l := range p.Extra {
		d := walletv1.Direction_DIRECTION_CREDIT
		if l.Debit {
			d = walletv1.Direction_DIRECTION_DEBIT
		}
		req.Postings = append(req.Postings, &walletv1.Posting{
			AccountId: l.Account.String(), Direction: d, Memo: l.Memo,
			Amount: &walletv1.Money{AmountMinor: l.Amount, Currency: p.Currency},
		})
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

func (l *GRPCLedger) OpenBookAccount(ctx context.Context, kind Book, name, currency string) (uuid.UUID, error) {
	typ := map[Book]walletv1.AccountType{
		BookIncome:    walletv1.AccountType_ACCOUNT_TYPE_INCOME,
		BookExpense:   walletv1.AccountType_ACCOUNT_TYPE_EXPENSE,
		BookLiability: walletv1.AccountType_ACCOUNT_TYPE_LIABILITY,
		BookAsset:     walletv1.AccountType_ACCOUNT_TYPE_ASSET,
	}[kind]
	resp, err := l.client.CreateAccount(ctx, &walletv1.CreateAccountRequest{Type: typ, Name: name, Currency: currency})
	if err != nil {
		return uuid.Nil, ledgerError(err)
	}
	return uuid.Parse(resp.GetAccount().GetId())
}

func (l *GRPCLedger) Balances(ctx context.Context, ids ...uuid.UUID) (map[uuid.UUID]int64, error) {
	return l.balances(ctx, nil, ids)
}

func (l *GRPCLedger) BalancesAt(ctx context.Context, at time.Time, ids ...uuid.UUID) (map[uuid.UUID]int64, error) {
	return l.balances(ctx, timestamppb.New(at), ids)
}

func (l *GRPCLedger) Statement(ctx context.Context, account uuid.UUID, from, to time.Time) (LedgerStatement, error) {
	resp, err := l.client.GetStatement(ctx, &walletv1.GetStatementRequest{
		AccountId: account.String(), From: timestamppb.New(from), To: timestamppb.New(to),
	})
	if err != nil {
		return LedgerStatement{}, ledgerError(err)
	}
	st := LedgerStatement{
		Currency: resp.GetCurrency(), Opening: resp.GetOpeningMinor(), Closing: resp.GetClosingMinor(),
		Truncated: resp.GetTruncated(), Lines: make([]StatementLine, 0, len(resp.GetEntries())),
	}
	for _, e := range resp.GetEntries() {
		st.Lines = append(st.Lines, StatementLine{
			Description: e.GetDescription(), Amount: e.GetAmountMinor(), Balance: e.GetBalanceMinor(),
			At: e.GetCreateTime().AsTime(),
		})
	}
	return st, nil
}

func (l *GRPCLedger) balances(ctx context.Context, at *timestamppb.Timestamp, ids []uuid.UUID) (map[uuid.UUID]int64, error) {
	balances := make(map[uuid.UUID]int64, len(ids))
	for start := 0; start < len(ids); start += 100 {
		req := &walletv1.GetBalancesRequest{AsOf: at}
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
			txID: e.GetTransactionId(),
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
