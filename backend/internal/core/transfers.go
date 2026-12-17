package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Heriel143/bank-system/backend/internal/core/coredb"
	"github.com/Heriel143/bank-system/backend/internal/core/coreevents"
	"github.com/Heriel143/bank-system/backend/internal/fx"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/audit"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/Heriel143/bank-system/backend/internal/platform/page"
	"github.com/Heriel143/bank-system/backend/internal/transfer/risk"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Transfers: money a customer sends from one of their accounts to another
// account in the bank, theirs or someone else's. Both accounts are in the
// ledger, so a transfer is one ledger transaction: no saga, nothing held. It
// passes the risk rules first, which may send it to a reviewer. Like cash, it
// is written here first, posted under its own ID, and retried if the answer
// is lost.

// A transfer's status.
const (
	TransferPendingReview = "pending_review"
	TransferPosting       = "posting"
	TransferPosted        = "posted"
	TransferRejected      = "rejected"
	TransferFailed        = "failed"
)

// Errors clients see.
var (
	ErrTransferNotFound  = fmt.Errorf("transfer %w", apperr.ErrNotFound)
	ErrRecipientNotFound = apperr.FieldError("to_account_number", "recipient_not_found",
		"no open account in this bank has this number")
	ErrSameAccount = apperr.FieldError("to_account_number", "same_account",
		"choose a different account to send to")
	ErrCurrencyMismatch = apperr.FieldError("to_account_number", "currency_mismatch",
		"both accounts must be in the same currency")
	ErrRecipientClosed  = apperr.NewRule("recipient_unavailable", "the recipient's account can't receive money now")
	ErrAccountDormant   = apperr.NewRule("account_dormant", "this account is dormant: visit your branch to reactivate it")
	ErrTransferLimit    = apperr.NewRule("transfer_limit", "this would pass the account's daily transfer limit")
	ErrRiskDenied       = apperr.NewRule("risk_denied", "this transfer can't be made: please contact your branch")
	ErrKeyReused        = apperr.NewConflict("idempotency_key_reused", "this idempotency key was used for a different transfer")
	ErrNotUnderReview   = apperr.NewRule("not_pending", "this transfer isn't waiting for review")
	ErrMissingClientKey = apperr.FieldError("idempotency_key", "required",
		"send an Idempotency-Key header: a new one for each transfer")
)

