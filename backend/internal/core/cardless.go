package core

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"strings"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/core/coredb"
	"github.com/Heriel143/bank-system/backend/internal/core/coreevents"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/audit"
	"github.com/Heriel143/bank-system/backend/internal/rails/railsclient"
	"github.com/Heriel143/bank-system/backend/internal/transfer/risk"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Cash without a card. The customer makes a one-time code in the app; the
// amount and the fee are held at once, in the cardless withdrawals account.
// An agent or ATM (simulated by rails) pays the cash out against the
// customer's phone and the code, and the money goes to the agents'
// settlement account, the fee to the bank. A code not used in 30 minutes,
// or cancelled, gives everything back.

// Where a code is used.
const (
	PlaceAgent = "agent"
	PlaceATM   = "atm"

	ChannelCash = "cash"

	CodeHolding    = "holding"
	CodeOpen       = "open"
	CodePaying     = "paying"
	CodeUsed       = "used"
	CodeCancelling = "cancelling"
	CodeCancelled  = "cancelled"
	CodeExpiring   = "expiring"
	CodeExpired    = "expired"
	CodeFailed     = "failed"

	// CodeLife is how long a code waits for an agent.
	CodeLife = 30 * time.Minute
	// MaxLiveCodes is how many codes a customer may have waiting at once.
	MaxLiveCodes = 3
	// MaxCodeMisses is how many wrong codes a phone may have in half an hour,
	// before its codes are all cancelled.
	MaxCodeMisses = 5

	minCash = 100000    // TSh 1,000
	maxCash = 100000000 // TSh 1,000,000
)

// Errors clients see.
var (
	ErrWithdrawalNotFound = fmt.Errorf("withdrawal %w", apperr.ErrNotFound)
	ErrTooManyCodes       = apperr.NewRule("too_many_cash_codes", "you have 3 codes waiting already: use or cancel one first")
	ErrCodeNotOpen        = apperr.NewRule("code_not_open", "this code was used, cancelled or has expired")
	// ErrCodeRefused is every wrong phone, code or amount alike: an agent
	// learns nothing about which.
	ErrCodeRefused = apperr.NewRule("code_refused", "no code waiting matches this phone, code and amount")
)

// WithCardlessKey sets the secret the codes are hashed with.
func (s *Service) WithCardlessKey(key []byte) *Service {
	s.cardlessKey = key
	return s
}

