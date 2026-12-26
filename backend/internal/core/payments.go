package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/core/coredb"
	"github.com/Heriel143/bank-system/backend/internal/core/coreevents"
	"github.com/Heriel143/bank-system/backend/internal/fx"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/audit"
	"github.com/Heriel143/bank-system/backend/internal/platform/httpx"
	"github.com/Heriel143/bank-system/backend/internal/platform/page"
	"github.com/Heriel143/bank-system/backend/internal/rails/railsclient"
	"github.com/Heriel143/bank-system/backend/internal/transfer/risk"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Payments: money out of the bank. Over TIPS to another bank or a phone
// wallet, or to pay a bill: GePG's, by control number, or a biller's, by
// reference. The other side is the rails service, which plays the world
// outside.
//
// A payment is written first, as posting. The ledger moves the money from
// the customer to the rail's settlement account, a liability: the bank owes
// it to the rail until the rail has it. Then the rail is asked, under the
// payment's own ID: it took the money, and the payment is sent; or it said
// no, and the money goes back, fee and all, and the payment is refunded. A
// step that gets no answer is retried by RetryPostings, under the same keys,
// so nothing moves twice.

// A payment's kind, and its status.
const (
	PaymentTIPS   = "tips"
	PaymentGePG   = "gepg"
	PaymentBiller = "biller"

	PaymentPosting   = "posting"
	PaymentSending   = "sending"
	PaymentSent      = "sent"
	PaymentRefunding = "refunding"
	PaymentRefunded  = "refunded"
	PaymentFailed    = "failed"
)

// The daily limits' channels: what a customer may cap on each account.
const (
	ChannelTransfer = "transfer"
	ChannelTIPS     = "tips"
	ChannelBill     = "bill"
)

// Rails is the outside world, as core sees it: railsclient.Client, or a
// fake in tests.
type Rails interface {
	Institutions(ctx context.Context) ([]railsclient.Institution, error)
	Lookup(ctx context.Context, institution, account string) (name, acct string, err error)
	CreditTIPS(ctx context.Context, ref, institution, account string, amount int64) (railsclient.Receipt, error)
	Bill(ctx context.Context, control string) (railsclient.Bill, error)
	PayBill(ctx context.Context, ref, control string, amount int64) (railsclient.Receipt, error)
	Billers(ctx context.Context) ([]railsclient.Biller, error)
	LookupBiller(ctx context.Context, code, reference string) (name, ref string, err error)
	PayBiller(ctx context.Context, ref, code, reference string, amount int64) (railsclient.Receipt, error)
	Agents(ctx context.Context, q string) ([]railsclient.Agent, error)
}

// WithRails connects the payments to the outside world.
func (s *Service) WithRails(r Rails) *Service {
	s.rails = r
	return s
}

// Errors clients see.
var (
	ErrPaymentNotFound = fmt.Errorf("payment %w", apperr.ErrNotFound)
	ErrNotOffered      = apperr.NewRule("not_offered", "this account can't make this kind of payment")
	ErrOwnLimit        = apperr.NewRule("own_limit", "this would pass the daily limit you set for this account")
	ErrPaymentReview   = apperr.NewRule("payment_review", "this payment needs the bank to check it: please visit your branch")
	ErrBillNotOpen     = apperr.NewRule("bill_not_open", "this bill can't be paid now")
	ErrBillAmount      = apperr.FieldError("amount", "bill_amount", "this bill takes only its exact amount")
	ErrBillTooMuch     = apperr.FieldError("amount", "more_than_due", "this is more than the bill still asks for")
	ErrBillerAmount    = apperr.FieldError("amount", "biller_amount", "this biller doesn't take this amount")
	ErrUnknownBiller   = fmt.Errorf("biller %w", apperr.ErrNotFound)
	ErrInvalidChannel  = apperr.FieldError("channel", "invalid_channel", "must be transfer, tips, bill or cash")
	ErrLimitAboveMax   = apperr.FieldError("limit", "above_max", "can't be more than the account's own daily limit")
	errRailsDown       = httpx.NewError(http.StatusServiceUnavailable, "rails_unavailable",
		"the payment network can't be reached now: try again in a minute")
)

