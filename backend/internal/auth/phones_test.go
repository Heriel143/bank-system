package auth_test

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/auth"
	"github.com/Heriel143/bank-system/backend/internal/auth/authevents"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/Heriel143/bank-system/backend/internal/platform/postgres"
	"github.com/google/uuid"
)

const pin = "4826"

// fakeCore knows one customer per account number: who it is, and their phone.
type fakeCore struct {
	mu       sync.Mutex
	accounts map[string]struct {
		name string
		id   auth.Identity
	}
}

func (f *fakeCore) add(account, name string, id auth.Identity) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.accounts == nil {
		f.accounts = map[string]struct {
			name string
			id   auth.Identity
		}{}
	}
	f.accounts[account] = struct {
		name string
		id   auth.Identity
	}{name, id}
}

func (f *fakeCore) Identify(_ context.Context, name, account, phone string) (auth.Identity, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	a, ok := f.accounts[account]
	if !ok || a.name != name || a.id.Phone != phone {
		return auth.Identity{}, auth.ErrNoMatch
	}
	return a.id, nil
}

// fakeSMS keeps every text, so a test can read the code.
type fakeSMS struct {
	mu    sync.Mutex
	texts map[string][]string
}

var sixDigits = regexp.MustCompile(`\b[0-9]{6}\b`)

func (f *fakeSMS) SMS(_ context.Context, phone, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.texts == nil {
		f.texts = map[string][]string{}
	}
	f.texts[phone] = append(f.texts[phone], text)
	return nil
}

// lastCode is the code in the latest text to phone.
func (f *fakeSMS) lastCode(t *testing.T, phone string) string {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	texts := f.texts[phone]
	if len(texts) == 0 {
		t.Fatalf("no text to %s", phone)
	}
	return sixDigits.FindString(texts[len(texts)-1])
}

// clock is a time a test can move.
type clock struct {
	mu sync.Mutex
	at time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
}

// customer is a signed-up customer, with an account the fake core knows.
type customer struct {
	email, account, name, phone string
	user                        uuid.UUID
	device                      auth.DeviceLogin
}

type phoneKit struct {
	svc     *auth.Service
	pub     ed25519.PublicKey
	confirm *authn.Verifier
	core    *fakeCore
	sms     *fakeSMS
	clock   *clock
}

func newPhoneKit(t *testing.T) phoneKit {
	t.Helper()
	svc, pub := newServiceKey(t)
	k := phoneKit{svc: svc, pub: pub, confirm: authn.NewVerifier(pub, authn.ConfirmAudience),
		core: &fakeCore{}, sms: &fakeSMS{}, clock: &clock{at: time.Now()}}
	svc.UsePhones(k.core, k.sms)
	svc.SetClock(k.clock.now)
	return k
}

var accountSeq struct {
	sync.Mutex
	n int
}

// newCustomer signs a customer up with pin, on a first phone.
func (k phoneKit) newCustomer(t *testing.T) customer {
	t.Helper()
	accountSeq.Lock()
	accountSeq.n++
	n := accountSeq.n
	accountSeq.Unlock()
	c := customer{
		email:   uuid.NewString() + "@example.com",
		account: fmt.Sprintf("00%011d", time.Now().UnixNano()%1e9*100+int64(n)),
		name:    "Neema Lyimo",
		phone:   fmt.Sprintf("+2557%08d", time.Now().UnixNano()%1e8),
	}
	u, login, err := k.svc.SignUp(t.Context(), c.email, pin, "First phone")
	if err != nil {
		t.Fatalf("sign up: %v", err)
	}
	c.user, c.device = u.ID, login
	k.core.add(c.account, c.name, auth.Identity{UserID: u.ID, Phone: c.phone, FirstName: "Neema"})
	return c
}

// trustNewPhone runs all three steps, and returns the new phone.
func (k phoneKit) trustNewPhone(t *testing.T, c customer) auth.DeviceLogin {
	t.Helper()
	ch, err := k.svc.StartPhone(t.Context(), auth.PurposeTrustPhone, c.name, c.account, c.phone)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	token, err := k.svc.VerifyPhone(t.Context(), ch.ID, k.sms.lastCode(t, c.phone))
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	login, err := k.svc.CompletePhone(t.Context(), token, pin, "", "New phone")
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	return login
}

