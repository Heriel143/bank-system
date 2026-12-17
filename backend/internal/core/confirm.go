package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/Heriel143/bank-system/backend/internal/platform/httpx"
	"github.com/Heriel143/bank-system/backend/internal/platform/idempotency"
	goredis "github.com/redis/go-redis/v9"
)

// ConfirmHeader carries a confirm token, beside the access token, on every
// request that moves a customer's money.
const ConfirmHeader = "X-Confirm-Token"

// ErrConfirmRequired: the request moves money, and has no confirm token that
// works. The app asks for the PIN, or the fingerprint, and tries again.
var ErrConfirmRequired = apperr.NewRule("confirm_required", "confirm this payment with your PIN")

// Confirmations remembers which confirm tokens were used, so each is used once.
// A retry with the same Idempotency-Key may use it again: the idempotency
// layer answers that one, and it moves nothing.
type Confirmations interface {
	// Use records token id as used by key until ttl, and reports whether
	// that's allowed: the first use, or another with the same non-empty key.
	Use(ctx context.Context, id, key string, ttl time.Duration) (bool, error)
}

// RedisConfirmations keeps used confirm tokens in Redis, until they expire.
type RedisConfirmations struct{ Client *goredis.Client }

// Use implements Confirmations.
func (c RedisConfirmations) Use(ctx context.Context, id, key string, ttl time.Duration) (bool, error) {
	name := "core:confirm:" + id
	set, err := c.Client.SetNX(ctx, name, key, ttl).Result()
	if err != nil {
		return false, fmt.Errorf("confirm token: %w", err)
	}
	if set {
		return true, nil
	}
	was, err := c.Client.Get(ctx, name).Result()
	if errors.Is(err, goredis.Nil) {
		return false, nil // expired just now: so has the token
	}
	if err != nil {
		return false, fmt.Errorf("confirm token: %w", err)
	}
	return key != "" && was == key, nil
}

// RequireConfirm makes every route that moves a customer's money want a
// confirm token, checked with v and used once, through used.
func (h *Handler) RequireConfirm(v *authn.Verifier, used Confirmations) *Handler {
	h.confirm, h.confirmations = v, used
	return h
}

// confirmed is middleware, behind the access token check, for a route that
// moves money: without a confirm token for the same customer, unused, it
// answers confirm_required.
func (h *Handler) confirmed(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := h.checkConfirm(r); err != nil {
			httpx.Error(w, r, err)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// checkConfirm checks the request's confirm token, and uses it up: for a
// route that needs one only sometimes, like raising a limit.
func (h *Handler) checkConfirm(r *http.Request) error {
	if h.confirm == nil {
		return nil
	}
	token := r.Header.Get(ConfirmHeader)
	if token == "" {
		return ErrConfirmRequired
	}
	c, err := h.confirm.VerifyConfirm(token)
	user, _ := authn.UserID(r.Context())
	if err != nil || c.UserID != user {
		slog.InfoContext(r.Context(), "confirm token refused", "err", err)
		return ErrConfirmRequired
	}
	ok, err := h.confirmations.Use(r.Context(), c.ID, r.Header.Get(idempotency.KeyHeader), time.Until(c.ExpiresAt)+time.Minute)
	if err != nil {
		return err
	}
	if !ok {
		slog.InfoContext(r.Context(), "confirm token used before", "jti", c.ID)
		return ErrConfirmRequired
	}
	return nil
}
