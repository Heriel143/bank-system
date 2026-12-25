package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/core/coredb"
	"github.com/Heriel143/bank-system/backend/internal/core/coreevents"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/audit"
	"github.com/Heriel143/bank-system/backend/internal/vault/vaultclient"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Debit cards. A virtual card is free and works online at once; a physical
// one costs the product's card fee, is made and sent to a branch in two
// days, and the customer switches it on in the app with its last four
// digits and a new card PIN. The card number lives in the vault: core keeps
// the vault's token and the last four.

// Kinds and states of a card.
const (
	CardVirtual  = "virtual"
	CardPhysical = "physical"

	CardOrdered   = "ordered"
	CardReady     = "ready"
	CardActive    = "active"
	CardCancelled = "cancelled"
	CardExpired   = "expired"

	ChannelCard = "card"

	// cardDelivery is how many days a physical card takes to reach its branch.
	cardDelivery = 2
	// defaultCardLimit is what cards may spend in a day, until the customer
	// says otherwise: TSh 1,000,000, or the product's limit if lower.
	defaultCardLimit = 100_000_000
)

// Errors clients see.
var (
	ErrCardNotFound   = fmt.Errorf("card %w", apperr.ErrNotFound)
	ErrCardNotOffered = apperr.NewRule("card_not_offered", "cards aren't offered on this account")
	ErrCardExists     = apperr.NewRule("card_exists", "this account has a card of this kind already")
	ErrCardNotReady   = apperr.NewRule("card_not_ready", "this card isn't waiting to be switched on")
	ErrCardClosed     = apperr.NewRule("card_closed", "this card is cancelled or has expired")
	ErrLast4Wrong     = apperr.NewRule("last4_wrong", "those aren't the last four digits on the card")
	ErrNoCardPIN      = apperr.NewRule("card_pin_virtual", "a virtual card has no PIN")
	errVaultDown      = &apperr.RuleError{Code: "cards_unavailable", Message: "cards can't be reached right now: try again in a minute"}
)

// CardVault keeps card numbers: vaultclient's Client.
type CardVault interface {
	Issue(ctx context.Context, kind string) (vaultclient.Card, error)
	Reveal(ctx context.Context, token uuid.UUID) (vaultclient.Details, error)
	Lookup(ctx context.Context, pan string, expMonth, expYear int, cvv string) (vaultclient.Card, string, error)
	SetPIN(ctx context.Context, token uuid.UUID, pin string) error
	VerifyPIN(ctx context.Context, token uuid.UUID, pin string) (string, error)
	Close(ctx context.Context, token uuid.UUID) error
}

// WithCardVault connects cards to the vault.
func (s *Service) WithCardVault(v CardVault) *Service {
	s.cardVault = v
	return s
}

func (s *Service) vaultOrDown() (CardVault, error) {
	if s.cardVault == nil {
		return nil, errVaultDown
	}
	return s.cardVault, nil
}

// vaultError is a vault refusal as clients see it, or the vault being down.
func vaultError(err error) error {
	r, ok := vaultclient.IsRefused(err)
	if !ok {
		slog.Warn("vault unavailable", "err", err)
		return errVaultDown
	}
	switch r.Code {
	case "weak_pin":
		return apperr.FieldError("pin", "weak_pin", r.Message)
	case "invalid_input":
		return apperr.FieldError("pin", "invalid", "must be 4 digits")
	case "card_closed":
		return ErrCardClosed
	}
	return &apperr.RuleError{Code: r.Code, Message: r.Message}
}

// Card is a card, as its owner sees it.
type Card struct {
	ID            uuid.UUID  `json:"id"`
	AccountID     uuid.UUID  `json:"account_id"`
	AccountNumber string     `json:"account_number"`
	Kind          string     `json:"kind"`
	Last4         string     `json:"last4"`
	ExpMonth      int        `json:"exp_month"`
	ExpYear       int        `json:"exp_year"`
	Name          string     `json:"name"` // as it's printed: BARAKA M.
	Status        string     `json:"status"`
	Frozen        bool       `json:"frozen"`
	Online        bool       `json:"online"`
	Contactless   bool       `json:"contactless"`
	Abroad        bool       `json:"abroad"`
	PINSet        bool       `json:"pin_set"`
	PINBlocked    bool       `json:"pin_blocked"`
	Branch        string     `json:"branch,omitempty"`   // physical: where to collect it
	ReadyOn       string     `json:"ready_on,omitempty"` // physical: 2026-12-27
	Fee           int64      `json:"fee"`
	CreatedAt     time.Time  `json:"created_at"`
	ClosedAt      *time.Time `json:"closed_at,omitempty"`
}