// Payment is a payment, as the API shows it.
type Payment struct {
	ID            uuid.UUID  `json:"id"`
	Kind          string     `json:"kind"`
	FromAccountID uuid.UUID  `json:"from_account_id"`
	FromNumber    string     `json:"from_account_number,omitempty"`
	Amount        int64      `json:"amount"`
	Fee           int64      `json:"fee"`
	Currency      string     `json:"currency"`
	Target        string     `json:"target"`      // institution, control number, or biller code
	TargetName    string     `json:"target_name"` // M-Pesa; TRA; TANESCO LUKU
	Reference     string     `json:"reference,omitempty"`
	PayeeName     string     `json:"payee_name,omitempty"`
	Description   string     `json:"description,omitempty"`
	Status        string     `json:"status"`
	Receipt       string     `json:"receipt,omitempty"`
	Token         string     `json:"token,omitempty"`
	FailureReason string     `json:"failure_reason,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	SentAt        *time.Time `json:"sent_at,omitempty"`
	FinishedAt    *time.Time `json:"finished_at,omitempty"`
}

func toPayment(p coredb.Payment) Payment {
	return Payment{ID: p.ID, Kind: p.Kind, FromAccountID: p.FromAccountID, Amount: p.Amount, Fee: p.Fee,
		Currency: p.Currency, Target: p.Target, TargetName: p.TargetName, Reference: p.Reference,
		PayeeName: p.PayeeName, Description: p.Description, Status: p.Status, Receipt: p.Receipt, Token: p.Token,
		FailureReason: p.FailureReason, CreatedAt: p.CreatedAt, SentAt: p.SentAt, FinishedAt: p.FinishedAt}
}

// railsError is the rail's answer, in our errors: a refusal says what was
// wrong; anything else, that the rail can't be reached.
func railsError(err error) error {
	r, ok := railsclient.IsRefused(err)
	if !ok {
		slog.Warn("rails unavailable", "err", err)
		return errRailsDown
	}
	switch {
	case r.Status == http.StatusNotFound:
		return apperr.FieldError("account", "payee_not_found", "no one has this number: check it, and the network")
	case r.Code == "invalid_input":
		var v apperr.ValidationError
		for f, msg := range r.Fields {
			code := r.Codes[f]
			if code == "" {
				code = "invalid"
			}
			v.AddCode(f, code, msg)
		}
		if err := v.Err(); err != nil {
			return err
		}
		return apperr.FieldError("account", "invalid", r.Message)
	case r.Status == http.StatusConflict:
		return apperr.NewConflict(r.Code, r.Message)
	}
	return &apperr.RuleError{Code: r.Code, Message: r.Message}
}

func (s *Service) railsOrDown() (Rails, error) {
	if s.rails == nil {
		return nil, errRailsDown
	}
	return s.rails, nil
}

// Institutions lists the banks and wallets a customer may pay over TIPS.
func (s *Service) Institutions(ctx context.Context) ([]railsclient.Institution, error) {
	r, err := s.railsOrDown()
	if err != nil {
		return nil, err
	}
	list, err := r.Institutions(ctx)
	if err != nil {
		return nil, railsError(err)
	}
	return list, nil
}

// TIPSPayee is who is paid over TIPS: TIPS's name check.
type TIPSPayee struct {
	Institution     string `json:"institution"`
	InstitutionName string `json:"institution_name"`
	Kind            string `json:"kind"`    // bank or wallet
	Account         string `json:"account"` // a phone as 255…
	Name            string `json:"name"`
}

// LookupTIPS is the name behind an account at another bank or wallet.
func (s *Service) LookupTIPS(ctx context.Context, institution, account string) (TIPSPayee, error) {
	r, err := s.railsOrDown()
	if err != nil {
		return TIPSPayee{}, err
	}
	institution = strings.ToUpper(strings.TrimSpace(institution))
	list, err := r.Institutions(ctx)
	if err != nil {
		return TIPSPayee{}, railsError(err)
	}
	var inst *railsclient.Institution
	for i := range list {
		if list[i].Code == institution {
			inst = &list[i]
		}
	}
	if inst == nil {
		return TIPSPayee{}, apperr.FieldError("institution", "unknown_institution", "no bank or wallet on TIPS has this code")
	}
	name, acct, err := r.Lookup(ctx, institution, account)
	if err != nil {
		return TIPSPayee{}, railsError(err)
	}
	return TIPSPayee{Institution: inst.Code, InstitutionName: inst.Name, Kind: inst.Kind, Account: acct, Name: name}, nil
}

// GePGBill looks a bill up by its control number.
func (s *Service) GePGBill(ctx context.Context, control string) (railsclient.Bill, error) {
	r, err := s.railsOrDown()
	if err != nil {
		return railsclient.Bill{}, err
	}
	b, err := r.Bill(ctx, strings.ReplaceAll(strings.TrimSpace(control), " ", ""))
	if err != nil {
		if rf, ok := railsclient.IsRefused(err); ok && rf.Status == http.StatusNotFound {
			return railsclient.Bill{}, apperr.FieldError("control_number", "bill_not_found", "no bill has this control number")
		}
		return railsclient.Bill{}, railsError(err)
	}
	return b, nil
}

// Billers lists the companies customers pay by reference.
func (s *Service) Billers(ctx context.Context) ([]railsclient.Biller, error) {
	r, err := s.railsOrDown()
	if err != nil {
		return nil, err
	}
	list, err := r.Billers(ctx)
	if err != nil {
		return nil, railsError(err)
	}
	return list, nil
}

func (s *Service) biller(ctx context.Context, code string) (railsclient.Biller, error) {
	list, err := s.Billers(ctx)
	if err != nil {
		return railsclient.Biller{}, err
	}
	for _, b := range list {
		if b.Code == code {
			return b, nil
		}
	}
	return railsclient.Biller{}, ErrUnknownBiller
}

// BillPayee is who a reference belongs to, at a biller.
type BillPayee struct {
	Biller    string `json:"biller"`
	Reference string `json:"reference"`
	Name      string `json:"name"`
}

// LookupBiller is the name behind a reference: the meter's owner, the shop.
func (s *Service) LookupBiller(ctx context.Context, code, reference string) (BillPayee, error) {
	r, err := s.railsOrDown()
	if err != nil {
		return BillPayee{}, err
	}
	b, err := s.biller(ctx, code)
	if err != nil {
		return BillPayee{}, err
	}
	name, ref, err := r.LookupBiller(ctx, b.Code, reference)
	if err != nil {
		if rf, ok := railsclient.IsRefused(err); ok && rf.Status == http.StatusNotFound {
			return BillPayee{}, apperr.FieldError("reference", "payee_not_found", "no one has this "+strings.ToLower(b.RefLabel))
		}
		return BillPayee{}, railsError(err)
	}
	return BillPayee{Biller: b.Code, Reference: ref, Name: name}, nil
}

// PaymentRequest is what a customer asks to pay.
type PaymentRequest struct {
	FromAccountID uuid.UUID
	Kind          string // tips, gepg or biller
	Institution   string // tips: the bank or wallet's code
	Account       string // tips: the account, or phone
	ControlNumber string // gepg
	Biller        string // biller: its code
	Reference     string // biller: the meter, smartcard, phone
	Amount        int64  // gepg: 0 is the bill's amount due
	ClientKey     string // the Idempotency-Key header
}

// payee is what a payment pays, as the rail described it.
type payee struct {
	target, targetName, reference, name, description string
	channel                                          string
}

// resolve asks the rail who is paid, and checks the amount for bills.
func (s *Service) resolve(ctx context.Context, r *PaymentRequest) (payee, error) {
	switch r.Kind {
	case PaymentTIPS:
		p, err := s.LookupTIPS(ctx, r.Institution, r.Account)
		if err != nil {
			return payee{}, err
		}
		return payee{target: p.Institution, targetName: p.InstitutionName, reference: p.Account, name: p.Name,
			channel: ChannelTIPS}, nil
	case PaymentGePG:
		b, err := s.GePGBill(ctx, r.ControlNumber)
		if err != nil {
			return payee{}, err
		}
		if b.Status != "open" {
			return payee{}, &apperr.RuleError{Code: "bill_" + b.Status, Message: "this bill is " + b.Status + ": it can't be paid"}
		}
		switch {
		case r.Amount == 0:
			r.Amount = b.Due
		case b.PayType == "exact" && r.Amount != b.Due:
			return payee{}, ErrBillAmount
		case r.Amount > b.Due:
			return payee{}, ErrBillTooMuch
		}
		return payee{target: b.ControlNumber, targetName: b.Institution, name: b.Payer, description: b.Description,
			channel: ChannelBill}, nil
	case PaymentBiller:
		b, err := s.biller(ctx, strings.ToUpper(strings.TrimSpace(r.Biller)))
		if err != nil {
			return payee{}, err
		}
		if r.Amount > 0 && (r.Amount < b.MinAmount || r.Amount > b.MaxAmount) {
			return payee{}, ErrBillerAmount
		}
		p, err := s.LookupBiller(ctx, b.Code, r.Reference)
		if err != nil {
			return payee{}, err
		}
		return payee{target: b.Code, targetName: b.Name, reference: p.Reference, name: p.Name, description: b.Category,
			channel: ChannelBill}, nil
	}
	return payee{}, apperr.FieldError("kind", "invalid_kind", "must be tips, gepg or biller")
}

// Pay makes a payment out of the bank from one of the user's accounts. The
// same client key again returns the first payment, whatever happened to it.
func (s *Service) Pay(ctx context.Context, userID uuid.UUID, r PaymentRequest) (Payment, error) {
	if r.ClientKey == "" || len(r.ClientKey) > 100 {
		return Payment{}, ErrMissingClientKey
	}
	if r.Amount < 0 || (r.Amount == 0 && r.Kind != PaymentGePG) {
		return Payment{}, apperr.FieldError("amount", "invalid_amount", "must be more than zero, in minor units")
	}
	me, err := s.MyProfile(ctx, userID)
	if err != nil {
		return Payment{}, err
	}
	if prior, err := s.q.GetPaymentByKey(ctx, coredb.GetPaymentByKeyParams{CustomerID: me.ID, ClientKey: r.ClientKey}); err == nil {
		if prior.FromAccountID != r.FromAccountID || prior.Kind != r.Kind || (r.Amount != 0 && prior.Amount != r.Amount) {
			return Payment{}, ErrKeyReused
		}
		return s.describePayment(ctx, prior)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return Payment{}, fmt.Errorf("payment by key: %w", err)
	}
	// Who is paid, before anything is locked: the rail is a network away.
	who, err := s.resolve(ctx, &r)
	if err != nil {
		return Payment{}, err
	}

	var p coredb.Payment
	var decision risk.Decision
	err = s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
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
		product, err := q.GetProduct(ctx, from.ProductID)
		if err != nil {
			return fmt.Errorf("get product: %w", err)
		}
		feeOf := product.BillFee
		if r.Kind == PaymentTIPS {
			feeOf = product.TipsFee
		}
		if feeOf == nil || from.Currency != "TZS" {
			return ErrNotOffered
		}
		fee := *feeOf
		if err := s.checkLimits(ctx, q, from, product, who.channel, r.Amount); err != nil {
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
		assessment, err := s.screenPayment(ctx, userID, id, me.ID, from, who, r.Amount)
		if err != nil {
			return err
		}
		decision = assessment.Decision
		if payoutHeld(assessment) {
			if err := audit.Record(ctx, tx, audit.Event{
				Actor: userID.String(), Action: "payment.denied", Target: from.ID.String(),
				Details: map[string]any{"kind": r.Kind, "target": who.target, "reference": who.reference,
					"amount": r.Amount, "reasons": assessment.Reasons, "decision": assessment.Decision.String()},
			}); err != nil {
				return err
			}
			return errDenied{assessment.Reasons}
		}
		p, err = q.InsertPayment(ctx, coredb.InsertPaymentParams{
			CustomerID: me.ID, ClientKey: r.ClientKey, Kind: r.Kind, FromAccountID: from.ID, Amount: r.Amount,
			Fee: fee, Currency: from.Currency, Target: who.target, TargetName: who.targetName,
			Reference: who.reference, PayeeName: who.name, Description: memo(who.description),
			RiskReasons: nonNil(assessment.Reasons),
		})
		if uniqueViolation(err) == "payments_customer_id_client_key_key" {
			return errSameKeyRace
		}
		if err != nil {
			return fmt.Errorf("insert payment: %w", err)
		}
		if err := q.TouchAccount(ctx, from.ID); err != nil {
			return fmt.Errorf("touch account: %w", err)
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor: userID.String(), Action: "payment.send", Target: p.ID.String(),
			Details: map[string]any{"from": from.ID, "kind": r.Kind, "target": who.target, "reference": who.reference,
				"amount": r.Amount, "fee": fee, "currency": from.Currency, "risk": assessment.Reasons},
		})
	})
	var denied errDenied
	switch {
	case errors.As(err, &denied) && decision == risk.Deny:
		return Payment{}, ErrRiskDenied
	case errors.As(err, &denied):
		return Payment{}, ErrPaymentReview
	case errors.Is(err, errSameKeyRace):
		return s.Pay(ctx, userID, r)
	case err != nil:
		return Payment{}, err
	}
	p, err = s.advancePayment(ctx, p)
	if err != nil {
		return Payment{}, err
	}
	return s.describePayment(ctx, p)
}

// payoutHeld says whether the risk rules stop a payment out. There is no
// review queue for payments out, so one a person should look at first is
// refused, and the customer goes to their branch. Velocity out of reach is
// the exception: the daily limits still cap what can leave, and a cache
// that's down shouldn't stop every payment.
func payoutHeld(a risk.Assessment) bool {
	switch a.Decision {
	case risk.Deny:
		return true
	case risk.Review:
		for _, r := range a.Reasons {
			if r != "velocity_unknown" {
				return true
			}
		}
	}
	return false
}

// screenPayment runs the risk rules on a payment out, in US cents. The
// payee isn't one of our accounts, so its age is unknown: only whether this
// customer has paid it before counts.
func (s *Service) screenPayment(
	ctx context.Context, userID, id, customerID uuid.UUID, from coredb.Account, who payee, amount int64,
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
	paid, err := s.q.PaidPayeeBefore(ctx, coredb.PaidPayeeBeforeParams{CustomerID: customerID, Target: who.target, Reference: who.reference})
	if err != nil {
		return risk.Assessment{}, fmt.Errorf("paid before: %w", err)
	}
	// A bill is owed: its payee is never new in the rules' sense.
	signals := risk.Signals{Amount: dollars, ReceiverAge: 365 * 24 * time.Hour, PaidBefore: paid || who.channel == ChannelBill}
	if s.velocity == nil {
		signals.RecentUnknown = true
	} else if signals.Recent, err = s.velocity.Record(ctx, userID, id, dollars); err != nil {
		slog.WarnContext(ctx, "velocity unavailable", "payment", id, "err", err)
		signals.RecentUnknown = true
	}
	return s.risk.Evaluate(signals), nil
}

// spentToday is what left an account today, by channel: transfers to
// others, TIPS and bills.
func spentToday(ctx context.Context, q *coredb.Queries, accountID uuid.UUID) (map[string]int64, error) {
	transferred, err := q.TransferredToday(ctx, accountID)
	if err != nil {
		return nil, fmt.Errorf("transferred today: %w", err)
	}
	paid, err := q.PaidToday(ctx, accountID)
	if err != nil {
		return nil, fmt.Errorf("paid today: %w", err)
	}
	out := map[string]int64{ChannelTransfer: transferred, ChannelTIPS: 0, ChannelBill: 0}
	for _, p := range paid {
		if p.Kind == PaymentTIPS {
			out[ChannelTIPS] += p.Total
		} else {
			out[ChannelBill] += p.Total
		}
	}
	return out, nil
}

// checkLimits says whether amount may leave from by channel today: all
// channels together within the product's daily limit, and this one within
// the limit the customer set, if they did.
func (s *Service) checkLimits(
	ctx context.Context, q *coredb.Queries, from coredb.Account, product coredb.AccountProduct, channel string, amount int64,
) error {
	spent, err := spentToday(ctx, q, from.ID)
	if err != nil {
		return err
	}
	total := spent[ChannelTransfer] + spent[ChannelTIPS] + spent[ChannelBill]
	if total+amount > product.DailyTransferLimit {
		return ErrTransferLimit
	}
	own, err := q.AccountLimits(ctx, from.ID)
	if err != nil {
		return fmt.Errorf("account limits: %w", err)
	}
	for _, l := range own {
		if l.Channel == channel && spent[channel]+amount > l.DailyLimit {
			return ErrOwnLimit
		}
	}
	return nil
}

// advancePayment takes a payment as far as it can go now: to the ledger,
// to the rail, and back again if the rail says no. A ledger that refuses
// fails it, and that is the error; anything out of reach leaves it where it
// got to, for RetryPostings.
func (s *Service) advancePayment(ctx context.Context, p coredb.Payment) (coredb.Payment, error) {
	var err error
	if p.Status == PaymentPosting {
		if p, err = s.postPayment(ctx, p); err != nil || p.Status != PaymentSending {
			return p, err
		}
	}
	if p.Status == PaymentSending {
		if p, err = s.sendPayment(ctx, p); err != nil || p.Status != PaymentRefunding {
			return p, err
		}
	}
	if p.Status == PaymentRefunding {
		return s.refundPayment(ctx, p)
	}
	return p, nil
}

// lines are a payment's words, as the customer's statement shows them.
func (s *Service) lines(p coredb.Payment) (what, fee string) {
	switch p.Kind {
	case PaymentTIPS:
		return "TIPS to " + p.PayeeName + ", " + p.TargetName + " " + p.Reference, "TIPS fee: " + p.TargetName
	case PaymentGePG:
		return "GePG " + p.Target + ": " + p.TargetName + ", " + p.Description, "Bill payment fee: GePG"
	}
	return p.TargetName + " " + p.Reference, "Bill payment fee: " + p.TargetName
}

func settlementBook(kind string) string {
	if kind == PaymentTIPS {
		return "tips_settlement"
	}
	return "bills_settlement"
}

// postPayment moves the money out of the customer's account, to the rail's
// settlement account, and the fee to the bank.
func (s *Service) postPayment(ctx context.Context, p coredb.Payment) (coredb.Payment, error) {
	from, err := s.q.GetAccount(ctx, p.FromAccountID)
	if err != nil {
		return p, fmt.Errorf("get account: %w", err)
	}
	product, err := s.q.GetProduct(ctx, from.ProductID)
	if err != nil {
		return p, fmt.Errorf("get product: %w", err)
	}
	settlement, err := s.bookAccount(ctx, BookLiability, settlementBook(p.Kind), p.Currency)
	if err != nil {
		return p, err
	}
	what, feeLine := s.lines(p)
	post := Posting{
		Key:         p.ID.String(),
		Description: "Payment " + p.Kind + " from " + from.AccountNumber + " to " + p.Target,
		Debit:       from.LedgerAccountID,
		Credit:      settlement,
		DebitMemo:   memo(what),
		CreditMemo:  memo(what + " from " + from.AccountNumber),
		Amount:      p.Amount,
		Currency:    p.Currency,
		Floors:      map[uuid.UUID]int64{from.LedgerAccountID: product.MinBalance},
	}
	if p.Fee > 0 {
		income, err := s.bookAccount(ctx, BookIncome, "fee_income", p.Currency)
		if err != nil {
			return p, err
		}
		post.Extra = []Leg{
			{Account: from.LedgerAccountID, Debit: true, Amount: p.Fee, Memo: memo(feeLine)},
			{Account: income, Amount: p.Fee, Memo: memo(feeLine)},
		}
	}
	ledgerTx, postErr := s.ledger.Post(ctx, post)
	if postErr != nil && !isFinal(postErr) {
		slog.WarnContext(ctx, "payment posting will be retried", "payment", p.ID, "err", postErr)
		return p, nil
	}
	var done coredb.Payment
	if postErr != nil {
		done, err = s.q.MarkPaymentFailed(ctx, coredb.MarkPaymentFailedParams{ID: p.ID, FailureReason: reason(postErr)})
	} else {
		done, err = s.q.MarkPaymentSending(ctx, coredb.MarkPaymentSendingParams{ID: p.ID, LedgerTxID: &ledgerTx})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return s.q.GetPayment(ctx, p.ID) // a retry got there first
	}
	if err != nil {
		return p, fmt.Errorf("mark payment: %w", err)
	}
	if postErr != nil {
		return done, postErr
	}
	return done, nil
}

// sendPayment asks the rail to take the money, under the payment's ID.
func (s *Service) sendPayment(ctx context.Context, p coredb.Payment) (coredb.Payment, error) {
	r, err := s.railsOrDown()
	if err != nil {
		return p, nil // not connected: it waits, like a rail out of reach
	}
	ref := p.ID.String()
	var rc railsclient.Receipt
	switch p.Kind {
	case PaymentTIPS:
		rc, err = r.CreditTIPS(ctx, ref, p.Target, p.Reference, p.Amount)
	case PaymentGePG:
		rc, err = r.PayBill(ctx, ref, p.Target, p.Amount)
	default:
		rc, err = r.PayBiller(ctx, ref, p.Target, p.Reference, p.Amount)
	}
	refused, isRefused := railsclient.IsRefused(err)
	if err != nil && !isRefused {
		slog.WarnContext(ctx, "payment will be sent again", "payment", p.ID, "err", err)
		return p, nil
	}
	var done coredb.Payment
	err = s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		var err error
		if isRefused {
			why := refused.Code
			if why == "" || why == "invalid_input" {
				why = "declined"
			}
			done, err = q.MarkPaymentRefunding(ctx, coredb.MarkPaymentRefundingParams{ID: p.ID, FailureReason: why})
		} else {
			done, err = q.MarkPaymentSent(ctx, coredb.MarkPaymentSentParams{ID: p.ID, Receipt: rc.Receipt, Token: rc.Token, PayeeName: rc.Name})
		}
		if errors.Is(err, pgx.ErrNoRows) {
			done, err = q.GetPayment(ctx, p.ID)
			return err
		}
		if err != nil || isRefused {
			return err
		}
		return s.paymentEvent(ctx, q, coreevents.PaymentSent, done)
	})
	if err != nil {
		return p, err
	}
	return done, nil
}

// refundPayment gives the money back, fee and all, from the rail's
// settlement account, under a key of its own.
func (s *Service) refundPayment(ctx context.Context, p coredb.Payment) (coredb.Payment, error) {
	from, err := s.q.GetAccount(ctx, p.FromAccountID)
	if err != nil {
		return p, fmt.Errorf("get account: %w", err)
	}
	settlement, err := s.bookAccount(ctx, BookLiability, settlementBook(p.Kind), p.Currency)
	if err != nil {
		return p, err
	}
	what, _ := s.lines(p)
	post := Posting{
		Key:         p.ID.String() + ":refund",
		Description: "Refund of payment " + p.ID.String(),
		Debit:       settlement,
		Credit:      from.LedgerAccountID,
		DebitMemo:   memo("Returned: " + what + " from " + from.AccountNumber),
		CreditMemo:  memo("Returned: " + what),
		Amount:      p.Amount,
		Currency:    p.Currency,
	}
	if p.Fee > 0 {
		income, err := s.bookAccount(ctx, BookIncome, "fee_income", p.Currency)
		if err != nil {
			return p, err
		}
		post.Extra = []Leg{
			{Account: income, Debit: true, Amount: p.Fee, Memo: "Fee returned: payment refused"},
			{Account: from.LedgerAccountID, Amount: p.Fee, Memo: "Fee returned"},
		}
	}
	refundTx, err := s.ledger.Post(ctx, post)
	if err != nil {
		// Money the bank owes back: never given up on. A person sees it in
		// the logs if the ledger keeps saying no.
		slog.WarnContext(ctx, "payment refund will be retried", "payment", p.ID, "err", err)
		return p, nil
	}
	var done coredb.Payment
	err = s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		var err error
		done, err = q.MarkPaymentRefunded(ctx, coredb.MarkPaymentRefundedParams{ID: p.ID, RefundTxID: &refundTx})
		if errors.Is(err, pgx.ErrNoRows) {
			done, err = q.GetPayment(ctx, p.ID)
			return err
		}
		if err != nil {
			return err
		}
		return s.paymentEvent(ctx, q, coreevents.PaymentRefunded, done)
	})
	if err != nil {
		return p, err
	}
	return done, nil
}

// paymentEvent tells the customer what became of their payment.
func (s *Service) paymentEvent(ctx context.Context, q *coredb.Queries, typ string, p coredb.Payment) error {
	a, err := q.GetAccount(ctx, p.FromAccountID)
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
	return enqueue(ctx, q, typ, p.ID, coreevents.Payment{
		ID: p.ID,
		Account: coreevents.Account{ID: a.ID, Number: a.AccountNumber, CustomerID: c.ID, UserID: c.UserID,
			FirstName: c.FirstName, ProductName: product.Name, Currency: a.Currency},
		Kind: p.Kind, Target: p.Target, TargetName: p.TargetName, Reference: p.Reference, PayeeName: p.PayeeName,
		Amount: p.Amount, Fee: p.Fee, Currency: p.Currency, Receipt: p.Receipt, Token: p.Token, Reason: p.FailureReason,
	})
}

// retryPayments takes unfinished payments on, from wherever they stopped.
func (s *Service) retryPayments(ctx context.Context) (int, error) {
	stuck, err := s.q.UnfinishedPayments(ctx, s.Now().Add(-retryAfter))
	if err != nil {
		return 0, fmt.Errorf("unfinished payments: %w", err)
	}
	done := 0
	for _, p := range stuck {
		before := p.Status
		got, err := s.advancePayment(ctx, p)
		if err != nil && !isFinal(err) {
			return done, err
		}
		if got.Status != before {
			done++
		}
	}
	return done, nil
}

func (s *Service) describePayment(ctx context.Context, p coredb.Payment) (Payment, error) {
	out := toPayment(p)
	a, err := s.q.GetAccount(ctx, p.FromAccountID)
	if err != nil {
		return Payment{}, fmt.Errorf("get account: %w", err)
	}
	out.FromNumber = a.AccountNumber
	return out, nil
}

// PaymentPage is a page of payments, newest first.
type PaymentPage struct {
	Payments   []Payment `json:"payments"`
	NextCursor string    `json:"next_cursor,omitempty"`
}

// MyPayments returns the user's payments out of the bank, newest first.
func (s *Service) MyPayments(ctx context.Context, userID uuid.UUID, cursor string, limit int) (PaymentPage, error) {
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
		return PaymentPage{}, err
	}
	if before == 0 {
		before = 1<<63 - 1
	}
	me, err := s.MyProfile(ctx, userID)
	if err != nil {
		return PaymentPage{}, err
	}
	rows, err := s.q.CustomerPayments(ctx, coredb.CustomerPaymentsParams{CustomerID: me.ID, Before: before, PageSize: int32(limit + 1)})
	if err != nil {
		return PaymentPage{}, fmt.Errorf("payments: %w", err)
	}
	numbers := map[uuid.UUID]string{}
	out := PaymentPage{Payments: make([]Payment, 0, min(len(rows), limit))}
	for i, r := range rows {
		if i == limit {
			out.NextCursor = page.Encode(rows[i-1].Seq)
			break
		}
		p := toPayment(r)
		if n, ok := numbers[r.FromAccountID]; ok {
			p.FromNumber = n
		} else if a, err := s.q.GetAccount(ctx, r.FromAccountID); err == nil {
			p.FromNumber, numbers[r.FromAccountID] = a.AccountNumber, a.AccountNumber
		}
		out.Payments = append(out.Payments, p)
	}
	return out, nil
}

// MyPayment returns one of the user's payments: its receipt.
func (s *Service) MyPayment(ctx context.Context, userID, id uuid.UUID) (Payment, error) {
	me, err := s.MyProfile(ctx, userID)
	if err != nil {
		return Payment{}, err
	}
	p, err := s.q.GetPayment(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && p.CustomerID != me.ID) {
		return Payment{}, ErrPaymentNotFound
	}
	if err != nil {
		return Payment{}, fmt.Errorf("get payment: %w", err)
	}
	return s.describePayment(ctx, p)
}

// Limit is one channel's daily limit on an account.
type Limit struct {
	Channel string `json:"channel"`
	Limit   int64  `json:"limit"` // what may leave by this channel in a day
	Max     int64  `json:"max"`   // the most it may be: the product's daily limit
	Used    int64  `json:"used"`  // left by it today
	Own     bool   `json:"own"`   // the customer set it
}

// Limits are an account's daily limits, by channel.
func (s *Service) Limits(ctx context.Context, userID, accountID uuid.UUID) ([]Limit, error) {
	a, product, err := s.myAccountProduct(ctx, userID, accountID)
	if err != nil {
		return nil, err
	}
	spent, err := spentToday(ctx, s.q, a.ID)
	if err != nil {
		return nil, err
	}
	own, err := s.q.AccountLimits(ctx, a.ID)
	if err != nil {
		return nil, fmt.Errorf("account limits: %w", err)
	}
	set := map[string]int64{}
	for _, l := range own {
		set[l.Channel] = l.DailyLimit
	}
	channels := []string{ChannelTransfer}
	if product.TipsFee != nil {
		channels = append(channels, ChannelTIPS)
	}
	if product.BillFee != nil {
		channels = append(channels, ChannelBill)
	}
	out := make([]Limit, len(channels), len(channels)+1)
	for i, ch := range channels {
		l, ok := set[ch]
		if !ok {
			l = product.DailyTransferLimit
		}
		out[i] = Limit{Channel: ch, Limit: l, Max: product.DailyTransferLimit, Used: spent[ch], Own: ok}
	}
	// Cash has a limit of its own: the product's daily withdrawal limit.
	if product.CashFee != nil {
		cash, err := cashToday(ctx, s.q, a.ID)
		if err != nil {
			return nil, err
		}
		l, ok := set[ChannelCash]
		if !ok {
			l = product.DailyWithdrawalLimit
		}
		out = append(out, Limit{Channel: ChannelCash, Limit: l, Max: product.DailyWithdrawalLimit, Used: cash, Own: ok})
	}
	// Cards: at shops and ATMs, within the product's transfer limit.
	if product.CardFee != nil {
		card, err := cardToday(ctx, s.q, a.ID)
		if err != nil {
			return nil, err
		}
		l, ok := set[ChannelCard]
		if !ok {
			l = min(defaultCardLimit, product.DailyTransferLimit)
		}
		out = append(out, Limit{Channel: ChannelCard, Limit: l, Max: product.DailyTransferLimit, Used: card, Own: ok})
	}
	return out, nil
}

func (s *Service) myAccountProduct(ctx context.Context, userID, accountID uuid.UUID) (coredb.Account, coredb.AccountProduct, error) {
	me, err := s.MyProfile(ctx, userID)
	if err != nil {
		return coredb.Account{}, coredb.AccountProduct{}, err
	}
	a, err := s.q.GetAccount(ctx, accountID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && a.CustomerID != me.ID) {
		return coredb.Account{}, coredb.AccountProduct{}, ErrAccountNotFound
	}
	if err != nil {
		return coredb.Account{}, coredb.AccountProduct{}, fmt.Errorf("get account: %w", err)
	}
	product, err := s.q.GetProduct(ctx, a.ProductID)
	if err != nil {
		return coredb.Account{}, coredb.AccountProduct{}, fmt.Errorf("get product: %w", err)
	}
	return a, product, nil
}

// SetLimit sets one channel's daily limit on an account. Lowering it is
// always allowed; raising it is like moving money, so confirm, which checks
// the PIN or fingerprint the app sent, is asked first.
func (s *Service) SetLimit(ctx context.Context, userID, accountID uuid.UUID, channel string, limit int64, confirm func() error) ([]Limit, error) {
	if channel != ChannelTransfer && channel != ChannelTIPS && channel != ChannelBill && channel != ChannelCash && channel != ChannelCard {
		return nil, ErrInvalidChannel
	}
	if limit < 0 {
		return nil, apperr.FieldError("limit", "invalid", "can't be less than zero")
	}
	now, err := s.Limits(ctx, userID, accountID)
	if err != nil {
		return nil, err
	}
	var current *Limit
	for i := range now {
		if now[i].Channel == channel {
			current = &now[i]
		}
	}
	if current == nil {
		return nil, ErrNotOffered
	}
	if limit > current.Max {
		return nil, ErrLimitAboveMax
	}
	if limit > current.Limit {
		if err := confirm(); err != nil {
			return nil, err
		}
	}
	if err := s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		if err := q.SetAccountLimit(ctx, coredb.SetAccountLimitParams{AccountID: accountID, Channel: channel, DailyLimit: limit}); err != nil {
			return fmt.Errorf("set limit: %w", err)
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor: userID.String(), Action: "account.limit", Target: accountID.String(),
			Details: map[string]any{"channel": channel, "from": current.Limit, "to": limit},
		})
	}); err != nil {
		return nil, err
	}
	return s.Limits(ctx, userID, accountID)
}
