package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/core/coredb"
	"github.com/Heriel143/bank-system/backend/internal/core/coreevents"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/audit"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// An account's status.
const (
	AccountActive  = "active"
	AccountFrozen  = "frozen"
	AccountDormant = "dormant" // from Phase 3: no activity for a long time
	AccountClosed  = "closed"
)

// Errors clients see.
var (
	ErrAccountNotFound   = fmt.Errorf("account %w", apperr.ErrNotFound)
	ErrProductNotFound   = fmt.Errorf("product %w", apperr.ErrNotFound)
	ErrNotActive         = apperr.NewRule("customer_not_active", "the customer must pass KYC before opening an account")
	ErrAlreadyHasProduct = fmt.Errorf("%w: the customer already has an open account of this kind", apperr.ErrConflict)
	ErrAccountNotActive  = apperr.NewRule("account_not_active", "this account is frozen or closed")
	ErrBalanceNotZero    = apperr.NewRule("balance_not_zero", "an account can only close with a zero balance")
)

// Product is a kind of account, as the API shows it.
type Product struct {
	ID                   uuid.UUID `json:"id"`
	Code                 string    `json:"code"`
	Name                 string    `json:"name"`
	Type                 string    `json:"type"` // savings or current
	Currency             string    `json:"currency"`
	MinBalance           int64     `json:"min_balance"`
	DailyWithdrawalLimit int64     `json:"daily_withdrawal_limit"`
	DailyTransferLimit   int64     `json:"daily_transfer_limit"`
	MonthlyFee           int64     `json:"monthly_fee"`
	TransferFee          int64     `json:"transfer_fee"` // to another customer; free between one's own accounts
	TipsFee              *int64    `json:"tips_fee"`     // to another bank or wallet; null: not offered
	BillFee              *int64    `json:"bill_fee"`     // to pay a bill; null: not offered
	CashFee              *int64    `json:"cash_fee"`     // cash at an agent or ATM, without a card; null: not offered
	CardFee              *int64    `json:"card_fee"`     // a physical card; null: no cards on this product
	InterestRateBps      int32     `json:"interest_rate_bps"`
}

func toProduct(p coredb.AccountProduct) Product {
	return Product{
		ID: p.ID, Code: p.Code, Name: p.Name, Type: p.Type, Currency: p.Currency,
		MinBalance: p.MinBalance, DailyWithdrawalLimit: p.DailyWithdrawalLimit, DailyTransferLimit: p.DailyTransferLimit,
		MonthlyFee: p.MonthlyFee, TransferFee: p.TransferFee, TipsFee: p.TipsFee, BillFee: p.BillFee, CashFee: p.CashFee, CardFee: p.CardFee,
		InterestRateBps: p.InterestRateBps,
	}
}

// Account is a customer's account, as the API shows it, with its balance
// from the ledger when it was asked for.
type Account struct {
	ID            uuid.UUID  `json:"id"`
	AccountNumber string     `json:"account_number"`
	CustomerID    uuid.UUID  `json:"customer_id"`
	Product       Product    `json:"product"`
	BranchID      uuid.UUID  `json:"branch_id"`
	Currency      string     `json:"currency"`
	Status        string     `json:"status"`
	Balance       *int64     `json:"balance,omitempty"`
	OpenedChannel string     `json:"opened_channel"` // app or branch
	OpenedAt      time.Time  `json:"opened_at"`
	ClosedAt      *time.Time `json:"closed_at,omitempty"`

	ledgerID uuid.UUID
}

func toAccount(a coredb.Account, p coredb.AccountProduct) Account {
	return Account{
		ID: a.ID, AccountNumber: a.AccountNumber, CustomerID: a.CustomerID, Product: toProduct(p),
		BranchID: a.BranchID, Currency: a.Currency, Status: a.Status, OpenedChannel: a.OpenedChannel,
		OpenedAt: a.OpenedAt, ClosedAt: a.ClosedAt, ledgerID: a.LedgerAccountID,
	}
}

// AccountNumber writes an account's number: the branch's three digits, nine
// of sequence, and a Luhn check digit, so a mistyped digit is caught.
func AccountNumber(branch int32, seq int64) string {
	body := fmt.Sprintf("%03d%09d", branch, seq)
	return body + string(rune('0'+luhn(body)))
}