// CardDetails are a card's number, expiry and security code.
type CardDetails struct {
	PAN      string `json:"pan"`
	ExpMonth int    `json:"exp_month"`
	ExpYear  int    `json:"exp_year"`
	CVV      string `json:"cvv"`
	Name     string `json:"name"`
}

// toCard describes a card for its owner: q reads its account, branch and
// owner's name.
func (s *Service) toCard(ctx context.Context, q *coredb.Queries, c coredb.Card) (Card, error) {
	a, err := q.GetAccount(ctx, c.AccountID)
	if err != nil {
		return Card{}, fmt.Errorf("get account: %w", err)
	}
	cu, err := q.GetCustomer(ctx, c.CustomerID)
	if err != nil {
		return Card{}, fmt.Errorf("get customer: %w", err)
	}
	out := Card{
		ID: c.ID, AccountID: c.AccountID, AccountNumber: a.AccountNumber, Kind: c.Kind, Last4: c.Last4,
		ExpMonth: int(c.ExpMonth), ExpYear: int(c.ExpYear), Name: cardName(cu.FirstName, cu.LastName),
		Status: c.Status, Frozen: c.Frozen, Online: c.Online, Contactless: c.Contactless, Abroad: c.Abroad,
		PINSet: c.PinSet, PINBlocked: c.PinBlocked, Fee: c.Fee, CreatedAt: c.CreatedAt, ClosedAt: c.ClosedAt,
	}
	if c.BranchID != nil {
		b, err := q.GetBranch(ctx, *c.BranchID)
		if err != nil {
			return Card{}, fmt.Errorf("get branch: %w", err)
		}
		out.Branch = b.Name
	}
	if c.ReadyOn.Valid {
		out.ReadyOn = c.ReadyOn.Time.Format(time.DateOnly)
	}
	return out, nil
}

// cardName is the name as a card carries it: BARAKA M.
func cardName(first, last string) string {
	return upper(MaskedName(first, last))
}

func upper(s string) string {
	b := []rune(s)
	for i, r := range b {
		if r >= 'a' && r <= 'z' {
			b[i] = r - 'a' + 'A'
		}
	}
	return string(b)
}

// NewCardRequest is a customer asking for a card.
type NewCardRequest struct {
	AccountID uuid.UUID
	Kind      string
	BranchID  *uuid.UUID // physical: where to collect it
	ClientKey string
}

// IssueCard gives an account a card: a virtual one at once, a physical one
// ordered to a branch, its fee paid. The same client key again returns the
// first card.
func (s *Service) IssueCard(ctx context.Context, userID uuid.UUID, r NewCardRequest) (Card, error) {
	return s.issueCard(ctx, userID, r, nil)
}

