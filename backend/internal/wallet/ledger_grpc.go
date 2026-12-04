package wallet

import (
	"cmp"
	"context"
	"fmt"

	walletv1 "github.com/Heriel143/bank-system/backend/gen/wallet/v1"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/page"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// MaxActivityPage is the most entries ListEntries returns at once.
const MaxActivityPage = 100

// LedgerServer serves the ledger API to the core service. Its caller is a
// service, proven by its certificate, never a user: there's no owner check
// here, because core makes those.
type LedgerServer struct {
	walletv1.UnimplementedLedgerServiceServer
	store *Store
}

// NewLedgerServer returns a LedgerServer on store.
func NewLedgerServer(store *Store) *LedgerServer {
	return &LedgerServer{store: store}
}

// ledgerAccountPB describes acc. The bank's own accounts are told apart by
// their side, so a debit-side one is cash or expense, reported as typ when
// the caller knows which.
func ledgerAccountPB(acc Account, typ ...walletv1.AccountType) *walletv1.LedgerAccount {
	a := &walletv1.LedgerAccount{
		Id: acc.ID.String(), Name: acc.Name, Currency: acc.Currency, Frozen: acc.Frozen,
		Type: walletv1.AccountType_ACCOUNT_TYPE_CASH,
	}
	switch {
	case acc.Kind == KindWallet:
		a.Type = walletv1.AccountType_ACCOUNT_TYPE_CUSTOMER
	case len(typ) == 1:
		a.Type = typ[0]
	case acc.NormalBalance == Credit:
		a.Type = walletv1.AccountType_ACCOUNT_TYPE_LIABILITY
	}
	if acc.OwnerID != nil {
		a.OwnerId = acc.OwnerID.String()
	}
	return a
}

func directionPB(d Direction) walletv1.Direction {
	if d == Debit {
		return walletv1.Direction_DIRECTION_DEBIT
	}
	return walletv1.Direction_DIRECTION_CREDIT
}

// CreateAccount opens a customer's account, or a cash account.
func (s *LedgerServer) CreateAccount(
	ctx context.Context, req *walletv1.CreateAccountRequest,
) (*walletv1.CreateAccountResponse, error) {
	var kind string
	var owner *uuid.UUID
	switch req.GetType() {
	case walletv1.AccountType_ACCOUNT_TYPE_CUSTOMER:
		kind = BankCustomer
		id, err := parseID("owner_id", req.GetOwnerId())
		if err != nil {
			return nil, err
		}
		owner = &id
	case walletv1.AccountType_ACCOUNT_TYPE_CASH:
		kind = BankCash
	case walletv1.AccountType_ACCOUNT_TYPE_INCOME:
		kind = BankIncome
	case walletv1.AccountType_ACCOUNT_TYPE_EXPENSE:
		kind = BankExpense
	case walletv1.AccountType_ACCOUNT_TYPE_LIABILITY:
		kind = BankLiability
	case walletv1.AccountType_ACCOUNT_TYPE_ASSET:
		kind = BankAsset
	}
	acc, err := s.store.BankAccount(ctx, kind, owner, req.GetName(), req.GetCurrency())
	if err != nil {
		return nil, err
	}
	return &walletv1.CreateAccountResponse{Account: ledgerAccountPB(acc, req.GetType())}, nil
}

// Post records a balanced transaction, once per key.
func (s *LedgerServer) Post(ctx context.Context, req *walletv1.PostRequest) (*walletv1.PostResponse, error) {
	nt := NewTransaction{Description: req.GetDescription()}
	for i, p := range req.GetPostings() {
		id, err := parseID(fmt.Sprintf("postings[%d].account_id", i), p.GetAccountId())
		if err != nil {
			return nil, err
		}
		d := Debit
		switch p.GetDirection() {
		case walletv1.Direction_DIRECTION_DEBIT:
		case walletv1.Direction_DIRECTION_CREDIT:
			d = Credit
		default:
			var v apperr.ValidationError
			v.Add(fmt.Sprintf("postings[%d].direction", i), "must be debit or credit")
			return nil, v.Err()
		}
		nt.Postings = append(nt.Postings, Posting{
			AccountID: id, Direction: d, Amount: p.GetAmount().GetAmountMinor(), Currency: p.GetAmount().GetCurrency(),
			Memo: p.GetMemo(),
		})
	}
	var floors []Floor
	for i, raw := range req.GetNoOverdraftAccountIds() {
		id, err := parseID(fmt.Sprintf("no_overdraft_account_ids[%d]", i), raw)
		if err != nil {
			return nil, err
		}
		floors = append(floors, Floor{AccountID: id})
	}
	for i, f := range req.GetFloors() {
		id, err := parseID(fmt.Sprintf("floors[%d].account_id", i), f.GetAccountId())
		if err != nil {
			return nil, err
		}
		if f.GetMinMinor() < 0 {
			var v apperr.ValidationError
			v.Add(fmt.Sprintf("floors[%d].min_minor", i), "must not be negative")
			return nil, v.Err()
		}
		floors = append(floors, Floor{AccountID: id, Min: f.GetMinMinor()})
	}
	posted, replayed, err := s.store.PostKeyed(ctx, req.GetIdempotencyKey(), nt, floors)
	if err != nil {
		return nil, err
	}
	resp := &walletv1.PostResponse{
		TransactionId: posted.ID.String(),
		Replayed:      replayed,
		CreateTime:    timestamppb.New(posted.CreatedAt),
	}
	for _, e := range posted.Entries {
		resp.Entries = append(resp.Entries, &walletv1.LedgerEntry{
			Id: e.ID, TransactionId: e.TransactionID.String(), AccountId: e.AccountID.String(),
			Direction: directionPB(e.Direction), Amount: &walletv1.Money{AmountMinor: e.Amount, Currency: e.Currency},
			Description: cmp.Or(e.Memo.String, posted.Description), CreateTime: timestamppb.New(e.CreatedAt),
		})
	}
	return resp, nil
}

// GetBalances returns accounts' balances, in the order asked.
func (s *LedgerServer) GetBalances(
	ctx context.Context, req *walletv1.GetBalancesRequest,
) (*walletv1.GetBalancesResponse, error) {
	if n := len(req.GetAccountIds()); n == 0 || n > 100 {
		var v apperr.ValidationError
		v.Add("account_ids", "must name 1 to 100 accounts")
		return nil, v.Err()
	}
	resp := &walletv1.GetBalancesResponse{}
	for i, raw := range req.GetAccountIds() {
		id, err := parseID(fmt.Sprintf("account_ids[%d]", i), raw)
		if err != nil {
			return nil, err
		}
		var balance int64
		var currency string
		if req.GetAsOf() != nil {
			acc, err := s.store.Account(ctx, id)
			if err != nil {
				return nil, err
			}
			if balance, err = s.store.BalanceAt(ctx, id, req.GetAsOf().AsTime()); err != nil {
				return nil, err
			}
			currency = acc.Currency
		} else {
			b, err := s.store.Balance(ctx, id)
			if err != nil {
				return nil, err
			}
			balance, currency = b.Balance, b.Currency
		}
		resp.Balances = append(resp.Balances, &walletv1.AccountBalance{
			AccountId: raw, Balance: &walletv1.Money{AmountMinor: balance, Currency: currency},
		})
	}
	return resp, nil
}

// ListEntries returns a page of an account's entries, newest first.
func (s *LedgerServer) ListEntries(
	ctx context.Context, req *walletv1.ListEntriesRequest,
) (*walletv1.ListEntriesResponse, error) {
	var v apperr.ValidationError
	id, err := uuid.Parse(req.GetAccountId())
	if err != nil {
		v.Add("account_id", "must be a UUID")
	}
	size := int(req.GetPageSize())
	if size == 0 {
		size = 25
	}
	if size < 1 || size > MaxActivityPage {
		v.Add("page_size", fmt.Sprintf("must be between 1 and %d", MaxActivityPage))
	}
	before, err := page.Decode(req.GetPageToken())
	if err != nil {
		v.Add("page_token", "invalid page token")
	}
	if err := v.Err(); err != nil {
		return nil, err
	}
	rows, err := s.store.Activity(ctx, id, before, int32(size+1))
	if err != nil {
		return nil, err
	}
	resp := &walletv1.ListEntriesResponse{}
	for i, r := range rows {
		if i == size {
			resp.NextPageToken = page.Encode(rows[i-1].ID)
			break
		}
		resp.Entries = append(resp.Entries, &walletv1.LedgerEntry{
			Id: r.ID, TransactionId: r.TransactionID.String(), AccountId: r.AccountID.String(),
			Direction: directionPB(r.Direction), Amount: &walletv1.Money{AmountMinor: r.Amount, Currency: r.Currency},
			Description: r.Description, CreateTime: timestamppb.New(r.CreatedAt),
		})
	}
	return resp, nil
}

// SetFrozen freezes or unfreezes an account.
func (s *LedgerServer) SetFrozen(
	ctx context.Context, req *walletv1.SetFrozenRequest,
) (*walletv1.SetFrozenResponse, error) {
	id, err := parseID("account_id", req.GetAccountId())
	if err != nil {
		return nil, err
	}
	acc, err := s.store.SetFrozen(ctx, id, req.GetFrozen())
	if err != nil {
		return nil, err
	}
	return &walletv1.SetFrozenResponse{Account: ledgerAccountPB(acc)}, nil
}

// MaxStatementLines is the most lines one statement holds.
const MaxStatementLines = 5000

// GetStatement returns an account's entries in a period, with balances.
func (s *LedgerServer) GetStatement(
	ctx context.Context, req *walletv1.GetStatementRequest,
) (*walletv1.GetStatementResponse, error) {
	id, err := parseID("account_id", req.GetAccountId())
	if err != nil {
		return nil, err
	}
	from, to := req.GetFrom().AsTime(), req.GetTo().AsTime()
	if req.GetFrom() == nil || req.GetTo() == nil || !to.After(from) {
		var v apperr.ValidationError
		v.Add("to", "a statement needs from and to, with to after from")
		return nil, v.Err()
	}
	acc, err := s.store.Account(ctx, id)
	if err != nil {
		return nil, err
	}
	opening, err := s.store.BalanceAt(ctx, id, from)
	if err != nil {
		return nil, err
	}
	resp := &walletv1.GetStatementResponse{
		AccountId: acc.ID.String(), Currency: acc.Currency, OpeningMinor: opening, ClosingMinor: opening,
	}
	for line, err := range s.store.Statement(ctx, acc, from, to) {
		if err != nil {
			return nil, err
		}
		if len(resp.Entries) == MaxStatementLines {
			resp.Truncated = true
			break
		}
		resp.Entries = append(resp.Entries, &walletv1.StatementEntry{
			TransactionId: line.TransactionID.String(), Description: line.Description,
			AmountMinor: line.Amount, BalanceMinor: line.Balance, CreateTime: timestamppb.New(line.PostedAt),
		})
		resp.ClosingMinor = line.Balance
	}
	return resp, nil
}
