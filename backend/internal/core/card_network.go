package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/core/coredb"
	"github.com/Heriel143/bank-system/backend/internal/core/coreevents"
	"github.com/Heriel143/bank-system/backend/internal/fx"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/vault/vaultclient"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// The card network's side of a card: rails, as the network, asks to
// authorize a payment, then settles, reverses or refunds it.
//
// Approving holds the money: the customer's account to the card holds
// account. Settling moves what the shop took to the card settlement
// account, which the network is owed, any fx fee to the bank, and the rest
// back. Reversing, or 7 days without settling, gives it all back. A refund
// is the settlement account paying the customer.

// Where a card was used, and how a card payment stands.
const (
	EntryOnline      = "online"
	EntryContactless = "contactless"
	EntryChip        = "chip"
	EntryATM         = "atm"

	CardPurchase = "purchase"
	CardRefund   = "refund"

	CardHolding   = "holding"
	CardHeld      = "held"
	CardSettling  = "settling"
	CardSettled   = "settled"
	CardReleasing = "releasing"
	CardReleased  = "released"
	CardRefunding = "refunding"
	CardRefunded  = "refunded"
	CardDeclined  = "declined"

	// CardHoldLife is how long a hold waits for the network to settle it.
	CardHoldLife = 7 * 24 * time.Hour
	// TapWithoutPIN is the most a tap may be without the PIN: TSh 100,000.
	TapWithoutPIN = 10_000_000
	// fxFeeBasisPoints is the fee on a payment in another currency: 2.5%.
	fxFeeBasisPoints = 250
	homeCountry      = "TZ"
)

// Decline reasons the network is told, and the customer sees.
const (
	DeclineUnknown        = "card_unknown"
	DeclineClosed         = "card_closed"
	DeclineExpired        = "card_expired"
	DeclineNotActive      = "card_not_active"
	DeclineFrozen         = "card_frozen"
	DeclineOnlineOff      = "online_off"
	DeclineContactlessOff = "contactless_off"
	DeclineAbroadOff      = "abroad_off"
	DeclineVirtualOnline  = "virtual_online_only"
	DeclineCVV            = "cvv_wrong"
	DeclineExpiry         = "expiry_wrong"
	DeclinePINRequired    = "pin_required"
	DeclinePINWrong       = "pin_wrong"
	DeclinePINBlocked     = "pin_blocked"
	DeclineFunds          = "insufficient_funds"
	DeclineLimit          = "limit_exceeded"
	DeclineRisk           = "risk_declined"
	DeclineCurrency       = "currency_not_supported"
	DeclineAccount        = "account_not_active"
	DeclineUnavailable    = "issuer_unavailable"
)

// Errors the network sees.
var (
	ErrCardPaymentNotFound = fmt.Errorf("card payment %w", apperr.ErrNotFound)
	ErrNotHeld             = apperr.NewRule("not_held", "this payment isn't held: settled, reversed or declined already")
	ErrCaptureTooMuch      = apperr.NewRule("capture_too_much", "more than was approved")
	ErrRefundTooMuch       = apperr.NewRule("refund_too_much", "more than was settled, less what was refunded")
)

// CardAuthRequest is the network asking whether a card may pay.
type CardAuthRequest struct {
	NetworkRef string
	PAN        string
	ExpMonth   int
	ExpYear    int
	CVV        string // online
	PIN        string // chip, ATM, and a big tap
	MerchantID string
	Merchant   string
	Country    string
	Entry      string
	Amount     int64 // in the shop's currency, minor units
	Currency   string
}

// CardAuth is the answer.
type CardAuth struct {
	ID       uuid.UUID `json:"id,omitzero"`
	Approved bool      `json:"approved"`
	Reason   string    `json:"reason,omitempty"`
	Status   string    `json:"status,omitempty"`
	Amount   int64     `json:"amount,omitempty"` // in the account's currency, fx fee and all
	Currency string    `json:"currency,omitempty"`
	Last4    string    `json:"last4,omitempty"`
}

