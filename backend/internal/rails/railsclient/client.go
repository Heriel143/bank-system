// Package railsclient is how core talks to the rails service: the simulated
// outside world of TIPS, GePG and the billers.
package railsclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// Client calls rails over mTLS.
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// Refused is the rail saying no, for good: the account doesn't exist, the
// bill is paid, the other side declined. Anything else, like no answer at
// all, may have gone through, and is retried.
type Refused struct {
	Status  int
	Code    string
	Message string
	Fields  map[string]string // problems with the input, by field
	Codes   map[string]string // and their stable reasons
}

func (e *Refused) Error() string { return fmt.Sprintf("rails refused: %s: %s", e.Code, e.Message) }

// IsRefused reports whether err is a definite no from the rail.
func IsRefused(err error) (*Refused, bool) {
	var r *Refused
	ok := errors.As(err, &r)
	return r, ok
}

// Institution is a bank or wallet on TIPS.
type Institution struct {
	Code string `json:"code"`
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// Receipt is the rail's answer to a payment it took.
type Receipt struct {
	Ref     string `json:"ref"`
	Receipt string `json:"receipt"`
	Token   string `json:"token,omitempty"`
	Name    string `json:"name,omitempty"`
}

// Bill is a GePG bill.
type Bill struct {
	ControlNumber string    `json:"control_number"`
	Institution   string    `json:"institution"`
	Description   string    `json:"description"`
	Payer         string    `json:"payer"`
	Amount        int64     `json:"amount"`
	Paid          int64     `json:"paid"`
	Due           int64     `json:"due"`
	Currency      string    `json:"currency"`
	PayType       string    `json:"pay_type"`
	PayBy         time.Time `json:"pay_by"`
	Status        string    `json:"status"`
}

// Biller is a company paid by reference.
type Biller struct {
	Code       string `json:"code"`
	Category   string `json:"category"`
	Name       string `json:"name"`
	RefLabel   string `json:"ref_label"`
	RefLabelSw string `json:"ref_label_sw"`
	RefPattern string `json:"ref_pattern"`
	MinAmount  int64  `json:"min_amount"`
	MaxAmount  int64  `json:"max_amount"`
	GivesToken bool   `json:"gives_token"`
}

// Agent is a place that pays cash out: an agent's shop, or an ATM.
type Agent struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"` // agent or atm
	Name   string `json:"name"`
	Area   string `json:"area"`
	Region string `json:"region"`
}

// Agents lists the agents and ATMs whose name or place has q in it; all,
// for an empty q.
func (c *Client) Agents(ctx context.Context, q string) ([]Agent, error) {
	var out struct {
		Agents []Agent `json:"agents"`
	}
	return out.Agents, c.do(ctx, http.MethodGet, "/v1/agents?q="+url.QueryEscape(q), nil, &out)
}

// Institutions lists the banks and wallets on TIPS.
func (c *Client) Institutions(ctx context.Context) ([]Institution, error) {
	var out struct {
		Institutions []Institution `json:"institutions"`
	}
	return out.Institutions, c.do(ctx, http.MethodGet, "/v1/tips/institutions", nil, &out)
}

// Lookup is TIPS's name check. account comes back as the rail writes it.
func (c *Client) Lookup(ctx context.Context, institution, account string) (name, acct string, err error) {
	var out struct {
		Name    string `json:"name"`
		Account string `json:"account"`
	}
	err = c.do(ctx, http.MethodPost, "/v1/tips/lookup", map[string]any{"institution": institution, "account": account}, &out)
	return out.Name, out.Account, err
}

// CreditTIPS pays an account at another bank or wallet.
func (c *Client) CreditTIPS(ctx context.Context, ref, institution, account string, amount int64) (Receipt, error) {
	var out Receipt
	return out, c.do(ctx, http.MethodPost, "/v1/tips/credit",
		map[string]any{"ref": ref, "institution": institution, "account": account, "amount": amount}, &out)
}

// Bill looks up a GePG bill.
func (c *Client) Bill(ctx context.Context, control string) (Bill, error) {
	var out Bill
	return out, c.do(ctx, http.MethodGet, "/v1/gepg/bills/"+url.PathEscape(control), nil, &out)
}

// PayBill pays a GePG bill.
func (c *Client) PayBill(ctx context.Context, ref, control string, amount int64) (Receipt, error) {
	var out Receipt
	return out, c.do(ctx, http.MethodPost, "/v1/gepg/bills/"+url.PathEscape(control)+"/pay",
		map[string]any{"ref": ref, "amount": amount}, &out)
}

// Billers lists the billers.
func (c *Client) Billers(ctx context.Context) ([]Biller, error) {
	var out struct {
		Billers []Biller `json:"billers"`
	}
	return out.Billers, c.do(ctx, http.MethodGet, "/v1/billers", nil, &out)
}

// LookupBiller is the name behind a reference. reference comes back as the
// biller writes it.
func (c *Client) LookupBiller(ctx context.Context, code, reference string) (name, ref string, err error) {
	var out struct {
		Name      string `json:"name"`
		Reference string `json:"reference"`
	}
	err = c.do(ctx, http.MethodPost, "/v1/billers/"+url.PathEscape(code)+"/lookup", map[string]any{"reference": reference}, &out)
	return out.Name, out.Reference, err
}

// PayBiller pays a biller.
func (c *Client) PayBiller(ctx context.Context, ref, code, reference string, amount int64) (Receipt, error) {
	var out Receipt
	return out, c.do(ctx, http.MethodPost, "/v1/billers/"+url.PathEscape(code)+"/pay",
		map[string]any{"ref": ref, "reference": reference, "amount": amount}, &out)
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
		return fmt.Errorf("rails: %w", err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("rails: read: %w", err)
	}
	// 4xx but 401, 403, 408 and 429 is the rail's answer about this payment;
	// those, and 5xx, say nothing about it.
	switch s := res.StatusCode; {
	case s >= 200 && s < 300:
		if out == nil {
			return nil
		}
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("rails: decode: %w", err)
		}
		return nil
	case s >= 400 && s < 500 && s != 401 && s != 403 && s != 408 && s != 429:
		var e struct {
			Error struct {
				Code    string            `json:"code"`
				Message string            `json:"message"`
				Fields  map[string]string `json:"fields"`
				Codes   map[string]string `json:"field_codes"`
			} `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		return &Refused{Status: s, Code: e.Error.Code, Message: e.Error.Message, Fields: e.Error.Fields, Codes: e.Error.Codes}
	default:
		return fmt.Errorf("rails: %s %s: status %d", method, path, s)
	}
}
