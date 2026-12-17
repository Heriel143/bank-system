package rails

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/httpx"
	"github.com/Heriel143/bank-system/backend/internal/rails/railsdb"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Agent is a place that pays cash out: an agent's shop, or an ATM.
type Agent struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"` // agent or atm
	Name   string `json:"name"`
	Area   string `json:"area"`
	Region string `json:"region"`
}

// Agents lists the agents and ATMs whose name or place has q in it.
func (s *Service) Agents(ctx context.Context, q string) ([]Agent, error) {
	rows, err := s.q.ListAgents(ctx, strings.TrimSpace(q))
	if err != nil {
		return nil, fmt.Errorf("agents: %w", err)
	}
	out := make([]Agent, len(rows))
	for i, a := range rows {
		out[i] = Agent{ID: a.ID, Kind: a.Kind, Name: a.Name, Area: a.Area, Region: a.Region}
	}
	return out, nil
}

// Redeemer is the bank, asked to pay a code out: core, over mTLS.
type Redeemer interface {
	Redeem(ctx context.Context, r Redeem) (Redeemed, error)
}

// Redeem is an agent asking the bank whether to hand cash over.
type Redeem struct {
	Phone     string `json:"phone"`
	Code      string `json:"code"`
	Amount    int64  `json:"amount"`
	Agent     string `json:"agent"`
	AgentName string `json:"agent_name"`
}

// Redeemed is the bank's yes: pay this much to this person.
type Redeemed struct {
	ID       uuid.UUID `json:"id"`
	Amount   int64     `json:"amount"`
	Currency string    `json:"currency"`
	PayTo    string    `json:"pay_to"`
}

// Payout is cash an agent or ATM handed over.
type Payout struct {
	ID        uuid.UUID `json:"id"`
	Agent     string    `json:"agent"`
	AgentName string    `json:"agent_name"`
	Amount    int64     `json:"amount"`
	PayTo     string    `json:"pay_to"`
	At        time.Time `json:"at"`
}

// ErrNoBank is a payout asked for when rails can't reach the bank.
var ErrNoBank = httpx.NewError(http.StatusServiceUnavailable, "bank_unavailable", "the bank can't be reached: try again")

// PayOut is an agent or ATM paying a code out: the bank says yes or no, and
// a yes is recorded against the agent's float.
func (s *Service) PayOut(ctx context.Context, agentID, phone, code string, amount int64) (Payout, error) {
	if s.bank == nil {
		return Payout{}, ErrNoBank
	}
	a, err := s.q.GetAgent(ctx, agentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Payout{}, apperr.NewRule("unknown_agent", "no agent or ATM has this ID")
	}
	if err != nil {
		return Payout{}, fmt.Errorf("get agent: %w", err)
	}
	got, err := s.bank.Redeem(ctx, Redeem{Phone: phone, Code: code, Amount: amount, Agent: a.ID, AgentName: a.Name})
	if err != nil {
		return Payout{}, err
	}
	if err := s.q.InsertPayout(ctx, railsdb.InsertPayoutParams{ID: got.ID, AgentID: a.ID, Amount: got.Amount, PayTo: got.PayTo}); err != nil {
		return Payout{}, fmt.Errorf("record payout: %w", err)
	}
	return Payout{ID: got.ID, Agent: a.ID, AgentName: a.Name, Amount: got.Amount, PayTo: got.PayTo, At: s.now()}, nil
}

// RecentPayouts are the latest cash payouts, for the dev page.
func (s *Service) RecentPayouts(ctx context.Context) ([]Payout, error) {
	rows, err := s.q.RecentPayouts(ctx)
	if err != nil {
		return nil, fmt.Errorf("payouts: %w", err)
	}
	out := make([]Payout, len(rows))
	for i, p := range rows {
		out[i] = Payout{ID: p.ID, Agent: p.AgentID, AgentName: p.AgentName, Amount: p.Amount, PayTo: p.PayTo, At: p.CreatedAt}
	}
	return out, nil
}

// CoreClient asks core to pay codes out, over mTLS.
type CoreClient struct {
	BaseURL string
	HTTP    *http.Client
}

// Redeem asks core. Its refusals come back as they are, for the agent to
// read; no answer at all is ErrNoBank.
func (c *CoreClient) Redeem(ctx context.Context, r Redeem) (Redeemed, error) {
	body, err := json.Marshal(r)
	if err != nil {
		return Redeemed{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/internal/withdrawals/redeem", bytes.NewReader(body))
	if err != nil {
		return Redeemed{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return Redeemed{}, ErrNoBank
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return Redeemed{}, ErrNoBank
	}
	if res.StatusCode == http.StatusOK {
		var out Redeemed
		if err := json.Unmarshal(data, &out); err != nil {
			return Redeemed{}, fmt.Errorf("core: decode: %w", err)
		}
		return out, nil
	}
	var e struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &e) != nil || e.Error.Code == "" || res.StatusCode >= 500 {
		return Redeemed{}, ErrNoBank
	}
	// The bank's no, as it said it: a wrong code, or a field it didn't take.
	return Redeemed{}, &apperr.RuleError{Code: e.Error.Code, Message: e.Error.Message}
}