// ValidAccountNumber checks the shape and check digit of an account number.
func ValidAccountNumber(n string) bool {
	if len(n) != 13 || strings.Trim(n, "0123456789") != "" {
		return false
	}
	return int(n[12]-'0') == luhn(n[:12])
}

// luhn is the check digit for digits: double every second digit from the
// right, add the digits up, and make the total a multiple of ten.
func luhn(digits string) int {
	sum := 0
	for i := len(digits) - 1; i >= 0; i-- {
		d := int(digits[i] - '0')
		if (len(digits)-1-i)%2 == 0 {
			if d *= 2; d > 9 {
				d -= 9
			}
		}
		sum += d
	}
	return (10 - sum%10) % 10
}

// Products returns the kinds of account a customer can open.
func (s *Service) Products(ctx context.Context) ([]Product, error) {
	rows, err := s.q.ListProducts(ctx)
	if err != nil {
		return nil, fmt.Errorf("list products: %w", err)
	}
	products := make([]Product, len(rows))
	for i, r := range rows {
		products[i] = toProduct(r)
	}
	return products, nil
}

// opener is who opens an account, and where.
type opener struct {
	id      uuid.UUID
	channel string // app or branch
}

// OpenMyAccount opens an account of a product for the user, in the app, at
// their home branch.
func (s *Service) OpenMyAccount(ctx context.Context, userID, productID uuid.UUID) (Account, error) {
	c, err := s.MyProfile(ctx, userID)
	if err != nil {
		return Account{}, err
	}
	return s.openAccount(ctx, opener{userID, "app"}, c.ID, productID, nil)
}

// OpenAccountFor opens an account for a customer staff may see, at the branch.
func (s *Service) OpenAccountFor(ctx context.Context, staff authn.User, customerID, productID uuid.UUID) (Account, error) {
	if _, err := s.CustomerForStaff(ctx, staff, customerID); err != nil {
		return Account{}, err
	}
	return s.openAccount(ctx, opener{staff.ID, "branch"}, customerID, productID, &staff)
}

func (s *Service) openAccount(
	ctx context.Context, by opener, customerID, productID uuid.UUID, staff *authn.User,
) (Account, error) {
	product, err := s.q.GetProduct(ctx, productID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && product.Status != "active") {
		return Account{}, ErrProductNotFound
	}
	if err != nil {
		return Account{}, fmt.Errorf("get product: %w", err)
	}
	var created coredb.Account
	err = s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		// The customer's row, locked: two openings at once take turns, so
		// neither misses the other.
		c, err := q.GetCustomerForUpdate(ctx, customerID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrCustomerNotFound
		}
		if err != nil {
			return fmt.Errorf("lock customer: %w", err)
		}
		if c.Status != StatusActive {
			return ErrNotActive
		}
		existing, err := q.ListAccountsByCustomer(ctx, c.ID)
		if err != nil {
			return fmt.Errorf("list accounts: %w", err)
		}
		for _, a := range existing {
			if a.ProductID == product.ID && a.Status != AccountClosed {
				return ErrAlreadyHasProduct
			}
		}
		branch, err := q.GetBranch(ctx, c.HomeBranchID)
		if err != nil {
			return fmt.Errorf("get branch: %w", err)
		}
		// The money's home first. If what follows fails, the ledger keeps
		// an empty account nobody points at: harmless, and nothing lost.
		ledgerID, err := s.ledger.OpenCustomerAccount(ctx, c.UserID, product.Code, product.Currency)
		if err != nil {
			return err
		}
		seq, err := q.NextAccountSeq(ctx)
		if err != nil {
			return fmt.Errorf("account number: %w", err)
		}
		created, err = q.CreateAccount(ctx, coredb.CreateAccountParams{
			AccountNumber:   AccountNumber(branch.Number, seq),
			CustomerID:      c.ID,
			ProductID:       product.ID,
			BranchID:        branch.ID,
			Currency:        product.Currency,
			LedgerAccountID: ledgerID,
			OpenedBy:        by.id,
			OpenedChannel:   by.channel,
		})
		if err != nil {
			return fmt.Errorf("create account: %w", err)
		}
		if err := enqueue(ctx, q, coreevents.AccountOpened, created.ID, coreevents.Account{
			ID: created.ID, Number: created.AccountNumber, CustomerID: c.ID, UserID: c.UserID,
			FirstName: c.FirstName, ProductName: product.Name, Currency: product.Currency,
		}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor: by.id.String(), Action: "account.open", Target: created.ID.String(),
			Details: map[string]any{
				"customer_id": c.ID, "product": product.Code, "account_number": created.AccountNumber,
				"channel": by.channel, "staff_branch_id": staffBranch(staff),
			},
		})
	})
	if err != nil {
		return Account{}, err
	}
	return toAccount(created, product), nil
}

