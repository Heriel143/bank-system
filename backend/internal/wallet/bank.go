package wallet

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/wallet/walletdb"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// The ledger API's side of the wallet: accounts the core service opens for
// the bank, customers' accounts and cash in vaults and tills, and the
// postings that move their money. Core owns the rules about who may do
// what; the ledger keeps what only it can: balance, no overdraft where asked,
// and each key posted once.

// The kinds of account core opens.
const (
	BankCustomer = "customer" // a customer's money: a liability, so credits raise it
	BankCash     = "cash"     // cash in a vault or till, or a cash difference: debits raise it
	// The bank's own books, for what it earns, spends and owes.
	BankIncome    = "income"    // fees: credits raise it
	BankExpense   = "expense"   // interest the bank pays: debits raise it
	BankLiability = "liability" // tax withheld, owed to the state: credits raise it
	BankAsset     = "asset"     // a loan, owed to the bank: debits raise it
)

// Errors the ledger API's callers see.
var (
	ErrUnbalanced = apperr.NewRule("unbalanced", "a transaction's debits and credits must be equal in each currency")
	ErrKeyReused  = fmt.Errorf("%w: this idempotency key was used for a different transaction", apperr.ErrConflict)
)

// BankAccount opens an account for core: kind is BankCustomer, with an
// owner, or one of the bank's own (cash, income, expense, liability), with a
// name unique in its currency.
func (s *Store) BankAccount(ctx context.Context, kind string, owner *uuid.UUID, name, currency string) (Account, error) {
	var v apperr.ValidationError
	params := walletdb.CreateBankAccountParams{Name: name, Currency: currency, OwnerID: owner}
	switch kind {
	case BankCustomer:
		params.Kind, params.NormalBalance = KindWallet, Credit
		if owner == nil || *owner == uuid.Nil {
			v.Add("owner_id", "is required for a customer account")
		}
	case BankCash, BankExpense, BankAsset:
		params.Kind, params.NormalBalance, params.OwnerID = KindSystem, Debit, nil
	case BankIncome, BankLiability:
		params.Kind, params.NormalBalance, params.OwnerID = KindSystem, Credit, nil
	default:
		v.Add("type", "must be customer, cash, income, expense, liability or asset")
	}
	if !currencyCode.MatchString(currency) {
		v.Add("currency", "must be a three-letter ISO 4217 code, like TZS")
	}
	if name == "" || len(name) > 100 {
		v.Add("name", "must be 1 to 100 characters long")
	}
	if err := v.Err(); err != nil {
		return Account{}, err
	}
	// A currency we can't settle is one we don't hold.
	if _, err := s.SystemAccount(ctx, SettlementAccount, currency); errors.Is(err, ErrAccountNotFound) {
		v.Add("currency", "unsupported currency")
		return Account{}, v.Err()
	} else if err != nil {
		return Account{}, err
	}
	acc, err := s.q.CreateBankAccount(ctx, params)
	if isUniqueViolation(err) && kind != BankCustomer {
		// Opened before, by a call whose answer got lost: the same account,
		// as long as it's the bank's, on the same side.
		existing, err := s.SystemAccount(ctx, name, currency)
		if err == nil && existing.BankAccount && existing.NormalBalance == params.NormalBalance {
			return existing, nil
		}
		return Account{}, ErrAccountExists // a system account of the wallet's own, or another kind
	}
	if isUniqueViolation(err) {
		return Account{}, ErrAccountExists
	}
	if err != nil {
		return Account{}, fmt.Errorf("create bank account: %w", err)
	}
	return acc, nil
}

// Floor is the least an account may hold after a posting: 0 for no
// overdraft, or a savings account's minimum balance.
type Floor struct {
	AccountID uuid.UUID
	Min       int64
}

// NoOverdraft returns a zero floor for each account.
func NoOverdraft(ids ...uuid.UUID) []Floor {
	floors := make([]Floor, len(ids))
	for i, id := range ids {
		floors[i] = Floor{AccountID: id}
	}
	return floors
}

