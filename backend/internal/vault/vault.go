// Package vault keeps card numbers apart from the rest of the bank. Core
// holds a card's token and last four digits; the number itself, sealed, and
// the card PIN's hash live here, and only core may ask for them.
package vault

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/auth"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/vault/vaultdb"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The card ranges: made up, on a first digit no card network uses, so a
// number from here can never be anyone's real card.
const (
	BINVirtual  = "983401"
	BINPhysical = "983402"
	// MaxPINTries wrong PINs in a row block the card's PIN.
	MaxPINTries = 3
)

// Kinds of card.
const (
	KindVirtual  = "virtual"
	KindPhysical = "physical"
)

// Card is what core may keep about a card: never its number.
type Card struct {
	Token    uuid.UUID `json:"token"`
	Kind     string    `json:"kind"`
	Last4    string    `json:"last4"`
	ExpMonth int       `json:"exp_month"`
	ExpYear  int       `json:"exp_year"`
}

// Details are a card's number, expiry and CVV, for showing to its owner.
type Details struct {
	PAN      string `json:"pan"`
	ExpMonth int    `json:"exp_month"`
	ExpYear  int    `json:"exp_year"`
	CVV      string `json:"cvv"`
}

// Errors, with stable codes core passes on.
var (
	ErrUnknown    = apperr.NewRule("card_unknown", "no such card")
	ErrClosed     = apperr.NewRule("card_closed", "the card is closed")
	ErrCVV        = apperr.NewRule("cvv_wrong", "the security code is wrong")
	ErrExpiry     = apperr.NewRule("expiry_wrong", "the expiry date is wrong")
	ErrPINWrong   = apperr.NewRule("pin_wrong", "the card PIN is wrong")
	ErrPINBlocked = apperr.NewRule("pin_blocked", "the card PIN is blocked after too many wrong tries")
	ErrNoPIN      = apperr.NewRule("pin_not_set", "the card has no PIN")
	ErrWeakPIN    = apperr.NewRule("weak_pin", "choose a PIN that isn't a run or a repeat, like 1234 or 1111")
)

// Service is the vault.
type Service struct {
	pool    *pgxpool.Pool
	q       *vaultdb.Queries
	aead    cipher.AEAD
	hashKey []byte
	cvk     []byte
	now     func() time.Time
}

// New returns the vault. key seals card numbers, and a key derived from it
// hashes them; cvk works out CVVs. Both should be at least 32 bytes.
func New(pool *pgxpool.Pool, key, cvk []byte) (*Service, error) {
	if len(key) == 0 || len(cvk) == 0 {
		return nil, errors.New("vault: a key and a CVV key are needed")
	}
	sealKey := derive(key, "seal")
	block, err := aes.NewCipher(sealKey) // 32 bytes: AES-256
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Service{pool: pool, q: vaultdb.New(pool), aead: aead, hashKey: derive(key, "hash"), cvk: cvk, now: time.Now}, nil
}

// WithClock sets the clock, for tests.
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

// derive is a key of its own for each use, from one secret.
func derive(key []byte, use string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte("vault:" + use))
	return m.Sum(nil)
}

// Issue makes a new card number, seals it, and returns the card.
func (s *Service) Issue(ctx context.Context, kind string) (Card, error) {
	bin, years := BINVirtual, 3
	switch kind {
	case KindVirtual:
	case KindPhysical:
		bin, years = BINPhysical, 4
	default:
		return Card{}, apperr.FieldError("kind", "invalid", "must be virtual or physical")
	}
	exp := s.now().UTC().AddDate(years, 0, 0)
	for range 5 {
		pan, err := newPAN(bin)
		if err != nil {
			return Card{}, err
		}
		c := Card{Token: uuid.New(), Kind: kind, Last4: pan[len(pan)-4:], ExpMonth: int(exp.Month()), ExpYear: exp.Year()}
		err = s.q.InsertCard(ctx, vaultdb.InsertCardParams{
			Token: c.Token, Kind: kind, PanSealed: s.seal(c.Token, pan), PanHash: s.panHash(pan),
			Last4: c.Last4, ExpMonth: int32(c.ExpMonth), ExpYear: int32(c.ExpYear),
		})
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			continue // the number was taken, by a card open or closed: draw again
		}
		if err != nil {
			return Card{}, err
		}
		s.log(ctx, c.Token, "issue", true)
		return c, nil
	}
	return Card{}, errors.New("vault: no free card number after 5 draws")
}