func (s *Service) issueCard(ctx context.Context, userID uuid.UUID, r NewCardRequest, replaces *coredb.Card) (Card, error) {
	if r.ClientKey == "" || len(r.ClientKey) > 100 {
		return Card{}, ErrMissingClientKey
	}
	switch r.Kind {
	case CardVirtual:
		r.BranchID = nil
	case CardPhysical:
		if r.BranchID == nil {
			return Card{}, apperr.FieldError("branch_id", "required", "choose the branch to collect the card from")
		}
	default:
		return Card{}, apperr.FieldError("kind", "invalid", "must be virtual or physical")
	}
	v, err := s.vaultOrDown()
	if err != nil {
		return Card{}, err
	}
	me, err := s.MyProfile(ctx, userID)
	if err != nil {
		return Card{}, err
	}
	if prior, err := s.q.GetCardByKey(ctx, coredb.GetCardByKeyParams{CustomerID: me.ID, ClientKey: r.ClientKey}); err == nil {
		if prior.AccountID != r.AccountID || prior.Kind != r.Kind {
			return Card{}, ErrKeyReused
		}
		return s.toCard(ctx, s.q, prior)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return Card{}, fmt.Errorf("card by key: %w", err)
	}
	a, product, err := s.myAccountProduct(ctx, userID, r.AccountID)
	if err != nil {
		return Card{}, err
	}
	switch {
	case a.Status == AccountDormant:
		return Card{}, ErrAccountDormant
	case a.Status != AccountActive:
		return Card{}, ErrAccountNotActive
	case product.CardFee == nil:
		return Card{}, ErrCardNotOffered
	}
	if replaces == nil {
		if _, err := s.q.LiveCardOfKind(ctx, coredb.LiveCardOfKindParams{AccountID: a.ID, Kind: r.Kind}); err == nil {
			return Card{}, ErrCardExists
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return Card{}, fmt.Errorf("live card: %w", err)
		}
	}
	var branch *uuid.UUID
	var readyOn pgtype.Date
	if r.Kind == CardPhysical {
		b, err := s.q.GetBranch(ctx, *r.BranchID)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && b.Status != "open") {
			return Card{}, apperr.FieldError("branch_id", "branch_not_found", "no open branch has this id")
		}
		if err != nil {
			return Card{}, fmt.Errorf("get branch: %w", err)
		}
		branch = &b.ID
		readyOn = pgtype.Date{Time: BusinessDate(s.Now()).AddDate(0, 0, cardDelivery), Valid: true}
	}

	// The fee first, keyed by the request: asked again, it isn't taken twice.
	var fee int64
	var feeTx *uuid.UUID
	if r.Kind == CardPhysical && *product.CardFee > 0 {
		fee = *product.CardFee
		income, err := s.bookAccount(ctx, BookIncome, "fee_income", a.Currency)
		if err != nil {
			return Card{}, err
		}
		tx, err := s.ledger.Post(ctx, Posting{
			Key:         "card-fee:" + me.ID.String() + ":" + r.ClientKey,
			Description: "Physical card fee, " + a.AccountNumber,
			Debit:       a.LedgerAccountID, Credit: income,
			DebitMemo: "Physical card fee", CreditMemo: memo("Physical card fee, " + a.AccountNumber),
			Amount: fee, Currency: a.Currency,
			Floors: map[uuid.UUID]int64{a.LedgerAccountID: product.MinBalance},
		})
		if err != nil {
			if isFinal(err) {
				return Card{}, err
			}
			return Card{}, fmt.Errorf("card fee: %w", err)
		}
		feeTx = &tx
	}

	vc, err := v.Issue(ctx, r.Kind)
	if err != nil {
		return Card{}, vaultError(err)
	}
	status := CardActive
	if r.Kind == CardPhysical {
		status = CardOrdered
	}
	var c coredb.Card
	err = s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		var replacesID *uuid.UUID
		if replaces != nil {
			old, err := q.CloseCard(ctx, coredb.CloseCardParams{ID: replaces.ID, Status: CardCancelled})
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("close card: %w", err)
			}
			replacesID = &old.ID
			if errors.Is(err, pgx.ErrNoRows) {
				replacesID = &replaces.ID
			}
		}
		var err error
		c, err = q.InsertCard(ctx, coredb.InsertCardParams{
			CustomerID: me.ID, AccountID: a.ID, ClientKey: r.ClientKey, Kind: r.Kind, VaultToken: vc.Token,
			Last4: vc.Last4, ExpMonth: int32(vc.ExpMonth), ExpYear: int32(vc.ExpYear), Status: status,
			BranchID: branch, ReadyOn: readyOn, Fee: fee, FeeTxID: feeTx, Replaces: replacesID,
		})
		switch uniqueViolation(err) {
		case "cards_customer_id_client_key_key":
			return errSameKeyRace
		case "cards_one_live":
			return ErrCardExists
		}
		if err != nil {
			return fmt.Errorf("insert card: %w", err)
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor: userID.String(), Action: "card.issue", Target: c.ID.String(),
			Details: map[string]any{"account": a.ID, "kind": r.Kind, "fee": fee, "replaces": replacesID},
		})
	})
	switch {
	case errors.Is(err, errSameKeyRace):
		_ = v.Close(ctx, vc.Token) // the other request's card stands
		return s.issueCard(ctx, userID, r, replaces)
	case err != nil:
		_ = v.Close(ctx, vc.Token)
		return Card{}, err
	}
	if replaces != nil {
		if err := v.Close(ctx, replaces.VaultToken); err != nil {
			slog.WarnContext(ctx, "vault close, on replace", "card", replaces.ID, "err", err)
		}
	}
	return s.toCard(ctx, s.q, c)
}

// myCard is one of the user's cards.
func (s *Service) myCard(ctx context.Context, userID, id uuid.UUID) (coredb.Card, error) {
	me, err := s.MyProfile(ctx, userID)
	if err != nil {
		return coredb.Card{}, err
	}
	c, err := s.q.GetCard(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && c.CustomerID != me.ID) {
		return coredb.Card{}, ErrCardNotFound
	}
	if err != nil {
		return coredb.Card{}, fmt.Errorf("get card: %w", err)
	}
	return c, nil
}

