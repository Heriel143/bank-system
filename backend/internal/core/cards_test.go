package core_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/core"
	"github.com/Heriel143/bank-system/backend/internal/vault/vaultclient"
	"github.com/google/uuid"
)

// memVault is the vault, in memory: what core sees of it.
type memVault struct {
	mu    sync.Mutex
	n     int
	cards map[uuid.UUID]*memCard
	down  bool
	// expYear is the year its cards expire: the expiry job closes every
	// card in the database, so only one test gives its cards an early one.
	expYear int
}

type memCard struct {
	vaultclient.Card
	pan    string
	pin    string
	tries  int
	closed bool
}

func newMemVault() *memVault { return &memVault{cards: map[uuid.UUID]*memCard{}, expYear: 2031} }

func (v *memVault) Issue(_ context.Context, kind string) (vaultclient.Card, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.down {
		return vaultclient.Card{}, errors.New("vault down")
	}
	v.n++
	bin := "983401"
	if kind == "physical" {
		bin = "983402"
	}
	pan := fmt.Sprintf("%s%010d", bin, v.n)
	c := &memCard{Card: vaultclient.Card{Token: uuid.New(), Kind: kind, Last4: pan[12:], ExpMonth: 12, ExpYear: v.expYear}, pan: pan}
	v.cards[c.Token] = c
	return c.Card, nil
}

func (v *memVault) get(token uuid.UUID) (*memCard, error) {
	c, ok := v.cards[token]
	switch {
	case !ok:
		return nil, &vaultclient.Refused{Status: http.StatusUnprocessableEntity, Code: "card_unknown"}
	case c.closed:
		return nil, &vaultclient.Refused{Status: http.StatusUnprocessableEntity, Code: "card_closed"}
	}
	return c, nil
}

func (v *memVault) cvv(c *memCard) string { return "7" + c.pan[14:] } // never 000

func (v *memVault) Reveal(_ context.Context, token uuid.UUID) (vaultclient.Details, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	c, err := v.get(token)
	if err != nil {
		return vaultclient.Details{}, err
	}
	return vaultclient.Details{PAN: c.pan, ExpMonth: c.ExpMonth, ExpYear: c.ExpYear, CVV: v.cvv(c)}, nil
}

func (v *memVault) Lookup(_ context.Context, pan string, m, y int, cvv string) (vaultclient.Card, string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, c := range v.cards {
		if c.pan != pan {
			continue
		}
		switch {
		case c.closed:
			return c.Card, "card_closed", nil
		case c.ExpMonth != m || c.ExpYear != y:
			return c.Card, "expiry_wrong", nil
		case cvv != "" && cvv != v.cvv(c):
			return c.Card, "cvv_wrong", nil
		}
		return c.Card, "", nil
	}
	return vaultclient.Card{}, "", &vaultclient.Refused{Status: http.StatusUnprocessableEntity, Code: "card_unknown"}
}

func (v *memVault) SetPIN(_ context.Context, token uuid.UUID, pin string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	c, err := v.get(token)
	if err != nil {
		return err
	}
	if pin == "1234" || pin == "1111" {
		return &vaultclient.Refused{Status: http.StatusUnprocessableEntity, Code: "weak_pin", Message: "weak"}
	}
	c.pin, c.tries = pin, 0
	return nil
}

func (v *memVault) VerifyPIN(_ context.Context, token uuid.UUID, pin string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	c, err := v.get(token)
	switch {
	case err != nil:
		return "", err
	case c.pin == "":
		return vaultclient.PINNotSet, nil
	case c.tries >= 3:
		return vaultclient.PINBlocked, nil
	case c.pin == pin:
		c.tries = 0
		return vaultclient.PINOK, nil
	}
	c.tries++
	if c.tries >= 3 {
		return vaultclient.PINJustBlocked, nil
	}
	return vaultclient.PINWrong, nil
}

func (v *memVault) Close(_ context.Context, token uuid.UUID) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if c, ok := v.cards[token]; ok {
		c.closed = true
	}
	return nil
}

// cardEnv is a payEnv with a vault.
func cardEnv(t *testing.T) (env, *memVault) {
	e, _ := payEnv(t)
	v := newMemVault()
	e.svc.WithCardVault(v)
	return e, v
}