func staffBranch(staff *authn.User) *uuid.UUID {
	if staff == nil {
		return nil
	}
	return staff.BranchID
}

// withBalances fills in each account's balance from the ledger, in one call.
func (s *Service) withBalances(ctx context.Context, accounts []Account) error {
	if len(accounts) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(accounts))
	for i, a := range accounts {
		ids[i] = a.ledgerID
	}
	balances, err := s.ledger.Balances(ctx, ids...)
	if err != nil {
		return err
	}
	for i := range accounts {
		b := balances[accounts[i].ledgerID]
		accounts[i].Balance = &b
	}
	return nil
}

// accountsOf returns a customer's accounts, with their products and balances.
func (s *Service) accountsOf(ctx context.Context, customerID uuid.UUID) ([]Account, error) {
	rows, err := s.q.ListAccountsByCustomer(ctx, customerID)
	if err != nil {
		return nil, fmt.Errorf("list accounts: %w", err)
	}
	accounts := make([]Account, 0, len(rows))
	for _, r := range rows {
		p, err := s.q.GetProduct(ctx, r.ProductID)
		if err != nil {
			return nil, fmt.Errorf("get product: %w", err)
		}
		accounts = append(accounts, toAccount(r, p))
	}
	return accounts, s.withBalances(ctx, accounts)
}

// MyAccounts returns the user's accounts, with balances.
func (s *Service) MyAccounts(ctx context.Context, userID uuid.UUID) ([]Account, error) {
	c, err := s.MyProfile(ctx, userID)
	if err != nil {
		return nil, err
	}
	return s.accountsOf(ctx, c.ID)
}

// AccountsFor returns the accounts of a customer staff may see.
func (s *Service) AccountsFor(ctx context.Context, staff authn.User, customerID uuid.UUID) ([]Account, error) {
	if _, err := s.CustomerForStaff(ctx, staff, customerID); err != nil {
		return nil, err
	}
	return s.accountsOf(ctx, customerID)
}

// account returns an account with its product.
func (s *Service) account(ctx context.Context, id uuid.UUID) (Account, coredb.Account, error) {
	a, err := s.q.GetAccount(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, coredb.Account{}, ErrAccountNotFound
	}
	if err != nil {
		return Account{}, coredb.Account{}, fmt.Errorf("get account: %w", err)
	}
	p, err := s.q.GetProduct(ctx, a.ProductID)
	if err != nil {
		return Account{}, coredb.Account{}, fmt.Errorf("get product: %w", err)
	}
	return toAccount(a, p), a, nil
}

// MyAccount returns one of the user's accounts, with its balance. Anyone
// else's doesn't exist.
func (s *Service) MyAccount(ctx context.Context, userID, id uuid.UUID) (Account, error) {
	c, err := s.MyProfile(ctx, userID)
	if err != nil {
		return Account{}, err
	}
	acc, _, err := s.account(ctx, id)
	if err != nil {
		return Account{}, err
	}
	if acc.CustomerID != c.ID {
		return Account{}, ErrAccountNotFound
	}
	one := []Account{acc}
	if err := s.withBalances(ctx, one); err != nil {
		return Account{}, err
	}
	return one[0], nil
}

// MyAccountHistory returns a page of one of the user's accounts' history.
func (s *Service) MyAccountHistory(ctx context.Context, userID, id uuid.UUID, cursor string, limit int) (EntryPage, error) {
	acc, err := s.MyAccount(ctx, userID, id)
	if err != nil {
		return EntryPage{}, err
	}
	return s.history(ctx, acc, cursor, limit)
}

