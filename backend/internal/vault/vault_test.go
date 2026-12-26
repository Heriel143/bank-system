package vault_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/platform/httpx"
	"github.com/Heriel143/bank-system/backend/internal/platform/mtls"
	"github.com/Heriel143/bank-system/backend/internal/platform/mtls/devca"
	"github.com/Heriel143/bank-system/backend/internal/platform/postgres"
	"github.com/Heriel143/bank-system/backend/internal/vault"
	"github.com/Heriel143/bank-system/backend/internal/vault/vaultclient"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

const key, cvk = "a vault key for tests, thirty-two bytes or more", "a CVV key for tests, thirty-two bytes or more"

func newVault(t *testing.T) (*vault.Service, *pgxpool.Pool) {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test")
	}
	pool, err := postgres.NewPool(context.Background(), postgresURL, 5)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	s, err := vault.New(pool, []byte(key), []byte(cvk))
	if err != nil {
		t.Fatal(err)
	}
	return s, pool
}

func TestCards(t *testing.T) {
	t.Parallel()
	s, pool := newVault(t)
	ctx := context.Background()

	c, err := s.Issue(ctx, vault.KindVirtual)
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.Reveal(ctx, c.Token)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(d.PAN, vault.BINVirtual) || !vault.Luhn(d.PAN) || d.PAN[12:] != c.Last4 {
		t.Fatalf("revealed %+v for %+v", d, c)
	}
	if c.ExpYear != time.Now().Year()+3 || len(d.CVV) != 3 {
		t.Fatalf("expiry %d/%d, cvv %q", c.ExpMonth, c.ExpYear, d.CVV)
	}

	// The number isn't in the database as text, anywhere.
	var plain int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM cards WHERE position($1::bytea in pan_sealed) > 0 OR position($1::bytea in pan_hash) > 0`,
		[]byte(d.PAN)).Scan(&plain); err != nil || plain != 0 {
		t.Fatalf("the number in plain text: %d %v", plain, err)
	}
	// A sealed number moved to another card's row won't open.
	other, err := s.Issue(ctx, vault.KindPhysical)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE cards SET pan_sealed = (SELECT pan_sealed FROM cards WHERE token = $1) WHERE token = $2`, c.Token, other.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reveal(ctx, other.Token); err == nil {
		t.Fatal("a sealed number opened under another card's token")
	}

	// Looking a card up: by number and expiry, and the CVV when given.
	got, err := s.Lookup(ctx, d.PAN, d.ExpMonth, d.ExpYear, d.CVV)
	if err != nil || got.Token != c.Token {
		t.Fatalf("lookup = %+v %v", got, err)
	}
	if _, err := s.Lookup(ctx, d.PAN, d.ExpMonth, d.ExpYear, ""); err != nil {
		t.Fatalf("lookup without a CVV, as a till does: %v", err)
	}
	wrong := "000"
	if d.CVV == wrong {
		wrong = "001"
	}
	if got, err := s.Lookup(ctx, d.PAN, d.ExpMonth, d.ExpYear, wrong); !errors.Is(err, vault.ErrCVV) || got.Token != c.Token {
		t.Fatalf("wrong cvv = %+v %v", got, err)
	}
	if _, err := s.Lookup(ctx, d.PAN, d.ExpMonth%12+1, d.ExpYear, ""); !errors.Is(err, vault.ErrExpiry) {
		t.Fatalf("wrong expiry = %v", err)
	}
	if _, err := s.Lookup(ctx, "4111111111111111", 1, 2030, ""); !errors.Is(err, vault.ErrUnknown) {
		t.Fatalf("someone else's card = %v", err)
	}

	// Closed: the number is gone, and the lookup says so.
	if err := s.Close(ctx, c.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reveal(ctx, c.Token); !errors.Is(err, vault.ErrClosed) {
		t.Fatalf("reveal a closed card = %v", err)
	}
	if _, err := s.Lookup(ctx, d.PAN, d.ExpMonth, d.ExpYear, ""); !errors.Is(err, vault.ErrClosed) {
		t.Fatalf("lookup a closed card = %v", err)
	}
	var sealed []byte
	if err := pool.QueryRow(ctx, `SELECT pan_sealed FROM cards WHERE token = $1`, c.Token).Scan(&sealed); err != nil || sealed != nil {
		t.Fatalf("a closed card keeps its sealed number: %v", err)
	}
}

func TestPIN(t *testing.T) {
	t.Parallel()
	s, _ := newVault(t)
	ctx := context.Background()
	c, err := s.Issue(ctx, vault.KindPhysical)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.VerifyPIN(ctx, c.Token, "2580"); !errors.Is(err, vault.ErrNoPIN) {
		t.Fatalf("no PIN yet = %v", err)
	}
	if err := s.SetPIN(ctx, c.Token, "1234"); !errors.Is(err, vault.ErrWeakPIN) {
		t.Fatalf("weak PIN = %v", err)
	}
	if err := s.SetPIN(ctx, c.Token, "2580"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.VerifyPIN(ctx, c.Token, "2580"); err != nil {
		t.Fatal(err)
	}
	// Wrong, wrong, right: a right PIN starts the count again.
	for range 2 {
		if _, err := s.VerifyPIN(ctx, c.Token, "9999"); !errors.Is(err, vault.ErrPINWrong) {
			t.Fatalf("wrong PIN = %v", err)
		}
	}
	if _, err := s.VerifyPIN(ctx, c.Token, "2580"); err != nil {
		t.Fatal(err)
	}
	for i := range vault.MaxPINTries {
		blocked, err := s.VerifyPIN(ctx, c.Token, "9999")
		if last := i == vault.MaxPINTries-1; blocked != last || (last && !errors.Is(err, vault.ErrPINBlocked)) {
			t.Fatalf("try %d: blocked %v, %v", i+1, blocked, err)
		}
	}
	if blocked, err := s.VerifyPIN(ctx, c.Token, "2580"); blocked || !errors.Is(err, vault.ErrPINBlocked) {
		t.Fatalf("right PIN once blocked: %v %v", blocked, err)
	}
	// A new PIN unblocks it.
	if err := s.SetPIN(ctx, c.Token, "1357"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.VerifyPIN(ctx, c.Token, "1357"); err != nil {
		t.Fatal(err)
	}
}

// The API over mTLS: core gets in, nobody else does.
func TestAPI(t *testing.T) {
	t.Parallel()
	s, _ := newVault(t)
	ca, err := devca.New(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	load := func(name string) *mtls.Config {
		if err := ca.Write(dir, name); err != nil {
			t.Fatal(err)
		}
		c, err := mtls.Load(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	mux := http.NewServeMux()
	vault.NewHandler(s).Register(mux)
	srv := httptest.NewUnstartedServer(httpx.Routes(mux))
	srv.TLS = load("vault").Server()
	srv.StartTLS()
	t.Cleanup(srv.Close)
	client := func(name string) *vaultclient.Client {
		return &vaultclient.Client{BaseURL: srv.URL, HTTP: &http.Client{Timeout: 5 * time.Second,
			Transport: &http.Transport{TLSClientConfig: load(name).Client("vault")}}}
	}
	core, rails := client("core"), client("rails")
	ctx := context.Background()

	c, err := core.Issue(ctx, "physical")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rails.Issue(ctx, "physical"); err == nil {
		t.Fatal("only core may call the vault")
	}
	if _, err := rails.Reveal(ctx, c.Token); err == nil {
		t.Fatal("rails read a card number")
	}
	d, err := core.Reveal(ctx, c.Token)
	if err != nil || d.PAN[12:] != c.Last4 {
		t.Fatalf("reveal = %+v %v", d, err)
	}
	if got, refused, err := core.Lookup(ctx, d.PAN, d.ExpMonth, d.ExpYear, d.CVV); err != nil || refused != "" || got.Token != c.Token {
		t.Fatalf("lookup = %+v %q %v", got, refused, err)
	}
	if got, refused, err := core.Lookup(ctx, d.PAN, d.ExpMonth, d.ExpYear+1, ""); err != nil || refused != "expiry_wrong" || got.Token != c.Token {
		t.Fatalf("lookup, wrong expiry = %+v %q %v", got, refused, err)
	}
	if _, _, err := core.Lookup(ctx, "4111111111111111", 1, 2030, ""); err == nil {
		t.Fatal("someone else's card found")
	} else if r, ok := vaultclient.IsRefused(err); !ok || r.Code != "card_unknown" {
		t.Fatalf("someone else's card = %v", err)
	}
	if err := core.SetPIN(ctx, c.Token, "1111"); err == nil {
		t.Fatal("a weak PIN set")
	} else if r, ok := vaultclient.IsRefused(err); !ok || r.Code != "weak_pin" {
		t.Fatalf("weak PIN = %v", err)
	}
	if err := core.SetPIN(ctx, c.Token, "2580"); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{vaultclient.PINWrong, vaultclient.PINWrong, vaultclient.PINJustBlocked, vaultclient.PINBlocked} {
		if got, err := core.VerifyPIN(ctx, c.Token, "9999"); err != nil || got != want {
			t.Fatalf("try %d = %q %v, want %q", i+1, got, err, want)
		}
	}
	if err := core.Close(ctx, c.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := core.Reveal(ctx, uuid.New()); err == nil {
		t.Fatal("revealed a card that doesn't exist")
	}
}