// Transfer is a transfer, as the API shows it.
type Transfer struct {
	ID              uuid.UUID  `json:"id"`
	FromAccountID   uuid.UUID  `json:"from_account_id"`
	FromNumber      string     `json:"from_account_number,omitempty"`
	ToAccountID     uuid.UUID  `json:"to_account_id"`
	ToNumber        string     `json:"to_account_number,omitempty"`
	ToName          string     `json:"to_name,omitempty"` // masked: Amina J.
	Amount          int64      `json:"amount"`
	Fee             int64      `json:"fee"`
	Currency        string     `json:"currency"`
	Note            string     `json:"note,omitempty"`
	Status          string     `json:"status"`
	Direction       string     `json:"direction,omitempty"` // sent or received, for the customer
	RiskReasons     []string   `json:"risk_reasons,omitempty"`
	DecisionReason  string     `json:"decision_reason,omitempty"`
	FailureReason   string     `json:"failure_reason,omitempty"`
	ReviewerStaffID *uuid.UUID `json:"reviewer_staff_id,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	PostedAt        *time.Time `json:"posted_at,omitempty"`

	seq int64
}

func toTransfer(t coredb.Transfer) Transfer {
	return Transfer{
		ID: t.ID, FromAccountID: t.FromAccountID, ToAccountID: t.ToAccountID, Amount: t.Amount, Fee: t.Fee,
		Currency: t.Currency, Note: t.Note, Status: t.Status, RiskReasons: t.RiskReasons,
		DecisionReason: t.DecisionReason, FailureReason: t.FailureReason, ReviewerStaffID: t.ReviewerStaffID,
		CreatedAt: t.CreatedAt, PostedAt: t.PostedAt, seq: t.Seq,
	}
}

// MaskedName is how a customer's name shows to someone paying them: their
// first name and the first letter of their last, like Amina J.
func MaskedName(first, last string) string {
	if r, _ := utf8.DecodeRuneInString(last); r != utf8.RuneError {
		return first + " " + string(r) + "."
	}
	return first
}

// TransferRequest is what a customer asks to send.
type TransferRequest struct {
	FromAccountID   uuid.UUID
	ToAccountNumber string
	Amount          int64
	Note            string
	ClientKey       string     // the Idempotency-Key header: one per transfer the customer means
	RequestID       *uuid.UUID // a money request this pays, if any
}

// SendTransfer sends money from one of the user's accounts. The same client
// key again returns the first transfer, whatever happened to it.
func (s *Service) SendTransfer(ctx context.Context, userID uuid.UUID, r TransferRequest) (Transfer, error) {
	r.Note = strings.TrimSpace(r.Note)
	r.ToAccountNumber = strings.ReplaceAll(strings.TrimSpace(r.ToAccountNumber), " ", "")
	var v apperr.ValidationError
	if r.ClientKey == "" || len(r.ClientKey) > 100 {
		return Transfer{}, ErrMissingClientKey
	}
	if r.Amount <= 0 {
		v.AddCode("amount", "invalid_amount", "must be more than zero, in minor units")
	}
	if utf8.RuneCountInString(r.Note) > 140 {
		v.AddCode("note", "too_long", "must be at most 140 characters long")
	}
	if !ValidAccountNumber(r.ToAccountNumber) {
		v.AddCode("to_account_number", "invalid_account_number", "must be a 13-digit account number")
	}
	if err := v.Err(); err != nil {
		return Transfer{}, err
	}
	me, err := s.MyProfile(ctx, userID)
	if err != nil {
		return Transfer{}, err
	}
	if prior, err := s.q.GetTransferByKey(ctx, coredb.GetTransferByKeyParams{CustomerID: me.ID, ClientKey: r.ClientKey}); err == nil {
		if prior.FromAccountID != r.FromAccountID || prior.Amount != r.Amount {
			return Transfer{}, ErrKeyReused
		}
		return s.describeTransfer(ctx, prior, me.ID)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return Transfer{}, fmt.Errorf("transfer by key: %w", err)
	}

	var t coredb.Transfer
	var to coredb.Account
	err = s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		// The sending account's row, locked: its transfers take turns, so the
		// daily limit counts every one.
		from, err := q.GetAccountForUpdate(ctx, r.FromAccountID)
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
		to, err = q.GetAccountByNumber(ctx, r.ToAccountNumber)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrRecipientNotFound
		}
		if err != nil {
			return fmt.Errorf("get recipient: %w", err)
		}
		switch {
		case to.ID == from.ID:
			return ErrSameAccount
		case to.Currency != from.Currency:
			return ErrCurrencyMismatch
		case to.Status != AccountActive && to.Status != AccountDormant: // a dormant account may still receive
			return ErrRecipientClosed
		}
		if r.RequestID != nil {
			if err := s.checkRequest(ctx, *r.RequestID, me.ID, to.ID, r.Amount); err != nil {
				return err
			}
		}
		product, err := q.GetProduct(ctx, from.ProductID)
		if err != nil {
			return fmt.Errorf("get product: %w", err)
		}
		fee := int64(0)
		if to.CustomerID != from.CustomerID {
			fee = product.TransferFee
		}
		// Transfers, TIPS and bills share the product's daily limit, and each
		// keeps within the customer's own, if they set one.
		if err := s.checkLimits(ctx, q, from, product, ChannelTransfer, r.Amount); err != nil {
			return err
		}
		// A first look at the balance, for a clear answer now: the ledger
		// checks it again under its locks.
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
		assessment, err := s.screen(ctx, userID, id, me.ID, from, to, r.Amount)
		if err != nil {
			return err
		}
		status := TransferPosting
		switch assessment.Decision {
		case risk.Deny:
			if err := audit.Record(ctx, tx, audit.Event{
				Actor: userID.String(), Action: "transfer.denied", Target: from.ID.String(),
				Details: map[string]any{"to": to.ID, "amount": r.Amount, "currency": from.Currency, "reasons": assessment.Reasons},
			}); err != nil {
				return err
			}
			return errDenied{assessment.Reasons}
		case risk.Review:
			status = TransferPendingReview
		}
		t, err = q.InsertTransfer(ctx, coredb.InsertTransferParams{
			CustomerID: me.ID, ClientKey: r.ClientKey, FromAccountID: from.ID, ToAccountID: to.ID,
			Amount: r.Amount, Fee: fee, Currency: from.Currency, Note: r.Note, Status: status,
			RiskReasons: nonNil(assessment.Reasons),
		})
		if uniqueViolation(err) == "transfers_customer_id_client_key_key" {
			return errSameKeyRace
		}
		if err != nil {
			return fmt.Errorf("insert transfer: %w", err)
		}
		if r.RequestID != nil {
			// Claimed here, so two transfers can't both pay it.
			_, err := q.ClaimMoneyRequest(ctx, coredb.ClaimMoneyRequestParams{
				TransferID: &t.ID, ID: *r.RequestID, PayerCustomerID: me.ID, ToAccountID: to.ID, Amount: r.Amount,
			})
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrRequestNotPending
			}
			if err != nil {
				return fmt.Errorf("claim request: %w", err)
			}
		}
		if err := q.TouchAccount(ctx, from.ID); err != nil {
			return fmt.Errorf("touch account: %w", err)
		}
		if status == TransferPendingReview {
			if err := enqueue(ctx, q, coreevents.TransferHeld, t.ID, s.transferEvent(ctx, q, t)); err != nil {
				return err
			}
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor: userID.String(), Action: "transfer.send", Target: t.ID.String(),
			Details: map[string]any{"from": from.ID, "to": to.ID, "amount": r.Amount, "fee": fee,
				"currency": from.Currency, "status": status, "risk": assessment.Reasons},
		})
	})
	var denied errDenied
	switch {
	case errors.As(err, &denied):
		return Transfer{}, ErrRiskDenied
	case errors.Is(err, errSameKeyRace):
		// The same key, twice at once: the other one won. Answer with it.
		return s.SendTransfer(ctx, userID, r)
	case err != nil:
		return Transfer{}, err
	}
	if t.Status == TransferPosting {
		if t, err = s.postTransfer(ctx, t); err != nil {
			return Transfer{}, err
		}
	}
	return s.describeTransfer(ctx, t, me.ID)
}

// errDenied carries the rules' reasons out of the transaction, which commits
// the audit record of the refusal.
type errDenied struct{ reasons []string }

func (e errDenied) Error() string { return "risk denied: " + strings.Join(e.reasons, ", ") }

var errSameKeyRace = errors.New("the same idempotency key, at the same time")

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// screen runs the risk rules on a transfer, with every amount in US cents.
// Without velocity, the rules that need it ask for a review: never fail open
// with money, and never stop every payment because a cache is down.
func (s *Service) screen(
	ctx context.Context, userID, id, customerID uuid.UUID, from, to coredb.Account, amount int64,
) (risk.Assessment, error) {
	dollars := amount
	if from.Currency != "USD" {
		rate, err := s.rates.Rate(ctx, from.Currency, "USD")
		if err != nil {
			return risk.Assessment{}, fmt.Errorf("rate %s/USD: %w", from.Currency, err)
		}
		if dollars, err = fx.Convert(amount, from.Currency, "USD", rate, fx.Up); err != nil {
			return risk.Assessment{}, err
		}
	}
	paid, err := s.q.PaidBefore(ctx, coredb.PaidBeforeParams{CustomerID: customerID, ToAccountID: to.ID})
	if err != nil {
		return risk.Assessment{}, fmt.Errorf("paid before: %w", err)
	}
	// One's own accounts are never new recipients.
	paid = paid || to.CustomerID == from.CustomerID
	signals := risk.Signals{
		Amount:      dollars,
		ReceiverAge: s.Now().Sub(to.OpenedAt),
		PaidBefore:  paid,
	}
	if to.CustomerID == from.CustomerID {
		signals.ReceiverAge = 365 * 24 * time.Hour // moving money between one's own accounts
	}
	if s.velocity == nil {
		signals.RecentUnknown = true
	} else if signals.Recent, err = s.velocity.Record(ctx, userID, id, dollars); err != nil {
		slog.WarnContext(ctx, "velocity unavailable", "transfer", id, "err", err)
		signals.RecentUnknown = true
	}
	return s.risk.Evaluate(signals), nil
}

// postTransfer sends a transfer to the ledger: the amount from the sender to
// the recipient, the fee to the bank, and the sender keeping their minimum.
// A refusal fails the transfer, and is the error; a ledger out of reach
// leaves it posting, for RetryPostings.
func (s *Service) postTransfer(ctx context.Context, t coredb.Transfer) (coredb.Transfer, error) {
	from, err := s.q.GetAccount(ctx, t.FromAccountID)
	if err != nil {
		return t, fmt.Errorf("get account: %w", err)
	}
	to, err := s.q.GetAccount(ctx, t.ToAccountID)
	if err != nil {
		return t, fmt.Errorf("get account: %w", err)
	}
	product, err := s.q.GetProduct(ctx, from.ProductID)
	if err != nil {
		return t, fmt.Errorf("get product: %w", err)
	}
	// Customers' accounts rise with credits: the sender is debited, the
	// recipient credited, and the sender keeps their minimum balance. Each
	// side reads its own line: to whom, from whom, and the fee apart.
	name := func(a coredb.Account) string {
		if c, err := s.q.GetCustomer(ctx, a.CustomerID); err == nil {
			return " (" + MaskedName(c.FirstName, c.LastName) + ")"
		}
		return ""
	}
	note := ""
	if t.Note != "" {
		note = ": " + t.Note
	}
	p := Posting{
		Key:         t.ID.String(),
		Description: "Transfer " + from.AccountNumber + " to " + to.AccountNumber,
		Debit:       from.LedgerAccountID,
		Credit:      to.LedgerAccountID,
		DebitMemo:   memo("Transfer to " + to.AccountNumber + name(to) + note),
		CreditMemo:  memo("Transfer from " + from.AccountNumber + name(from) + note),
		Amount:      t.Amount,
		Currency:    t.Currency,
		Floors:      map[uuid.UUID]int64{from.LedgerAccountID: product.MinBalance},
	}
	if t.Fee > 0 {
		income, err := s.bookAccount(ctx, BookIncome, "fee_income", t.Currency)
		if err != nil {
			return t, err
		}
		fee := "Transfer fee: to " + to.AccountNumber
		p.Extra = []Leg{
			{Account: from.LedgerAccountID, Debit: true, Amount: t.Fee, Memo: fee},
			{Account: income, Amount: t.Fee, Memo: fee},
		}
	}
	ledgerTx, postErr := s.ledger.Post(ctx, p)
	if postErr != nil && !isFinal(postErr) {
		slog.WarnContext(ctx, "transfer posting will be retried", "transfer", t.ID, "err", postErr)
		return t, nil
	}
	var done coredb.Transfer
	err = s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		var err error
		if postErr != nil {
			done, err = q.MarkTransferFailed(ctx, coredb.MarkTransferFailedParams{ID: t.ID, FailureReason: reason(postErr)})
		} else {
			done, err = q.MarkTransferPosted(ctx, coredb.MarkTransferPostedParams{ID: t.ID, LedgerTxID: &ledgerTx})
		}
		if errors.Is(err, pgx.ErrNoRows) {
			done, err = q.GetTransfer(ctx, t.ID) // a retry finished it first
			return err
		}
		if err != nil {
			return err
		}
		if postErr != nil {
			return reopenRequest(ctx, q, t.ID)
		}
		if err := s.settleRequest(ctx, q, done.ID); err != nil {
			return err
		}
		evt := s.transferEvent(ctx, q, done)
		if err := enqueue(ctx, q, coreevents.TransferSent, done.ID, evt); err != nil {
			return err
		}
		return enqueue(ctx, q, coreevents.TransferReceived, done.ID, evt)
	})
	if err != nil {
		return t, err
	}
	if postErr != nil {
		return done, postErr
	}
	return done, nil
}

// bookAccount returns one of the bank's own accounts, like fee_income in
// TZS, opening it the first time.
func (s *Service) bookAccount(ctx context.Context, kind Book, name, currency string) (uuid.UUID, error) {
	key := fmt.Sprintf("book:%d:%s/%s", kind, name, currency)
	s.cash.mu.Lock()
	id, ok := s.cash.ids[key]
	s.cash.mu.Unlock()
	if ok {
		return id, nil
	}
	id, err := s.ledger.OpenBookAccount(ctx, kind, name, currency)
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

// transferEvent describes a transfer for both its parties' emails. A failure
// to read a party only leaves their name out: the event still goes.
func (s *Service) transferEvent(ctx context.Context, q *coredb.Queries, t coredb.Transfer) coreevents.Transfer {
	evt := coreevents.Transfer{ID: t.ID, Amount: t.Amount, Fee: t.Fee, Currency: t.Currency, Note: t.Note, Status: t.Status}
	party := func(accountID uuid.UUID) coreevents.Party {
		a, err := q.GetAccount(ctx, accountID)
		if err != nil {
			return coreevents.Party{AccountID: accountID}
		}
		c, err := q.GetCustomer(ctx, a.CustomerID)
		if err != nil {
			return coreevents.Party{AccountID: accountID, AccountNumber: a.AccountNumber}
		}
		return coreevents.Party{
			AccountID: a.ID, AccountNumber: a.AccountNumber, UserID: c.UserID,
			FirstName: c.FirstName, MaskedName: MaskedName(c.FirstName, c.LastName),
		}
	}
	evt.From, evt.To = party(t.FromAccountID), party(t.ToAccountID)
	return evt
}

// describeTransfer fills in what a customer sees: the account numbers, the
// recipient's masked name, and whether they sent or received it. Never why
// the risk rules held it, nor who reviewed it: telling people which rule
// caught them teaches them to slip past it. A rejection's reason, written
// for them, they do see.
func (s *Service) describeTransfer(ctx context.Context, t coredb.Transfer, customerID uuid.UUID) (Transfer, error) {
	out, err := s.staffTransfer(ctx, t)
	if err != nil {
		return Transfer{}, err
	}
	out.RiskReasons, out.ReviewerStaffID = nil, nil
	out.Direction = "sent"
	if t.CustomerID != customerID {
		out.Direction = "received"
		out.Fee, out.DecisionReason = 0, "" // the sender's business, not the recipient's
	}
	return out, nil
}

// staffTransfer is a transfer as staff see it: everything, with the account
// numbers and the recipient's masked name.
func (s *Service) staffTransfer(ctx context.Context, t coredb.Transfer) (Transfer, error) {
	out := toTransfer(t)
	from, err := s.q.GetAccount(ctx, t.FromAccountID)
	if err != nil {
		return Transfer{}, fmt.Errorf("get account: %w", err)
	}
	to, err := s.q.GetAccount(ctx, t.ToAccountID)
	if err != nil {
		return Transfer{}, fmt.Errorf("get account: %w", err)
	}
	out.FromNumber, out.ToNumber = from.AccountNumber, to.AccountNumber
	if c, err := s.q.GetCustomer(ctx, to.CustomerID); err == nil {
		out.ToName = MaskedName(c.FirstName, c.LastName)
	}
	return out, nil
}

// TransferPage is a page of transfers, newest first.
type TransferPage struct {
	Transfers  []Transfer `json:"transfers"`
	NextCursor string     `json:"next_cursor,omitempty"`
}

// MyTransfers returns the user's transfers, sent and received, newest first.
func (s *Service) MyTransfers(ctx context.Context, userID uuid.UUID, cursor string, limit int) (TransferPage, error) {
	if limit == 0 {
		limit = DefaultPageSize
	}
	var v apperr.ValidationError
	if limit < 1 || limit > MaxPageSize {
		v.Add("limit", fmt.Sprintf("must be between 1 and %d", MaxPageSize))
	}
	before, err := page.Decode(cursor)
	if err != nil {
		v.Add("cursor", "invalid cursor")
	}
	if err := v.Err(); err != nil {
		return TransferPage{}, err
	}
	if before == 0 {
		before = 1<<63 - 1
	}
	me, err := s.MyProfile(ctx, userID)
	if err != nil {
		return TransferPage{}, err
	}
	rows, err := s.q.CustomerTransfers(ctx, coredb.CustomerTransfersParams{
		CustomerID: me.ID, Before: before, PageSize: int32(limit + 1),
	})
	if err != nil {
		return TransferPage{}, fmt.Errorf("transfers: %w", err)
	}
	p := TransferPage{Transfers: make([]Transfer, 0, min(len(rows), limit))}
	for i, r := range rows {
		if i == limit {
			p.NextCursor = page.Encode(rows[i-1].Seq)
			break
		}
		t, err := s.describeTransfer(ctx, r, me.ID)
		if err != nil {
			return TransferPage{}, err
		}
		p.Transfers = append(p.Transfers, t)
	}
	return p, nil
}

// Recipient is what a sender sees of an account before paying it.
type Recipient struct {
	AccountNumber string `json:"account_number"`
	Name          string `json:"name"` // masked: Amina J.
	Currency      string `json:"currency"`
	Own           bool   `json:"own"` // one of the sender's own accounts
}

// LookupRecipient finds the account a customer is about to pay, by number.
func (s *Service) LookupRecipient(ctx context.Context, userID uuid.UUID, number string) (Recipient, error) {
	number = strings.ReplaceAll(strings.TrimSpace(number), " ", "")
	if !ValidAccountNumber(number) {
		var v apperr.ValidationError
		v.AddCode("number", "invalid_account_number", "must be a 13-digit account number")
		return Recipient{}, v.Err()
	}
	me, err := s.MyProfile(ctx, userID)
	if err != nil {
		return Recipient{}, err
	}
	a, err := s.q.GetAccountByNumber(ctx, number)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && a.Status != AccountActive && a.Status != AccountDormant) {
		return Recipient{}, ErrRecipientNotFound
	}
	if err != nil {
		return Recipient{}, fmt.Errorf("get account: %w", err)
	}
	c, err := s.q.GetCustomer(ctx, a.CustomerID)
	if err != nil {
		return Recipient{}, fmt.Errorf("get customer: %w", err)
	}
	return Recipient{AccountNumber: a.AccountNumber, Name: MaskedName(c.FirstName, c.LastName),
		Currency: a.Currency, Own: a.CustomerID == me.ID}, nil
}

// TransferReviews returns the transfers waiting for a reviewer, oldest first.
func (s *Service) TransferReviews(ctx context.Context) ([]Transfer, error) {
	rows, err := s.q.PendingTransferReviews(ctx)
	if err != nil {
		return nil, fmt.Errorf("pending reviews: %w", err)
	}
	list := make([]Transfer, 0, len(rows))
	for _, r := range rows {
		t, err := s.staffTransfer(ctx, r)
		if err != nil {
			return nil, err
		}
		if a, err := s.q.GetAccount(ctx, r.FromAccountID); err == nil {
			t.FromNumber = a.AccountNumber
		}
		list = append(list, t)
	}
	return list, nil
}

// ApproveTransfer lets a held transfer go ahead, for a reviewer. If the money
// has gone since, it fails, with the ledger's reason.
func (s *Service) ApproveTransfer(ctx context.Context, reviewer authn.User, id uuid.UUID, note string) (Transfer, error) {
	t, err := s.decideTransfer(ctx, reviewer, id, TransferPosting, strings.TrimSpace(note))
	if err != nil {
		return Transfer{}, err
	}
	posted, err := s.postTransfer(ctx, t)
	if err != nil && !isFinal(err) {
		return Transfer{}, err
	}
	return s.staffTransfer(ctx, posted)
}

// RejectTransfer stops a held transfer, for a reason the customer reads.
func (s *Service) RejectTransfer(ctx context.Context, reviewer authn.User, id uuid.UUID, why string) (Transfer, error) {
	why = strings.TrimSpace(why)
	if why == "" || utf8.RuneCountInString(why) > 500 {
		var v apperr.ValidationError
		v.Add("reason", "is required, and at most 500 characters long: the customer reads it")
		return Transfer{}, v.Err()
	}
	t, err := s.decideTransfer(ctx, reviewer, id, TransferRejected, why)
	if err != nil {
		return Transfer{}, err
	}
	return s.staffTransfer(ctx, t)
}

func (s *Service) decideTransfer(
	ctx context.Context, reviewer authn.User, id uuid.UUID, to, why string,
) (coredb.Transfer, error) {
	var t coredb.Transfer
	err := s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		held, err := q.GetTransferForUpdate(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrTransferNotFound
		}
		if err != nil {
			return fmt.Errorf("lock transfer: %w", err)
		}
		if held.Status != TransferPendingReview {
			return ErrNotUnderReview
		}
		t, err = q.DecideTransfer(ctx, coredb.DecideTransferParams{
			ID: id, Status: to, ReviewerStaffID: &reviewer.ID, DecisionReason: why,
		})
		if err != nil {
			return fmt.Errorf("decide transfer: %w", err)
		}
		if to == TransferRejected {
			if err := enqueue(ctx, q, coreevents.TransferRejected, t.ID, s.transferEvent(ctx, q, t)); err != nil {
				return err
			}
			if err := reopenRequest(ctx, q, t.ID); err != nil {
				return err
			}
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor: reviewer.ID.String(), Action: map[string]string{
				TransferPosting: "transfer.approve", TransferRejected: "transfer.reject",
			}[to], Target: id.String(),
			Details: map[string]any{"reason": why, "amount": t.Amount, "currency": t.Currency, "risk": t.RiskReasons},
		})
	})
	return t, err
}

// retryTransfers finishes transfers left posting.
func (s *Service) retryTransfers(ctx context.Context) (int, error) {
	stuck, err := s.q.StuckTransfers(ctx, s.Now().Add(-retryAfter))
	if err != nil {
		return 0, fmt.Errorf("stuck transfers: %w", err)
	}
	done := 0
	for _, t := range stuck {
		got, err := s.postTransfer(ctx, t)
		if err != nil && !isFinal(err) {
			return done, err
		}
		if got.Status != TransferPosting {
			done++
		}
	}
	return done, nil
}

// Beneficiary is an account a customer pays often.
type Beneficiary struct {
	ID            uuid.UUID `json:"id"`
	Nickname      string    `json:"nickname"`
	AccountNumber string    `json:"account_number"`
	Name          string    `json:"name"` // masked
	Currency      string    `json:"currency"`
	Available     bool      `json:"available"` // the account can receive money now
	CreatedAt     time.Time `json:"created_at"`
}

// Beneficiaries returns the user's saved recipients.
func (s *Service) Beneficiaries(ctx context.Context, userID uuid.UUID) ([]Beneficiary, error) {
	me, err := s.MyProfile(ctx, userID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListBeneficiaries(ctx, me.ID)
	if err != nil {
		return nil, fmt.Errorf("beneficiaries: %w", err)
	}
	list := make([]Beneficiary, len(rows))
	for i, r := range rows {
		list[i] = Beneficiary{
			ID: r.ID, Nickname: r.Nickname, AccountNumber: r.AccountNumber, Currency: r.Currency,
			Name: MaskedName(r.FirstName, r.LastName), CreatedAt: r.CreatedAt,
			Available: r.Status == AccountActive || r.Status == AccountDormant,
		}
	}
	return list, nil
}

// ErrBeneficiaryExists is a recipient saved already.
var ErrBeneficiaryExists = apperr.NewConflict("beneficiary_exists", "this account is saved already")

// AddBeneficiary saves an account the user pays often, by number.
func (s *Service) AddBeneficiary(ctx context.Context, userID uuid.UUID, number, nickname string) (Beneficiary, error) {
	nickname = strings.Join(strings.Fields(nickname), " ")
	if n := utf8.RuneCountInString(nickname); n < 1 || n > 50 {
		var v apperr.ValidationError
		v.AddCode("nickname", "required", "must be 1 to 50 characters long")
		return Beneficiary{}, v.Err()
	}
	rcpt, err := s.LookupRecipient(ctx, userID, number)
	if err != nil {
		return Beneficiary{}, err
	}
	me, err := s.MyProfile(ctx, userID)
	if err != nil {
		return Beneficiary{}, err
	}
	a, err := s.q.GetAccountByNumber(ctx, rcpt.AccountNumber)
	if err != nil {
		return Beneficiary{}, fmt.Errorf("get account: %w", err)
	}
	b, err := s.q.InsertBeneficiary(ctx, coredb.InsertBeneficiaryParams{CustomerID: me.ID, AccountID: a.ID, Nickname: nickname})
	if uniqueViolation(err) != "" {
		return Beneficiary{}, ErrBeneficiaryExists
	}
	if err != nil {
		return Beneficiary{}, fmt.Errorf("insert beneficiary: %w", err)
	}
	return Beneficiary{ID: b.ID, Nickname: b.Nickname, AccountNumber: a.AccountNumber, Name: rcpt.Name,
		Currency: a.Currency, Available: true, CreatedAt: b.CreatedAt}, nil
}

// ErrBeneficiaryNotFound is a saved recipient that isn't the user's.
var ErrBeneficiaryNotFound = fmt.Errorf("beneficiary %w", apperr.ErrNotFound)

// DeleteBeneficiary forgets a saved recipient.
func (s *Service) DeleteBeneficiary(ctx context.Context, userID, id uuid.UUID) error {
	me, err := s.MyProfile(ctx, userID)
	if err != nil {
		return err
	}
	n, err := s.q.DeleteBeneficiary(ctx, coredb.DeleteBeneficiaryParams{ID: id, CustomerID: me.ID})
	if err != nil {
		return fmt.Errorf("delete beneficiary: %w", err)
	}
	if n == 0 {
		return ErrBeneficiaryNotFound
	}
	return nil
}

// memo cuts a line's words to what the ledger keeps: 200 bytes, at a
// character, never in the middle of one.
func memo(s string) string {
	for len(s) > 200 {
		_, size := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-size]
	}
	return s
}