// Withdrawal is a cardless withdrawal code, as the API shows it. Code is
// there once: in the answer that made it.
type Withdrawal struct {
	ID         uuid.UUID  `json:"id"`
	AccountID  uuid.UUID  `json:"account_id"`
	Place      string     `json:"place"` // agent or atm
	Amount     int64      `json:"amount"`
	Fee        int64      `json:"fee"`
	Currency   string     `json:"currency"`
	Status     string     `json:"status"`
	Code       string     `json:"code,omitempty"`
	ExpiresAt  time.Time  `json:"expires_at"`
	UsedBy     string     `json:"used_by,omitempty"` // the agent or ATM's name
	PayTo      string     `json:"pay_to,omitempty"`  // for the agent, at a payout: Amina J.
	Reason     string     `json:"reason,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

func toWithdrawal(w coredb.Withdrawal) Withdrawal {
	return Withdrawal{
		ID: w.ID, AccountID: w.AccountID, Place: w.Place, Amount: w.Amount, Fee: w.Fee, Currency: w.Currency,
		Status: w.Status, ExpiresAt: w.ExpiresAt, UsedBy: w.UsedByName, Reason: w.FailureReason,
		CreatedAt: w.CreatedAt, FinishedAt: w.FinishedAt,
	}
}

// WithdrawalRequest is what a customer asks for: cash at an agent or ATM.
type WithdrawalRequest struct {
	AccountID uuid.UUID
	Place     string
	Amount    int64
	ClientKey string
}

// newCode is six random digits, never all one digit or a run like 123456.
func newCode() (string, error) {
	for {
		n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
		if err != nil {
			return "", fmt.Errorf("code: %w", err)
		}
		c := fmt.Sprintf("%06d", n.Int64())
		if !weakCode(c) {
			return c, nil
		}
	}
}

func weakCode(c string) bool {
	same, up, down := true, true, true
	for i := 1; i < len(c); i++ {
		d := int(c[i]) - int(c[i-1])
		same = same && d == 0
		up = up && d == 1
		down = down && d == -1
	}
	return same || up || down
}

// codeHash is the code's HMAC under the service's secret, salted with the
// withdrawal's ID: the same code on two withdrawals hashes apart.
func (s *Service) codeHash(id uuid.UUID, code string) []byte {
	m := hmac.New(sha256.New, s.cardlessKey)
	m.Write(id[:])
	m.Write([]byte(code))
	return m.Sum(nil)
}

// CardlessWithdraw makes a cash code on one of the user's accounts, and
// holds the amount and fee. The same client key again returns the first
// withdrawal, without its code: that is shown only once.
func (s *Service) CardlessWithdraw(ctx context.Context, userID uuid.UUID, r WithdrawalRequest) (Withdrawal, error) {
	if len(s.cardlessKey) == 0 {
		return Withdrawal{}, errors.New("cardless withdrawals: no key set")
	}
	if r.ClientKey == "" || len(r.ClientKey) > 100 {
		return Withdrawal{}, ErrMissingClientKey
	}
	var v apperr.ValidationError
	step := int64(100000) // TSh 1,000 at an agent
	switch r.Place {
	case PlaceAgent:
	case PlaceATM:
		step = 1000000 // TSh 10,000 notes at an ATM
	default:
		v.AddCode("place", "invalid_place", "must be agent or atm")
	}
	switch {
	case r.Amount < minCash || r.Amount > maxCash:
		v.AddCode("amount", "cash_range", "must be from TSh 1,000 to TSh 1,000,000")
	case r.Amount%step != 0:
		v.AddCode("amount", "amount_step", fmt.Sprintf("must be in steps of TSh %d", step/100))
	}
	if err := v.Err(); err != nil {
		return Withdrawal{}, err
	}
	me, err := s.MyProfile(ctx, userID)
	if err != nil {
		return Withdrawal{}, err
	}
	if prior, err := s.q.GetWithdrawalByKey(ctx, coredb.GetWithdrawalByKeyParams{CustomerID: me.ID, ClientKey: r.ClientKey}); err == nil {
		if prior.AccountID != r.AccountID || prior.Place != r.Place || prior.Amount != r.Amount {
			return Withdrawal{}, ErrKeyReused
		}
		return toWithdrawal(prior), nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return Withdrawal{}, fmt.Errorf("withdrawal by key: %w", err)
	}

	code, err := newCode()
	if err != nil {
		return Withdrawal{}, err
	}
	var w coredb.Withdrawal
	var decision risk.Decision
	err = s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		from, err := q.GetAccountForUpdate(ctx, r.AccountID)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && from.CustomerID != me.ID) {
			return ErrAccountNotFound
		}
		if err != nil {
			return fmt.Errorf("lock account: %w", err)
		}
		switch from.Status {
		case AccountActive:
		case AccountDormant:
			return ErrAccountDormant
		default:
			return ErrAccountNotActive
		}
		c, err := q.GetCustomer(ctx, me.ID)
		if err != nil {
			return fmt.Errorf("get customer: %w", err)
		}
		if c.Status != StatusActive {
			return &apperr.RuleError{Code: "customer_not_active", Message: "your profile is " + c.Status + ": no money can move"}
		}
		product, err := q.GetProduct(ctx, from.ProductID)
		if err != nil {
			return fmt.Errorf("get product: %w", err)
		}
		if product.CashFee == nil || from.Currency != "TZS" {
			return ErrNotOffered
		}
		fee := *product.CashFee
		live, err := q.CountLiveWithdrawals(ctx, me.ID)
		if err != nil {
			return fmt.Errorf("live codes: %w", err)
		}
		if live >= MaxLiveCodes {
			return ErrTooManyCodes
		}
		if err := s.checkCashLimits(ctx, q, from, product, r.Amount); err != nil {
			return err
		}
		b, err := s.ledger.Balances(ctx, from.LedgerAccountID)
		if err != nil {
			return err
		}
		if have := b[from.LedgerAccountID]; have-r.Amount-fee < product.MinBalance {
			if have < r.Amount+fee {
				return ErrInsufficientFunds
			}
			return ErrBelowMinBalance
		}
		id := uuid.New()
		assessment, err := s.screenCash(ctx, userID, id, from, r.Amount)
		if err != nil {
			return err
		}
		decision = assessment.Decision
		if payoutHeld(assessment) {
			if err := audit.Record(ctx, tx, audit.Event{
				Actor: userID.String(), Action: "cardless.denied", Target: from.ID.String(),
				Details: map[string]any{"place": r.Place, "amount": r.Amount, "reasons": assessment.Reasons,
					"decision": assessment.Decision.String()},
			}); err != nil {
				return err
			}
			return errDenied{assessment.Reasons}
		}
		w, err = q.InsertWithdrawal(ctx, coredb.InsertWithdrawalParams{
			ID: id, CustomerID: me.ID, ClientKey: r.ClientKey, AccountID: from.ID, Place: r.Place,
			Amount: r.Amount, Fee: fee, Currency: from.Currency, CodeHash: s.codeHash(id, code),
			ExpiresAt: s.Now().Add(CodeLife),
		})
		if uniqueViolation(err) == "withdrawals_customer_id_client_key_key" {
			return errSameKeyRace
		}
		if err != nil {
			return fmt.Errorf("insert withdrawal: %w", err)
		}
		if err := q.TouchAccount(ctx, from.ID); err != nil {
			return fmt.Errorf("touch account: %w", err)
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor: userID.String(), Action: "cardless.code", Target: w.ID.String(),
			Details: map[string]any{"account": from.ID, "place": r.Place, "amount": r.Amount, "fee": fee},
		})
	})
	var denied errDenied
	switch {
	case errors.As(err, &denied) && decision == risk.Deny:
		return Withdrawal{}, ErrRiskDenied
	case errors.As(err, &denied):
		return Withdrawal{}, ErrPaymentReview
	case errors.Is(err, errSameKeyRace):
		return s.CardlessWithdraw(ctx, userID, r)
	case err != nil:
		return Withdrawal{}, err
	}
	w, err = s.advanceWithdrawal(ctx, w)
	if err != nil {
		return Withdrawal{}, err
	}
	out := toWithdrawal(w)
	if w.Status == CodeOpen || w.Status == CodeHolding {
		out.Code = code // a hold still posting opens on retry: the code works then
	}
	return out, nil
}

// screenCash runs the risk rules on cash out. The customer is paying
// themself: only the amount and how often count.
func (s *Service) screenCash(ctx context.Context, userID, id uuid.UUID, from coredb.Account, amount int64) (risk.Assessment, error) {
	return s.screenPayment(ctx, userID, id, from.CustomerID, from,
		payee{target: "cash", reference: from.AccountNumber, channel: ChannelBill}, amount)
}

// cashToday is the cash that left an account today: at a teller, and
// without a card.
func cashToday(ctx context.Context, q *coredb.Queries, accountID uuid.UUID) (int64, error) {
	teller, err := q.WithdrawnToday(ctx, &accountID)
	if err != nil {
		return 0, fmt.Errorf("withdrawn today: %w", err)
	}
	cardless, err := q.CardlessToday(ctx, accountID)
	if err != nil {
		return 0, fmt.Errorf("cardless today: %w", err)
	}
	return teller + cardless, nil
}

// checkCashLimits says whether amount more cash may leave from today: within
// the product's daily withdrawal limit, and the customer's own cash limit.
func (s *Service) checkCashLimits(ctx context.Context, q *coredb.Queries, from coredb.Account, product coredb.AccountProduct, amount int64) error {
	today, err := cashToday(ctx, q, from.ID)
	if err != nil {
		return err
	}
	if today+amount > product.DailyWithdrawalLimit {
		return ErrDailyLimit
	}
	own, err := q.AccountLimits(ctx, from.ID)
	if err != nil {
		return fmt.Errorf("account limits: %w", err)
	}
	for _, l := range own {
		if l.Channel == ChannelCash && today+amount > l.DailyLimit {
			return ErrOwnLimit
		}
	}
	return nil
}

// advanceWithdrawal takes a withdrawal as far as it can go now: the hold to
// the ledger, and a payout or the money back once it is decided.
func (s *Service) advanceWithdrawal(ctx context.Context, w coredb.Withdrawal) (coredb.Withdrawal, error) {
	switch w.Status {
	case CodeHolding:
		return s.holdCash(ctx, w)
	case CodePaying, CodeCancelling, CodeExpiring:
		return s.settleCash(ctx, w)
	}
	return w, nil
}

func placeName(place string) string {
	if place == PlaceATM {
		return "BOT ATM"
	}
	return "BOT agent"
}

// holdCash moves the amount and the fee out of the customer's account, into
// the cardless withdrawals account, until the code is used or given back.
func (s *Service) holdCash(ctx context.Context, w coredb.Withdrawal) (coredb.Withdrawal, error) {
	from, err := s.q.GetAccount(ctx, w.AccountID)
	if err != nil {
		return w, fmt.Errorf("get account: %w", err)
	}
	product, err := s.q.GetProduct(ctx, from.ProductID)
	if err != nil {
		return w, fmt.Errorf("get product: %w", err)
	}
	held, err := s.bookAccount(ctx, BookLiability, "cardless_withdrawals", w.Currency)
	if err != nil {
		return w, err
	}
	what := "Cash withdrawal code, " + placeName(w.Place)
	post := Posting{
		Key:         w.ID.String(),
		Description: "Cardless withdrawal from " + from.AccountNumber,
		Debit:       from.LedgerAccountID,
		Credit:      held,
		DebitMemo:   memo(what),
		CreditMemo:  memo(what + " for " + from.AccountNumber),
		Amount:      w.Amount,
		Currency:    w.Currency,
		Floors:      map[uuid.UUID]int64{from.LedgerAccountID: product.MinBalance},
	}
	if w.Fee > 0 {
		post.Extra = []Leg{
			{Account: from.LedgerAccountID, Debit: true, Amount: w.Fee, Memo: "Cash withdrawal fee"},
			{Account: held, Amount: w.Fee, Memo: memo("Cash withdrawal fee, held for " + from.AccountNumber)},
		}
	}
	tx, postErr := s.ledger.Post(ctx, post)
	if postErr != nil && !isFinal(postErr) {
		slog.WarnContext(ctx, "cardless hold will be retried", "withdrawal", w.ID, "err", postErr)
		return w, nil
	}
	var done coredb.Withdrawal
	if postErr != nil {
		done, err = s.q.MarkWithdrawalFailed(ctx, coredb.MarkWithdrawalFailedParams{ID: w.ID, FailureReason: reason(postErr)})
	} else {
		done, err = s.q.MarkWithdrawalOpen(ctx, coredb.MarkWithdrawalOpenParams{ID: w.ID, LedgerTxID: &tx})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return s.q.GetWithdrawal(ctx, w.ID) // a retry got there first
	}
	if err != nil {
		return w, fmt.Errorf("mark withdrawal: %w", err)
	}
	if postErr != nil {
		return done, postErr
	}
	return done, nil
}

// settleCash finishes a decided withdrawal: the held money to the agents'
// settlement account and the fee to the bank, for a payout; all of it back
// to the customer, for a cancel or an expiry.
func (s *Service) settleCash(ctx context.Context, w coredb.Withdrawal) (coredb.Withdrawal, error) {
	from, err := s.q.GetAccount(ctx, w.AccountID)
	if err != nil {
		return w, fmt.Errorf("get account: %w", err)
	}
	held, err := s.bookAccount(ctx, BookLiability, "cardless_withdrawals", w.Currency)
	if err != nil {
		return w, err
	}
	post := Posting{Key: w.ID.String() + ":settle", Debit: held, Amount: w.Amount + w.Fee, Currency: w.Currency}
	if w.Status == CodePaying {
		agents, err := s.bookAccount(ctx, BookLiability, "agent_settlement", w.Currency)
		if err != nil {
			return w, err
		}
		post.Description = "Cardless withdrawal paid out by " + w.UsedBy
		post.Credit, post.Amount = agents, w.Amount
		post.DebitMemo = memo("Paid out by " + w.UsedByName + " for " + from.AccountNumber)
		post.CreditMemo = memo("Cash paid out by " + w.UsedByName)
		if w.Fee > 0 {
			income, err := s.bookAccount(ctx, BookIncome, "fee_income", w.Currency)
			if err != nil {
				return w, err
			}
			post.Extra = []Leg{
				{Account: held, Debit: true, Amount: w.Fee, Memo: memo("Cash withdrawal fee, " + from.AccountNumber)},
				{Account: income, Amount: w.Fee, Memo: "Cash withdrawal fee"},
			}
		}
	} else {
		post.Description = "Cardless withdrawal code given back: " + w.Status
		post.Credit = from.LedgerAccountID
		post.DebitMemo = memo("Returned to " + from.AccountNumber)
		post.CreditMemo = "Returned: unused cash withdrawal code"
	}
	tx, err := s.ledger.Post(ctx, post)
	if err != nil {
		// The money is the customer's or the agent's: never given up on.
		slog.WarnContext(ctx, "cardless settlement will be retried", "withdrawal", w.ID, "err", err)
		return w, nil
	}
	var done coredb.Withdrawal
	err = s.inTx(ctx, func(_ pgx.Tx, q *coredb.Queries) error {
		var err error
		done, err = q.MarkWithdrawalSettled(ctx, coredb.MarkWithdrawalSettledParams{ID: w.ID, SettleTxID: &tx})
		if errors.Is(err, pgx.ErrNoRows) {
			done, err = q.GetWithdrawal(ctx, w.ID)
			return err
		}
		if err != nil {
			return err
		}
		typ := coreevents.WithdrawalReturned
		if done.Status == CodeUsed {
			typ = coreevents.WithdrawalUsed
		}
		return s.withdrawalEvent(ctx, q, typ, done)
	})
	if err != nil {
		return w, err
	}
	return done, nil
}

func (s *Service) withdrawalEvent(ctx context.Context, q *coredb.Queries, typ string, w coredb.Withdrawal) error {
	a, err := q.GetAccount(ctx, w.AccountID)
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
	return enqueue(ctx, q, typ, w.ID, coreevents.Withdrawal{
		ID: w.ID,
		Account: coreevents.Account{ID: a.ID, Number: a.AccountNumber, CustomerID: c.ID, UserID: c.UserID,
			FirstName: c.FirstName, ProductName: product.Name, Currency: a.Currency},
		Place: w.Place, Amount: w.Amount, Fee: w.Fee, Currency: w.Currency, UsedBy: w.UsedByName,
		Status: w.Status, Reason: w.FailureReason,
	})
}

// RedeemRequest is an agent or ATM asking to pay cash out.
type RedeemRequest struct {
	Phone     string
	Code      string
	Amount    int64
	Agent     string // the agent or ATM's id, in rails
	AgentName string
}

// RedeemCode pays a code out at an agent or ATM: the phone, the code and the
// amount must all match one waiting. Every wrong answer is the same
// refusal, and counts against the phone: at MaxCodeMisses in half an hour,
// its codes are all given back.
func (s *Service) RedeemCode(ctx context.Context, r RedeemRequest) (Withdrawal, error) {
	var v apperr.ValidationError
	if r.Agent == "" {
		v.Add("agent", "is required")
	}
	if len(r.Code) != 6 || strings.Trim(r.Code, "0123456789") != "" {
		v.AddCode("code", "invalid_code", "must be 6 digits")
	}
	if r.Amount <= 0 {
		v.AddCode("amount", "invalid_amount", "must be more than zero, in minor units")
	}
	if err := v.Err(); err != nil {
		return Withdrawal{}, err
	}
	phone := NormalizePhone(strings.TrimSpace(r.Phone))
	c, err := s.q.GetCustomerByPhone(ctx, phone)
	if errors.Is(err, pgx.ErrNoRows) {
		return Withdrawal{}, s.missCode(ctx, phone, nil)
	}
	if err != nil {
		return Withdrawal{}, fmt.Errorf("customer by phone: %w", err)
	}
	open, err := s.q.OpenWithdrawalsForCustomer(ctx, c.ID)
	if err != nil {
		return Withdrawal{}, fmt.Errorf("open codes: %w", err)
	}
	var match *coredb.Withdrawal
	for i := range open {
		if hmac.Equal(open[i].CodeHash, s.codeHash(open[i].ID, r.Code)) && open[i].Amount == r.Amount {
			match = &open[i]
		}
	}
	if match == nil {
		return Withdrawal{}, s.missCode(ctx, phone, &c)
	}
	name := r.AgentName
	if name == "" {
		name = r.Agent
	}
	w, err := s.q.ClaimWithdrawal(ctx, coredb.ClaimWithdrawalParams{ID: match.ID, UsedBy: r.Agent, UsedByName: memo(name)})
	if errors.Is(err, pgx.ErrNoRows) {
		return Withdrawal{}, ErrCodeRefused // cancelled or expired a moment ago
	}
	if err != nil {
		return Withdrawal{}, fmt.Errorf("claim code: %w", err)
	}
	if w, err = s.settleCash(ctx, w); err != nil {
		return Withdrawal{}, err
	}
	// Claimed is paid: the agent hands the cash over, and a payout still
	// posting finishes on retry.
	out := toWithdrawal(w)
	out.PayTo = MaskedName(c.FirstName, c.LastName)
	return out, nil
}

// missCode counts a wrong code against a phone, and gives back every code
// of the phone's customer at the limit.
func (s *Service) missCode(ctx context.Context, phone string, c *coredb.Customer) error {
	n, err := s.q.RecordWithdrawalMiss(ctx, phone)
	if err != nil {
		return fmt.Errorf("record miss: %w", err)
	}
	if c == nil || n < MaxCodeMisses {
		return ErrCodeRefused
	}
	open, err := s.q.OpenWithdrawalsForCustomer(ctx, c.ID)
	if err != nil {
		return fmt.Errorf("open codes: %w", err)
	}
	for _, w := range open {
		w, err := s.q.CancelWithdrawal(ctx, coredb.CancelWithdrawalParams{ID: w.ID, FailureReason: "too_many_tries"})
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return fmt.Errorf("cancel code: %w", err)
		}
		if _, err := s.settleCash(ctx, w); err != nil {
			return err
		}
	}
	if len(open) > 0 {
		if err := s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
			if err := audit.Record(ctx, tx, audit.Event{
				Actor: "rails", Action: "cardless.locked", Target: c.ID.String(),
				Details: map[string]any{"misses": n, "cancelled": len(open)},
			}); err != nil {
				return err
			}
			return enqueue(ctx, q, coreevents.WithdrawalCodesLocked, c.ID, coreevents.CodesLocked{
				CustomerID: c.ID, UserID: c.UserID, FirstName: c.FirstName, Cancelled: len(open),
			})
		}); err != nil {
			return err
		}
	}
	return ErrCodeRefused
}

// CancelCode gives a waiting code's money back, at the customer's asking.
func (s *Service) CancelCode(ctx context.Context, userID, id uuid.UUID) (Withdrawal, error) {
	me, err := s.MyProfile(ctx, userID)
	if err != nil {
		return Withdrawal{}, err
	}
	w, err := s.q.GetWithdrawal(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && w.CustomerID != me.ID) {
		return Withdrawal{}, ErrWithdrawalNotFound
	}
	if err != nil {
		return Withdrawal{}, fmt.Errorf("get withdrawal: %w", err)
	}
	w, err = s.q.CancelWithdrawal(ctx, coredb.CancelWithdrawalParams{ID: id, FailureReason: "cancelled"})
	if errors.Is(err, pgx.ErrNoRows) {
		return Withdrawal{}, ErrCodeNotOpen
	}
	if err != nil {
		return Withdrawal{}, fmt.Errorf("cancel code: %w", err)
	}
	if err := audit.Record(ctx, s.pool, audit.Event{Actor: userID.String(), Action: "cardless.cancel", Target: id.String()}); err != nil {
		return Withdrawal{}, err
	}
	w, err = s.settleCash(ctx, w)
	if err != nil {
		return Withdrawal{}, err
	}
	return toWithdrawal(w), nil
}

// ExpireCodes gives back the money of every code not used in time.
func (s *Service) ExpireCodes(ctx context.Context, now time.Time) (map[string]int, error) {
	expired, err := s.q.ExpireWithdrawals(ctx, now)
	if err != nil {
		return nil, fmt.Errorf("expire codes: %w", err)
	}
	done := 0
	for _, w := range expired {
		got, err := s.settleCash(ctx, w)
		if err != nil {
			return map[string]int{"expired": done}, err
		}
		if got.Status == CodeExpired {
			done++
		}
	}
	if err := s.q.PruneWithdrawalMisses(ctx); err != nil {
		return nil, fmt.Errorf("prune misses: %w", err)
	}
	return map[string]int{"expired": done}, nil
}

// retryWithdrawals takes unfinished holds and settlements on.
func (s *Service) retryWithdrawals(ctx context.Context) (int, error) {
	stuck, err := s.q.UnfinishedWithdrawals(ctx, s.Now().Add(-retryAfter))
	if err != nil {
		return 0, fmt.Errorf("unfinished withdrawals: %w", err)
	}
	done := 0
	for _, w := range stuck {
		before := w.Status
		got, err := s.advanceWithdrawal(ctx, w)
		if err != nil && !isFinal(err) {
			return done, err
		}
		if got.Status != before {
			done++
		}
	}
	return done, nil
}

// MyCodes are the customer's cash codes: waiting ones, then recent.
func (s *Service) MyCodes(ctx context.Context, userID uuid.UUID) ([]Withdrawal, error) {
	me, err := s.MyProfile(ctx, userID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.CustomerWithdrawals(ctx, me.ID)
	if err != nil {
		return nil, fmt.Errorf("withdrawals: %w", err)
	}
	out := make([]Withdrawal, len(rows))
	for i, w := range rows {
		out[i] = toWithdrawal(w)
	}
	return out, nil
}

// Agents are the agents and ATMs that pay cash out, from rails.
func (s *Service) Agents(ctx context.Context, q string) ([]railsclient.Agent, error) {
	r, err := s.railsOrDown()
	if err != nil {
		return nil, err
	}
	list, err := r.Agents(ctx, q)
	if err != nil {
		return nil, railsError(err)
	}
	return list, nil
}
