package rails_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/platform/httpx"
	"github.com/Heriel143/bank-system/backend/internal/platform/mtls"
	"github.com/Heriel143/bank-system/backend/internal/platform/mtls/devca"
	"github.com/Heriel143/bank-system/backend/internal/rails"
	"github.com/Heriel143/bank-system/backend/internal/rails/railsclient"
)

// server runs the rails API over mTLS, and returns clients for the named
// callers.
func server(t *testing.T, callers ...string) (*httptest.Server, map[string]*railsclient.Client) {
	t.Helper()
	s := newService(t, 0)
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
	mine := load("rails")
	mux := http.NewServeMux()
	rails.NewHandler(s).Register(mux)
	srv := httptest.NewUnstartedServer(httpx.Routes(mux))
	srv.TLS = mine.Server()
	srv.StartTLS()
	t.Cleanup(srv.Close)
	clients := map[string]*railsclient.Client{}
	for _, name := range callers {
		tlsc := load(name).Client("rails")
		clients[name] = &railsclient.Client{BaseURL: srv.URL,
			HTTP: &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: tlsc}}}
	}
	return srv, clients
}

func TestAPI(t *testing.T) {
	t.Parallel()
	_, c := server(t, "core", "ops")
	ctx := context.Background()

	name, acct, err := c["core"].Lookup(ctx, "MPESA", "0754123456")
	if err != nil || name != "Neema Lyimo" || acct != "255754123456" {
		t.Fatalf("lookup = %q %q %v", name, acct, err)
	}
	if _, _, err := c["ops"].Lookup(ctx, "MPESA", "0754123456"); err == nil {
		t.Fatal("only core may call rails")
	} else if r, ok := railsclient.IsRefused(err); ok {
		t.Fatalf("a 403 says nothing about the payment, so it isn't a refusal: %+v", r)
	}

	_, _, err = c["core"].Lookup(ctx, "MPESA", "0754123000")
	if r, ok := railsclient.IsRefused(err); !ok || r.Code != "not_found" {
		t.Fatalf("no such account: %v", err)
	}
	_, err = c["core"].CreditTIPS(ctx, ref(), "NMB", "20110034999", 100000)
	if r, ok := railsclient.IsRefused(err); !ok || r.Code != "account_closed" {
		t.Fatalf("closed: %v", err)
	}
	rc, err := c["core"].CreditTIPS(ctx, ref(), "NMB", "20110034567", 100000)
	if err != nil || rc.Name != "Faraja Ngowi" || rc.Receipt == "" {
		t.Fatalf("credit = %+v, %v", rc, err)
	}

	bill, err := c["core"].Bill(ctx, "991234567890")
	if err != nil || bill.Institution != "Dar es Salaam City Council" || bill.PayType != "exact" {
		t.Fatalf("bill = %+v, %v", bill, err)
	}
	billers, err := c["core"].Billers(ctx)
	if err != nil || len(billers) == 0 {
		t.Fatalf("billers = %v", err)
	}
	rc, err = c["core"].PayBiller(ctx, ref(), "LUKU", "04123456789", 1000000)
	if err != nil || len(rc.Token) != 20 {
		t.Fatalf("LUKU = %+v, %v", rc, err)
	}
}

// The dev routes are for people and scripts: no client certificate needed.
func TestDevBills(t *testing.T) {
	t.Parallel()
	srv, c := server(t, "ops") // any caller: the dev routes check none
	hc := c["ops"].HTTP
	resp, err := hc.Post(srv.URL+"/dev/gepg/bills", "application/json",
		strings.NewReader(`{"institution":"TRA","description":"Road licence","payer":"Upendo Massawe","amount":5000000}`))
	if err != nil {
		t.Fatal(err)
	}
	var issued rails.Bill
	if err := json.NewDecoder(resp.Body).Decode(&issued); err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("issue = %d, %v", resp.StatusCode, err)
	}
	resp.Body.Close()

	resp, err = hc.Get(srv.URL + "/dev/gepg/bills")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var list struct{ Bills []rails.Bill }
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	if len(list.Bills) == 0 || list.Bills[0].ControlNumber != issued.ControlNumber || list.Bills[0].Payer != "Upendo Massawe" {
		t.Fatalf("the newest bill first: %+v", list.Bills)
	}
}