// AccountForStaff returns an account, with its balance, if staff may see
// its customer.
func (s *Service) AccountForStaff(ctx context.Context, staff authn.User, id uuid.UUID) (Account, error) {
	acc, row, err := s.account(ctx, id)
	if err != nil {
		return Account{}, err
	}
	if !canSee(staff, row.BranchID) {
		return Account{}, ErrAccountNotFound
	}
	one := []Account{acc}
	if err := s.withBalances(ctx, one); err != nil {
		return Account{}, err
	}
	return one[0], nil
}

// AccountByNumber finds an account by its number, for a teller at the counter.
func (s *Service) AccountByNumber(ctx context.Context, staff authn.User, number string) (Account, error) {
	number = strings.ReplaceAll(strings.TrimSpace(number), " ", "")
	if !ValidAccountNumber(number) {
		var v apperr.ValidationError
		v.Add("number", "must be a 13-digit account number")
		return Account{}, v.Err()
	}
	a, err := s.q.GetAccountByNumber(ctx, number)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrAccountNotFound
	}
	if err != nil {
		return Account{}, fmt.Errorf("get account: %w", err)
	}
	return s.AccountForStaff(ctx, staff, a.ID)
}

// AccountHistoryForStaff returns a page of an account's history, for staff.
func (s *Service) AccountHistoryForStaff(
	ctx context.Context, staff authn.User, id uuid.UUID, cursor string, limit int,
) (EntryPage, error) {
	acc, err := s.AccountForStaff(ctx, staff, id)
	if err != nil {
		return EntryPage{}, err
	}
	return s.history(ctx, acc, cursor, limit)
}

func (s *Service) history(ctx context.Context, acc Account, cursor string, limit int) (EntryPage, error) {
	if limit == 0 {
		limit = DefaultPageSize
	}
	if limit < 1 || limit > MaxPageSize {
		var v apperr.ValidationError
		v.Add("limit", fmt.Sprintf("must be between 1 and %d", MaxPageSize))
		return EntryPage{}, v.Err()
	}
	p, err := s.ledger.Entries(ctx, acc.ledgerID, cursor, limit)
	if err != nil {
		return EntryPage{}, err
	}
	return p, s.markPending(ctx, p.Entries)
}