// Reveal opens a card's number, for its owner to see.
func (s *Service) Reveal(ctx context.Context, token uuid.UUID) (Details, error) {
	row, err := s.get(ctx, token)
	if err != nil {
		return Details{}, err
	}
	pan, err := s.open(row)
	if err != nil {
		return Details{}, err
	}
	s.log(ctx, token, "reveal", true)
	m, y := int(row.ExpMonth), int(row.ExpYear)
	return Details{PAN: pan, ExpMonth: m, ExpYear: y, CVV: s.CVV(pan, m, y)}, nil
}

// Lookup finds the card a number belongs to, checking its expiry, and its
// CVV when one is given: a shop online asks for it, a till with the chip
// doesn't.
func (s *Service) Lookup(ctx context.Context, pan string, expMonth, expYear int, cvv string) (Card, error) {
	if !Luhn(pan) {
		return Card{}, ErrUnknown
	}
	row, err := s.q.CardByHash(ctx, s.panHash(pan))
	if errors.Is(err, pgx.ErrNoRows) {
		return Card{}, ErrUnknown
	}
	if err != nil {
		return Card{}, err
	}
	c := toCard(row)
	if row.ClosedAt.Valid {
		s.log(ctx, row.Token, "lookup", false)
		return c, ErrClosed
	}
	if int(row.ExpMonth) != expMonth || int(row.ExpYear) != expYear {
		s.log(ctx, row.Token, "lookup", false)
		return c, ErrExpiry
	}
	if cvv != "" && !hmac.Equal([]byte(cvv), []byte(s.CVV(pan, expMonth, expYear))) {
		s.log(ctx, row.Token, "lookup", false)
		return c, ErrCVV
	}
	s.log(ctx, row.Token, "lookup", true)
	return c, nil
}

// SetPIN sets a card's PIN, and unblocks it.
func (s *Service) SetPIN(ctx context.Context, token uuid.UUID, pin string) error {
	if err := checkPIN(pin); err != nil {
		return err
	}
	if _, err := s.get(ctx, token); err != nil {
		return err
	}
	hash, err := auth.HashPassword(ctx, pin)
	if err != nil {
		return err
	}
	if err := s.q.SetPIN(ctx, vaultdb.SetPINParams{Token: token, PinHash: pgtype.Text{String: hash, Valid: true}}); err != nil {
		return err
	}
	s.log(ctx, token, "set_pin", true)
	return nil
}

// VerifyPIN checks a PIN at a till or ATM. MaxPINTries wrong in a row
// block it, until the owner sets a new one; blocked reports that this try
// was the one that did.
func (s *Service) VerifyPIN(ctx context.Context, token uuid.UUID, pin string) (blocked bool, err error) {
	var outcome error // a wrong PIN: the count must still be kept, so not the transaction's error
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		row, err := q.GetCardForUpdate(ctx, token)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrUnknown
		}
		if err != nil {
			return err
		}
		switch {
		case row.ClosedAt.Valid:
			return ErrClosed
		case row.PinBlocked:
			return ErrPINBlocked
		case !row.PinHash.Valid:
			return ErrNoPIN
		}
		ok, err := auth.VerifyPassword(ctx, pin, row.PinHash.String)
		if err != nil {
			return err
		}
		if ok {
			return q.SetPINTries(ctx, vaultdb.SetPINTriesParams{Token: token})
		}
		tries := row.PinTries + 1
		blocked = tries >= MaxPINTries
		outcome = ErrPINWrong
		if blocked {
			outcome = ErrPINBlocked
		}
		return q.SetPINTries(ctx, vaultdb.SetPINTriesParams{Token: token, PinTries: tries, PinBlocked: blocked})
	})
	if err == nil {
		err = outcome
	}
	s.log(ctx, token, "verify_pin", err == nil)
	return blocked, err
}

// Close wipes a card's number and PIN. Its hash stays, so the number is
// never issued again.
func (s *Service) Close(ctx context.Context, token uuid.UUID) error {
	if _, err := s.q.GetCard(ctx, token); errors.Is(err, pgx.ErrNoRows) {
		return ErrUnknown
	} else if err != nil {
		return err
	}
	if err := s.q.CloseCard(ctx, token); err != nil {
		return err
	}
	s.log(ctx, token, "close", true)
	return nil
}

