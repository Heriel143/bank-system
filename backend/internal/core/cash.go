package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/core/coredb"
	"github.com/Heriel143/bank-system/backend/internal/core/coreevents"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/audit"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Cash at the branches: tellers' tills, the branch vault, and every movement
// of cash between them and customers' accounts.
//
// Each movement is a cash transaction: a row here, then a posting in the
// ledger under the row's ID. The row is written first, as posting; then the
// ledger is asked; then the row is marked posted, or failed with the
// ledger's reason. If the ledger can't be reached, or we crash in between,
// the row stays posting, and RetryPostings asks again with the same key: the
// ledger posts each key once, so money is never lost or doubled.

// Kinds of cash transaction.
const (
	CashDeposit     = "deposit"
	CashWithdrawal  = "withdrawal"
	CashVaultToTill = "vault_to_till"
	CashTillToVault = "till_to_vault"
	CashVaultIn     = "vault_cash_in"
	CashShortage    = "till_shortage"
	CashOverage     = "till_overage"
)

// A cash transaction's status.
const (
	CashPending  = "pending_approval"
	CashPosting  = "posting"
	CashPosted   = "posted"
	CashRejected = "rejected"
	CashFailed   = "failed"
)

// retryAfter is how long a posting may stay unfinished before it's retried.
const retryAfter = 30 * time.Second

// Errors clients see.
var (
	ErrTillNotFound    = fmt.Errorf("till %w", apperr.ErrNotFound)
	ErrCashNotFound    = fmt.Errorf("cash transaction %w", apperr.ErrNotFound)
	ErrHeadOffice      = apperr.NewRule("no_branch", "only staff at a branch handle cash: head office has no till or vault")
	ErrTillOpen        = fmt.Errorf("%w: you already have an open till in this currency", apperr.ErrConflict)
	ErrNoOpenTill      = apperr.NewRule("no_open_till", "open a till in this currency first")
	ErrTillBusy        = apperr.NewRule("till_busy", "this till has cash movements waiting for approval or posting")
	ErrDailyLimit      = apperr.NewRule("daily_limit", "this would pass the account's daily withdrawal limit")
	ErrOwnApproval     = apperr.NewRule("own_approval", "someone else must approve what you started")
	ErrNotPending      = apperr.NewRule("not_pending", "this cash transaction isn't waiting for approval")
	ErrBelowMinBalance = apperr.NewRule("min_balance", "the account must keep its minimum balance")
)

