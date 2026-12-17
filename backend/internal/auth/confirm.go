package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"

	"github.com/Heriel143/bank-system/backend/internal/auth/authdb"
	"github.com/Heriel143/bank-system/backend/internal/auth/authevents"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/audit"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ErrBiometricOff: the phone has no fingerprint sign-in, or not this one any
// more. The app forgets its fingerprint secret, and asks for the PIN.
var ErrBiometricOff = apperr.NewRule("biometric_off", "fingerprint sign-in is off on this phone: use your PIN")

// ConfirmPIN checks the PIN a customer typed on one of their trusted phones to
// approve a payment, and returns a confirm token for it. Wrong PINs count
// against the phone, as at sign-in: the fifth stops trusting it.
func (s *Service) ConfirmPIN(ctx context.Context, userID, deviceID uuid.UUID, pin string) (string, error) {
	return s.confirm(ctx, userID, deviceID, func(ctx context.Context, tx pgx.Tx, q *authdb.Queries, d authdb.Device) error {
		return s.checkDevicePIN(ctx, tx, q, d, pin)
	}, authn.MethodPIN)
}

// ConfirmBiometric is ConfirmPIN for a fingerprint: the app read the phone's
// fingerprint secret, which it can only do after the phone checked the finger.
func (s *Service) ConfirmBiometric(ctx context.Context, userID, deviceID uuid.UUID, secret string) (string, error) {
	return s.confirm(ctx, userID, deviceID, func(_ context.Context, _ pgx.Tx, _ *authdb.Queries, d authdb.Device) error {
		return checkBiometric(d, secret)
	}, authn.MethodBiometric)
}

func (s *Service) confirm(
	ctx context.Context, userID, deviceID uuid.UUID,
	check func(context.Context, pgx.Tx, *authdb.Queries, authdb.Device) error, method string,
) (string, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)
	d, err := s.ownDevice(ctx, q, userID, deviceID)
	if err != nil {
		return "", err
	}
	if err := check(ctx, tx, q, d); err != nil {
		// A wrong PIN is counted, and the count must stick.
		if cerr := tx.Commit(ctx); cerr != nil {
			return "", fmt.Errorf("commit: %w", cerr)
		}
		return "", err
	}
	if err := q.TouchDevice(ctx, d.ID); err != nil {
		return "", fmt.Errorf("touch device: %w", err)
	}
	err = audit.Record(ctx, tx, audit.Event{Actor: userID.String(), Action: "payment.confirm",
		Target: d.ID.String(), Details: map[string]any{"method": method}})
	if err != nil {
		return "", err
	}
	token, err := s.signer.IssueConfirm(userID, d.ID, method, s.now())
	if err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("commit: %w", err)
	}
	return token, nil
}

// ConfirmPassword is ConfirmPIN for scripts: their password, on no phone. It
// works only where customers may sign in with a password, in development.
func (s *Service) ConfirmPassword(ctx context.Context, userID uuid.UUID, password string) (string, error) {
	u, err := s.q.GetUser(ctx, userID)
	if err != nil {
		return "", fmt.Errorf("get user: %w", err)
	}
	if !s.passwordLogin || !u.PasswordHash.Valid {
		VerifyPassword(ctx, password, s.dummyHash)
		return "", ErrInvalidCredentials
	}
	ok, err := VerifyPassword(ctx, password, u.PasswordHash.String)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", ErrInvalidCredentials
	}
	return s.signer.IssueConfirm(userID, uuid.Nil, authn.MethodPassword, s.now())
}

// EnableBiometric turns fingerprint sign-in on for one of a customer's phones,
// after their PIN, and returns the secret the app keeps behind the fingerprint.
func (s *Service) EnableBiometric(ctx context.Context, userID, deviceID uuid.UUID, pin string) (string, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)
	d, err := s.ownDevice(ctx, q, userID, deviceID)
	if err != nil {
		return "", err
	}
	if err := s.checkDevicePIN(ctx, tx, q, d, pin); err != nil {
		if cerr := tx.Commit(ctx); cerr != nil {
			return "", fmt.Errorf("commit: %w", cerr)
		}
		return "", err
	}
	secret := newSecret()
	if _, err := q.SetDeviceBiometric(ctx, authdb.SetDeviceBiometricParams{
		BiometricHash: hashToken(secret), ID: d.ID, UserID: userID,
	}); err != nil {
		return "", fmt.Errorf("set biometric: %w", err)
	}
	if err := q.TouchDevice(ctx, d.ID); err != nil {
		return "", fmt.Errorf("touch device: %w", err)
	}
	if err := audit.Record(ctx, tx, audit.Event{Actor: userID.String(), Action: "biometric.on", Target: d.ID.String()}); err != nil {
		return "", err
	}
	err = enqueue(ctx, q, authevents.BiometricOn, authevents.Phone{UserID: userID, DeviceID: d.ID,
		DeviceName: d.Name, At: s.now().UTC()})
	if err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("commit: %w", err)
	}
	return secret, nil
}

