package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net/mail"
	"strings"
	"sync"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/auth/authdb"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/audit"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Customers sign in with a 4-digit PIN, on a phone BOT trusts. A phone earns
// that trust once: the customer proves who they are (the name on an account,
// its number, and the phone number on their record), types a code we text to
// that phone, then their PIN. After that, the PIN alone, until the phone
// loses our trust.
const (
	codeTTL         = 5 * time.Minute  // how long an SMS code works
	codeResend      = time.Minute      // the wait before another code
	codesPerHour    = 5                // codes one customer may get in an hour
	maxTries        = 5                // wrong codes and PINs, per code we send
	phoneTokenTTL   = 10 * time.Minute // from the right code to the PIN
	maxWrongPINs    = 5                // in a row, on one phone: then it's untrusted
	deviceIdleLimit = 90 * 24 * time.Hour
)

// Purposes of a code.
const (
	PurposeTrustPhone = "trust_phone"
	PurposeResetPIN   = "reset_pin"
)

// The rules a client sees, by code. None says which detail was wrong.
var (
	ErrDetailsMismatch = apperr.NewRule("details_mismatch", "these details don't match our records")
	ErrTooManyCodes    = apperr.NewRule("too_many_codes", "too many codes: try again in an hour")
	ErrResendTooSoon   = apperr.NewRule("resend_too_soon", "wait a minute before asking for another code")
	ErrWrongCode       = apperr.NewRule("wrong_code", "that code is wrong")
	ErrCodeExpired     = apperr.NewRule("code_expired", "that code has expired: ask for a new one")
	ErrCodeUsed        = apperr.NewRule("code_used", "that code has been used: ask for a new one")
	ErrTooManyTries    = apperr.NewRule("too_many_tries", "too many wrong tries: ask for a new code")
	ErrWrongPIN        = apperr.NewRule("wrong_pin", "that PIN is wrong")
	ErrPINNotSet       = apperr.NewRule("pin_not_set", "create a PIN first")
	ErrPhoneNotTrusted = apperr.NewRule("device_not_trusted", "this phone isn't trusted any more: check it again")
	ErrPasswordLogin   = apperr.NewRule("use_pin", "customers sign in with their PIN, in the app")
	ErrTooManyMisses   = apperr.NewRule("too_many_attempts", "too many tries: wait 15 minutes")
	ErrDeviceNotFound  = fmt.Errorf("device %w", apperr.ErrNotFound)
)

// ErrNoMatch is what an Identifier returns when the details fit no customer.
var ErrNoMatch = errors.New("no customer matches")

// An Identity is the customer some details belong to.
type Identity struct {
	UserID    uuid.UUID
	Phone     string // like +255754123456
	FirstName string
}

// An Identifier finds the customer that a name, an account number and a
// phone number all belong to. The core service knows customers; we ask it.
type Identifier interface {
	Identify(ctx context.Context, name, accountNumber, phone string) (Identity, error)
}

// A Messenger reaches customers. In this bank both are simulated: texts and
// email land in Mailpit, never on a real phone.
type Messenger interface {
	SMS(ctx context.Context, phone, text string) error
	Email(ctx context.Context, to, subject, text string) error
}

// Challenge is a code we've sent: its ID, and where it went, masked.
type Challenge struct {
	ID          uuid.UUID
	MaskedPhone string
	ExpiresAt   time.Time
	ResendAt    time.Time
}

// DeviceLogin is a phone we now trust, and the session it starts. Secret goes
// to the app once, and lives only in its secure storage.
type DeviceLogin struct {
	DeviceID uuid.UUID
	Secret   string
	Tokens   Tokens
}

// Device is a trusted phone, for the customer's own list.
type Device struct {
	ID         uuid.UUID
	Name       string
	CreatedAt  time.Time
	LastUsedAt time.Time
}

// UsePhones lets s trust phones: id finds customers, m sends their codes.
func (s *Service) UsePhones(id Identifier, m Messenger) {
	s.ids, s.msg = id, m
}

// AllowPasswordLogin turns customers' email-and-password login on or off.
// The app never uses it; scripts and load tests do, in development only.
func (s *Service) AllowPasswordLogin(on bool) { s.passwordLogin = on }