func toCardAuth(p coredb.CardPayment, last4 string) CardAuth {
	a := CardAuth{ID: p.ID, Status: p.Status, Reason: p.Reason, Amount: p.Amount, Currency: p.Currency, Last4: last4}
	switch p.Status {
	case CardHeld, CardSettling, CardSettled:
		a.Approved = true
	case CardReleasing, CardReleased:
		a.Approved = p.Reason != "not_confirmed"
	case CardHolding:
		a.Reason = DeclineUnavailable // the network was told no; the retry gives it back
	}
	if a.Approved && p.Status != CardHeld {
		a.Reason = ""
	}
	return a
}

// CardPayment is a card payment, as its owner sees it.
type CardPayment struct {
	ID           uuid.UUID  `json:"id"`
	CardID       uuid.UUID  `json:"card_id"`
	Kind         string     `json:"kind"` // purchase or refund
	Merchant     string     `json:"merchant"`
	Country      string     `json:"country"`
	Entry        string     `json:"entry"`
	Amount       int64      `json:"amount"`
	Currency     string     `json:"currency"`
	ShopAmount   int64      `json:"shop_amount"`
	ShopCurrency string     `json:"shop_currency"`
	FxFee        int64      `json:"fx_fee"`
	Captured     int64      `json:"captured"`
	Refunded     int64      `json:"refunded"`
	Status       string     `json:"status"`
	Reason       string     `json:"reason,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	FinishedAt   *time.Time `json:"finished_at,omitempty"`
}

func toCardPayment(p coredb.CardPayment) CardPayment {
	return CardPayment{
		ID: p.ID, CardID: p.CardID, Kind: p.Kind, Merchant: p.Merchant, Country: p.Country, Entry: p.Entry,
		Amount: p.Amount, Currency: p.Currency, ShopAmount: p.ShopAmount, ShopCurrency: p.ShopCurrency,
		FxFee: p.FxFee, Captured: p.Captured, Refunded: p.Refunded, Status: p.Status, Reason: p.Reason,
		CreatedAt: p.CreatedAt, FinishedAt: p.FinishedAt,
	}
}

func (r CardAuthRequest) validate() error {
	var v apperr.ValidationError
	if r.NetworkRef == "" || len(r.NetworkRef) > 64 {
		v.Add("network_ref", "is required, up to 64 characters")
	}
	switch r.Entry {
	case EntryOnline, EntryContactless, EntryChip, EntryATM:
	default:
		v.AddCode("entry", "invalid", "must be online, contactless, chip or atm")
	}
	if r.Amount <= 0 {
		v.AddCode("amount", "invalid_amount", "must be more than zero, in minor units")
	}
	if len(r.Currency) != 3 {
		v.AddCode("currency", "invalid", "must be a currency code, like TZS")
	}
	if len(r.Country) != 2 || strings.ToUpper(r.Country) != r.Country {
		v.AddCode("country", "invalid", "must be a country code, like TZ")
	}
	if r.Merchant == "" || r.MerchantID == "" {
		v.Add("merchant", "is required")
	}
	return v.Err()
}

// AuthorizeCard decides a card payment: approved, the money held; or
// declined, with why. The same network reference again gets the first
// answer. An error is the bank unable to answer at all.
func (s *Service) AuthorizeCard(ctx context.Context, r CardAuthRequest) (CardAuth, error) {
	if err := r.validate(); err != nil {
		return CardAuth{}, err
	}
	v, err := s.vaultOrDown()
	if err != nil {
		return CardAuth{}, err
	}
	if prior, err := s.q.GetCardPaymentByRef(ctx, r.NetworkRef); err == nil {
		c, err := s.q.GetCard(ctx, prior.CardID)
		if err != nil {
			return CardAuth{}, fmt.Errorf("get card: %w", err)
		}
		return toCardAuth(prior, c.Last4), nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return CardAuth{}, fmt.Errorf("payment by ref: %w", err)
	}

	cvv := ""
	if r.Entry == EntryOnline {
		cvv = r.CVV
		if cvv == "" {
			cvv = "-" // online always asks for it: none given is a wrong one
		}
	}
	vc, refused, err := v.Lookup(ctx, r.PAN, r.ExpMonth, r.ExpYear, cvv)
	if vr, ok := vaultclient.IsRefused(err); ok && vr.Code == "card_unknown" {
		return CardAuth{Reason: DeclineUnknown}, nil
	}
	if err != nil {
		return CardAuth{}, vaultError(err)
	}
	card, err := s.q.GetCardByToken(ctx, vc.Token)
	if errors.Is(err, pgx.ErrNoRows) {
		return CardAuth{Reason: DeclineUnknown}, nil // issued, but never given to anyone
	}
	if err != nil {
		return CardAuth{}, fmt.Errorf("card by token: %w", err)
	}
	a, err := s.q.GetAccount(ctx, card.AccountID)
	if err != nil {
		return CardAuth{}, fmt.Errorf("get account: %w", err)
	}

	// What it costs, in the account's currency.
	amount, fee := r.Amount, int64(0)
	if r.Currency != a.Currency {
		rate, err := s.rates.Rate(ctx, r.Currency, a.Currency)
		if err != nil {
			return s.declineCard(ctx, r, card, a, 0, 0, DeclineCurrency)
		}
		if amount, err = fx.Convert(r.Amount, r.Currency, a.Currency, rate, fx.Up); err != nil {
			return s.declineCard(ctx, r, card, a, 0, 0, DeclineCurrency)
		}
		fee = (amount*fxFeeBasisPoints + 9999) / 10000 // rounded up
		amount += fee
	}

	reason := ""
	switch {
	case refused == "card_closed":
		reason = DeclineClosed
	case refused == "cvv_wrong":
		reason = DeclineCVV
	case refused == "expiry_wrong":
		reason = DeclineExpiry
	case card.Status == CardExpired:
		reason = DeclineExpired
	case card.Status == CardCancelled:
		reason = DeclineClosed
	case card.Status != CardActive:
		reason = DeclineNotActive
	case card.Frozen:
		reason = DeclineFrozen
	case card.Kind == CardVirtual && r.Entry != EntryOnline:
		reason = DeclineVirtualOnline
	case r.Entry == EntryOnline && !card.Online:
		reason = DeclineOnlineOff
	case r.Entry == EntryContactless && !card.Contactless:
		reason = DeclineContactlessOff
	case r.Country != homeCountry && !card.Abroad:
		reason = DeclineAbroadOff
	case a.Status != AccountActive:
		reason = DeclineAccount
	}
	if reason != "" {
		return s.declineCard(ctx, r, card, a, amount, fee, reason)
	}
	// The PIN: at a till with the chip, at an ATM, and on a big tap.
	if r.Entry == EntryChip || r.Entry == EntryATM || (r.Entry == EntryContactless && amount > TapWithoutPIN) {
		if r.PIN == "" {
			return s.declineCard(ctx, r, card, a, amount, fee, DeclinePINRequired)
		}
		res, err := v.VerifyPIN(ctx, card.VaultToken, r.PIN)
		if err != nil {
			return CardAuth{}, vaultError(err)
		}
		switch res {
		case vaultclient.PINOK:
		case vaultclient.PINWrong:
			return s.declineCard(ctx, r, card, a, amount, fee, DeclinePINWrong)
		case vaultclient.PINJustBlocked:
			if err := s.inTx(ctx, func(_ pgx.Tx, q *coredb.Queries) error {
				if err := q.SetCardPINBlocked(ctx, coredb.SetCardPINBlockedParams{ID: card.ID, PinBlocked: true}); err != nil {
					return fmt.Errorf("pin blocked: %w", err)
				}
				return s.cardEvent(ctx, q, coreevents.CardPINBlocked, card)
			}); err != nil {
				return CardAuth{}, err
			}
			return s.declineCard(ctx, r, card, a, amount, fee, DeclinePINBlocked)
		default:
			return s.declineCard(ctx, r, card, a, amount, fee, DeclinePINBlocked)
		}
	}

	// The limits and the rules, then a row that counts against the limit at
	// once: two payments at the same moment can't both slip under it.
	var p coredb.CardPayment
	err = s.inTx(ctx, func(_ pgx.Tx, q *coredb.Queries) error {
		from, err := q.GetAccountForUpdate(ctx, a.ID)
		if err != nil {
			return fmt.Errorf("lock account: %w", err)
		}
		limits, err := s.cardLimit(ctx, q, from)
		if err != nil {
			return err
		}
		spent, err := q.CardSpentToday(ctx, from.ID)
		if err != nil {
			return fmt.Errorf("card spent today: %w", err)
		}
		owner, err := q.GetCustomer(ctx, from.CustomerID)
		if err != nil {
			return fmt.Errorf("get customer: %w", err)
		}
		reason := ""
		if spent+amount > limits {
			reason = DeclineLimit
		} else {
			assessment, err := s.screenPayment(ctx, owner.UserID, uuid.New(), from.CustomerID, from,
				payee{target: "card", reference: r.MerchantID, channel: ChannelCard}, amount)
			if err != nil {
				return err
			}
			if payoutHeld(assessment) {
				reason = DeclineRisk
			}
		}
		status := CardHolding
		if reason != "" {
			status = CardDeclined
		}
		p, err = q.InsertCardPayment(ctx, coredb.InsertCardPaymentParams{
			NetworkRef: r.NetworkRef, Kind: CardPurchase, CardID: card.ID, AccountID: from.ID, CustomerID: from.CustomerID,
			Merchant: memo(r.Merchant), MerchantID: r.MerchantID, Country: r.Country, Entry: r.Entry,
			ShopAmount: r.Amount, ShopCurrency: r.Currency, Amount: amount, FxFee: fee, Currency: from.Currency,
			Status: status, Reason: reason, ExpiresAt: s.Now().Add(CardHoldLife),
		})
		if uniqueViolation(err) != "" {
			return errSameKeyRace
		}
		if err != nil {
			return fmt.Errorf("insert card payment: %w", err)
		}
		if status == CardDeclined {
			return s.cardPaymentEvent(ctx, q, coreevents.CardDeclined, p)
		}
		return nil
	})
	if errors.Is(err, errSameKeyRace) {
		return s.AuthorizeCard(ctx, r)
	}
	if err != nil {
		return CardAuth{}, err
	}
	if p.Status == CardDeclined {
		return toCardAuth(p, card.Last4), nil
	}
	p, err = s.holdCard(ctx, p, true)
	if err != nil {
		return CardAuth{}, err
	}
	if p.Status == CardHolding {
		// The ledger didn't answer: the network hears no, and the retry
		// gives back whatever it held.
		return CardAuth{ID: p.ID, Reason: DeclineUnavailable, Last4: card.Last4}, nil
	}
	if p.Status == CardHeld && p.Entry == EntryATM {
		// The cash is out of the machine: settled at once.
		if p, err = s.captureCard(ctx, p, p.Amount-p.FxFee); err != nil {
			return CardAuth{}, err
		}
	}
	return toCardAuth(p, card.Last4), nil
}

// cardLimit is what an account's cards may spend in a day.
func (s *Service) cardLimit(ctx context.Context, q *coredb.Queries, a coredb.Account) (int64, error) {
	product, err := q.GetProduct(ctx, a.ProductID)
	if err != nil {
		return 0, fmt.Errorf("get product: %w", err)
	}
	own, err := q.AccountLimits(ctx, a.ID)
	if err != nil {
		return 0, fmt.Errorf("account limits: %w", err)
	}
	for _, l := range own {
		if l.Channel == ChannelCard {
			return l.DailyLimit, nil
		}
	}
	return min(defaultCardLimit, product.DailyTransferLimit), nil
}

// declineCard records a decline the customer should hear about.
func (s *Service) declineCard(ctx context.Context, r CardAuthRequest, card coredb.Card, a coredb.Account, amount, fee int64, reason string) (CardAuth, error) {
	var p coredb.CardPayment
	err := s.inTx(ctx, func(_ pgx.Tx, q *coredb.Queries) error {
		var err error
		p, err = q.InsertCardPayment(ctx, coredb.InsertCardPaymentParams{
			NetworkRef: r.NetworkRef, Kind: CardPurchase, CardID: card.ID, AccountID: a.ID, CustomerID: a.CustomerID,
			Merchant: memo(r.Merchant), MerchantID: r.MerchantID, Country: r.Country, Entry: r.Entry,
			ShopAmount: r.Amount, ShopCurrency: r.Currency, Amount: amount, FxFee: fee, Currency: a.Currency,
			Status: CardDeclined, Reason: reason, ExpiresAt: s.Now(),
		})
		if uniqueViolation(err) != "" {
			return errSameKeyRace
		}
		if err != nil {
			return fmt.Errorf("insert decline: %w", err)
		}
		return s.cardPaymentEvent(ctx, q, coreevents.CardDeclined, p)
	})
	if errors.Is(err, errSameKeyRace) {
		return s.AuthorizeCard(ctx, r)
	}
	if err != nil {
		return CardAuth{}, err
	}
	return toCardAuth(p, card.Last4), nil
}

func cardMemo(last4, merchant string) string {
	return memo("Card •••• " + last4 + ", " + merchant)
}

// holdCard posts a hold to the ledger. fresh is the network still
// waiting: a hold that lands later, on a retry, is given straight back.
func (s *Service) holdCard(ctx context.Context, p coredb.CardPayment, fresh bool) (coredb.CardPayment, error) {
	a, err := s.q.GetAccount(ctx, p.AccountID)
	if err != nil {
		return p, fmt.Errorf("get account: %w", err)
	}
	product, err := s.q.GetProduct(ctx, a.ProductID)
	if err != nil {
		return p, fmt.Errorf("get product: %w", err)
	}
	card, err := s.q.GetCard(ctx, p.CardID)
	if err != nil {
		return p, fmt.Errorf("get card: %w", err)
	}
	holds, err := s.bookAccount(ctx, BookLiability, "card_holds", p.Currency)
	if err != nil {
		return p, err
	}
	tx, postErr := s.ledger.Post(ctx, Posting{
		Key:         p.ID.String(),
		Description: "Card payment, " + p.Merchant,
		Debit:       a.LedgerAccountID, Credit: holds,
		DebitMemo: cardMemo(card.Last4, p.Merchant), CreditMemo: memo("Card hold for " + a.AccountNumber + ", " + p.Merchant),
		Amount: p.Amount, Currency: p.Currency,
		Floors: map[uuid.UUID]int64{a.LedgerAccountID: product.MinBalance},
	})
	if postErr != nil && !isFinal(postErr) {
		slog.WarnContext(ctx, "card hold will be retried", "payment", p.ID, "err", postErr)
		return p, nil
	}
	var done coredb.CardPayment
	err = s.inTx(ctx, func(_ pgx.Tx, q *coredb.Queries) error {
		var err error
		if postErr != nil {
			why := reason(postErr)
			if why == "below_min_balance" || why == "insufficient_funds" {
				why = DeclineFunds
			}
			done, err = q.MarkCardPaymentDeclined(ctx, coredb.MarkCardPaymentDeclinedParams{ID: p.ID, Reason: why})
			if err != nil {
				return err
			}
			if fresh {
				return s.cardPaymentEvent(ctx, q, coreevents.CardDeclined, done)
			}
			return nil
		}
		if done, err = q.MarkCardPaymentHeld(ctx, coredb.MarkCardPaymentHeldParams{ID: p.ID, HoldTxID: &tx}); err != nil {
			return err
		}
		if !fresh {
			// The network was told no: give it back.
			done, err = q.ReleaseCardPayment(ctx, coredb.ReleaseCardPaymentParams{ID: p.ID, Reason: "not_confirmed"})
			return err
		}
		if done.Entry == EntryATM {
			return nil // its event comes with the settlement, a moment later
		}
		return s.cardPaymentEvent(ctx, q, coreevents.CardAuthorized, done)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return s.q.GetCardPayment(ctx, p.ID) // a retry got there first
	}
	if err != nil {
		return p, fmt.Errorf("mark card payment: %w", err)
	}
	if done.Status == CardReleasing {
		return s.finishCard(ctx, done)
	}
	return done, nil
}

// CaptureCard settles a held payment for amount, in the shop's currency: up
// to what was approved, the rest given back.
func (s *Service) CaptureCard(ctx context.Context, ref string, shopAmount int64) (CardPayment, error) {
	p, err := s.cardPaymentByRef(ctx, ref)
	if err != nil {
		return CardPayment{}, err
	}
	if p.Kind != CardPurchase || p.Status != CardHeld {
		if p.Status == CardSettled || p.Status == CardSettling {
			return toCardPayment(p), nil // settled already: the same answer
		}
		return CardPayment{}, ErrNotHeld
	}
	if shopAmount <= 0 || shopAmount > p.ShopAmount {
		return CardPayment{}, ErrCaptureTooMuch
	}
	got, err := s.captureCard(ctx, p, inAccountCurrency(p, shopAmount))
	if err != nil {
		return CardPayment{}, err
	}
	return toCardPayment(got), nil
}

// inAccountCurrency is part of a payment's shop amount, at the payment's
// own rate, without the fee.
func inAccountCurrency(p coredb.CardPayment, shopAmount int64) int64 {
	if shopAmount == p.ShopAmount {
		return p.Amount - p.FxFee
	}
	return (p.Amount - p.FxFee) * shopAmount / p.ShopAmount
}

func (s *Service) captureCard(ctx context.Context, p coredb.CardPayment, captured int64) (coredb.CardPayment, error) {
	got, err := s.q.CaptureCardPayment(ctx, coredb.CaptureCardPaymentParams{ID: p.ID, Captured: captured})
	if errors.Is(err, pgx.ErrNoRows) {
		return s.q.GetCardPayment(ctx, p.ID)
	}
	if err != nil {
		return p, fmt.Errorf("capture: %w", err)
	}
	return s.finishCard(ctx, got)
}

// ReverseCard gives a held payment back, at the network's asking.
func (s *Service) ReverseCard(ctx context.Context, ref string) (CardPayment, error) {
	p, err := s.cardPaymentByRef(ctx, ref)
	if err != nil {
		return CardPayment{}, err
	}
	if p.Status == CardReleased || p.Status == CardReleasing {
		return toCardPayment(p), nil
	}
	got, err := s.q.ReleaseCardPayment(ctx, coredb.ReleaseCardPaymentParams{ID: p.ID, Reason: "reversed"})
	if errors.Is(err, pgx.ErrNoRows) {
		return CardPayment{}, ErrNotHeld
	}
	if err != nil {
		return CardPayment{}, fmt.Errorf("release: %w", err)
	}
	got, err = s.finishCard(ctx, got)
	if err != nil {
		return CardPayment{}, err
	}
	return toCardPayment(got), nil
}

// RefundCard gives a customer money back from a settled payment: amount in
// the shop's currency, under its own network reference.
func (s *Service) RefundCard(ctx context.Context, ref, refundRef string, shopAmount int64) (CardPayment, error) {
	if refundRef == "" || len(refundRef) > 64 {
		return CardPayment{}, apperr.FieldError("refund_ref", "required", "is required, up to 64 characters")
	}
	if prior, err := s.q.GetCardPaymentByRef(ctx, refundRef); err == nil {
		return toCardPayment(prior), nil
	}
	p, err := s.cardPaymentByRef(ctx, ref)
	if err != nil {
		return CardPayment{}, err
	}
	if p.Kind != CardPurchase || p.Status != CardSettled {
		return CardPayment{}, ErrNotHeld
	}
	if shopAmount <= 0 || shopAmount > p.ShopAmount {
		return CardPayment{}, ErrRefundTooMuch
	}
	amount := inAccountCurrency(p, shopAmount)
	var r coredb.CardPayment
	err = s.inTx(ctx, func(_ pgx.Tx, q *coredb.Queries) error {
		if _, err := q.AddCardRefund(ctx, coredb.AddCardRefundParams{ID: p.ID, Amount: amount}); errors.Is(err, pgx.ErrNoRows) {
			return ErrRefundTooMuch
		} else if err != nil {
			return fmt.Errorf("add refund: %w", err)
		}
		var err error
		r, err = q.InsertCardPayment(ctx, coredb.InsertCardPaymentParams{
			NetworkRef: refundRef, Kind: CardRefund, ParentID: &p.ID, CardID: p.CardID, AccountID: p.AccountID,
			CustomerID: p.CustomerID, Merchant: p.Merchant, MerchantID: p.MerchantID, Country: p.Country, Entry: p.Entry,
			ShopAmount: shopAmount, ShopCurrency: p.ShopCurrency, Amount: amount, Currency: p.Currency,
			Status: CardRefunding, ExpiresAt: s.Now(),
		})
		if uniqueViolation(err) != "" {
			return errSameKeyRace
		}
		if err != nil {
			return fmt.Errorf("insert refund: %w", err)
		}
		return nil
	})
	if errors.Is(err, errSameKeyRace) {
		return s.RefundCard(ctx, ref, refundRef, shopAmount)
	}
	if err != nil {
		return CardPayment{}, err
	}
	r, err = s.finishCard(ctx, r)
	if err != nil {
		return CardPayment{}, err
	}
	return toCardPayment(r), nil
}

func (s *Service) cardPaymentByRef(ctx context.Context, ref string) (coredb.CardPayment, error) {
	p, err := s.q.GetCardPaymentByRef(ctx, ref)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, ErrCardPaymentNotFound
	}
	if err != nil {
		return p, fmt.Errorf("payment by ref: %w", err)
	}
	return p, nil
}

// finishCard posts a decided payment: a settlement, a release or a refund.
// The money is the customer's or the network's: never given up on.
func (s *Service) finishCard(ctx context.Context, p coredb.CardPayment) (coredb.CardPayment, error) {
	a, err := s.q.GetAccount(ctx, p.AccountID)
	if err != nil {
		return p, fmt.Errorf("get account: %w", err)
	}
	card, err := s.q.GetCard(ctx, p.CardID)
	if err != nil {
		return p, fmt.Errorf("get card: %w", err)
	}
	holds, err := s.bookAccount(ctx, BookLiability, "card_holds", p.Currency)
	if err != nil {
		return p, err
	}
	network, err := s.bookAccount(ctx, BookLiability, "card_settlement", p.Currency)
	if err != nil {
		return p, err
	}
	var post Posting
	typ := ""
	switch p.Status {
	case CardReleasing:
		typ = coreevents.CardReleased
		post = Posting{Key: p.ID.String() + ":release", Description: "Card hold given back, " + p.Merchant,
			Debit: holds, Credit: a.LedgerAccountID, Amount: p.Amount, Currency: p.Currency,
			DebitMemo: memo("Card hold given back to " + a.AccountNumber), CreditMemo: memo("Given back: " + cardMemo(card.Last4, p.Merchant))}
	case CardRefunding:
		typ = coreevents.CardRefunded
		post = Posting{Key: p.ID.String(), Description: "Card refund, " + p.Merchant,
			Debit: network, Credit: a.LedgerAccountID, Amount: p.Amount, Currency: p.Currency,
			DebitMemo: memo("Refund to " + a.AccountNumber + ", " + p.Merchant), CreditMemo: memo("Refund: " + cardMemo(card.Last4, p.Merchant))}
	case CardSettling:
		to := network
		if p.Entry == EntryATM {
			if to, err = s.bookAccount(ctx, BookLiability, "agent_settlement", p.Currency); err != nil {
				return p, err
			}
			typ = coreevents.CardAuthorized // the cash out: its one note
		}
		post = Posting{Key: p.ID.String() + ":settle", Description: "Card payment settled, " + p.Merchant,
			Debit: holds, Credit: to, Amount: p.Captured, Currency: p.Currency,
			DebitMemo: memo("Settled: " + a.AccountNumber + ", " + p.Merchant), CreditMemo: memo("Card payments owed, " + p.Merchant)}
		rest := p.Amount - p.Captured
		if p.FxFee > 0 {
			income, err := s.bookAccount(ctx, BookIncome, "fee_income", p.Currency)
			if err != nil {
				return p, err
			}
			post.Extra = append(post.Extra,
				Leg{Account: holds, Debit: true, Amount: p.FxFee, Memo: memo("Card fx fee, " + a.AccountNumber)},
				Leg{Account: income, Amount: p.FxFee, Memo: "Card fx fee"})
			rest -= p.FxFee
		}
		if rest > 0 {
			post.Extra = append(post.Extra,
				Leg{Account: holds, Debit: true, Amount: rest, Memo: memo("Card hold, the part not taken, " + a.AccountNumber)},
				Leg{Account: a.LedgerAccountID, Amount: rest, Memo: memo("Given back: the part not taken, " + p.Merchant)})
		}
	default:
		return p, nil
	}
	tx, err := s.ledger.Post(ctx, post)
	if err != nil {
		slog.WarnContext(ctx, "card posting will be retried", "payment", p.ID, "status", p.Status, "err", err)
		return p, nil
	}
	var done coredb.CardPayment
	err = s.inTx(ctx, func(_ pgx.Tx, q *coredb.Queries) error {
		var err error
		done, err = q.FinishCardPayment(ctx, coredb.FinishCardPaymentParams{ID: p.ID, SettleTxID: &tx})
		if errors.Is(err, pgx.ErrNoRows) {
			done, err = q.GetCardPayment(ctx, p.ID)
			return err
		}
		if err != nil {
			return err
		}
		if typ == "" || (typ == coreevents.CardReleased && p.Reason == "not_confirmed") {
			return nil
		}
		return s.cardPaymentEvent(ctx, q, typ, done)
	})
	if err != nil {
		return p, err
	}
	return done, nil
}

func (s *Service) cardPaymentEvent(ctx context.Context, q *coredb.Queries, typ string, p coredb.CardPayment) error {
	acct, err := cardAccount(ctx, q, p.AccountID)
	if err != nil {
		return err
	}
	card, err := q.GetCard(ctx, p.CardID)
	if err != nil {
		return fmt.Errorf("get card: %w", err)
	}
	evt := coreevents.CardPayment{
		ID: p.ID, CardID: p.CardID, Account: acct, Last4: card.Last4, Merchant: p.Merchant, Country: p.Country,
		Amount: p.Amount, Currency: p.Currency, Entry: p.Entry, Reason: p.Reason,
	}
	if p.ShopCurrency != p.Currency {
		evt.ShopAmount, evt.ShopCurrency = p.ShopAmount, p.ShopCurrency
	}
	return enqueue(ctx, q, typ, p.ID, evt)
}

// ExpireCardHolds gives back holds the network never settled.
func (s *Service) ExpireCardHolds(ctx context.Context, at time.Time) (map[string]int, error) {
	due, err := s.q.ExpireCardHolds(ctx, at)
	if err != nil {
		return nil, fmt.Errorf("expire holds: %w", err)
	}
	n := 0
	for _, p := range due {
		got, err := s.finishCard(ctx, p)
		if err != nil {
			return map[string]int{"released": n}, err
		}
		if got.Status == CardReleased {
			n++
		}
	}
	return map[string]int{"released": n}, nil
}

// retryCardPayments takes unfinished holds and postings on.
func (s *Service) retryCardPayments(ctx context.Context) (int, error) {
	stuck, err := s.q.UnfinishedCardPayments(ctx, s.Now().Add(-retryAfter))
	if err != nil {
		return 0, fmt.Errorf("unfinished card payments: %w", err)
	}
	done := 0
	for _, p := range stuck {
		before := p.Status
		var got coredb.CardPayment
		if p.Status == CardHolding {
			got, err = s.holdCard(ctx, p, false)
		} else {
			got, err = s.finishCard(ctx, p)
		}
		if err != nil && !isFinal(err) {
			return done, err
		}
		if got.Status != before {
			done++
		}
	}
	return done, nil
}

// CardActivity is a card's recent payments, for its owner.
func (s *Service) CardActivity(ctx context.Context, cardID uuid.UUID) ([]CardPayment, error) {
	rows, err := s.q.CardActivity(ctx, cardID)
	if err != nil {
		return nil, fmt.Errorf("card activity: %w", err)
	}
	out := make([]CardPayment, len(rows))
	for i, p := range rows {
		out[i] = toCardPayment(p)
	}
	return out, nil
}