// CVV is the card's security code: worked out from its number and expiry
// under the CVV key, never kept.
func (s *Service) CVV(pan string, expMonth, expYear int) string {
	m := hmac.New(sha256.New, s.cvk)
	fmt.Fprintf(m, "%s|%02d%04d", pan, expMonth, expYear)
	n := binary.BigEndian.Uint32(m.Sum(nil)) % 1000
	return fmt.Sprintf("%03d", n)
}

func (s *Service) get(ctx context.Context, token uuid.UUID) (vaultdb.Card, error) {
	row, err := s.q.GetCard(ctx, token)
	if errors.Is(err, pgx.ErrNoRows) {
		return row, ErrUnknown
	}
	if err != nil {
		return row, err
	}
	if row.ClosedAt.Valid {
		return row, ErrClosed
	}
	return row, nil
}

func (s *Service) seal(token uuid.UUID, pan string) []byte {
	nonce := make([]byte, s.aead.NonceSize())
	_, _ = rand.Read(nonce) // crypto/rand doesn't fail
	return s.aead.Seal(nonce, nonce, []byte(pan), token[:])
}

func (s *Service) open(row vaultdb.Card) (string, error) {
	n := s.aead.NonceSize()
	if len(row.PanSealed) < n {
		return "", errors.New("vault: sealed number too short")
	}
	pan, err := s.aead.Open(nil, row.PanSealed[:n], row.PanSealed[n:], row.Token[:])
	if err != nil {
		return "", fmt.Errorf("vault: open card %s: %w", row.Token, err)
	}
	return string(pan), nil
}

func (s *Service) panHash(pan string) []byte {
	m := hmac.New(sha256.New, s.hashKey)
	m.Write([]byte(pan))
	return m.Sum(nil)
}

// log records who touched a card. Losing a log line mustn't fail the call,
// but it is worth a warning in the service's own logs.
func (s *Service) log(ctx context.Context, token uuid.UUID, action string, ok bool) {
	if err := s.q.LogAccess(ctx, vaultdb.LogAccessParams{Token: token, Action: action, Ok: ok}); err != nil {
		slog.WarnContext(ctx, "access log", "token", token, "action", action, "err", err)
	}
}

func toCard(r vaultdb.Card) Card {
	return Card{Token: r.Token, Kind: r.Kind, Last4: r.Last4, ExpMonth: int(r.ExpMonth), ExpYear: int(r.ExpYear)}
}

// newPAN is bin, random digits, and a Luhn check digit: 16 in all.
func newPAN(bin string) (string, error) {
	b := []byte(bin)
	for len(b) < 15 {
		d, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil {
			return "", err
		}
		b = append(b, byte('0'+d.Int64()))
	}
	return string(b) + string(rune('0'+checkDigit(string(b)))), nil
}

// Luhn reports whether pan is all digits, 12 to 19 of them, with a good
// check digit.
func Luhn(pan string) bool {
	if len(pan) < 12 || len(pan) > 19 {
		return false
	}
	for _, c := range pan {
		if c < '0' || c > '9' {
			return false
		}
	}
	return checkDigit(pan[:len(pan)-1]) == int(pan[len(pan)-1]-'0')
}

func checkDigit(body string) int {
	sum := 0
	for i := len(body) - 1; i >= 0; i-- {
		d := int(body[i] - '0')
		if (len(body)-1-i)%2 == 0 { // every other digit, from the right, doubled
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
	}
	return (10 - sum%10) % 10
}

// checkPIN: four digits, not a run or a repeat.
func checkPIN(pin string) error {
	if len(pin) != 4 {
		return apperr.FieldError("pin", "invalid", "must be 4 digits")
	}
	for _, c := range pin {
		if c < '0' || c > '9' {
			return apperr.FieldError("pin", "invalid", "must be 4 digits")
		}
	}
	same, up, down := true, true, true
	for i := 1; i < len(pin); i++ {
		d := int(pin[i]) - int(pin[i-1])
		same, up, down = same && d == 0, up && d == 1, down && d == -1
	}
	if same || up || down {
		return ErrWeakPIN
	}
	return nil
}