func triesLeft(err error) int {
	var d *apperr.RuleDetails
	if errors.As(err, &d) {
		return d.Details["tries_left"]
	}
	return -1
}

func TestCheckPIN(t *testing.T) {
	t.Parallel()
	for pin, code := range map[string]string{
		"4826": "", "0090": "", "1357": "",
		"123": "pin_format", "12345": "pin_format", "12a4": "pin_format", "": "pin_format", "١٢٣٤": "pin_format",
		"1111": "weak_pin", "0000": "weak_pin", "1234": "weak_pin", "6789": "weak_pin", "9876": "weak_pin", "3210": "weak_pin",
	} {
		err := auth.CheckPIN("pin", pin)
		var v *apperr.ValidationError
		got := ""
		if errors.As(err, &v) {
			got = v.Codes["pin"]
		}
		if got != code {
			t.Errorf("CheckPIN(%q) = %q, want %q", pin, got, code)
		}
	}
}

func TestMaskPhone(t *testing.T) {
	t.Parallel()
	if got := auth.MaskPhone("+255754123456"); got != "+255 754 ••• 456" {
		t.Errorf("MaskPhone = %q", got)
	}
	if got := auth.MaskPhone("12"); got != "•••" {
		t.Errorf("MaskPhone(short) = %q", got)
	}
}

func TestSignUpAndPINLogin(t *testing.T) {
	t.Parallel()
	k := newPhoneKit(t)
	c := k.newCustomer(t)
	d := c.device

	if _, err := k.svc.PINLogin(t.Context(), d.DeviceID, d.Secret, pin); err != nil {
		t.Fatalf("right PIN: %v", err)
	}
	// A wrong secret is a phone we don't trust, whatever the PIN.
	if _, err := k.svc.PINLogin(t.Context(), d.DeviceID, "not-the-secret", pin); !errors.Is(err, auth.ErrPhoneNotTrusted) {
		t.Fatalf("wrong secret: %v", err)
	}
	// A customer who signed up with a PIN has no password to log in with.
	if _, err := k.svc.Login(t.Context(), c.email, pin); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("password login: %v", err)
	}
	// Four wrong PINs count down; a right one starts the count again.
	for want := 4; want >= 1; want-- {
		_, err := k.svc.PINLogin(t.Context(), d.DeviceID, d.Secret, "9999")
		if !errors.Is(err, auth.ErrWrongPIN) || triesLeft(err) != want {
			t.Fatalf("wrong PIN: %v, tries left %d, want %d", err, triesLeft(err), want)
		}
	}
	if _, err := k.svc.PINLogin(t.Context(), d.DeviceID, d.Secret, pin); err != nil {
		t.Fatalf("right PIN after four wrong: %v", err)
	}
	// Five in a row, and the phone isn't trusted any more, even with the right PIN.
	for range 4 {
		k.svc.PINLogin(t.Context(), d.DeviceID, d.Secret, "9999")
	}
	if _, err := k.svc.PINLogin(t.Context(), d.DeviceID, d.Secret, "9999"); !errors.Is(err, auth.ErrPhoneNotTrusted) {
		t.Fatalf("fifth wrong PIN: %v", err)
	}
	if _, err := k.svc.PINLogin(t.Context(), d.DeviceID, d.Secret, pin); !errors.Is(err, auth.ErrPhoneNotTrusted) {
		t.Fatalf("right PIN on an untrusted phone: %v", err)
	}
	// The way back: check the phone again.
	again := k.trustNewPhone(t, c)
	if _, err := k.svc.PINLogin(t.Context(), again.DeviceID, again.Secret, pin); err != nil {
		t.Fatalf("PIN on the phone trusted again: %v", err)
	}
}