func newCard(t *testing.T, e env, user, account uuid.UUID, kind string, branch *uuid.UUID) (core.Card, error) {
	t.Helper()
	return e.svc.IssueCard(t.Context(), user, core.NewCardRequest{AccountID: account, Kind: kind, BranchID: branch, ClientKey: uuid.NewString()})
}

func TestVirtualCard(t *testing.T) {
	t.Parallel()
	e, v := cardEnv(t)
	d := newBranchDay(t, e)
	c, a := d.funded(t, "SAV-TZS", tzs(100_000))

	req := core.NewCardRequest{AccountID: a.ID, Kind: core.CardVirtual, ClientKey: uuid.NewString()}
	card, err := e.svc.IssueCard(t.Context(), c.UserID, req)
	if err != nil || card.Status != core.CardActive || card.Kind != core.CardVirtual || card.Fee != 0 ||
		!card.Online || !card.Contactless || card.Abroad || card.Frozen || card.AccountNumber != a.AccountNumber {
		t.Fatalf("virtual = %+v, %v", card, err)
	}
	if want := fmt.Sprintf("%s %c.", c.FirstName, c.LastName[0]); card.Name != upperASCII(want) {
		t.Errorf("name on the card = %q, want %q", card.Name, upperASCII(want))
	}
	// Free: the balance didn't move.
	if got := d.balance(t, c.UserID, a.ID); got != tzs(100_000) {
		t.Errorf("balance = %d", got)
	}
	// The same key again: the same card.
	if again, err := e.svc.IssueCard(t.Context(), c.UserID, req); err != nil || again.ID != card.ID {
		t.Errorf("again = %+v, %v", again, err)
	}
	// One virtual card on an account.
	if _, err := newCard(t, e, c.UserID, a.ID, core.CardVirtual, nil); !isRule(err, "card_exists") {
		t.Errorf("a second virtual card: %v", err)
	}
	// Only the token and last four in core: the number is the vault's.
	var cols int
	e.admin.QueryRow(t.Context(), `SELECT count(*) FROM information_schema.columns
		WHERE table_name = 'cards' AND column_name IN ('pan', 'number', 'cvv', 'pin', 'pin_hash')`).Scan(&cols)
	if cols != 0 {
		t.Errorf("cards has %d columns for card data", cols)
	}
	details, err := e.svc.RevealCard(t.Context(), c.UserID, card.ID)
	if err != nil || details.PAN[12:] != card.Last4 || len(details.CVV) != 3 || details.Name != card.Name {
		t.Fatalf("reveal = %+v, %v", details, err)
	}
	var revealed int
	e.admin.QueryRow(t.Context(), `SELECT count(*) FROM audit_log WHERE action = 'card.reveal' AND target = $1`, card.ID.String()).Scan(&revealed)
	if revealed != 1 {
		t.Errorf("reveals audited: %d", revealed)
	}
	// Someone else's card isn't there.
	other := e.active(t, d.branch)
	if _, err := e.svc.RevealCard(t.Context(), other.UserID, card.ID); !errors.Is(err, core.ErrCardNotFound) {
		t.Errorf("someone else's card: %v", err)
	}

	// Switches: off without the PIN, on with it.
	off, on := false, true
	asked := 0
	confirm := func() error { asked++; return nil }
	card, err = e.svc.SetCardControls(t.Context(), c.UserID, card.ID, core.CardControls{Online: &off, Frozen: &on}, confirm)
	if err != nil || card.Online || !card.Frozen || asked != 0 {
		t.Fatalf("off = %+v, %v, asked %d", card, err, asked)
	}
	if _, err := e.svc.SetCardControls(t.Context(), c.UserID, card.ID, core.CardControls{Frozen: &off},
		func() error { return core.ErrConfirmRequired }); !errors.Is(err, core.ErrConfirmRequired) {
		t.Fatalf("unfreeze without the PIN: %v", err)
	}
	card, err = e.svc.SetCardControls(t.Context(), c.UserID, card.ID, core.CardControls{Frozen: &off, Abroad: &on}, confirm)
	if err != nil || card.Frozen || !card.Abroad || card.Online || asked != 1 {
		t.Fatalf("on = %+v, %v, asked %d", card, err, asked)
	}
	// A virtual card has no PIN.
	if _, err := e.svc.SetCardPIN(t.Context(), c.UserID, card.ID, "2580"); !isRule(err, "card_pin_virtual") {
		t.Errorf("virtual PIN: %v", err)
	}

	// Replaced: a new number, the old card closed in the vault too.
	newer, err := e.svc.ReplaceCard(t.Context(), c.UserID, card.ID, uuid.NewString())
	if err != nil || newer.ID == card.ID || newer.Last4 == card.Last4 || newer.Status != core.CardActive {
		t.Fatalf("replace = %+v, %v", newer, err)
	}
	if old, _ := e.svc.MyCard(t.Context(), c.UserID, card.ID); old.Status != core.CardCancelled || old.ClosedAt == nil {
		t.Errorf("old card = %+v", old)
	}
	if _, err := e.svc.RevealCard(t.Context(), c.UserID, card.ID); !isRule(err, "card_closed") {
		t.Errorf("reveal the old card: %v", err)
	}
	if _, _, err := v.Lookup(t.Context(), details.PAN, details.ExpMonth, details.ExpYear, ""); err != nil {
		t.Fatal(err)
	} else if _, refused, _ := v.Lookup(t.Context(), details.PAN, details.ExpMonth, details.ExpYear, ""); refused != "card_closed" {
		t.Errorf("the old number in the vault: %q", refused)
	}
	list, err := e.svc.MyCards(t.Context(), c.UserID)
	if err != nil || len(list) != 2 || list[0].ID != newer.ID || list[1].ID != card.ID {
		t.Fatalf("cards = %+v, %v", list, err)
	}

	// Cancelled.
	if gone, err := e.svc.CancelCard(t.Context(), c.UserID, newer.ID); err != nil || gone.Status != core.CardCancelled {
		t.Fatalf("cancel = %+v, %v", gone, err)
	}
	if _, err := e.svc.CancelCard(t.Context(), c.UserID, newer.ID); !isRule(err, "card_closed") {
		t.Errorf("cancel twice: %v", err)
	}
	// Then a new one may be had.
	if _, err := newCard(t, e, c.UserID, a.ID, core.CardVirtual, nil); err != nil {
		t.Errorf("a card after cancelling: %v", err)
	}
}

func upperASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'a' && c <= 'z' {
			b[i] = c - 'a' + 'A'
		}
	}
	return string(b)
}

func TestPhysicalCard(t *testing.T) {
	t.Parallel()
	e, v := cardEnv(t)
	v.expYear = 2027 // the only cards to expire, when this test runs the job
	d := newBranchDay(t, e)
	c, a := d.funded(t, "CUR-TZS", tzs(100_000))

	if _, err := newCard(t, e, c.UserID, a.ID, core.CardPhysical, nil); !isField(err, "branch_id", "required") {
		t.Fatalf("no branch: %v", err)
	}
	card, err := newCard(t, e, c.UserID, a.ID, core.CardPhysical, &d.branch)
	readyOn := core.BusinessDate(time.Now()).AddDate(0, 0, 2).Format(time.DateOnly)
	if err != nil || card.Status != core.CardOrdered || card.Fee != tzs(5_000) || card.ReadyOn != readyOn || card.Branch == "" {
		t.Fatalf("physical = %+v, %v (ready on %s)", card, err, readyOn)
	}
	if got := d.balance(t, c.UserID, a.ID); got != tzs(95_000) {
		t.Errorf("after the fee, balance = %d", got)
	}
	// Not at the branch yet.
	if _, err := e.svc.ActivateCard(t.Context(), c.UserID, card.ID, card.Last4, "2580"); !isRule(err, "card_not_ready") {
		t.Fatalf("too soon: %v", err)
	}
	// The day after tomorrow, it's there: its owner hears.
	if got, err := e.svc.DeliverCards(t.Context(), time.Now().AddDate(0, 0, 1)); err != nil {
		t.Fatal(err)
	} else if mine, _ := e.svc.MyCard(t.Context(), c.UserID, card.ID); mine.Status != core.CardOrdered {
		t.Fatalf("a day early: %v, %+v", got, mine)
	}
	if _, err := e.svc.DeliverCards(t.Context(), time.Now().AddDate(0, 0, 2)); err != nil {
		t.Fatal(err)
	}
	var ready int
	e.admin.QueryRow(t.Context(), `SELECT count(*) FROM outbox WHERE subject = 'core.events.card.ready.v1'
		AND payload->>'aggregate_id' = $1`, card.ID.String()).Scan(&ready)
	if mine, _ := e.svc.MyCard(t.Context(), c.UserID, card.ID); mine.Status != core.CardReady || ready != 1 {
		t.Fatalf("delivered: %+v, %d events", mine, ready)
	}
	// Switched on with its last four and a new PIN.
	if _, err := e.svc.ActivateCard(t.Context(), c.UserID, card.ID, "0000", "2580"); !isRule(err, "last4_wrong") {
		t.Errorf("wrong digits: %v", err)
	}
	if _, err := e.svc.ActivateCard(t.Context(), c.UserID, card.ID, card.Last4, "1234"); !isField(err, "pin", "weak_pin") {
		t.Errorf("weak PIN: %v", err)
	}
	card, err = e.svc.ActivateCard(t.Context(), c.UserID, card.ID, card.Last4, "2580")
	if err != nil || card.Status != core.CardActive || !card.PINSet {
		t.Fatalf("activate = %+v, %v", card, err)
	}
	if card, err = e.svc.SetCardPIN(t.Context(), c.UserID, card.ID, "1357"); err != nil || !card.PINSet {
		t.Fatalf("new PIN = %+v, %v", card, err)
	}
	// Alongside it, a virtual card on the same account.
	if _, err := newCard(t, e, c.UserID, a.ID, core.CardVirtual, nil); err != nil {
		t.Errorf("virtual beside physical: %v", err)
	}
	// Card spending has a daily limit of its own.
	view, err := e.svc.CardView(t.Context(), c.UserID, card.ID)
	if err != nil || view.DailyLimit != tzs(1_000_000) || view.SpentToday != 0 {
		t.Errorf("view = %+v, %v", view, err)
	}

	// Expired, at the end of the month on it.
	until := time.Date(card.ExpYear, time.Month(card.ExpMonth), 1, 12, 0, 0, 0, time.UTC).AddDate(0, 1, 0)
	if _, err := e.svc.ExpireCards(t.Context(), until.AddDate(0, 0, -2)); err != nil {
		t.Fatal(err)
	} else if mine, _ := e.svc.MyCard(t.Context(), c.UserID, card.ID); mine.Status != core.CardActive {
		t.Fatalf("expired early: %+v", mine)
	}
	if _, err := e.svc.ExpireCards(t.Context(), until); err != nil {
		t.Fatal(err)
	} else if mine, _ := e.svc.MyCard(t.Context(), c.UserID, card.ID); mine.Status != core.CardExpired {
		t.Fatalf("not expired: %+v", mine)
	}
}