func liveCard(c coredb.Card) error {
	if c.Status == CardCancelled || c.Status == CardExpired {
		return ErrCardClosed
	}
	return nil
}

// MyCards are the customer's cards: live ones first.
func (s *Service) MyCards(ctx context.Context, userID uuid.UUID) ([]Card, error) {
	me, err := s.MyProfile(ctx, userID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.CustomerCards(ctx, me.ID)
	if err != nil {
		return nil, fmt.Errorf("cards: %w", err)
	}
	out := make([]Card, 0, len(rows))
	for _, c := range rows {
		card, err := s.toCard(ctx, s.q, c)
		if err != nil {
			return nil, err
		}
		out = append(out, card)
	}
	return out, nil
}

// MyCard is one of the customer's cards.
func (s *Service) MyCard(ctx context.Context, userID, id uuid.UUID) (Card, error) {
	c, err := s.myCard(ctx, userID, id)
	if err != nil {
		return Card{}, err
	}
	return s.toCard(ctx, s.q, c)
}

// CardControls are the switches on a card; nil leaves one as it is.
type CardControls struct {
	Frozen      *bool `json:"frozen"`
	Online      *bool `json:"online"`
	Contactless *bool `json:"contactless"`
	Abroad      *bool `json:"abroad"`
}

// SetCardControls sets a card's switches. Turning anything on, and
// unfreezing, lets money out, so confirm, which checks the PIN or
// fingerprint the app sent, is asked first; turning things off isn't.
func (s *Service) SetCardControls(ctx context.Context, userID, id uuid.UUID, set CardControls, confirm func() error) (Card, error) {
	c, err := s.myCard(ctx, userID, id)
	if err != nil {
		return Card{}, err
	}
	if err := liveCard(c); err != nil {
		return Card{}, err
	}
	next := c
	pick := func(p *bool, cur bool) bool {
		if p == nil {
			return cur
		}
		return *p
	}
	next.Frozen = pick(set.Frozen, c.Frozen)
	next.Online = pick(set.Online, c.Online)
	next.Contactless = pick(set.Contactless, c.Contactless)
	next.Abroad = pick(set.Abroad, c.Abroad)
	opens := (c.Frozen && !next.Frozen) || (!c.Online && next.Online) || (!c.Contactless && next.Contactless) || (!c.Abroad && next.Abroad)
	if opens {
		if err := confirm(); err != nil {
			return Card{}, err
		}
	}
	err = s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		var err error
		c, err = q.SetCardControls(ctx, coredb.SetCardControlsParams{
			ID: c.ID, Frozen: next.Frozen, Online: next.Online, Contactless: next.Contactless, Abroad: next.Abroad,
		})
		if err != nil {
			return fmt.Errorf("set controls: %w", err)
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor: userID.String(), Action: "card.controls", Target: c.ID.String(),
			Details: map[string]any{"frozen": c.Frozen, "online": c.Online, "contactless": c.Contactless, "abroad": c.Abroad},
		})
	})
	if err != nil {
		return Card{}, err
	}
	return s.toCard(ctx, s.q, c)
}

// RevealCard is a card's number, expiry and CVV, for its owner, who
// confirmed with their PIN or fingerprint first.
func (s *Service) RevealCard(ctx context.Context, userID, id uuid.UUID) (CardDetails, error) {
	v, err := s.vaultOrDown()
	if err != nil {
		return CardDetails{}, err
	}
	c, err := s.myCard(ctx, userID, id)
	if err != nil {
		return CardDetails{}, err
	}
	if err := liveCard(c); err != nil {
		return CardDetails{}, err
	}
	d, err := v.Reveal(ctx, c.VaultToken)
	if err != nil {
		return CardDetails{}, vaultError(err)
	}
	if err := audit.Record(ctx, s.pool, audit.Event{Actor: userID.String(), Action: "card.reveal", Target: c.ID.String()}); err != nil {
		return CardDetails{}, err
	}
	cu, err := s.q.GetCustomer(ctx, c.CustomerID)
	if err != nil {
		return CardDetails{}, fmt.Errorf("get customer: %w", err)
	}
	return CardDetails{PAN: d.PAN, ExpMonth: d.ExpMonth, ExpYear: d.ExpYear, CVV: d.CVV, Name: cardName(cu.FirstName, cu.LastName)}, nil
}