func TestSignUpRules(t *testing.T) {
	t.Parallel()
	k := newPhoneKit(t)
	c := k.newCustomer(t)
	if _, _, err := k.svc.SignUp(t.Context(), c.email, "4826", ""); !errors.Is(err, auth.ErrEmailTaken) {
		t.Errorf("same email: %v", err)
	}
	_, _, err := k.svc.SignUp(t.Context(), "not an email", "1234", "")
	var v *apperr.ValidationError
	if !errors.As(err, &v) || v.Codes["email"] != "invalid_email" || v.Codes["pin"] != "weak_pin" {
		t.Errorf("bad email and weak PIN: %v", err)
	}
}

func TestTrustPhone(t *testing.T) {
	t.Parallel()
	k := newPhoneKit(t)
	c := k.newCustomer(t)

	ch, err := k.svc.StartPhone(t.Context(), auth.PurposeTrustPhone, " "+c.name, c.account, c.phone)
	if !errors.Is(err, auth.ErrDetailsMismatch) {
		// The fake core is strict: the real one folds case and spaces.
		t.Fatalf("name with a space: %v", err)
	}
	ch, err = k.svc.StartPhone(t.Context(), auth.PurposeTrustPhone, c.name, c.account, c.phone)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if !strings.HasPrefix(ch.MaskedPhone, "+255 7") || !strings.Contains(ch.MaskedPhone, "•••") {
		t.Errorf("masked phone = %q", ch.MaskedPhone)
	}
	code := k.sms.lastCode(t, c.phone)

	// Another code, straight away, is too soon.
	if _, err := k.svc.StartPhone(t.Context(), auth.PurposeTrustPhone, c.name, c.account, c.phone); !errors.Is(err, auth.ErrResendTooSoon) {
		t.Fatalf("resend at once: %v", err)
	}

	wrong := "000000"
	if wrong == code {
		wrong = "111111"
	}
	_, err = k.svc.VerifyPhone(t.Context(), ch.ID, wrong)
	if !errors.Is(err, auth.ErrWrongCode) || triesLeft(err) != 4 {
		t.Fatalf("wrong code: %v, tries left %d", err, triesLeft(err))
	}
	token, err := k.svc.VerifyPhone(t.Context(), ch.ID, code)
	if err != nil {
		t.Fatalf("right code: %v", err)
	}
	if _, err := k.svc.VerifyPhone(t.Context(), ch.ID, code); !errors.Is(err, auth.ErrCodeUsed) {
		t.Fatalf("code twice: %v", err)
	}
	// A wrong PIN spends one of the same five tries: one is gone already.
	_, err = k.svc.CompletePhone(t.Context(), token, "9999", "", "New phone")
	if !errors.Is(err, auth.ErrWrongPIN) || triesLeft(err) != 3 {
		t.Fatalf("wrong PIN: %v, tries left %d", err, triesLeft(err))
	}
	login, err := k.svc.CompletePhone(t.Context(), token, pin, "", "New phone")
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if _, err := k.svc.CompletePhone(t.Context(), token, pin, "", "New phone"); !errors.Is(err, auth.ErrCodeUsed) {
		t.Fatalf("token twice: %v", err)
	}
	if _, err := k.svc.PINLogin(t.Context(), login.DeviceID, login.Secret, pin); err != nil {
		t.Fatalf("PIN on the new phone: %v", err)
	}
	// Both phones are trusted now, and an event tells the customer.
	ds, err := k.svc.Devices(t.Context(), c.user)
	if err != nil || len(ds) != 2 {
		t.Fatalf("devices: %v, %d", err, len(ds))
	}
	if got := outboxEvents(t, c.user); !slices.Contains(got, authevents.PhoneTrusted) {
		t.Errorf("events = %v", got)
	}
}

