package rails_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/httpx"
	"github.com/Heriel143/bank-system/backend/internal/rails"
	"github.com/google/uuid"
)

// bank says yes to one code, 123456, for TSh 50,000.
type bank struct{ asked []rails.Redeem }

func (b *bank) Redeem(_ context.Context, r rails.Redeem) (rails.Redeemed, error) {
	b.asked = append(b.asked, r)
	if r.Code != "123456" || r.Amount != 5_000_000 {
		return rails.Redeemed{}, &apperr.RuleError{Code: "code_refused", Message: "no code waiting matches"}
	}
	return rails.Redeemed{ID: uuid.New(), Amount: r.Amount, Currency: "TZS", PayTo: "Amina J."}, nil
}

func TestAgents(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	b := &bank{}
	s := newService(t, 0).WithBank(b)

	all, err := s.Agents(ctx, "")
	if err != nil || len(all) != 12 {
		t.Fatalf("agents = %d, %v", len(all), err)
	}
	arusha, err := s.Agents(ctx, "arusha")
	if err != nil || len(arusha) != 2 || arusha[0].Region != "Arusha" {
		t.Errorf("in Arusha = %+v, %v", arusha, err)
	}

	before, _ := s.Totals(ctx)
	p, err := s.PayOut(ctx, "AG-001", "0712345678", "123456", 5_000_000)
	if err != nil || p.PayTo != "Amina J." || p.AgentName != "Mama Upendo Shop" {
		t.Fatalf("pay out = %+v, %v", p, err)
	}
	// The bank is told who is paying, by name.
	if got := b.asked[0]; got.Agent != "AG-001" || got.AgentName != "Mama Upendo Shop" || got.Phone != "0712345678" {
		t.Errorf("asked %+v", got)
	}
	after, _ := s.Totals(ctx)
	if after["cash"]-before["cash"] < 5_000_000 {
		t.Errorf("cash paid out went from %d to %d", before["cash"], after["cash"])
	}
	var rule *apperr.RuleError
	if _, err := s.PayOut(ctx, "AG-001", "0712345678", "654321", 5_000_000); !errors.As(err, &rule) || rule.Code != "code_refused" {
		t.Errorf("a wrong code: %v", err)
	}
	if _, err := s.PayOut(ctx, "AG-999", "0712345678", "123456", 5_000_000); !errors.As(err, &rule) || rule.Code != "unknown_agent" {
		t.Errorf("no such agent: %v", err)
	}
	if _, err := newService(t, 0).PayOut(ctx, "AG-001", "0712345678", "123456", 5_000_000); !errors.Is(err, rails.ErrNoBank) {
		t.Errorf("no bank: %v", err)
	}
}

// CoreClient passes the bank's refusals on as they are, and anything else
// as the bank being out of reach.
func TestCoreClient(t *testing.T) {
	t.Parallel()
	answers := map[string]struct {
		status int
		body   string
	}{
		"111111": {200, `{"id":"` + uuid.NewString() + `","amount":100,"currency":"TZS","pay_to":"Baraka K."}`},
		"222222": {422, `{"error":{"code":"code_refused","message":"no code waiting matches"}}`},
		"333333": {500, `{"error":{"code":"internal","message":"oops"}}`},
	}
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/withdrawals/redeem" {
			http.NotFound(w, r)
			return
		}
		var req rails.Redeem
		json.NewDecoder(r.Body).Decode(&req)
		a := answers[req.Code]
		w.WriteHeader(a.status)
		w.Write([]byte(a.body))
	}))
	t.Cleanup(core.Close)
	c := &rails.CoreClient{BaseURL: core.URL, HTTP: core.Client()}
	ctx := context.Background()

	if got, err := c.Redeem(ctx, rails.Redeem{Code: "111111"}); err != nil || got.PayTo != "Baraka K." {
		t.Errorf("yes = %+v, %v", got, err)
	}
	var rule *apperr.RuleError
	if _, err := c.Redeem(ctx, rails.Redeem{Code: "222222"}); !errors.As(err, &rule) || rule.Code != "code_refused" {
		t.Errorf("no: %v", err)
	}
	if _, err := c.Redeem(ctx, rails.Redeem{Code: "333333"}); !errors.Is(err, rails.ErrNoBank) {
		t.Errorf("core broken: %v", err)
	}
	core.Close()
	if _, err := c.Redeem(ctx, rails.Redeem{Code: "111111"}); !errors.Is(err, rails.ErrNoBank) {
		t.Errorf("core down: %v", err)
	}
}

func TestDevQR(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	rails.NewHandler(newService(t, 0)).Register(mux)
	h := httpx.Routes(mux)
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}
	if rec := get("/dev/qr/123456.png?amount=35000"); rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" ||
		!strings.HasPrefix(rec.Body.String(), "\x89PNG") {
		t.Errorf("png: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	if rec := get("/dev/qr/123456.txt?amount=35000"); rec.Code != 200 ||
		!strings.Contains(rec.Body.String(), "5919Mama Ntilie Kitchen") || !strings.Contains(rec.Body.String(), "540535000") {
		t.Errorf("txt: %d %s", rec.Code, rec.Body)
	}
	if rec := get("/dev/qr/123000.png"); rec.Code < 400 {
		t.Errorf("no such merchant: %d", rec.Code)
	}
}