// DisableBiometric turns fingerprint sign-in off on one of a customer's phones.
func (s *Service) DisableBiometric(ctx context.Context, userID, deviceID uuid.UUID) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)
	n, err := q.SetDeviceBiometric(ctx, authdb.SetDeviceBiometricParams{BiometricHash: nil, ID: deviceID, UserID: userID})
	if err != nil {
		return fmt.Errorf("clear biometric: %w", err)
	}
	if n == 0 {
		return ErrDeviceNotFound
	}
	if err := audit.Record(ctx, tx, audit.Event{Actor: userID.String(), Action: "biometric.off", Target: deviceID.String()}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// BiometricLogin signs a customer in with their fingerprint, on a phone where
// it's on: like PINLogin, with the fingerprint secret in place of the PIN.
func (s *Service) BiometricLogin(ctx context.Context, deviceID uuid.UUID, deviceSecret, biometricSecret string) (Tokens, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Tokens{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)
	d, err := s.trustedDevice(ctx, tx, q, deviceID, deviceSecret)
	if err != nil {
		return Tokens{}, err
	}
	if err := checkBiometric(d, biometricSecret); err != nil {
		return Tokens{}, err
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

// trustedDevice locks the phone deviceID, if we trust it and secret is its
// secret. A phone unused for too long is untrusted on the way, for good.
func (s *Service) trustedDevice(
	ctx context.Context, tx pgx.Tx, q *authdb.Queries, deviceID uuid.UUID, secret string,
) (authdb.Device, error) {
	d, err := q.GetDeviceForUpdate(ctx, deviceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return d, ErrPhoneNotTrusted
	}
	if err != nil {
		return d, fmt.Errorf("get device: %w", err)
	}
	if d.RevokedAt.Valid || subtle.ConstantTimeCompare(hashToken(secret), d.SecretHash) != 1 {
		return d, ErrPhoneNotTrusted
	}
	if s.now().Sub(d.LastUsedAt) > deviceIdleLimit {
		if _, err := q.RevokeDevice(ctx, authdb.RevokeDeviceParams{ID: d.ID, Reason: pgText("expired")}); err != nil {
			return d, fmt.Errorf("revoke device: %w", err)
		}
		if err := tx.Commit(ctx); err != nil {
			return d, fmt.Errorf("commit: %w", err)
		}
		return d, ErrPhoneNotTrusted
	}
	return d, nil
}

// ownDevice locks one of a signed-in customer's phones, if we still trust it.
func (s *Service) ownDevice(ctx context.Context, q *authdb.Queries, userID, deviceID uuid.UUID) (authdb.Device, error) {
	d, err := q.GetDeviceForUpdate(ctx, deviceID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (d.UserID != userID || d.RevokedAt.Valid)) {
		return d, ErrPhoneNotTrusted
	}
	if err != nil {
		return d, fmt.Errorf("get device: %w", err)
	}
	return d, nil
}

// checkDevicePIN checks pin against the customer's, on phone d. A wrong one is
// counted on d, and the fifth in a row stops trusting it. The caller commits
// either way.
func (s *Service) checkDevicePIN(ctx context.Context, tx pgx.Tx, q *authdb.Queries, d authdb.Device, pin string) error {
	hash, err := q.GetCustomerPIN(ctx, d.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrPINNotSet
	}
	if err != nil {
		return fmt.Errorf("get pin: %w", err)
	}
	ok, err := VerifyPassword(ctx, pin, hash)
	if err != nil {
		return err
	}
	if ok {
		return nil
	}
	n, err := q.CountWrongPIN(ctx, d.ID)
	if err != nil {
		return fmt.Errorf("count wrong pin: %w", err)
	}
	if n >= maxWrongPINs {
		if _, err := q.RevokeDevice(ctx, authdb.RevokeDeviceParams{ID: d.ID, Reason: pgText("wrong_pins")}); err != nil {
			return fmt.Errorf("revoke device: %w", err)
		}
		if err := s.untrusted(ctx, tx, q, d); err != nil {
			return err
		}
		return ErrPhoneNotTrusted
	}
	return ErrWrongPIN.With(map[string]int{"tries_left": maxWrongPINs - int(n)})
}

// untrusted records that phone d lost our trust to wrong PINs, and tells the
// customer through an event.
func (s *Service) untrusted(ctx context.Context, tx pgx.Tx, q *authdb.Queries, d authdb.Device) error {
	err := audit.Record(ctx, tx, audit.Event{Actor: d.UserID.String(), Action: "phone.untrusted",
		Target: d.ID.String(), Details: map[string]any{"reason": "wrong_pins"}})
	if err != nil {
		return err
	}
	return enqueue(ctx, q, authevents.PhoneUntrusted, authevents.Phone{UserID: d.UserID, DeviceID: d.ID,
		DeviceName: d.Name, Reason: "wrong_pins", At: s.now().UTC()})
}

// checkBiometric checks a fingerprint secret against phone d's.
func checkBiometric(d authdb.Device, secret string) error {
	if len(d.BiometricHash) == 0 || subtle.ConstantTimeCompare(hashToken(secret), d.BiometricHash) != 1 {
		return ErrBiometricOff
	}
	return nil
}