func TestPhoneCodeLimits(t *testing.T) {
	t.Parallel()
	k := newPhoneKit(t)
	c := k.newCustomer(t)

	ch, err := k.svc.StartPhone(t.Context(), auth.PurposeTrustPhone, c.name, c.account, c.phone)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	code := k.sms.lastCode(t, c.phone)
	// Six minutes later, the code has expired.
	k.clock.add(6 * time.Minute)
	if _, err := k.svc.VerifyPhone(t.Context(), ch.ID, code); !errors.Is(err, auth.ErrCodeExpired) {
		t.Fatalf("expired code: %v", err)
	}
	// Five wrong codes, and that code is done for.
	ch, err = k.svc.StartPhone(t.Context(), auth.PurposeTrustPhone, c.name, c.account, c.phone)
	if err != nil {
		t.Fatalf("start again: %v", err)
	}
	code = k.sms.lastCode(t, c.phone)
	wrong := "000000"
	if wrong == code {
		wrong = "111111"
	}
	for range 4 {
		k.svc.VerifyPhone(t.Context(), ch.ID, wrong)
	}
	if _, err := k.svc.VerifyPhone(t.Context(), ch.ID, wrong); !errors.Is(err, auth.ErrTooManyTries) {
		t.Fatalf("fifth wrong code: %v", err)
	}
	if _, err := k.svc.VerifyPhone(t.Context(), ch.ID, code); !errors.Is(err, auth.ErrTooManyTries) {
		t.Fatalf("right code after five wrong: %v", err)
	}
	// Five codes an hour, at most.
	for range 3 {
		k.clock.add(2 * time.Minute)
		if _, err := k.svc.StartPhone(t.Context(), auth.PurposeTrustPhone, c.name, c.account, c.phone); err != nil {
			t.Fatalf("start: %v", err)
		}
	}
	k.clock.add(2 * time.Minute)
	if _, err := k.svc.StartPhone(t.Context(), auth.PurposeTrustPhone, c.name, c.account, c.phone); !errors.Is(err, auth.ErrTooManyCodes) {
		t.Fatalf("sixth code in an hour: %v", err)
	}
}

func TestWrongDetails(t *testing.T) {
	t.Parallel()
	k := newPhoneKit(t)
	c := k.newCustomer(t)
	// Every wrong detail gets the same answer, and no text goes out.
	for _, tt := range []struct{ name, account, phone string }{
		{"Neema Mushi", c.account, c.phone},
		{c.name, c.account, "+255700000000"},
		{c.name, c.account, c.phone + "0"},
		{c.name, c.account, "+255711111111"},
	} {
		if _, err := k.svc.StartPhone(t.Context(), auth.PurposeTrustPhone, tt.name, tt.account, tt.phone); !errors.Is(err, auth.ErrDetailsMismatch) {
			t.Fatalf("%v: %v", tt, err)
		}
	}
	if len(k.sms.texts[c.phone]) != 0 {
		t.Fatalf("texts sent: %v", k.sms.texts[c.phone])
	}
	// The fifth miss on one account number, and even the right details wait.
	k.svc.StartPhone(t.Context(), auth.PurposeTrustPhone, "Someone Else", c.account, c.phone)
	if _, err := k.svc.StartPhone(t.Context(), auth.PurposeTrustPhone, c.name, c.account, c.phone); !errors.Is(err, auth.ErrTooManyMisses) {
		t.Fatalf("after five misses: %v", err)
	}
	k.clock.add(16 * time.Minute)
	if _, err := k.svc.StartPhone(t.Context(), auth.PurposeTrustPhone, c.name, c.account, c.phone); err != nil {
		t.Fatalf("after the wait: %v", err)
	}
}

func TestIdlePhone(t *testing.T) {
	t.Parallel()
	k := newPhoneKit(t)
	c := k.newCustomer(t)
	k.clock.add(89 * 24 * time.Hour)
	if _, err := k.svc.PINLogin(t.Context(), c.device.DeviceID, c.device.Secret, pin); err != nil {
		t.Fatalf("after 89 days: %v", err)
	}
	// Using it counted from the database's clock, which hasn't moved: 91 days on
	// from there, it's no longer trusted.
	k.clock.add(2 * 24 * time.Hour)
	if _, err := k.svc.PINLogin(t.Context(), c.device.DeviceID, c.device.Secret, pin); !errors.Is(err, auth.ErrPhoneNotTrusted) {
		t.Fatalf("after 91 days: %v", err)
	}
}