// markPending marks the lines that are card holds the network hasn't
// settled yet, so the statement can say Pending.
func (s *Service) markPending(ctx context.Context, entries []Entry) error {
	ids := make([]uuid.UUID, 0, len(entries))
	for _, e := range entries {
		if id, err := uuid.Parse(e.txID); err == nil && e.Direction == "debit" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	held, err := s.q.PendingCardHolds(ctx, ids)
	if err != nil {
		return fmt.Errorf("pending holds: %w", err)
	}
	pending := make(map[uuid.UUID]bool, len(held))
	for _, id := range held {
		pending[id] = true
	}
	for i := range entries {
		if id, err := uuid.Parse(entries[i].txID); err == nil {
			entries[i].Pending = pending[id]
		}
	}
	return nil
}

// FreezeAccount stops all money in and out of an account, for a reason.
func (s *Service) FreezeAccount(ctx context.Context, staff authn.User, id uuid.UUID, reason string) (Account, error) {
	return s.changeAccount(ctx, staff, id, AccountFrozen, reason)
}

// UnfreezeAccount lets money move again.
func (s *Service) UnfreezeAccount(ctx context.Context, staff authn.User, id uuid.UUID, reason string) (Account, error) {
	return s.changeAccount(ctx, staff, id, AccountActive, reason)
}

// CloseAccount closes an account that holds nothing. It stays in the ledger,
// frozen, for its history.
func (s *Service) CloseAccount(ctx context.Context, staff authn.User, id uuid.UUID, reason string) (Account, error) {
	return s.changeAccount(ctx, staff, id, AccountClosed, reason)
}

// accountMoves is which status each account status may move to.
var accountMoves = map[string][]string{
	AccountActive:  {AccountFrozen, AccountClosed},
	AccountFrozen:  {AccountActive, AccountClosed},
	AccountDormant: {AccountActive, AccountFrozen, AccountClosed},
}

func (s *Service) changeAccount(
	ctx context.Context, staff authn.User, id uuid.UUID, to, reason string,
) (Account, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" || len([]rune(reason)) > maxReasonRunes {
		var v apperr.ValidationError
		v.Add("reason", fmt.Sprintf("is required, and at most %d characters long", maxReasonRunes))
		return Account{}, v.Err()
	}
	var updated coredb.Account
	err := s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		a, err := q.GetAccountForUpdate(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !canSee(staff, a.BranchID)) {
			return ErrAccountNotFound
		}
		if err != nil {
			return fmt.Errorf("lock account: %w", err)
		}
		allowed := false
		for _, s := range accountMoves[a.Status] {
			allowed = allowed || s == to
		}
		if !allowed {
			return &apperr.RuleError{Code: "invalid_status_change",
				Message: fmt.Sprintf("an account that is %s can't become %s", a.Status, to)}
		}
		if to == AccountClosed {
			b, err := s.ledger.Balances(ctx, a.LedgerAccountID)
			if err != nil {
				return err
			}
			if b[a.LedgerAccountID] != 0 {
				return ErrBalanceNotZero
			}
		}
		// The ledger first: if it can't hear us, nothing changes here either.
		if err := s.ledger.SetFrozen(ctx, a.LedgerAccountID, to != AccountActive); err != nil {
			return err
		}
		updated, err = q.SetAccountStatus(ctx, coredb.SetAccountStatusParams{ID: a.ID, Status: to})
		if err != nil {
			return fmt.Errorf("set status: %w", err)
		}
		// Reactivated: the customer came in, which counts as activity.
		if a.Status == AccountDormant && to == AccountActive {
			if err := q.TouchAccount(ctx, a.ID); err != nil {
				return fmt.Errorf("touch account: %w", err)
			}
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor: staff.ID.String(), Action: "account." + accountAction(a.Status, to), Target: a.ID.String(),
			Details: map[string]any{"reason": reason, "from": a.Status, "to": to, "branch_id": staff.BranchID},
		})
	})
	if err != nil {
		return Account{}, err
	}
	acc, _, err := s.account(ctx, updated.ID)
	return acc, err
}

// accountAction names a status change for the audit log.
func accountAction(from, to string) string {
	switch {
	case to == AccountClosed:
		return "close"
	case to == AccountFrozen:
		return "freeze"
	case from == AccountDormant:
		return "reactivate"
	}
	return "unfreeze"
}

// ReactivateAccount wakes a dormant account, for a branch manager, after the
// customer has come in.
func (s *Service) ReactivateAccount(ctx context.Context, staff authn.User, id uuid.UUID, reason string) (Account, error) {
	a, _, err := s.account(ctx, id)
	if err != nil {
		return Account{}, err
	}
	if a.Status != AccountDormant {
		return Account{}, &apperr.RuleError{Code: "invalid_status_change", Message: "only a dormant account can be reactivated"}
	}
	return s.changeAccount(ctx, staff, id, AccountActive, reason)
}

// DormantAccounts returns the dormant accounts at staff's branch, or all.
func (s *Service) DormantAccounts(ctx context.Context, staff authn.User) ([]Account, error) {
	rows, err := s.q.ListDormant(ctx, staff.BranchID)
	if err != nil {
		return nil, fmt.Errorf("dormant accounts: %w", err)
	}
	list := make([]Account, 0, len(rows))
	for _, r := range rows {
		p, err := s.q.GetProduct(ctx, r.ProductID)
		if err != nil {
			return nil, fmt.Errorf("get product: %w", err)
		}
		list = append(list, toAccount(r, p))
	}
	return list, s.withBalances(ctx, list)
}

// AccountChargesForStaff returns an account's month-end charges, for staff.
func (s *Service) AccountChargesForStaff(ctx context.Context, staff authn.User, id uuid.UUID) ([]Charge, error) {
	if _, err := s.AccountForStaff(ctx, staff, id); err != nil {
		return nil, err
	}
	return s.charges(ctx, id)
}