// PostKeyed records nt once per key. Every account in it is locked first, in
// one order, so concurrent postings take turns; then it's posted, and every
// account with a floor must end at or above it. A key posted before returns
// its first transaction, with replayed set, as long as it was the same
// transaction.
func (s *Store) PostKeyed(
	ctx context.Context, key string, nt NewTransaction, floors []Floor,
) (posted Transaction, replayed bool, err error) {
	if err := checkPostings(key, nt); err != nil {
		return Transaction{}, false, err
	}
	err = s.inTx(ctx, func(q *walletdb.Queries) error {
		replayed = false
		if prior, found, err := keyedTransaction(ctx, q, key); err != nil {
			return err
		} else if found {
			posted, replayed = prior, true
			return nil
		}
		ids := postingAccounts(nt)
		for _, id := range ids {
			if _, err := q.LockAccount(ctx, id); errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("account %s: %w", id, ErrAccountNotFound)
			} else if err != nil {
				return fmt.Errorf("lock account %s: %w", id, err)
			}
			acc, err := q.GetAccount(ctx, id)
			if err != nil {
				return fmt.Errorf("get account %s: %w", id, err)
			}
			if acc.Frozen {
				return fmt.Errorf("account %s: %w", id, ErrWalletFrozen)
			}
		}
		journal, err := q.CreateKeyedTransaction(ctx, walletdb.CreateKeyedTransactionParams{
			Description:    nt.Description,
			IdempotencyKey: pgtype.Text{String: key, Valid: true},
		})
		if err != nil {
			return fmt.Errorf("insert transaction: %w", err)
		}
		posted = Transaction{Transaction: journal}
		for _, p := range nt.Postings {
			entry, err := q.CreateEntry(ctx, walletdb.CreateEntryParams{
				TransactionID: journal.ID, AccountID: p.AccountID, Direction: p.Direction,
				Amount: p.Amount, Currency: p.Currency, Memo: p.memo(),
			})
			if fk, ok := errors.AsType[*pgconn.PgError](err); ok && fk.Code == "23503" {
				var v apperr.ValidationError
				v.Add("postings", fmt.Sprintf("account %s is not in %s", p.AccountID, p.Currency))
				return v.Err()
			}
			if err != nil {
				return fmt.Errorf("insert entry: %w", err)
			}
			posted.Entries = append(posted.Entries, entry)
		}
		for _, f := range floors {
			b, err := q.GetAccountBalance(ctx, f.AccountID)
			if err != nil {
				return fmt.Errorf("balance %s: %w", f.AccountID, err)
			}
			if b.Balance < f.Min {
				return fmt.Errorf("account %s: %w", f.AccountID, ErrInsufficientFunds)
			}
		}
		return nil
	})
	// Two callers with one key, at once: the second finds the first's.
	if isUniqueViolation(err) {
		prior, found, rerr := keyedTransaction(ctx, s.q, key)
		if rerr != nil || !found {
			return Transaction{}, false, fmt.Errorf("post %s: %w", key, err)
		}
		posted, replayed, err = prior, true, nil
	}
	if err != nil {
		return Transaction{}, false, err
	}
	if replayed && !sameTransaction(posted, nt) {
		return Transaction{}, false, ErrKeyReused
	}
	return posted, replayed, nil
}

// checkPostings refuses what the database would refuse anyway, with reasons.
func checkPostings(key string, nt NewTransaction) error {
	var v apperr.ValidationError
	if key == "" || len(key) > 100 {
		v.Add("idempotency_key", "must be 1 to 100 characters long")
	}
	if nt.Description == "" || len(nt.Description) > 200 {
		v.Add("description", "must be 1 to 200 characters long")
	}
	for _, p := range nt.Postings {
		if len(p.Memo) > 200 {
			v.Add("postings", "a memo must be at most 200 characters long")
			break
		}
	}
	if len(nt.Postings) < 2 {
		v.Add("postings", "a transaction needs at least two postings")
	}
	sums := map[string]int64{}
	for _, p := range nt.Postings {
		if p.Amount <= 0 || p.Amount > math.MaxInt64/4 {
			v.Add("postings", "every amount must be positive")
			break
		}
		if p.Direction != Debit && p.Direction != Credit {
			v.Add("postings", "every posting must be a debit or a credit")
			break
		}
		if p.Direction == Debit {
			sums[p.Currency] += p.Amount
		} else {
			sums[p.Currency] -= p.Amount
		}
	}
	if err := v.Err(); err != nil {
		return err
	}
	for _, sum := range sums {
		if sum != 0 {
			return ErrUnbalanced
		}
	}
	return nil
}