// ActivateCard switches a physical card on, once it's at the branch: the
// customer shows they hold it with its last four digits, and sets its PIN.
func (s *Service) ActivateCard(ctx context.Context, userID, id uuid.UUID, last4, pin string) (Card, error) {
	v, err := s.vaultOrDown()
	if err != nil {
		return Card{}, err
	}
	c, err := s.myCard(ctx, userID, id)
	if err != nil {
		return Card{}, err
	}
	if c.Status != CardReady {
		return Card{}, ErrCardNotReady
	}
	if last4 != c.Last4 {
		return Card{}, ErrLast4Wrong
	}
	if err := v.SetPIN(ctx, c.VaultToken, pin); err != nil {
		return Card{}, vaultError(err)
	}
	err = s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		var err error
		c, err = q.ActivateCard(ctx, c.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrCardNotReady
		}
		if err != nil {
			return fmt.Errorf("activate card: %w", err)
		}
		return audit.Record(ctx, tx, audit.Event{Actor: userID.String(), Action: "card.activate", Target: c.ID.String()})
	})
	if err != nil {
		return Card{}, err
	}
	return s.toCard(ctx, s.q, c)
}

// SetCardPIN gives a physical card a new PIN, and unblocks it.
func (s *Service) SetCardPIN(ctx context.Context, userID, id uuid.UUID, pin string) (Card, error) {
	v, err := s.vaultOrDown()
	if err != nil {
		return Card{}, err
	}
	c, err := s.myCard(ctx, userID, id)
	if err != nil {
		return Card{}, err
	}
	if err := liveCard(c); err != nil {
		return Card{}, err
	}
	switch {
	case c.Kind != CardPhysical:
		return Card{}, ErrNoCardPIN
	case c.Status != CardActive:
		return Card{}, ErrCardNotReady
	}
	if err := v.SetPIN(ctx, c.VaultToken, pin); err != nil {
		return Card{}, vaultError(err)
	}
	err = s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		var err error
		if c, err = q.SetCardPIN(ctx, c.ID); err != nil {
			return fmt.Errorf("set card pin: %w", err)
		}
		return audit.Record(ctx, tx, audit.Event{Actor: userID.String(), Action: "card.pin", Target: c.ID.String()})
	})
	if err != nil {
		return Card{}, err
	}
	return s.toCard(ctx, s.q, c)
}

// ReplaceCard cancels a card and gives the account a new one of its kind,
// with a new number: a physical one is ordered, and paid for, again.
func (s *Service) ReplaceCard(ctx context.Context, userID, id uuid.UUID, clientKey string) (Card, error) {
	c, err := s.myCard(ctx, userID, id)
	if err != nil {
		return Card{}, err
	}
	if prior, err := s.q.GetCardByKey(ctx, coredb.GetCardByKeyParams{CustomerID: c.CustomerID, ClientKey: clientKey}); err == nil {
		if prior.Replaces == nil || *prior.Replaces != c.ID {
			return Card{}, ErrKeyReused
		}
		return s.toCard(ctx, s.q, prior)
	}
	if err := liveCard(c); err != nil {
		return Card{}, err
	}
	return s.issueCard(ctx, userID, NewCardRequest{AccountID: c.AccountID, Kind: c.Kind, BranchID: c.BranchID, ClientKey: clientKey}, &c)
}

// CancelCard closes a card for good. Holds already on it still settle.
func (s *Service) CancelCard(ctx context.Context, userID, id uuid.UUID) (Card, error) {
	c, err := s.myCard(ctx, userID, id)
	if err != nil {
		return Card{}, err
	}
	err = s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		var err error
		c, err = q.CloseCard(ctx, coredb.CloseCardParams{ID: c.ID, Status: CardCancelled})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrCardClosed
		}
		if err != nil {
			return fmt.Errorf("close card: %w", err)
		}
		return audit.Record(ctx, tx, audit.Event{Actor: userID.String(), Action: "card.cancel", Target: c.ID.String()})
	})
	if err != nil {
		return Card{}, err
	}
	if s.cardVault != nil {
		if err := s.cardVault.Close(ctx, c.VaultToken); err != nil {
			slog.WarnContext(ctx, "vault close", "card", c.ID, "err", err)
		}
	}
	return s.toCard(ctx, s.q, c)
}

