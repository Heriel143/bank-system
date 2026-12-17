package core_test

import (
	"bytes"
	"crypto/ed25519"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/auth"
	"github.com/Heriel143/bank-system/backend/internal/core"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/Heriel143/bank-system/backend/internal/platform/redis"
	"github.com/google/uuid"
)

// A payment needs a confirm token for the same customer, used once; a retry
// with the same Idempotency-Key may bring it again.
func TestPaymentsNeedConfirm(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	pub, key, _ := ed25519.GenerateKey(nil)
	rdb, err := redis.NewClient(redisURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rdb.Close() })
	mux := http.NewServeMux()
	core.NewHandler(e.svc, authn.NewVerifier(pub, authn.Audience), authn.NewVerifier(pub, authn.StaffAudience)).
		RequireConfirm(authn.NewVerifier(pub, authn.ConfirmAudience), core.RedisConfirmations{Client: rdb}).
		Register(mux)
	signer := auth.NewSigner(key, time.Minute)

	d := newBranchDay(t, e)
	payer, from := d.funded(t, "CUR-TZS", tzs(100_000))
	_, to := d.funded(t, "CUR-TZS", 0)
	access, _ := signer.Issue(payer.UserID, time.Now())
	confirm := func(user uuid.UUID, at time.Time) string {
		token, err := signer.IssueConfirm(user, uuid.New(), authn.MethodPIN, at)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	send := func(confirmToken, key string) *httptest.ResponseRecorder {
		body := []byte(`{"to_account_number":"` + to.AccountNumber + `","amount":100000}`)
		r := httptest.NewRequest("POST", "/v1/accounts/"+from.ID.String()+"/transfers", bytes.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+access)
		r.Header.Set("Idempotency-Key", key)
		if confirmToken != "" {
			r.Header.Set(core.ConfirmHeader, confirmToken)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	refused := func(name string, w *httptest.ResponseRecorder) {
		t.Helper()
		if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "confirm_required") {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}

	refused("no confirm token", send("", uuid.NewString()))
	refused("somebody else's", send(confirm(uuid.New(), time.Now()), uuid.NewString()))
	refused("expired", send(confirm(payer.UserID, time.Now().Add(-auth.ConfirmTTL-time.Minute)), uuid.NewString()))
	refused("an access token", send(access, uuid.NewString()))

	token, idem := confirm(payer.UserID, time.Now()), uuid.NewString()
	if w := send(token, idem); w.Code != http.StatusCreated {
		t.Fatalf("confirmed: %d %s", w.Code, w.Body)
	}
	// The same request again: the idempotency layer answers, nothing moves.
	if w := send(token, idem); w.Code != http.StatusCreated && w.Code != http.StatusOK {
		t.Errorf("retry: %d %s", w.Code, w.Body)
	}
	refused("used for another payment", send(token, uuid.NewString()))

	// Repayments too.
	r := httptest.NewRequest("POST", "/v1/loans/"+uuid.NewString()+"/repayments", strings.NewReader(`{"amount":100}`))
	r.Header.Set("Authorization", "Bearer "+access)
	r.Header.Set("Idempotency-Key", uuid.NewString())
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	refused("repayment", w)

	// Payments out of the bank, and raising a limit; lowering one isn't.
	e.svc.WithRails(newFakeRails())
	call := func(method, path, body, confirmToken string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+access)
		r.Header.Set("Idempotency-Key", uuid.NewString())
		if confirmToken != "" {
			r.Header.Set(core.ConfirmHeader, confirmToken)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	acct := "/v1/accounts/" + from.ID.String()
	tips := `{"institution":"MPESA","account":"0754123456","amount":100000}`
	refused("TIPS", call("POST", acct+"/tips", tips, ""))
	refused("bill", call("POST", acct+"/bills", `{"biller":"DAWASA","reference":"12345678","amount":100000}`, ""))
	if w := call("POST", acct+"/tips", tips, confirm(payer.UserID, time.Now())); w.Code != http.StatusCreated ||
		!strings.Contains(w.Body.String(), `"status":"sent"`) {
		t.Errorf("TIPS, confirmed: %d %s", w.Code, w.Body)
	}
	if w := call("PUT", acct+"/limits", `{"channel":"tips","limit":100000}`, ""); w.Code != http.StatusOK {
		t.Errorf("lowering a limit: %d %s", w.Code, w.Body)
	}
	refused("raising a limit", call("PUT", acct+"/limits", `{"channel":"tips","limit":200000}`, ""))
	if w := call("PUT", acct+"/limits", `{"channel":"tips","limit":200000}`, confirm(payer.UserID, time.Now())); w.Code != http.StatusOK {
		t.Errorf("raising, confirmed: %d %s", w.Code, w.Body)
	}
	// Looking up needs no confirm token.
	if w := call("POST", "/v1/tips/lookup", `{"institution":"MPESA","account":"0754123456"}`, ""); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), "Neema Lyimo") {
		t.Errorf("lookup: %d %s", w.Code, w.Body)
	}
	if w := call("GET", "/v1/gepg/991234567890", "", ""); w.Code != http.StatusOK {
		t.Errorf("bill: %d %s", w.Code, w.Body)
	}
}