// postingAccounts returns the accounts nt touches, once each, in the order
// every caller locks them: by ID, so no two postings deadlock.
func postingAccounts(nt NewTransaction) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(nt.Postings))
	for _, p := range nt.Postings {
		ids = append(ids, p.AccountID)
	}
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	return slices.Compact(ids)
}

// keyedTransaction returns the transaction posted under key, if there is one.
func keyedTransaction(ctx context.Context, q *walletdb.Queries, key string) (Transaction, bool, error) {
	t, err := q.GetTransactionByKey(ctx, pgtype.Text{String: key, Valid: true})
	if errors.Is(err, pgx.ErrNoRows) {
		return Transaction{}, false, nil
	}
	if err != nil {
		return Transaction{}, false, fmt.Errorf("get transaction by key: %w", err)
	}
	entries, err := q.ListEntriesByTransaction(ctx, t.ID)
	if err != nil {
		return Transaction{}, false, fmt.Errorf("list entries: %w", err)
	}
	return Transaction{Transaction: t, Entries: entries}, true, nil
}

// sameTransaction says whether posted is what nt asks for: a replayed key
// must be the same movement of money, or it's a caller's bug.
func sameTransaction(posted Transaction, nt NewTransaction) bool {
	if len(posted.Entries) != len(nt.Postings) {
		return false
	}
	for i, p := range nt.Postings {
		e := posted.Entries[i]
		if e.AccountID != p.AccountID || e.Direction != p.Direction || e.Amount != p.Amount || e.Currency != p.Currency {
			return false
		}
	}
	return true
}

// SetFrozen freezes or unfreezes an account. Frozen, it can't send or
// receive: not through the ledger API, and not through transfers.
func (s *Store) SetFrozen(ctx context.Context, id uuid.UUID, frozen bool) (Account, error) {
	acc, err := s.q.SetAccountFrozen(ctx, walletdb.SetAccountFrozenParams{ID: id, Frozen: frozen})
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrAccountNotFound
	}
	if err != nil {
		return Account{}, fmt.Errorf("set frozen %s: %w", id, err)
	}
	return acc, nil
}

// Activity is an account's entry, with its transaction's description.
type Activity = walletdb.ListAccountActivityRow

// Activity returns a page of an account's entries with descriptions, newest
// first. Pass 0 as before for the first page.
func (s *Store) Activity(ctx context.Context, id uuid.UUID, before int64, limit int32) ([]Activity, error) {
	if _, err := s.Account(ctx, id); err != nil {
		return nil, err
	}
	if before <= 0 {
		before = math.MaxInt64
	}
	rows, err := s.q.ListAccountActivity(ctx, walletdb.ListAccountActivityParams{
		AccountID: id, BeforeID: before, PageSize: limit,
	})
	if err != nil {
		return nil, fmt.Errorf("list activity %s: %w", id, err)
	}
	return rows, nil
}

// BalanceAt is an account's balance at a moment: from its entries before it.
func (s *Store) BalanceAt(ctx context.Context, id uuid.UUID, at time.Time) (int64, error) {
	b, err := s.q.BalanceBefore(ctx, walletdb.BalanceBeforeParams{AccountID: id, Before: at})
	if err != nil {
		return 0, fmt.Errorf("balance of %s at %s: %w", id, at, err)
	}
	return b, nil
}
