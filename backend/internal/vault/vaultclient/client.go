// Package vaultclient is how core talks to the vault, where card numbers
// are kept.
package vaultclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/google/uuid"
)

// Client calls the vault over mTLS.
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// Card is what core keeps about a card.
type Card struct {
	Token    uuid.UUID `json:"token"`
	Kind     string    `json:"kind"`
	Last4    string    `json:"last4"`
	ExpMonth int       `json:"exp_month"`
	ExpYear  int       `json:"exp_year"`
}

// Details are a card's number, expiry and CVV.
type Details struct {
	PAN      string `json:"pan"`
	ExpMonth int    `json:"exp_month"`
	ExpYear  int    `json:"exp_year"`
	CVV      string `json:"cvv"`
}

// PIN check results.
const (
	PINOK          = "ok"
	PINWrong       = "wrong"
	PINBlocked     = "blocked"
	PINJustBlocked = "just_blocked"
	PINNotSet      = "not_set"
)

// Refused is the vault's definite no, with its stable code.
type Refused struct {
	Status  int
	Code    string
	Message string
}

func (e *Refused) Error() string { return fmt.Sprintf("vault refused: %s: %s", e.Code, e.Message) }

// IsRefused reports whether err is a definite no from the vault.
func IsRefused(err error) (*Refused, bool) {
	var r *Refused
	ok := errors.As(err, &r)
	return r, ok
}

// Issue makes a new card of kind.
func (c *Client) Issue(ctx context.Context, kind string) (Card, error) {
	var out Card
	return out, c.do(ctx, http.MethodPost, "/internal/v1/cards", map[string]string{"kind": kind}, &out)
}

// Reveal is a card's number, for its owner.
func (c *Client) Reveal(ctx context.Context, token uuid.UUID) (Details, error) {
	var out Details
	return out, c.do(ctx, http.MethodPost, "/internal/v1/cards/"+token.String()+"/reveal", nil, &out)
}

// Lookup finds a card by its number. A card that is ours but whose details
// are wrong comes back with refused set: cvv_wrong, expiry_wrong, card_closed.
// A number that isn't ours is a Refused with code card_unknown.
func (c *Client) Lookup(ctx context.Context, pan string, expMonth, expYear int, cvv string) (card Card, refused string, err error) {
	var out struct {
		Card    Card   `json:"card"`
		Refused string `json:"refused"`
	}
	err = c.do(ctx, http.MethodPost, "/internal/v1/lookup",
		map[string]any{"pan": pan, "exp_month": expMonth, "exp_year": expYear, "cvv": cvv}, &out)
	return out.Card, out.Refused, err
}

// SetPIN sets a card's PIN.
func (c *Client) SetPIN(ctx context.Context, token uuid.UUID, pin string) error {
	return c.do(ctx, http.MethodPut, "/internal/v1/cards/"+token.String()+"/pin", map[string]string{"pin": pin}, nil)
}

// VerifyPIN checks a PIN, and says how it went: one of the PIN results.
func (c *Client) VerifyPIN(ctx context.Context, token uuid.UUID, pin string) (string, error) {
	var out struct {
		Result string `json:"result"`
	}
	err := c.do(ctx, http.MethodPost, "/internal/v1/cards/"+token.String()+"/pin/verify", map[string]string{"pin": pin}, &out)
	return out.Result, err
}

// Close wipes a card's number.
func (c *Client) Close(ctx context.Context, token uuid.UUID) error {
	return c.do(ctx, http.MethodDelete, "/internal/v1/cards/"+token.String(), nil, nil)
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, rd)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("vault: %w", err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("vault: read: %w", err)
	}
	switch s := res.StatusCode; {
	case s >= 200 && s < 300:
		if out == nil || len(data) == 0 {
			return nil
		}
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("vault: decode: %w", err)
		}
		return nil
	case s >= 400 && s < 500 && s != 401 && s != 403 && s != 408 && s != 429:
		var e struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		return &Refused{Status: s, Code: e.Error.Code, Message: e.Error.Message}
	default:
		return fmt.Errorf("vault: %s %s: status %d", method, path, s)
	}
}