// SetClock replaces time.Now, for tests that need a phone left unused for months.
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// CheckPIN says what's wrong with a new PIN, or nil. Four digits, and not one
// anybody would guess first: all the same digit, or a straight run.
func CheckPIN(field, pin string) error {
	if len(pin) != 4 || strings.Trim(pin, "0123456789") != "" {
		return apperr.FieldError(field, "pin_format", "must be 4 digits")
	}
	same, up, down := true, true, true
	for i := 1; i < 4; i++ {
		d := int(pin[i]) - int(pin[i-1])
		same = same && d == 0
		up = up && d == 1
		down = down && d == -1
	}
	if same || up || down {
		return apperr.FieldError(field, "weak_pin", "is too easy to guess, like 1111 or 1234")
	}
	return nil
}

// SignUp makes a customer who signed up in the app: an email and a PIN, no
// password. The phone they signed up on is trusted from the start.
func (s *Service) SignUp(ctx context.Context, email, pin, deviceName string) (User, DeviceLogin, error) {
	email = strings.TrimSpace(email)
	var v apperr.ValidationError
	if addr, err := mail.ParseAddress(email); err != nil || addr.Address != email || len(email) > 254 {
		v.AddCode("email", "invalid_email", "must be an email address, like alice@example.com")
	}
	if err := CheckPIN("pin", pin); err != nil {
		var fe *apperr.ValidationError
		errors.As(err, &fe)
		for f, msg := range fe.Fields {
			v.AddCode(f, fe.Codes[f], msg)
		}
	}
	if err := v.Err(); err != nil {
		return User{}, DeviceLogin{}, err
	}
	hash, err := HashPassword(ctx, pin)
	if err != nil {
		return User{}, DeviceLogin{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return User{}, DeviceLogin{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)
	u, err := q.CreateCustomerUser(ctx, email)
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == "23505" {
		return User{}, DeviceLogin{}, ErrEmailTaken
	}
	if err != nil {
		return User{}, DeviceLogin{}, fmt.Errorf("create user: %w", err)
	}
	if err := q.SetCustomerPIN(ctx, authdb.SetCustomerPINParams{UserID: u.ID, PinHash: hash}); err != nil {
		return User{}, DeviceLogin{}, fmt.Errorf("set pin: %w", err)
	}
	login, err := s.trust(ctx, q, u.ID, deviceName)
	if err != nil {
		return User{}, DeviceLogin{}, err
	}
	err = audit.Record(ctx, tx, audit.Event{Actor: u.ID.String(), Action: "customer.sign_up",
		Target: u.ID.String(), Details: map[string]any{"device_id": login.DeviceID}})
	if err != nil {
		return User{}, DeviceLogin{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return User{}, DeviceLogin{}, fmt.Errorf("commit: %w", err)
	}
	return toUser(u), login, nil
}

// StartPhone checks who the customer is, and texts a code to the phone on
// their record. A wrong detail gets the same answer as an unknown one.
func (s *Service) StartPhone(ctx context.Context, purpose, name, accountNumber, phone string) (Challenge, error) {
	if purpose != PurposeTrustPhone && purpose != PurposeResetPIN {
		return Challenge{}, apperr.FieldError("purpose", "invalid_purpose", "must be trust_phone or reset_pin")
	}
	var v apperr.ValidationError
	for field, value := range map[string]string{"name": name, "account_number": accountNumber, "phone": phone} {
		if strings.TrimSpace(value) == "" || len(value) > 200 {
			v.AddCode(field, "required", "is required")
		}
	}
	if err := v.Err(); err != nil {
		return Challenge{}, err
	}
	// Guessing at someone's details: a few misses per account number, then a wait.
	key := strings.TrimSpace(accountNumber)
	if s.misses.blocked(key, s.now()) {
		return Challenge{}, ErrTooManyMisses
	}
	who, err := s.ids.Identify(ctx, name, accountNumber, phone)
	if errors.Is(err, ErrNoMatch) {
		s.misses.add(key, s.now())
		return Challenge{}, ErrDetailsMismatch
	}
	if err != nil {
		return Challenge{}, fmt.Errorf("identify: %w", err)
	}

	now := s.now()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Challenge{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)
	// One customer's codes go out one at a time: the lock makes two requests
	// take turns, so both see the other's code when they count.
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", who.UserID.String()); err != nil {
		return Challenge{}, fmt.Errorf("lock: %w", err)
	}
	last, err := q.LastChallengeAt(ctx, who.UserID)
	if err != nil {
		return Challenge{}, fmt.Errorf("last code: %w", err)
	}
	if now.Sub(last) < codeResend {
		return Challenge{}, ErrResendTooSoon.With(map[string]int{"retry_after": int((codeResend - now.Sub(last)).Seconds()) + 1})
	}
	n, err := q.CountRecentChallenges(ctx, authdb.CountRecentChallengesParams{UserID: who.UserID, CreatedAt: now.Add(-time.Hour)})
	if err != nil {
		return Challenge{}, fmt.Errorf("count codes: %w", err)
	}
	if n >= codesPerHour {
		return Challenge{}, ErrTooManyCodes
	}

	code := newCode()
	c, err := q.CreatePhoneChallenge(ctx, authdb.CreatePhoneChallengeParams{
		UserID:    who.UserID,
		Purpose:   purpose,
		CodeHash:  codeHash(who.UserID, code),
		ExpiresAt: now.Add(codeTTL),
	})
	if err != nil {
		return Challenge{}, fmt.Errorf("create code: %w", err)
	}
	err = audit.Record(ctx, tx, audit.Event{Actor: who.UserID.String(), Action: "phone.code_sent",
		Target: c.ID.String(), Details: map[string]any{"purpose": purpose}})
	if err != nil {
		return Challenge{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Challenge{}, fmt.Errorf("commit: %w", err)
	}
	// After the commit: a code we can't check is worse than one that never came.
	text := fmt.Sprintf("BOT: your code is %s. It works for 5 minutes. BOT staff will never ask you for it.", code)
	if err := s.msg.SMS(ctx, who.Phone, text); err != nil {
		return Challenge{}, fmt.Errorf("send code: %w", err)
	}
	return Challenge{ID: c.ID, MaskedPhone: MaskPhone(who.Phone), ExpiresAt: c.ExpiresAt, ResendAt: now.Add(codeResend)}, nil
}

// VerifyPhone checks a code, and returns a one-time token for the last step.
func (s *Service) VerifyPhone(ctx context.Context, challengeID uuid.UUID, code string) (string, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)
	c, err := q.GetPhoneChallengeForUpdate(ctx, challengeID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrCodeExpired
	}
	if err != nil {
		return "", fmt.Errorf("get code: %w", err)
	}
	switch {
	case c.VerifiedAt.Valid || c.UsedAt.Valid:
		return "", ErrCodeUsed
	case c.Tries >= maxTries:
		return "", ErrTooManyTries
	case !s.now().Before(c.ExpiresAt):
		return "", ErrCodeExpired
	}
	if subtle.ConstantTimeCompare(codeHash(c.UserID, strings.TrimSpace(code)), c.CodeHash) != 1 {
		if err := q.CountChallengeTry(ctx, c.ID); err != nil {
			return "", fmt.Errorf("count try: %w", err)
		}
		if err := tx.Commit(ctx); err != nil {
			return "", fmt.Errorf("commit: %w", err)
		}
		left := maxTries - int(c.Tries) - 1
		if left == 0 {
			return "", ErrTooManyTries
		}
		return "", ErrWrongCode.With(map[string]int{"tries_left": left})
	}
	token := newSecret()
	if err := q.VerifyPhoneChallenge(ctx, authdb.VerifyPhoneChallengeParams{ID: c.ID, TokenHash: hashToken(token)}); err != nil {
		return "", fmt.Errorf("verify code: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("commit: %w", err)
	}
	return token, nil
}

// CompletePhone is the last step. To trust a phone, the customer types their
// PIN; to reset it, a new one, and every other phone stops being trusted.
func (s *Service) CompletePhone(ctx context.Context, token, pin, newPIN, deviceName string) (DeviceLogin, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return DeviceLogin{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)
	c, err := q.GetChallengeByTokenForUpdate(ctx, hashToken(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return DeviceLogin{}, ErrCodeExpired
	}
	if err != nil {
		return DeviceLogin{}, fmt.Errorf("get code: %w", err)
	}
	switch {
	case c.UsedAt.Valid:
		return DeviceLogin{}, ErrCodeUsed
	case c.Tries >= maxTries:
		return DeviceLogin{}, ErrTooManyTries
	case !s.now().Before(c.VerifiedAt.Time.Add(phoneTokenTTL)):
		return DeviceLogin{}, ErrCodeExpired
	}

	action := "phone.trust"
	if c.Purpose == PurposeResetPIN {
		action = "pin.reset"
		if err := CheckPIN("new_pin", newPIN); err != nil {
			return DeviceLogin{}, err
		}
		hash, err := HashPassword(ctx, newPIN)
		if err != nil {
			return DeviceLogin{}, err
		}
		if err := q.SetCustomerPIN(ctx, authdb.SetCustomerPINParams{UserID: c.UserID, PinHash: hash}); err != nil {
			return DeviceLogin{}, fmt.Errorf("set pin: %w", err)
		}
		if _, err := q.RevokeUserDevices(ctx, authdb.RevokeUserDevicesParams{UserID: c.UserID, Reason: pgText("pin_reset")}); err != nil {
			return DeviceLogin{}, fmt.Errorf("revoke devices: %w", err)
		}
	} else {
		hash, err := q.GetCustomerPIN(ctx, c.UserID)
		if errors.Is(err, pgx.ErrNoRows) {
			return DeviceLogin{}, ErrPINNotSet
		}
		if err != nil {
			return DeviceLogin{}, fmt.Errorf("get pin: %w", err)
		}
		ok, err := VerifyPassword(ctx, pin, hash)
		if err != nil {
			return DeviceLogin{}, err
		}
		if !ok {
			// Wrong PINs here spend the same tries as wrong codes.
			if err := q.CountChallengeTry(ctx, c.ID); err != nil {
				return DeviceLogin{}, fmt.Errorf("count try: %w", err)
			}
			if err := tx.Commit(ctx); err != nil {
				return DeviceLogin{}, fmt.Errorf("commit: %w", err)
			}
			left := maxTries - int(c.Tries) - 1
			if left == 0 {
				return DeviceLogin{}, ErrTooManyTries
			}
			return DeviceLogin{}, ErrWrongPIN.With(map[string]int{"tries_left": left})
		}
	}
	if err := q.UsePhoneChallenge(ctx, c.ID); err != nil {
		return DeviceLogin{}, fmt.Errorf("use code: %w", err)
	}
	login, err := s.trust(ctx, q, c.UserID, deviceName)
	if err != nil {
		return DeviceLogin{}, err
	}
	err = audit.Record(ctx, tx, audit.Event{Actor: c.UserID.String(), Action: action,
		Target: login.DeviceID.String(), Details: map[string]any{"device_name": deviceName}})
	if err != nil {
		return DeviceLogin{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return DeviceLogin{}, fmt.Errorf("commit: %w", err)
	}
	s.notify(ctx, c.UserID, action, deviceName)
	return login, nil
}

// PINLogin signs a customer in on a phone we trust. Five wrong PINs in a row,
// or 90 days unused, and the phone has to be checked again.
func (s *Service) PINLogin(ctx context.Context, deviceID uuid.UUID, secret, pin string) (Tokens, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Tokens{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)
	d, err := q.GetDeviceForUpdate(ctx, deviceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Tokens{}, ErrPhoneNotTrusted
	}
	if err != nil {
		return Tokens{}, fmt.Errorf("get device: %w", err)
	}
	if d.RevokedAt.Valid || subtle.ConstantTimeCompare(hashToken(secret), d.SecretHash) != 1 {
		return Tokens{}, ErrPhoneNotTrusted
	}
	if s.now().Sub(d.LastUsedAt) > deviceIdleLimit {
		if _, err := q.RevokeDevice(ctx, authdb.RevokeDeviceParams{ID: d.ID, Reason: pgText("expired")}); err != nil {
			return Tokens{}, fmt.Errorf("revoke device: %w", err)
		}
		if err := tx.Commit(ctx); err != nil {
			return Tokens{}, fmt.Errorf("commit: %w", err)
		}
		return Tokens{}, ErrPhoneNotTrusted
	}
	hash, err := q.GetCustomerPIN(ctx, d.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Tokens{}, ErrPINNotSet
	}
	if err != nil {
		return Tokens{}, fmt.Errorf("get pin: %w", err)
	}
	ok, err := VerifyPassword(ctx, pin, hash)
	if err != nil {
		return Tokens{}, err
	}
	if !ok {
		n, err := q.CountWrongPIN(ctx, d.ID)
		if err != nil {
			return Tokens{}, fmt.Errorf("count wrong pin: %w", err)
		}
		if n >= maxWrongPINs {
			if _, err := q.RevokeDevice(ctx, authdb.RevokeDeviceParams{ID: d.ID, Reason: pgText("wrong_pins")}); err != nil {
				return Tokens{}, fmt.Errorf("revoke device: %w", err)
			}
			err = audit.Record(ctx, tx, audit.Event{Actor: d.UserID.String(), Action: "phone.untrusted",
				Target: d.ID.String(), Details: map[string]any{"reason": "wrong_pins"}})
			if err != nil {
				return Tokens{}, err
			}
		}
		if err := tx.Commit(ctx); err != nil {
			return Tokens{}, fmt.Errorf("commit: %w", err)
		}
		if n >= maxWrongPINs {
			return Tokens{}, ErrPhoneNotTrusted
		}
		return Tokens{}, ErrWrongPIN.With(map[string]int{"tries_left": maxWrongPINs - int(n)})
	}
	if err := q.TouchDevice(ctx, d.ID); err != nil {
		return Tokens{}, fmt.Errorf("touch device: %w", err)
	}
	tokens, err := s.issue(ctx, q, d.UserID, uuid.New(), nil)
	if err != nil {
		return Tokens{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Tokens{}, fmt.Errorf("commit: %w", err)
	}
	return tokens, nil
}

// SetPIN sets the PIN of a signed-in customer. One who has a PIN must type it
// first; one who never had one (signed up with a password) sets it directly.
func (s *Service) SetPIN(ctx context.Context, userID uuid.UUID, current, pin string) error {
	if err := CheckPIN("pin", pin); err != nil {
		return err
	}
	old, err := s.q.GetCustomerPIN(ctx, userID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return fmt.Errorf("get pin: %w", err)
	default:
		ok, err := VerifyPassword(ctx, current, old)
		if err != nil {
			return err
		}
		if !ok {
			return ErrWrongPIN
		}
	}
	hash, err := HashPassword(ctx, pin)
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)
	if err := s.q.WithTx(tx).SetCustomerPIN(ctx, authdb.SetCustomerPINParams{UserID: userID, PinHash: hash}); err != nil {
		return fmt.Errorf("set pin: %w", err)
	}
	if err := audit.Record(ctx, tx, audit.Event{Actor: userID.String(), Action: "pin.change", Target: userID.String()}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Devices lists a customer's trusted phones, the most recently used first.
func (s *Service) Devices(ctx context.Context, userID uuid.UUID) ([]Device, error) {
	rows, err := s.q.ListUserDevices(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list devices: %w", err)
	}
	out := make([]Device, len(rows))
	for i, d := range rows {
		out[i] = Device{ID: d.ID, Name: d.Name, CreatedAt: d.CreatedAt, LastUsedAt: d.LastUsedAt}
	}
	return out, nil
}

// ForgetDevice stops trusting one of a customer's phones: signing out of it.
func (s *Service) ForgetDevice(ctx context.Context, userID, deviceID uuid.UUID) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)
	d, err := q.GetDeviceForUpdate(ctx, deviceID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && d.UserID != userID) {
		return ErrDeviceNotFound // somebody else's phone is none of their business
	}
	if err != nil {
		return fmt.Errorf("get device: %w", err)
	}
	if _, err := q.RevokeDevice(ctx, authdb.RevokeDeviceParams{ID: d.ID, Reason: pgText("signed_out")}); err != nil {
		return fmt.Errorf("revoke device: %w", err)
	}
	if err := audit.Record(ctx, tx, audit.Event{Actor: userID.String(), Action: "phone.sign_out", Target: d.ID.String()}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// trust makes a new trusted phone for a user, and a session on it.
func (s *Service) trust(ctx context.Context, q *authdb.Queries, userID uuid.UUID, name string) (DeviceLogin, error) {
	name = strings.TrimSpace(name)
	if len(name) > 100 {
		name = name[:100]
	}
	secret := newSecret()
	d, err := q.CreateDevice(ctx, authdb.CreateDeviceParams{UserID: userID, SecretHash: hashToken(secret), Name: name})
	if err != nil {
		return DeviceLogin{}, fmt.Errorf("create device: %w", err)
	}
	tokens, err := s.issue(ctx, q, userID, uuid.New(), nil)
	if err != nil {
		return DeviceLogin{}, err
	}
	return DeviceLogin{DeviceID: d.ID, Secret: secret, Tokens: tokens}, nil
}

// notify emails the customer about a phone trusted, or a PIN reset. Mail that
// fails is logged: the customer is already signed in, and that stands.
func (s *Service) notify(ctx context.Context, userID uuid.UUID, action, deviceName string) {
	u, err := s.q.GetUser(ctx, userID)
	if err != nil {
		slog.WarnContext(ctx, "notify: get user", "err", err)
		return
	}
	if deviceName == "" {
		deviceName = "a phone"
	}
	subject, text := "A new phone can use your BOT account",
		fmt.Sprintf("You can now sign in to BOT on %s with your PIN.\n\nNot you? Call your branch at once.", deviceName)
	if action == "pin.reset" {
		subject, text = "Your BOT PIN was changed",
			fmt.Sprintf("Your PIN was reset on %s, and your other phones were signed out.\n\nNot you? Call your branch at once.", deviceName)
	}
	if err := s.msg.Email(ctx, u.Email, subject, text); err != nil {
		slog.WarnContext(ctx, "notify: email", "err", err, "user_id", userID)
	}
}

// MaskPhone shows enough of a number to recognise it: +255 754 ••• 456.
func MaskPhone(phone string) string {
	if len(phone) != 13 || !strings.HasPrefix(phone, "+255") {
		return "•••"
	}
	return "+255 " + phone[4:7] + " ••• " + phone[10:]
}

// misses counts wrong details per account number, in this process. Replicas
// count apart, which only makes a guesser's life a little easier: the SMS
// code, then the PIN, still stand in the way.
type misses struct {
	mu sync.Mutex
	at map[string][]time.Time
}

const (
	missWindow = 15 * time.Minute
	missLimit  = 5
)

func (m *misses) recent(key string, now time.Time) []time.Time {
	var keep []time.Time
	for _, t := range m.at[key] {
		if now.Sub(t) < missWindow {
			keep = append(keep, t)
		}
	}
	if len(keep) == 0 {
		delete(m.at, key)
	} else {
		m.at[key] = keep
	}
	return keep
}

func (m *misses) blocked(key string, now time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.recent(key, now)) >= missLimit
}

func (m *misses) add(key string, now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.at == nil {
		m.at = map[string][]time.Time{}
	}
	m.at[key] = append(m.recent(key, now), now)
}

// newCode is six random digits.
func newCode() string {
	n, _ := rand.Int(rand.Reader, big.NewInt(1_000_000)) // never fails
	return fmt.Sprintf("%06d", n.Int64())
}

// codeHash is what we keep instead of a code: tied to its user, so the same
// code for two people hashes differently.
func codeHash(userID uuid.UUID, code string) []byte {
	h := sha256.Sum256([]byte(userID.String() + ":" + code))
	return h[:]
}

// newSecret is 32 random bytes, for a device or a one-time token.
func newSecret() string {
	b := make([]byte, 32)
	rand.Read(b) // never fails
	return base64.RawURLEncoding.EncodeToString(b)
}