func TestCardsNotOffered(t *testing.T) {
	t.Parallel()
	e, v := cardEnv(t)
	d := newBranchDay(t, e)
	c := e.active(t, d.branch)
	usd, err := e.svc.OpenMyAccount(t.Context(), c.UserID, e.product(t, "SAV-USD").ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := newCard(t, e, c.UserID, usd.ID, core.CardVirtual, nil); !isRule(err, "card_not_offered") {
		t.Errorf("USD: %v", err)
	}
	// The fee needs the money.
	_, poor := d.funded(t, "SAV-TZS", tzs(2_000))
	if _, err := newCard(t, e, c.UserID, poor.ID, core.CardPhysical, &d.branch); !errors.Is(err, core.ErrAccountNotFound) {
		t.Errorf("someone else's account: %v", err)
	}
	pc, pa := d.funded(t, "SAV-TZS", tzs(2_000))
	if _, err := newCard(t, e, pc.UserID, pa.ID, core.CardPhysical, &d.branch); !isRule(err, "insufficient_funds") {
		t.Errorf("no money for the fee: %v", err)
	}
	// The vault down: nothing issued, nothing charged.
	v.mu.Lock()
	v.down = true
	v.mu.Unlock()
	rc, ra := d.funded(t, "SAV-TZS", tzs(10_000))
	if _, err := newCard(t, e, rc.UserID, ra.ID, core.CardVirtual, nil); !isRule(err, "cards_unavailable") {
		t.Errorf("vault down: %v", err)
	}
}
