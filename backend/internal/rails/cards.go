package rails

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/rails/railsdb"
	"github.com/jackc/pgx/v5"
)

// The card network, simulated. A shop takes a BOT card: the network asks the
// bank, which holds the money or says no. The network settles approved
// payments later, as real ones do in batches: AutoSettleAfter, or at once
// from the dev page. Reversals and refunds go the same way.

// AutoSettleAfter is how long an approved payment waits to be settled.
const AutoSettleAfter = 10 * time.Minute

// CardShop is a shop that takes cards.
type CardShop struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	City     string `json:"city"`
	Country  string `json:"country"`
	Currency string `json:"currency"`
	Kind     string `json:"kind"` // till, online or atm
}

// Issuer is the bank that issued the cards: core, over mTLS.
type Issuer interface {
	Authorize(ctx context.Context, r Authorize) (Authorized, error)
	Capture(ctx context.Context, ref string, amount int64) error
	Reverse(ctx context.Context, ref string) error
	Refund(ctx context.Context, ref, refundRef string, amount int64) error
}

// Authorize is the network asking the bank about a card payment.
type Authorize struct {
	NetworkRef string `json:"network_ref"`
	PAN        string `json:"pan"`
	ExpMonth   int    `json:"exp_month"`
	ExpYear    int    `json:"exp_year"`
	CVV        string `json:"cvv,omitempty"`
	PIN        string `json:"pin,omitempty"`
	MerchantID string `json:"merchant_id"`
	Merchant   string `json:"merchant"`
	Country    string `json:"country"`
	Entry      string `json:"entry"`
	Amount     int64  `json:"amount"`
	Currency   string `json:"currency"`
}

// Authorized is the bank's answer.
type Authorized struct {
	Approved bool   `json:"approved"`
	Reason   string `json:"reason"`
	Amount   int64  `json:"amount"`   // what the customer pays, in their currency
	Currency string `json:"currency"` // theirs
	Last4    string `json:"last4"`
}

// WithIssuer sets the bank the network asks about cards.
func (s *Service) WithIssuer(i Issuer) *Service {
	s.issuer = i
	return s
}

// TakeCard is a shop taking a card.
type TakeCard struct {
	Shop       string `json:"shop"`
	PAN        string `json:"pan"`
	ExpMonth   int    `json:"exp_month"`
	ExpYear    int    `json:"exp_year"`
	CVV        string `json:"cvv"`
	PIN        string `json:"pin"`
	Entry      string `json:"entry"`  // online, contactless, chip or atm; a till's default is contactless
	Amount     int64  `json:"amount"` // in the shop's currency, minor units
	AutoSettle *bool  `json:"auto_settle"`
}

