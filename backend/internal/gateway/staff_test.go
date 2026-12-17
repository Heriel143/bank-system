package gateway_test

import (
	"bytes"
	"crypto/ed25519"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/auth"
	"github.com/Heriel143/bank-system/backend/internal/gateway"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/google/uuid"
)

// upstream is a fake service that says who it is, and how much body it got.
func upstream(t *testing.T, name string) *url.URL {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, _ := io.Copy(io.Discard, r.Body)
		w.Header().Set("Served-By", name)
		w.Header().Set("Body-Bytes", string(rune('0'+min(n>>20, 9)))) // MiB, roughly
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	return u
}

// Each new route reaches the right service, behind the right kind of token.
func TestStaffAndCoreRoutes(t *testing.T) {
	t.Parallel()
	pub, key, _ := ed25519.GenerateKey(nil)
	signer := auth.NewSigner(key, time.Minute)
	gw := gateway.New(gateway.Config{
		AuthURL:       upstream(t, "auth"),
		CoreURL:       upstream(t, "core"),
		Notifications: upstream(t, "notification"),
		Verifier:      authn.NewVerifier(pub, authn.Audience),
		StaffVerifier: authn.NewVerifier(pub, authn.StaffAudience),
		Redis:         testRedis(t),
		IPLimit:       100,
		UserLimit:     100,
		Logger:        slog.New(slog.DiscardHandler),
	})
	customer, _ := signer.Issue(uuid.New(), time.Now())
	staff, _ := signer.IssueStaff(uuid.New(), nil, time.Now(), authn.RoleAdmin)
	tokens := map[string]string{"none": "", "customer": customer, "staff": staff}

	tests := []struct {
		who, method, path string
		want              string // the service that answers, or the status
	}{
		{"none", "POST", "/v1/staff/auth/login", "auth"},
		{"none", "POST", "/v1/staff/auth/password", "auth"},
		{"none", "GET", "/v1/staff/auth/me", "401"},
		{"staff", "GET", "/v1/staff/auth/me", "auth"},
		{"staff", "GET", "/v1/staff/directory", "auth"},
		{"customer", "GET", "/v1/staff/directory", "401"},
		{"staff", "GET", "/v1/staff/tills/closed", "core"},
		{"customer", "GET", "/v1/staff/users", "401"},
		{"staff", "GET", "/v1/staff/users", "auth"},
		{"staff", "PATCH", "/v1/staff/users/" + uuid.NewString(), "auth"},
		{"customer", "GET", "/v1/branches", "core"},
		{"staff", "GET", "/v1/branches", "401"},
		{"customer", "POST", "/v1/customers/me", "core"},
		{"staff", "GET", "/v1/customers/me", "401"},
		{"customer", "GET", "/v1/staff/customers", "401"},
		{"staff", "GET", "/v1/staff/customers", "core"},
		{"staff", "GET", "/v1/staff/customers/" + uuid.NewString() + "/documents/" + uuid.NewString(), "core"},
		{"staff", "POST", "/v1/staff/branches", "core"},
		{"customer", "PATCH", "/v1/staff/branches/" + uuid.NewString(), "401"},
		{"customer", "GET", "/v1/products", "core"},
		{"customer", "GET", "/v1/accounts", "core"},
		{"customer", "POST", "/v1/accounts", "core"},
		{"customer", "GET", "/v1/accounts/" + uuid.NewString() + "/transactions", "core"},
		{"staff", "GET", "/v1/accounts", "401"},
		{"staff", "GET", "/v1/staff/dashboard", "core"},
		{"staff", "POST", "/v1/staff/cash/deposit", "core"},
		{"staff", "POST", "/v1/staff/tills/" + uuid.NewString() + "/close", "core"},
		{"staff", "POST", "/v1/staff/approvals/" + uuid.NewString() + "/approve", "core"},
		{"staff", "GET", "/v1/staff/vaults", "core"},
		{"customer", "POST", "/v1/staff/cash/withdrawal", "401"},
		{"customer", "GET", "/v1/transfers", "core"},
		{"customer", "POST", "/v1/accounts/" + uuid.NewString() + "/transfers", "core"},
		{"customer", "GET", "/v1/accounts/lookup", "core"},
		{"customer", "GET", "/v1/beneficiaries", "core"},
		{"customer", "DELETE", "/v1/beneficiaries/" + uuid.NewString(), "core"},
		{"customer", "GET", "/v1/accounts/" + uuid.NewString() + "/statement", "core"},
		{"staff", "GET", "/v1/transfers", "401"},
		{"staff", "GET", "/v1/staff/transfers/reviews", "core"},
		{"customer", "GET", "/v1/staff/transfers/reviews", "401"},
		{"staff", "POST", "/v1/staff/jobs/month-end/run", "core"},
		{"staff", "GET", "/v1/staff/accounts/" + uuid.NewString() + "/statement", "core"},
		{"staff", "GET", "/v1/staff/accounts/dormant", "core"},
		{"customer", "GET", "/v1/loan-products", "core"},
		{"customer", "GET", "/v1/loans", "core"},
		{"customer", "POST", "/v1/loans/" + uuid.NewString() + "/repayments", "core"},
		{"staff", "GET", "/v1/loans", "401"},
		{"staff", "GET", "/v1/staff/loans", "core"},
		{"staff", "POST", "/v1/staff/loan-applications/" + uuid.NewString() + "/approve", "core"},
		{"staff", "POST", "/v1/staff/customers/" + uuid.NewString() + "/loans/applications", "core"},
		{"customer", "GET", "/v1/staff/loans/portfolio", "401"},
		// The inbox, and the PIN and fingerprint routes.
		{"customer", "GET", "/v1/notifications", "notification"},
		{"customer", "GET", "/v1/notifications/unread-count", "notification"},
		{"customer", "POST", "/v1/notifications/read", "notification"},
		{"none", "GET", "/v1/notifications", "401"},
		{"staff", "GET", "/v1/notifications", "401"},
		{"none", "POST", "/v1/auth/biometric-login", "auth"},
		{"customer", "POST", "/v1/auth/confirm", "auth"},
		{"none", "POST", "/v1/auth/confirm", "401"},
		// No self-service deposits, unless a load test turns them on.
		{"customer", "POST", "/v1/wallets/" + uuid.NewString() + "/deposits", "Not Found"},
		{"customer", "POST", "/v1/wallets", "Not Found"},
	}
	for _, tt := range tests {
		t.Run(tt.who+" "+tt.method+" "+tt.path, func(t *testing.T) {
			r := httptest.NewRequest(tt.method, tt.path, nil)
			if token := tokens[tt.who]; token != "" {
				r.Header.Set("Authorization", "Bearer "+token)
			}
			w := httptest.NewRecorder()
			gw.ServeHTTP(w, r)
			got := w.Header().Get("Served-By")
			if got == "" {
				got = http.StatusText(w.Code)
				if w.Code == http.StatusUnauthorized {
					got = "401"
				}
			}
			if got != tt.want {
				t.Errorf("got %s (%d), want %s", got, w.Code, tt.want)
			}
		})
	}

	// Only the upload route takes a document-sized body.
	big := bytes.Repeat([]byte("x"), 3<<20)
	for path, want := range map[string]int{
		"/v1/customers/me/documents": http.StatusOK,
		"/v1/customers/me":           http.StatusRequestEntityTooLarge,
	} {
		r := httptest.NewRequest("POST", path, bytes.NewReader(big))
		r.Header.Set("Authorization", "Bearer "+customer)
		w := httptest.NewRecorder()
		gw.ServeHTTP(w, r)
		// The proxy reports a body cut short as a bad gateway or a 413,
		// depending on when it noticed; either way, core never got it all.
		if want == http.StatusOK && (w.Code != http.StatusOK || w.Header().Get("Body-Bytes") != "3") {
			t.Errorf("POST %s with 3 MiB: %d, %s MiB arrived", path, w.Code, w.Header().Get("Body-Bytes"))
		}
		if want != http.StatusOK && w.Code == http.StatusOK && w.Header().Get("Body-Bytes") == "3" {
			t.Errorf("POST %s with 3 MiB: all of it arrived", path)
		}
	}
}
