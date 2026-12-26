package auth_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/auth"
	"github.com/Heriel143/bank-system/backend/internal/auth/authevents"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/google/uuid"
)

func TestConfirmWithPIN(t *testing.T) {
	t.Parallel()
	k := newPhoneKit(t)
	c := k.newCustomer(t)
	d := c.device.DeviceID

	token, err := k.svc.ConfirmPIN(t.Context(), c.user, d, pin)
	if err != nil {
		t.Fatalf("confirm: %v", err)
	}
	got, err := k.confirm.VerifyConfirm(token)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if got.UserID != c.user || got.DeviceID != d.String() || got.Method != authn.MethodPIN || got.ID == "" {
		t.Errorf("confirmation = %+v", got)
	}
	if left := time.Until(got.ExpiresAt); left > auth.ConfirmTTL || left < auth.ConfirmTTL-time.Minute {
		t.Errorf("expires in %v", left)
	}
	// It is no access token, and an access token is no confirm token.
	if _, err := authn.NewVerifier(k.pub, authn.Audience).Verify(token); err == nil {
		t.Error("a confirm token opened the API")
	}

	// Somebody else's phone is not trusted, for this customer.
	other := k.newCustomer(t)
	if _, err := k.svc.ConfirmPIN(t.Context(), c.user, other.device.DeviceID, pin); !errors.Is(err, auth.ErrPhoneNotTrusted) {
		t.Errorf("other's phone: %v", err)
	}
}

func TestConfirmWrongPINsUntrustPhone(t *testing.T) {
	t.Parallel()
	k := newPhoneKit(t)
	c := k.newCustomer(t)
	d := c.device.DeviceID

	for want := 4; want >= 1; want-- {
		_, err := k.svc.ConfirmPIN(t.Context(), c.user, d, "9999")
		if !errors.Is(err, auth.ErrWrongPIN) || triesLeft(err) != want {
			t.Fatalf("wrong PIN: %v, tries left %d, want %d", err, triesLeft(err), want)
		}
	}
	if _, err := k.svc.ConfirmPIN(t.Context(), c.user, d, "9999"); !errors.Is(err, auth.ErrPhoneNotTrusted) {
		t.Fatalf("fifth wrong PIN: %v", err)
	}
	// Gone for sign-in too, and the customer is told.
	if _, err := k.svc.PINLogin(t.Context(), d, c.device.Secret, pin); !errors.Is(err, auth.ErrPhoneNotTrusted) {
		t.Errorf("sign in after: %v", err)
	}
	if got := outboxEvents(t, c.user); !slices.Contains(got, authevents.PhoneUntrusted) {
		t.Errorf("events = %v", got)
	}
}

func TestBiometric(t *testing.T) {
	t.Parallel()
	k := newPhoneKit(t)
	c := k.newCustomer(t)
	d := c.device.DeviceID

	// Off until turned on, and turning it on takes the PIN.
	if _, err := k.svc.ConfirmBiometric(t.Context(), c.user, d, "anything"); !errors.Is(err, auth.ErrBiometricOff) {
		t.Fatalf("before: %v", err)
	}
	if _, err := k.svc.EnableBiometric(t.Context(), c.user, d, "9999"); !errors.Is(err, auth.ErrWrongPIN) {
		t.Fatalf("on with a wrong PIN: %v", err)
	}
	secret, err := k.svc.EnableBiometric(t.Context(), c.user, d, pin)
	if err != nil {
		t.Fatalf("on: %v", err)
	}
	ds, _ := k.svc.Devices(t.Context(), c.user)
	if len(ds) != 1 || !ds[0].Biometric {
		t.Errorf("devices = %+v", ds)
	}

	token, err := k.svc.ConfirmBiometric(t.Context(), c.user, d, secret)
	if err != nil {
		t.Fatalf("confirm: %v", err)
	}
	if got, err := k.confirm.VerifyConfirm(token); err != nil || got.Method != authn.MethodBiometric {
		t.Errorf("confirmation = %+v, %v", got, err)
	}
	if _, err := k.svc.BiometricLogin(t.Context(), d, c.device.Secret, secret); err != nil {
		t.Errorf("sign in: %v", err)
	}
	// The fingerprint secret alone is not enough: the phone's own is needed too.
	if _, err := k.svc.BiometricLogin(t.Context(), d, "wrong", secret); !errors.Is(err, auth.ErrPhoneNotTrusted) {
		t.Errorf("without the phone's secret: %v", err)
	}
	if _, err := k.svc.BiometricLogin(t.Context(), d, c.device.Secret, "wrong"); !errors.Is(err, auth.ErrBiometricOff) {
		t.Errorf("wrong fingerprint secret: %v", err)
	}
	if got := outboxEvents(t, c.user); !slices.Contains(got, authevents.BiometricOn) {
		t.Errorf("events = %v", got)
	}

	if err := k.svc.DisableBiometric(t.Context(), c.user, d); err != nil {
		t.Fatalf("off: %v", err)
	}
	if _, err := k.svc.BiometricLogin(t.Context(), d, c.device.Secret, secret); !errors.Is(err, auth.ErrBiometricOff) {
		t.Errorf("after off: %v", err)
	}
	if err := k.svc.DisableBiometric(t.Context(), uuid.New(), d); !errors.Is(err, auth.ErrDeviceNotFound) {
		t.Errorf("someone else's phone: %v", err)
	}
}