// CardTxn is a card payment, as the network keeps it.
type CardTxn struct {
	NetworkRef  string     `json:"network_ref"`
	Shop        string     `json:"shop"`
	ShopName    string     `json:"shop_name"`
	Last4       string     `json:"last4"`
	Entry       string     `json:"entry"`
	Amount      int64      `json:"amount"`
	Currency    string     `json:"currency"`
	Status      string     `json:"status"` // approved, declined, settled or reversed
	Reason      string     `json:"reason,omitempty"`
	Settled     int64      `json:"settled"`
	Refunded    int64      `json:"refunded"`
	AutoSettle  bool       `json:"auto_settle"`
	CustomerPay int64      `json:"customer_pays,omitempty"` // in the customer's currency, at approval
	PayCurrency string     `json:"customer_currency,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	SettledAt   *time.Time `json:"settled_at,omitempty"`
}

func toTxn(t railsdb.CardTransaction, shop string) CardTxn {
	out := CardTxn{NetworkRef: t.NetworkRef, Shop: t.ShopID, ShopName: shop, Last4: t.Last4, Entry: t.Entry,
		Amount: t.Amount, Currency: t.Currency, Status: t.Status, Reason: t.Reason, Settled: t.Settled,
		Refunded: t.Refunded, AutoSettle: t.AutoSettle, CreatedAt: t.CreatedAt}
	if t.SettledAt.Valid {
		out.SettledAt = &t.SettledAt.Time
	}
	return out
}

var (
	ErrUnknownShop  = apperr.NewRule("unknown_shop", "no shop has this ID")
	ErrEntry        = apperr.NewRule("entry_not_here", "this shop doesn't take cards that way")
	ErrTxnNotFound  = apperr.NewRule("payment_not_found", "the network has no payment with this reference")
	ErrNotApproved  = apperr.NewRule("not_approved", "this payment isn't waiting to be settled")
	ErrNotSettled   = apperr.NewRule("not_settled", "only a settled payment can be refunded")
	ErrSettleAmount = apperr.NewRule("settle_amount", "settle from one minor unit up to the approved amount")
)

// CardShops are the shops that take cards.
func (s *Service) CardShops(ctx context.Context) ([]CardShop, error) {
	rows, err := s.q.ListCardShops(ctx)
	if err != nil {
		return nil, fmt.Errorf("card shops: %w", err)
	}
	out := make([]CardShop, len(rows))
	for i, r := range rows {
		out[i] = CardShop(r)
	}
	return out, nil
}

// PayByCard is a shop taking a card: the bank's answer is recorded either
// way. An error is the network unable to ask.
func (s *Service) PayByCard(ctx context.Context, r TakeCard) (CardTxn, error) {
	if s.issuer == nil {
		return CardTxn{}, ErrNoBank
	}
	shop, err := s.q.GetCardShop(ctx, r.Shop)
	if errors.Is(err, pgx.ErrNoRows) {
		return CardTxn{}, ErrUnknownShop
	}
	if err != nil {
		return CardTxn{}, fmt.Errorf("get shop: %w", err)
	}
	switch shop.Kind {
	case "online":
		if r.Entry == "" {
			r.Entry = "online"
		}
		if r.Entry != "online" {
			return CardTxn{}, ErrEntry
		}
	case "atm":
		if r.Entry == "" {
			r.Entry = "atm"
		}
		if r.Entry != "atm" {
			return CardTxn{}, ErrEntry
		}
	default:
		if r.Entry == "" {
			r.Entry = "contactless"
		}
		if r.Entry != "contactless" && r.Entry != "chip" {
			return CardTxn{}, ErrEntry
		}
	}
	if r.Amount <= 0 {
		return CardTxn{}, apperr.FieldError("amount", "invalid_amount", "must be more than zero, in minor units")
	}
	pan := strings.ReplaceAll(strings.ReplaceAll(r.PAN, " ", ""), "-", "")
	ref := newRef()
	got, err := s.issuer.Authorize(ctx, Authorize{
		NetworkRef: ref, PAN: pan, ExpMonth: r.ExpMonth, ExpYear: r.ExpYear, CVV: r.CVV, PIN: r.PIN,
		MerchantID: shop.ID, Merchant: shop.Name, Country: shop.Country, Entry: r.Entry,
		Amount: r.Amount, Currency: shop.Currency,
	})
	if err != nil {
		return CardTxn{}, err
	}
	last4 := got.Last4
	if last4 == "" && len(pan) >= 4 {
		last4 = pan[len(pan)-4:]
	}
	status := "declined"
	if got.Approved {
		status = "approved"
	}
	auto := r.AutoSettle == nil || *r.AutoSettle
	t, err := s.q.InsertCardTransaction(ctx, railsdb.InsertCardTransactionParams{
		NetworkRef: ref, ShopID: shop.ID, Last4: last4, Entry: r.Entry, Amount: r.Amount, Currency: shop.Currency,
		Status: status, Reason: got.Reason, AutoSettle: auto && shop.Kind != "atm",
	})
	if err != nil {
		return CardTxn{}, fmt.Errorf("record card payment: %w", err)
	}
	// The bank settles a cash machine at once: so does the network.
	if got.Approved && shop.Kind == "atm" {
		if t, err = s.q.SettleCardTransaction(ctx, railsdb.SettleCardTransactionParams{NetworkRef: ref, Settled: r.Amount}); err != nil {
			return CardTxn{}, fmt.Errorf("settle atm: %w", err)
		}
	}
	out := toTxn(t, shop.Name)
	out.CustomerPay, out.PayCurrency = got.Amount, got.Currency
	return out, nil
}

func newRef() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "N" + strings.ToUpper(hex.EncodeToString(b))
}

// SettleCard settles an approved payment for amount, in the shop's
// currency: 0 is all of it.
func (s *Service) SettleCard(ctx context.Context, ref string, amount int64) (CardTxn, error) {
	t, err := s.cardTxn(ctx, ref)
	if err != nil {
		return CardTxn{}, err
	}
	if t.Status != "approved" {
		return CardTxn{}, ErrNotApproved
	}
	if amount == 0 {
		amount = t.Amount
	}
	if amount < 0 || amount > t.Amount {
		return CardTxn{}, ErrSettleAmount
	}
	if s.issuer == nil {
		return CardTxn{}, ErrNoBank
	}
	if err := s.issuer.Capture(ctx, ref, amount); err != nil {
		return CardTxn{}, err
	}
	t, err = s.q.SettleCardTransaction(ctx, railsdb.SettleCardTransactionParams{NetworkRef: ref, Settled: amount})
	if errors.Is(err, pgx.ErrNoRows) {
		return s.cardTxnView(ctx, ref) // settled a moment ago, by the ticker
	}
	if err != nil {
		return CardTxn{}, fmt.Errorf("settle: %w", err)
	}
	return s.cardTxnView(ctx, ref)
}

// ReverseCard calls an approved payment off: the customer's money is freed.
func (s *Service) ReverseCard(ctx context.Context, ref string) (CardTxn, error) {
	t, err := s.cardTxn(ctx, ref)
	if err != nil {
		return CardTxn{}, err
	}
	if t.Status != "approved" {
		return CardTxn{}, ErrNotApproved
	}
	if s.issuer == nil {
		return CardTxn{}, ErrNoBank
	}
	if err := s.issuer.Reverse(ctx, ref); err != nil {
		return CardTxn{}, err
	}
	if _, err := s.q.ReverseCardTransaction(ctx, ref); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return CardTxn{}, fmt.Errorf("reverse: %w", err)
	}
	return s.cardTxnView(ctx, ref)
}

// RefundCard gives a customer money back on a settled payment: 0 is all
// that's left.
func (s *Service) RefundCard(ctx context.Context, ref string, amount int64) (CardTxn, error) {
	t, err := s.cardTxn(ctx, ref)
	if err != nil {
		return CardTxn{}, err
	}
	if t.Status != "settled" {
		return CardTxn{}, ErrNotSettled
	}
	if amount == 0 {
		amount = t.Settled - t.Refunded
	}
	if s.issuer == nil {
		return CardTxn{}, ErrNoBank
	}
	if err := s.issuer.Refund(ctx, ref, fmt.Sprintf("%s-R%d", ref, t.Refunds+1), amount); err != nil {
		return CardTxn{}, err
	}
	if _, err := s.q.AddCardRefund(ctx, railsdb.AddCardRefundParams{NetworkRef: ref, Amount: amount}); err != nil {
		return CardTxn{}, fmt.Errorf("record refund: %w", err)
	}
	return s.cardTxnView(ctx, ref)
}

// SettleDue settles the approved payments older than AutoSettleAfter.
func (s *Service) SettleDue(ctx context.Context) (int, error) {
	due, err := s.q.DueCardTransactions(ctx, s.now().Add(-AutoSettleAfter))
	if err != nil {
		return 0, fmt.Errorf("due card payments: %w", err)
	}
	n := 0
	for _, t := range due {
		if _, err := s.SettleCard(ctx, t.NetworkRef, t.Amount); err != nil {
			var rule *apperr.RuleError
			if errors.As(err, &rule) {
				// The bank said no for good (reversed, or expired there):
				// the network stops asking.
				slog.WarnContext(ctx, "card settlement refused", "ref", t.NetworkRef, "code", rule.Code)
				_, _ = s.q.ReverseCardTransaction(ctx, t.NetworkRef)
				continue
			}
			return n, err
		}
		n++
	}
	return n, nil
}

// RecentCardTxns are the latest card payments, for the dev page.
func (s *Service) RecentCardTxns(ctx context.Context) ([]CardTxn, error) {
	rows, err := s.q.RecentCardTransactions(ctx)
	if err != nil {
		return nil, fmt.Errorf("card payments: %w", err)
	}
	out := make([]CardTxn, len(rows))
	for i, r := range rows {
		out[i] = toTxn(railsdb.CardTransaction{NetworkRef: r.NetworkRef, ShopID: r.ShopID, Last4: r.Last4, Entry: r.Entry,
			Amount: r.Amount, Currency: r.Currency, Status: r.Status, Reason: r.Reason, Settled: r.Settled,
			Refunded: r.Refunded, Refunds: r.Refunds, AutoSettle: r.AutoSettle, CreatedAt: r.CreatedAt, SettledAt: r.SettledAt}, r.ShopName)
	}
	return out, nil
}

func (s *Service) cardTxn(ctx context.Context, ref string) (railsdb.CardTransaction, error) {
	t, err := s.q.GetCardTransaction(ctx, ref)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, ErrTxnNotFound
	}
	if err != nil {
		return t, fmt.Errorf("get card payment: %w", err)
	}
	return t, nil
}

func (s *Service) cardTxnView(ctx context.Context, ref string) (CardTxn, error) {
	t, err := s.cardTxn(ctx, ref)
	if err != nil {
		return CardTxn{}, err
	}
	shop, err := s.q.GetCardShop(ctx, t.ShopID)
	if err != nil {
		return CardTxn{}, fmt.Errorf("get shop: %w", err)
	}
	return toTxn(t, shop.Name), nil
}

// Authorize asks core about a card payment.
func (c *CoreClient) Authorize(ctx context.Context, r Authorize) (Authorized, error) {
	var out Authorized
	return out, c.post(ctx, "/internal/cards/authorize", r, &out)
}

// Capture settles a payment with core.
func (c *CoreClient) Capture(ctx context.Context, ref string, amount int64) error {
	return c.post(ctx, "/internal/cards/"+ref+"/capture", map[string]int64{"amount": amount}, nil)
}

// Reverse calls a payment off with core.
func (c *CoreClient) Reverse(ctx context.Context, ref string) error {
	return c.post(ctx, "/internal/cards/"+ref+"/reverse", map[string]any{}, nil)
}

// Refund gives money back through core.
func (c *CoreClient) Refund(ctx context.Context, ref, refundRef string, amount int64) error {
	return c.post(ctx, "/internal/cards/"+ref+"/refund", map[string]any{"refund_ref": refundRef, "amount": amount}, nil)
}

// post sends body to core. Its refusals come back as rule errors; no answer
// at all is ErrNoBank.
func (c *CoreClient) post(ctx context.Context, path string, body, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return ErrNoBank
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return ErrNoBank
	}
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		if out == nil {
			return nil
		}
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("core: decode: %w", err)
		}
		return nil
	}
	var e struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &e) != nil || e.Error.Code == "" || res.StatusCode >= 500 {
		return ErrNoBank
	}
	return &apperr.RuleError{Code: e.Error.Code, Message: e.Error.Message}
}

// WithClock sets the clock, for tests.
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}