func TestResetPIN(t *testing.T) {
	t.Parallel()
	k := newPhoneKit(t)
	c := k.newCustomer(t)
	other := k.trustNewPhone(t, c)

	k.clock.add(2 * time.Minute)
	ch, err := k.svc.StartPhone(t.Context(), auth.PurposeResetPIN, c.name, c.account, c.phone)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	token, err := k.svc.VerifyPhone(t.Context(), ch.ID, k.sms.lastCode(t, c.phone))
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if _, err := k.svc.CompletePhone(t.Context(), token, "", "1111", "Lost phone's replacement"); err == nil {
		t.Fatal("weak new PIN accepted")
	}
	login, err := k.svc.CompletePhone(t.Context(), token, "", "5071", "Lost phone's replacement")
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	// The new PIN works here; every other phone is signed out.
	if _, err := k.svc.PINLogin(t.Context(), login.DeviceID, login.Secret, "5071"); err != nil {
		t.Fatalf("new PIN: %v", err)
	}
	for _, d := range []auth.DeviceLogin{c.device, other} {
		if _, err := k.svc.PINLogin(t.Context(), d.DeviceID, d.Secret, "5071"); !errors.Is(err, auth.ErrPhoneNotTrusted) {
			t.Fatalf("old phone after reset: %v", err)
		}
	}
}

func TestSetPINAndForgetDevice(t *testing.T) {
	t.Parallel()
	k := newPhoneKit(t)
	c := k.newCustomer(t)
	stranger := k.newCustomer(t)

	if err := k.svc.SetPIN(t.Context(), c.user, "9999", "5071"); !errors.Is(err, auth.ErrWrongPIN) {
		t.Fatalf("change PIN with the wrong one: %v", err)
	}
	if err := k.svc.SetPIN(t.Context(), c.user, pin, "5071"); err != nil {
		t.Fatalf("change PIN: %v", err)
	}
	if _, err := k.svc.PINLogin(t.Context(), c.device.DeviceID, c.device.Secret, "5071"); err != nil {
		t.Fatalf("new PIN: %v", err)
	}
	// Somebody else's phone looks like no phone at all.
	if err := k.svc.ForgetDevice(t.Context(), stranger.user, c.device.DeviceID); !errors.Is(err, auth.ErrDeviceNotFound) {
		t.Fatalf("forget a stranger's phone: %v", err)
	}
	if err := k.svc.ForgetDevice(t.Context(), c.user, c.device.DeviceID); err != nil {
		t.Fatalf("forget: %v", err)
	}
	if _, err := k.svc.PINLogin(t.Context(), c.device.DeviceID, c.device.Secret, "5071"); !errors.Is(err, auth.ErrPhoneNotTrusted) {
		t.Fatalf("PIN on a forgotten phone: %v", err)
	}
}

func TestPasswordLoginOff(t *testing.T) {
	t.Parallel()
	svc, _ := newService(t)
	email := newUser(t, svc) // signed up with a password, while it's allowed
	svc.AllowPasswordLogin(false)
	if _, err := svc.Login(t.Context(), email, password); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("login: %v", err)
	}
	if _, err := svc.Register(t.Context(), "x"+email, password); !errors.Is(err, auth.ErrPasswordLogin) {
		t.Fatalf("register: %v", err)
	}
}

// outboxEvents lists the types of the events about user in the outbox, oldest first.
func outboxEvents(t *testing.T, user uuid.UUID) []string {
	t.Helper()
	pool, err := postgres.NewPool(t.Context(), postgresURL, 1)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer pool.Close()
	rows, err := pool.Query(t.Context(),
		`SELECT payload->>'type' FROM outbox WHERE payload->'data'->>'user_id' = $1 ORDER BY seq`, user.String())
	if err != nil {
		t.Fatalf("outbox: %v", err)
	}
	var types []string
	for rows.Next() {
		var typ string
		if err := rows.Scan(&typ); err != nil {
			t.Fatalf("scan: %v", err)
		}
		types = append(types, typ)
	}
	return types
}