// DeliverCards marks the physical cards that have reached their branch by
// at's business date as ready, and tells their owners.
func (s *Service) DeliverCards(ctx context.Context, at time.Time) (map[string]int, error) {
	n := 0
	err := s.inTx(ctx, func(_ pgx.Tx, q *coredb.Queries) error {
		ready, err := q.DeliverCards(ctx, pgtype.Date{Time: BusinessDate(at), Valid: true})
		if err != nil {
			return fmt.Errorf("deliver cards: %w", err)
		}
		for _, c := range ready {
			if err := s.cardEvent(ctx, q, coreevents.CardReady, c); err != nil {
				return err
			}
		}
		n = len(ready)
		return nil
	})
	return map[string]int{"ready": n}, err
}

// ExpireCards closes the cards past the end of the month on them.
func (s *Service) ExpireCards(ctx context.Context, at time.Time) (map[string]int, error) {
	due, err := s.q.ExpiringCards(ctx, BusinessDate(at))
	if err != nil {
		return nil, fmt.Errorf("expiring cards: %w", err)
	}
	n := 0
	for _, c := range due {
		if _, err := s.q.CloseCard(ctx, coredb.CloseCardParams{ID: c.ID, Status: CardExpired}); errors.Is(err, pgx.ErrNoRows) {
			continue
		} else if err != nil {
			return map[string]int{"expired": n}, fmt.Errorf("expire card: %w", err)
		}
		if s.cardVault != nil {
			if err := s.cardVault.Close(ctx, c.VaultToken); err != nil {
				slog.WarnContext(ctx, "vault close, on expiry", "card", c.ID, "err", err)
			}
		}
		n++
	}
	return map[string]int{"expired": n}, nil
}

// cardAccount is a card's account, as events carry it.
func cardAccount(ctx context.Context, q *coredb.Queries, accountID uuid.UUID) (coreevents.Account, error) {
	a, err := q.GetAccount(ctx, accountID)
	if err != nil {
		return coreevents.Account{}, fmt.Errorf("get account: %w", err)
	}
	c, err := q.GetCustomer(ctx, a.CustomerID)
	if err != nil {
		return coreevents.Account{}, fmt.Errorf("get customer: %w", err)
	}
	product, err := q.GetProduct(ctx, a.ProductID)
	if err != nil {
		return coreevents.Account{}, fmt.Errorf("get product: %w", err)
	}
	return coreevents.Account{ID: a.ID, Number: a.AccountNumber, CustomerID: c.ID, UserID: c.UserID,
		FirstName: c.FirstName, ProductName: product.Name, Currency: a.Currency}, nil
}

func (s *Service) cardEvent(ctx context.Context, q *coredb.Queries, typ string, c coredb.Card) error {
	acct, err := cardAccount(ctx, q, c.AccountID)
	if err != nil {
		return err
	}
	evt := coreevents.Card{ID: c.ID, Account: acct, Kind: c.Kind, Last4: c.Last4}
	if c.BranchID != nil {
		b, err := q.GetBranch(ctx, *c.BranchID)
		if err != nil {
			return fmt.Errorf("get branch: %w", err)
		}
		evt.Branch = b.Name
	}
	return enqueue(ctx, q, typ, c.ID, evt)
}

// CardView is a card with what it spent today, against its daily limit,
// and its recent payments.
type CardView struct {
	Card
	SpentToday int64         `json:"spent_today"`
	DailyLimit int64         `json:"daily_limit"`
	Activity   []CardPayment `json:"activity"`
}

// CardView is one of the customer's cards, with today's spending.
func (s *Service) CardView(ctx context.Context, userID, id uuid.UUID) (CardView, error) {
	c, err := s.MyCard(ctx, userID, id)
	if err != nil {
		return CardView{}, err
	}
	out := CardView{Card: c}
	limits, err := s.Limits(ctx, userID, c.AccountID)
	if err != nil {
		return CardView{}, err
	}
	for _, l := range limits {
		if l.Channel == ChannelCard {
			out.SpentToday, out.DailyLimit = l.Used, l.Limit
		}
	}
	if out.Activity, err = s.CardActivity(ctx, c.ID); err != nil {
		return CardView{}, err
	}
	return out, nil
}

// cardToday is what an account's cards spent today: held, or settled with
// any fx fee.
func cardToday(ctx context.Context, q *coredb.Queries, accountID uuid.UUID) (int64, error) {
	n, err := q.CardSpentToday(ctx, accountID)
	if err != nil {
		return 0, fmt.Errorf("card spent today: %w", err)
	}
	return n, nil
}