// CashTransaction is a movement of cash, as the API shows it.
type CashTransaction struct {
	ID             uuid.UUID  `json:"id"`
	Kind           string     `json:"kind"`
	BranchID       uuid.UUID  `json:"branch_id"`
	AccountID      *uuid.UUID `json:"account_id,omitempty"`
	AccountNumber  string     `json:"account_number,omitempty"` // in the approvals list
	TillID         *uuid.UUID `json:"till_id,omitempty"`
	Amount         int64      `json:"amount"`
	Currency       string     `json:"currency"`
	Status         string     `json:"status"`
	Note           string     `json:"note,omitempty"`
	FailureReason  string     `json:"failure_reason,omitempty"`
	MakerStaffID   uuid.UUID  `json:"maker_staff_id"`
	CheckerStaffID *uuid.UUID `json:"checker_staff_id,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	PostedAt       *time.Time `json:"posted_at,omitempty"`
}

func toCash(c coredb.CashTransaction) CashTransaction {
	return CashTransaction{
		ID: c.ID, Kind: c.Kind, BranchID: c.BranchID, AccountID: c.AccountID, TillID: c.TillSessionID,
		Amount: c.Amount, Currency: c.Currency, Status: c.Status, Note: c.Note, FailureReason: c.FailureReason,
		MakerStaffID: c.MakerStaffID, CheckerStaffID: c.CheckerStaffID, CreatedAt: c.CreatedAt, PostedAt: c.PostedAt,
	}
}

// Till is a teller's cash drawer, as the API shows it.
type Till struct {
	ID             uuid.UUID  `json:"id"`
	TellerStaffID  uuid.UUID  `json:"teller_staff_id"`
	BranchID       uuid.UUID  `json:"branch_id"`
	Currency       string     `json:"currency"`
	Status         string     `json:"status"`
	Balance        *int64     `json:"balance,omitempty"` // what the ledger says is in it
	OpenedAt       time.Time  `json:"opened_at"`
	CountedAmount  *int64     `json:"counted_amount,omitempty"`
	ExpectedAmount *int64     `json:"expected_amount,omitempty"`
	Variance       *int64     `json:"variance,omitempty"` // counted - expected
	ClosedAt       *time.Time `json:"closed_at,omitempty"`
}

func toTill(t coredb.TillSession) Till {
	return Till{
		ID: t.ID, TellerStaffID: t.TellerStaffID, BranchID: t.BranchID, Currency: t.Currency, Status: t.Status,
		OpenedAt: t.OpenedAt, CountedAmount: t.CountedAmount, ExpectedAmount: t.ExpectedAmount,
		Variance: t.Variance, ClosedAt: t.ClosedAt,
	}
}

// Vault is a branch's cash in one currency.
type Vault struct {
	BranchID uuid.UUID `json:"branch_id"`
	Currency string    `json:"currency"`
	Balance  int64     `json:"balance"`
}

// cashAccounts remembers ledger cash accounts by name: they never change.
type cashAccounts struct {
	mu  sync.Mutex
	ids map[string]uuid.UUID
}

// cashAccount returns the ledger's cash account with name and currency,
// opening it the first time.
func (s *Service) cashAccount(ctx context.Context, name, currency string) (uuid.UUID, error) {
	key := name + "/" + currency
	s.cash.mu.Lock()
	id, ok := s.cash.ids[key]
	s.cash.mu.Unlock()
	if ok {
		return id, nil
	}
	id, err := s.ledger.OpenCashAccount(ctx, name, currency)
	if err != nil {
		return uuid.Nil, err
	}
	s.cash.mu.Lock()
	if s.cash.ids == nil {
		s.cash.ids = map[string]uuid.UUID{}
	}
	s.cash.ids[key] = id
	s.cash.mu.Unlock()
	return id, nil
}

// vault returns a branch's vault in a currency, opening it the first time.
func (s *Service) vault(ctx context.Context, branch uuid.UUID, currency string) (coredb.Vault, error) {
	v, err := s.q.GetVault(ctx, coredb.GetVaultParams{BranchID: branch, Currency: currency})
	if err == nil {
		return v, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return coredb.Vault{}, fmt.Errorf("get vault: %w", err)
	}
	ledgerID, err := s.cashAccount(ctx, "vault:"+branch.String(), currency)
	if err != nil {
		return coredb.Vault{}, err
	}
	err = s.q.InsertVault(ctx, coredb.InsertVaultParams{BranchID: branch, Currency: currency, LedgerAccountID: ledgerID})
	if err != nil {
		return coredb.Vault{}, fmt.Errorf("insert vault: %w", err)
	}
	return s.q.GetVault(ctx, coredb.GetVaultParams{BranchID: branch, Currency: currency})
}

// checkCurrency says whether the bank holds currency.
func (s *Service) checkCurrency(ctx context.Context, currency string) (coredb.Currency, error) {
	c, err := s.q.GetCurrency(ctx, currency)
	if errors.Is(err, pgx.ErrNoRows) {
		var v apperr.ValidationError
		v.Add("currency", "the bank doesn't hold this currency")
		return coredb.Currency{}, v.Err()
	}
	if err != nil {
		return coredb.Currency{}, fmt.Errorf("get currency: %w", err)
	}
	return c, nil
}

func checkAmount(amount int64, note string) error {
	var v apperr.ValidationError
	if amount <= 0 {
		v.Add("amount", "must be more than zero, in minor units")
	}
	if len([]rune(note)) > 500 {
		v.Add("note", "must be at most 500 characters long")
	}
	return v.Err()
}

// branchOf returns the branch of staff who handle cash.
func branchOf(staff authn.User) (uuid.UUID, error) {
	if staff.BranchID == nil {
		return uuid.Nil, ErrHeadOffice
	}
	return *staff.BranchID, nil
}

// OpenTill opens a till for a teller, empty, in a currency. Cash comes into
// it from customers' deposits, and from the vault, as a float a manager approves.
func (s *Service) OpenTill(ctx context.Context, teller authn.User, currency string) (Till, error) {
	branch, err := branchOf(teller)
	if err != nil {
		return Till{}, err
	}
	if _, err := s.checkCurrency(ctx, currency); err != nil {
		return Till{}, err
	}
	if open, err := s.q.OpenTills(ctx, teller.ID); err != nil {
		return Till{}, fmt.Errorf("open tills: %w", err)
	} else {
		for _, t := range open {
			if t.Currency == currency {
				return Till{}, ErrTillOpen
			}
		}
	}
	ledgerID, err := s.ledger.OpenCashAccount(ctx, "till:"+uuid.NewString(), currency)
	if err != nil {
		return Till{}, err
	}
	var till coredb.TillSession
	err = s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		till, err = q.CreateTill(ctx, coredb.CreateTillParams{
			TellerStaffID: teller.ID, BranchID: branch, Currency: currency, LedgerAccountID: ledgerID,
		})
		if uniqueViolation(err) != "" {
			return ErrTillOpen
		}
		if err != nil {
			return fmt.Errorf("create till: %w", err)
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor: teller.ID.String(), Action: "till.open", Target: till.ID.String(),
			Details: map[string]any{"branch_id": branch, "currency": currency},
		})
	})
	if err != nil {
		return Till{}, err
	}
	zero := int64(0)
	t := toTill(till)
	t.Balance = &zero
	return t, nil
}

// MyTills returns a teller's open tills, with what each holds.
func (s *Service) MyTills(ctx context.Context, teller authn.User) ([]Till, error) {
	rows, err := s.q.OpenTills(ctx, teller.ID)
	if err != nil {
		return nil, fmt.Errorf("open tills: %w", err)
	}
	tills := make([]Till, len(rows))
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		tills[i], ids[i] = toTill(r), r.LedgerAccountID
	}
	if len(ids) > 0 {
		balances, err := s.ledger.Balances(ctx, ids...)
		if err != nil {
			return nil, err
		}
		for i := range tills {
			b := balances[ids[i]]
			tills[i].Balance = &b
		}
	}
	return tills, nil
}

// ClosedTills returns tills closed in the last 30 days, newest first, with
// their count and variance: a teller sees their own; a branch manager or an
// admin sees their branch's, or every branch's from head office.
func (s *Service) ClosedTills(ctx context.Context, staff authn.User) ([]Till, error) {
	p := coredb.ClosedTillsParams{BranchID: staff.BranchID}
	if !authn.HasAnyRole(staff, authn.RoleBranchManager, authn.RoleAdmin) {
		p.TellerStaffID = &staff.ID
	}
	rows, err := s.q.ClosedTills(ctx, p)
	if err != nil {
		return nil, fmt.Errorf("closed tills: %w", err)
	}
	tills := make([]Till, len(rows))
	for i, r := range rows {
		tills[i] = toTill(r)
	}
	return tills, nil
}

// myOpenTill returns the teller's open till in currency.
func (s *Service) myOpenTill(ctx context.Context, q *coredb.Queries, teller authn.User, currency string) (coredb.TillSession, error) {
	open, err := q.OpenTills(ctx, teller.ID)
	if err != nil {
		return coredb.TillSession{}, fmt.Errorf("open tills: %w", err)
	}
	for _, t := range open {
		if t.Currency == currency {
			return t, nil
		}
	}
	return coredb.TillSession{}, ErrNoOpenTill
}

// CashRequest is what a teller enters at the counter.
type CashRequest struct {
	AccountID uuid.UUID
	Amount    int64
	Note      string
}

// Deposit takes a customer's cash into their account, through the teller's
// till in the account's currency.
func (s *Service) Deposit(ctx context.Context, teller authn.User, r CashRequest) (CashTransaction, error) {
	return s.counter(ctx, teller, CashDeposit, r)
}

// Withdraw pays cash out of a customer's account, through the teller's till.
// A large amount waits for a branch manager's approval.
func (s *Service) Withdraw(ctx context.Context, teller authn.User, r CashRequest) (CashTransaction, error) {
	return s.counter(ctx, teller, CashWithdrawal, r)
}

func (s *Service) counter(ctx context.Context, teller authn.User, kind string, r CashRequest) (CashTransaction, error) {
	if _, err := branchOf(teller); err != nil {
		return CashTransaction{}, err
	}
	if err := checkAmount(r.Amount, r.Note); err != nil {
		return CashTransaction{}, err
	}
	var ct coredb.CashTransaction
	err := s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		// The account's row, locked: its withdrawals take turns, so the daily
		// limit counts every one of them.
		a, err := q.GetAccountForUpdate(ctx, r.AccountID)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !canSee(teller, a.BranchID)) {
			return ErrAccountNotFound
		}
		if err != nil {
			return fmt.Errorf("lock account: %w", err)
		}
		if a.Status != AccountActive {
			return ErrAccountNotActive
		}
		c, err := q.GetCustomer(ctx, a.CustomerID)
		if err != nil {
			return fmt.Errorf("get customer: %w", err)
		}
		if c.Status != StatusActive {
			return &apperr.RuleError{Code: "customer_not_active", Message: "the customer is " + c.Status + ": no cash can move"}
		}
		till, err := s.myOpenTill(ctx, q, teller, a.Currency)
		if err != nil {
			return err
		}
		status := CashPosting
		if kind == CashWithdrawal {
			product, err := q.GetProduct(ctx, a.ProductID)
			if err != nil {
				return fmt.Errorf("get product: %w", err)
			}
			today, err := cashToday(ctx, q, a.ID)
			if err != nil {
				return err
			}
			if today+r.Amount > product.DailyWithdrawalLimit {
				return ErrDailyLimit
			}
			// A first look at the balance, for a clear answer now; the
			// ledger checks it again, under its locks, when it posts.
			b, err := s.ledger.Balances(ctx, a.LedgerAccountID)
			if err != nil {
				return err
			}
			if b[a.LedgerAccountID]-r.Amount < product.MinBalance {
				if b[a.LedgerAccountID] < r.Amount {
					return ErrInsufficientFunds
				}
				return ErrBelowMinBalance
			}
			cur, err := q.GetCurrency(ctx, a.Currency)
			if err != nil {
				return fmt.Errorf("get currency: %w", err)
			}
			if r.Amount > cur.ApprovalThreshold {
				status = CashPending
			}
		}
		ct, err = q.InsertCashTransaction(ctx, coredb.InsertCashTransactionParams{
			Kind: kind, BranchID: till.BranchID, AccountID: &a.ID, TillSessionID: &till.ID,
			Amount: r.Amount, Currency: a.Currency, Status: status, Note: strings.TrimSpace(r.Note),
			MakerStaffID: teller.ID,
		})
		if err != nil {
			return fmt.Errorf("insert cash transaction: %w", err)
		}
		// The customer came to the counter: not dormant.
		if err := q.TouchAccount(ctx, a.ID); err != nil {
			return fmt.Errorf("touch account: %w", err)
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor: teller.ID.String(), Action: "cash." + kind, Target: a.ID.String(),
			Details: map[string]any{"cash_transaction_id": ct.ID, "amount": r.Amount, "currency": a.Currency, "status": status},
		})
	})
	if err != nil {
		return CashTransaction{}, err
	}
	if ct.Status == CashPending {
		return toCash(ct), nil
	}
	return s.post(ctx, ct)
}

// RequestFloat asks for cash from the vault into the teller's till. A
// branch manager approves it.
func (s *Service) RequestFloat(ctx context.Context, teller authn.User, currency string, amount int64, note string) (CashTransaction, error) {
	return s.tillTransfer(ctx, teller, CashVaultToTill, currency, amount, note)
}

// ReturnCash asks to move cash from the teller's till back to the vault.
func (s *Service) ReturnCash(ctx context.Context, teller authn.User, currency string, amount int64, note string) (CashTransaction, error) {
	return s.tillTransfer(ctx, teller, CashTillToVault, currency, amount, note)
}

func (s *Service) tillTransfer(
	ctx context.Context, teller authn.User, kind, currency string, amount int64, note string,
) (CashTransaction, error) {
	if _, err := branchOf(teller); err != nil {
		return CashTransaction{}, err
	}
	if err := checkAmount(amount, note); err != nil {
		return CashTransaction{}, err
	}
	var ct coredb.CashTransaction
	err := s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		till, err := s.myOpenTill(ctx, q, teller, currency)
		if err != nil {
			return err
		}
		ct, err = q.InsertCashTransaction(ctx, coredb.InsertCashTransactionParams{
			Kind: kind, BranchID: till.BranchID, TillSessionID: &till.ID, Amount: amount,
			Currency: currency, Status: CashPending, Note: strings.TrimSpace(note), MakerStaffID: teller.ID,
		})
		if err != nil {
			return fmt.Errorf("insert cash transaction: %w", err)
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor: teller.ID.String(), Action: "cash." + kind, Target: till.ID.String(),
			Details: map[string]any{"cash_transaction_id": ct.ID, "amount": amount, "currency": currency},
		})
	})
	if err != nil {
		return CashTransaction{}, err
	}
	return toCash(ct), nil
}

// VaultCashIn records a delivery of cash into a branch's vault, from the
// bank's cash supply. Branch managers record their own branch's; admins,
// any branch's.
func (s *Service) VaultCashIn(
	ctx context.Context, staff authn.User, branch uuid.UUID, currency string, amount int64, note string,
) (CashTransaction, error) {
	if !canSee(staff, branch) {
		return CashTransaction{}, ErrBranchNotFound
	}
	if err := checkAmount(amount, note); err != nil {
		return CashTransaction{}, err
	}
	if _, err := s.checkCurrency(ctx, currency); err != nil {
		return CashTransaction{}, err
	}
	if _, err := s.q.GetBranch(ctx, branch); errors.Is(err, pgx.ErrNoRows) {
		return CashTransaction{}, ErrBranchNotFound
	} else if err != nil {
		return CashTransaction{}, fmt.Errorf("get branch: %w", err)
	}
	var ct coredb.CashTransaction
	err := s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		var err error
		ct, err = q.InsertCashTransaction(ctx, coredb.InsertCashTransactionParams{
			Kind: CashVaultIn, BranchID: branch, Amount: amount, Currency: currency, Status: CashPosting,
			Note: strings.TrimSpace(note), MakerStaffID: staff.ID,
		})
		if err != nil {
			return fmt.Errorf("insert cash transaction: %w", err)
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor: staff.ID.String(), Action: "cash.vault_cash_in", Target: branch.String(),
			Details: map[string]any{"cash_transaction_id": ct.ID, "amount": amount, "currency": currency},
		})
	})
	if err != nil {
		return CashTransaction{}, err
	}
	return s.post(ctx, ct)
}

// Vaults returns the vaults staff may see, with what each holds.
func (s *Service) Vaults(ctx context.Context, staff authn.User) ([]Vault, error) {
	rows, err := s.q.ListVaults(ctx, staff.BranchID)
	if err != nil {
		return nil, fmt.Errorf("list vaults: %w", err)
	}
	vaults := make([]Vault, len(rows))
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		vaults[i], ids[i] = Vault{BranchID: r.BranchID, Currency: r.Currency}, r.LedgerAccountID
	}
	if len(ids) > 0 {
		balances, err := s.ledger.Balances(ctx, ids...)
		if err != nil {
			return nil, err
		}
		for i := range vaults {
			vaults[i].Balance = balances[ids[i]]
		}
	}
	return vaults, nil
}

// PendingApprovals returns what waits for a manager at staff's branch, or at
// every branch for head office.
func (s *Service) PendingApprovals(ctx context.Context, staff authn.User) ([]CashTransaction, error) {
	rows, err := s.q.PendingApprovals(ctx, staff.BranchID)
	if err != nil {
		return nil, fmt.Errorf("pending approvals: %w", err)
	}
	list := make([]CashTransaction, len(rows))
	for i, r := range rows {
		list[i] = toCash(r.CashTransaction)
		if r.AccountNumber != nil {
			list[i].AccountNumber = *r.AccountNumber
		}
	}
	return list, nil
}

// Approve lets a waiting cash transaction go ahead, for a branch manager at
// its branch who didn't start it: the checker is never the maker.
func (s *Service) Approve(ctx context.Context, manager authn.User, id uuid.UUID) (CashTransaction, error) {
	ct, err := s.decide(ctx, manager, id, CashPosting, "")
	if err != nil {
		return CashTransaction{}, err
	}
	return s.post(ctx, ct)
}

// Reject stops a waiting cash transaction, for a reason.
func (s *Service) Reject(ctx context.Context, manager authn.User, id uuid.UUID, reason string) (CashTransaction, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" || len([]rune(reason)) > 500 {
		var v apperr.ValidationError
		v.Add("reason", "is required, and at most 500 characters long")
		return CashTransaction{}, v.Err()
	}
	ct, err := s.decide(ctx, manager, id, CashRejected, reason)
	if err != nil {
		return CashTransaction{}, err
	}
	return toCash(ct), nil
}

func (s *Service) decide(
	ctx context.Context, manager authn.User, id uuid.UUID, to, reason string,
) (coredb.CashTransaction, error) {
	var ct coredb.CashTransaction
	err := s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		pending, err := q.GetCashTransactionForUpdate(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !canSee(manager, pending.BranchID)) {
			return ErrCashNotFound
		}
		if err != nil {
			return fmt.Errorf("lock cash transaction: %w", err)
		}
		if pending.Status != CashPending {
			return ErrNotPending
		}
		if pending.MakerStaffID == manager.ID {
			return ErrOwnApproval
		}
		// Things may have changed while it waited: no cash for an account
		// frozen since, or a customer suspended since.
		if to == CashPosting && pending.AccountID != nil {
			a, err := q.GetAccount(ctx, *pending.AccountID)
			if err != nil {
				return fmt.Errorf("get account: %w", err)
			}
			if a.Status != AccountActive {
				return ErrAccountNotActive
			}
			if c, err := q.GetCustomer(ctx, a.CustomerID); err != nil {
				return fmt.Errorf("get customer: %w", err)
			} else if c.Status != StatusActive {
				return &apperr.RuleError{Code: "customer_not_active", Message: "the customer is " + c.Status + ": no cash can move"}
			}
		}
		ct, err = q.DecideCashTransaction(ctx, coredb.DecideCashTransactionParams{
			ID: id, Status: to, CheckerStaffID: &manager.ID,
		})
		if err != nil {
			return fmt.Errorf("decide: %w", err)
		}
		action := "cash.approve"
		if to == CashRejected {
			action = "cash.reject"
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor: manager.ID.String(), Action: action, Target: id.String(),
			Details: map[string]any{"kind": ct.Kind, "amount": ct.Amount, "currency": ct.Currency, "reason": reason},
		})
	})
	return ct, err
}

// CloseTill ends a teller's shift. The teller counts the cash; the ledger
// says what should be there; any difference is posted as a shortage or an
// overage, and the counted cash goes back to the vault, so the till ends empty.
func (s *Service) CloseTill(ctx context.Context, teller authn.User, id uuid.UUID, counted int64) (Till, error) {
	if counted < 0 {
		var v apperr.ValidationError
		v.Add("counted_amount", "must not be negative")
		return Till{}, v.Err()
	}
	var closed coredb.TillSession
	var moves []coredb.CashTransaction
	err := s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		till, err := q.GetTillForUpdate(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && till.TellerStaffID != teller.ID) {
			return ErrTillNotFound
		}
		if err != nil {
			return fmt.Errorf("lock till: %w", err)
		}
		if till.Status != "open" {
			return &apperr.RuleError{Code: "till_closed", Message: "this till is already closed"}
		}
		if n, err := q.UnfinishedForTill(ctx, &till.ID); err != nil {
			return fmt.Errorf("unfinished: %w", err)
		} else if n > 0 {
			return ErrTillBusy
		}
		b, err := s.ledger.Balances(ctx, till.LedgerAccountID)
		if err != nil {
			return err
		}
		expected := b[till.LedgerAccountID]
		variance := counted - expected
		insert := func(kind string, amount int64) error {
			ct, err := q.InsertCashTransaction(ctx, coredb.InsertCashTransactionParams{
				Kind: kind, BranchID: till.BranchID, TillSessionID: &till.ID, Amount: amount,
				Currency: till.Currency, Status: CashPosting, Note: "till closing", MakerStaffID: teller.ID,
			})
			moves = append(moves, ct)
			return err
		}
		switch {
		case variance < 0:
			err = insert(CashShortage, -variance)
		case variance > 0:
			err = insert(CashOverage, variance)
		}
		if err == nil && counted > 0 {
			err = insert(CashTillToVault, counted)
		}
		if err != nil {
			return fmt.Errorf("insert cash transaction: %w", err)
		}
		closed, err = q.CloseTill(ctx, coredb.CloseTillParams{
			ID: till.ID, CountedAmount: &counted, ExpectedAmount: &expected, Variance: &variance,
		})
		if err != nil {
			return fmt.Errorf("close till: %w", err)
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor: teller.ID.String(), Action: "till.close", Target: till.ID.String(),
			Details: map[string]any{"counted": counted, "expected": expected, "variance": variance, "currency": till.Currency},
		})
	})
	if err != nil {
		return Till{}, err
	}
	// The difference first, then the cash back: in that order, the till
	// holds exactly what was counted when it goes back.
	for _, m := range moves {
		if _, err := s.post(ctx, m); err != nil {
			slog.ErrorContext(ctx, "till closing posting failed", "cash_transaction_id", m.ID, "err", err)
		}
	}
	zero := int64(0)
	t := toTill(closed)
	t.Balance = &zero
	return t, nil
}

// legs says where a cash transaction's money goes: the account debited, the
// one credited, and the floors that must hold.
func (s *Service) legs(ctx context.Context, ct coredb.CashTransaction) (Posting, error) {
	p := Posting{Key: ct.ID.String(), Amount: ct.Amount, Currency: ct.Currency, Floors: map[uuid.UUID]int64{}}
	branch, err := s.q.GetBranch(ctx, ct.BranchID)
	if err != nil {
		return Posting{}, fmt.Errorf("get branch: %w", err)
	}
	var till coredb.TillSession
	if ct.TillSessionID != nil {
		if till, err = s.q.GetTill(ctx, *ct.TillSessionID); err != nil {
			return Posting{}, fmt.Errorf("get till: %w", err)
		}
	}
	vault := func() (uuid.UUID, error) {
		v, err := s.vault(ctx, ct.BranchID, ct.Currency)
		return v.LedgerAccountID, err
	}
	switch ct.Kind {
	case CashDeposit, CashWithdrawal:
		a, err := s.q.GetAccount(ctx, *ct.AccountID)
		if err != nil {
			return Posting{}, fmt.Errorf("get account: %w", err)
		}
		if ct.Kind == CashDeposit {
			p.Description = "Cash deposit at " + branch.Name
			p.Debit, p.Credit = till.LedgerAccountID, a.LedgerAccountID
		} else {
			product, err := s.q.GetProduct(ctx, a.ProductID)
			if err != nil {
				return Posting{}, fmt.Errorf("get product: %w", err)
			}
			p.Description = "Cash withdrawal at " + branch.Name
			p.Debit, p.Credit = a.LedgerAccountID, till.LedgerAccountID
			p.Floors[a.LedgerAccountID] = product.MinBalance
			p.Floors[till.LedgerAccountID] = 0
		}
	case CashVaultToTill:
		v, err := vault()
		if err != nil {
			return Posting{}, err
		}
		p.Description = "Float to a till at " + branch.Name
		p.Debit, p.Credit = till.LedgerAccountID, v
		p.Floors[v] = 0
	case CashTillToVault:
		v, err := vault()
		if err != nil {
			return Posting{}, err
		}
		p.Description = "Cash back to the vault at " + branch.Name
		p.Debit, p.Credit = v, till.LedgerAccountID
		p.Floors[till.LedgerAccountID] = 0
	case CashVaultIn:
		v, err := vault()
		if err != nil {
			return Posting{}, err
		}
		supply, err := s.cashAccount(ctx, "cash_supply", ct.Currency)
		if err != nil {
			return Posting{}, err
		}
		p.Description = "Cash delivery to the vault at " + branch.Name
		p.Debit, p.Credit = v, supply
	case CashShortage, CashOverage:
		diff, err := s.cashAccount(ctx, "cash_difference:"+ct.BranchID.String(), ct.Currency)
		if err != nil {
			return Posting{}, err
		}
		if ct.Kind == CashShortage {
			p.Description = "Till shortage at " + branch.Name
			p.Debit, p.Credit = diff, till.LedgerAccountID
		} else {
			p.Description = "Till overage at " + branch.Name
			p.Debit, p.Credit = till.LedgerAccountID, diff
		}
	default:
		return Posting{}, fmt.Errorf("cash transaction %s: unknown kind %q", ct.ID, ct.Kind)
	}
	return p, nil
}

// post sends a cash transaction to the ledger, and records the answer. A
// refusal fails it, and comes back as the error; a ledger out of reach
// leaves it posting, for RetryPostings, and isn't an error to the caller.
func (s *Service) post(ctx context.Context, ct coredb.CashTransaction) (CashTransaction, error) {
	p, err := s.legs(ctx, ct)
	if err != nil {
		return CashTransaction{}, err
	}
	ledgerTx, postErr := s.ledger.Post(ctx, p)
	if postErr != nil && !isFinal(postErr) {
		slog.WarnContext(ctx, "posting will be retried", "cash_transaction_id", ct.ID, "err", postErr)
		return toCash(ct), nil
	}
	var done coredb.CashTransaction
	err = s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		var err error
		if postErr != nil {
			done, err = q.MarkCashFailed(ctx, coredb.MarkCashFailedParams{ID: ct.ID, FailureReason: reason(postErr)})
		} else {
			done, err = q.MarkCashPosted(ctx, coredb.MarkCashPostedParams{ID: ct.ID, LedgerTxID: &ledgerTx})
		}
		if errors.Is(err, pgx.ErrNoRows) {
			// Someone else, a retry, finished it first.
			done, err = q.GetCashTransaction(ctx, ct.ID)
			return err
		}
		if err != nil || postErr != nil {
			return err
		}
		return s.cashEvent(ctx, q, done)
	})
	if err != nil {
		return CashTransaction{}, err
	}
	if postErr != nil {
		return toCash(done), postErr
	}
	return toCash(done), nil
}

// reason is what a failed cash transaction says about why.
func reason(err error) string {
	if rule, ok := errors.AsType[*apperr.RuleError](err); ok {
		return rule.Code
	}
	return err.Error()
}

// cashEvent tells the customer about cash in or out of their account.
func (s *Service) cashEvent(ctx context.Context, q *coredb.Queries, ct coredb.CashTransaction) error {
	if ct.Kind != CashDeposit && ct.Kind != CashWithdrawal {
		return nil
	}
	a, err := q.GetAccount(ctx, *ct.AccountID)
	if err != nil {
		return fmt.Errorf("get account: %w", err)
	}
	c, err := q.GetCustomer(ctx, a.CustomerID)
	if err != nil {
		return fmt.Errorf("get customer: %w", err)
	}
	product, err := q.GetProduct(ctx, a.ProductID)
	if err != nil {
		return fmt.Errorf("get product: %w", err)
	}
	branch, err := q.GetBranch(ctx, ct.BranchID)
	if err != nil {
		return fmt.Errorf("get branch: %w", err)
	}
	typ := coreevents.CashDeposited
	if ct.Kind == CashWithdrawal {
		typ = coreevents.CashWithdrawn
	}
	return enqueue(ctx, q, typ, a.ID, coreevents.Cash{
		TransactionID: ct.ID,
		Account: coreevents.Account{
			ID: a.ID, Number: a.AccountNumber, CustomerID: c.ID, UserID: c.UserID,
			FirstName: c.FirstName, ProductName: product.Name, Currency: a.Currency,
		},
		Amount:     ct.Amount,
		BranchName: branch.Name,
	})
}

// RetryPostings finishes cash transactions left posting: by a crash, or a
// ledger out of reach. The ledger posts each key once, so a retry of one
// that did post just learns its answer. It returns how many it finished.
func (s *Service) RetryPostings(ctx context.Context) (int, error) {
	stuck, err := s.q.StuckPostings(ctx, s.Now().Add(-retryAfter))
	if err != nil {
		return 0, fmt.Errorf("stuck postings: %w", err)
	}
	done, err := s.retryTransfers(ctx)
	if err != nil {
		return done, err
	}
	codes, err := s.retryWithdrawals(ctx)
	done += codes
	if err != nil {
		return done, err
	}
	// Cash codes not used in time give their money back, within seconds:
	// every replica may try, and each code is taken by one.
	if expired, err := s.ExpireCodes(ctx, s.Now()); err != nil {
		return done, err
	} else {
		done += expired["expired"]
	}
	payments, err := s.retryPayments(ctx)
	done += payments
	if err != nil {
		return done, err
	}
	charges, err := s.retryCharges(ctx)
	done += charges
	if err != nil {
		return done, err
	}
	loans, err := s.retryLoanPostings(ctx)
	done += loans
	if err != nil {
		return done, err
	}
	cards, err := s.retryCardPayments(ctx)
	done += cards
	if err != nil {
		return done, err
	}
	for _, ct := range stuck {
		got, err := s.post(ctx, ct)
		if err != nil && !isFinal(err) {
			return done, err
		}
		if got.Status != CashPosting {
			done++
		}
	}
	return done, nil
}

// TillTransactions returns a till's cash movements, for its teller or their
// branch's managers.
func (s *Service) TillTransactions(ctx context.Context, staff authn.User, id uuid.UUID) ([]CashTransaction, error) {
	till, err := s.q.GetTill(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && till.TellerStaffID != staff.ID && !canSee(staff, till.BranchID)) {
		return nil, ErrTillNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get till: %w", err)
	}
	rows, err := s.q.ListTillTransactions(ctx, &till.ID)
	if err != nil {
		return nil, fmt.Errorf("till transactions: %w", err)
	}
	list := make([]CashTransaction, len(rows))
	for i, r := range rows {
		list[i] = toCash(r)
	}
	return list, nil
}

// Dashboard is what the staff portal's home page shows.
type Dashboard struct {
	KYCWaiting       int64 `json:"kyc_waiting"`
	ApprovalsWaiting int64 `json:"approvals_waiting"`
	ActiveCustomers  int64 `json:"active_customers"`
	OpenAccounts     int64 `json:"open_accounts"`
	OpenTills        int64 `json:"open_tills"`
}

// Dashboard returns the counts for staff's branch, or every branch.
func (s *Service) Dashboard(ctx context.Context, staff authn.User) (Dashboard, error) {
	d, err := s.q.Dashboard(ctx, staff.BranchID)
	if err != nil {
		return Dashboard{}, fmt.Errorf("dashboard: %w", err)
	}
	return Dashboard{
		KYCWaiting: d.KycWaiting, ApprovalsWaiting: d.ApprovalsWaiting, ActiveCustomers: d.ActiveCustomers,
		OpenAccounts: d.OpenAccounts, OpenTills: d.OpenTills,
	}, nil
}
