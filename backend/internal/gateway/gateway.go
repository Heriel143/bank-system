// Package gateway is the payments API's front door. It routes requests to
// our services, and holds no business rules: the services decide everything.
package gateway

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/Heriel143/bank-system/backend/internal/platform/httpx"
	"github.com/Heriel143/bank-system/backend/internal/wallet/walletclient"
	"github.com/redis/go-redis/v9"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

// Config is what the gateway needs: services, token checks and limits.
type Config struct {
	AuthURL       *url.URL             // the auth service, over HTTP
	CoreURL       *url.URL             // the core service: branches, customers, KYC
	Transfers     *url.URL             // the transfer service, over HTTP
	Webhooks      *url.URL             // the webhook service, over HTTP
	WalletAPI     *url.URL             // the wallet's REST API, for conversions
	Notifications *url.URL             // the notification service: the inbox in the app
	Assistant     *url.URL             // the assistant service: the support chat; nil serves none
	Wallet        *walletclient.Client // the wallet service, over gRPC
	Verifier      *authn.Verifier      // customers' access tokens
	StaffVerifier *authn.Verifier      // staff access tokens
	Redis         *redis.Client        // the rate limiters' buckets
	IPLimit       int                  // requests per minute from one IP address, to public routes
	UserLimit     int                  // requests per minute from one user
	Origins       []string             // browser apps that may call us
	// DevDeposits serves the course's self-service wallets and deposits,
	// for load tests and chaos experiments. Off by default: in the bank,
	// cash comes in through a teller, and accounts open through core.
	DevDeposits bool
	Logger      *slog.Logger
}

// How long each service gets to answer. Auth hashes passwords, slowly.
const (
	authTimeout     = 5 * time.Second
	walletTimeout   = 3 * time.Second
	transferTimeout = 3 * time.Second
	webhookTimeout  = 3 * time.Second
	reportTimeout   = time.Minute // a year of entries
	coreTimeout     = 5 * time.Second
	// A 5 MiB document, from a phone on a slow connection.
	documentTimeout = time.Minute
	// An answer from the model, streamed: up to a minute of thinking.
	assistantTimeout = 90 * time.Second
)

// Request bodies are small, except a customer's identity document.
const (
	maxBody         = 64 << 10
	maxDocumentBody = 5<<20 + 64<<10 // the document, and the form around it
)

// uploadRoute is where customers send their documents.
const uploadRoute = "POST /v1/customers/me/documents"

// New returns the gateway's handler.
func New(cfg Config) http.Handler {
	byIP := NewLimiter(cfg.Redis, cfg.IPLimit, time.Minute).Middleware(clientIP)
	byUser := NewLimiter(cfg.Redis, cfg.UserLimit, time.Minute).Middleware(userID)
	// Public routes are limited per IP. Private ones need a token first.
	public := func(d time.Duration, h http.Handler) http.Handler {
		return httpx.Chain(h, byIP, timeout(d))
	}
	private := func(d time.Duration, h http.Handler) http.Handler {
		return httpx.Chain(h, cfg.Verifier.Require, byUser, timeout(d))
	}
	// Staff routes need a staff token: a customer's is refused, and the reverse.
	staff := func(d time.Duration, h http.Handler) http.Handler {
		return httpx.Chain(h, cfg.StaffVerifier.Require, byUser, timeout(d))
	}

	mux := http.NewServeMux()

	auth := newProxy(cfg.AuthURL)
	mux.Handle("POST /v1/auth/register", public(authTimeout, auth))
	mux.Handle("POST /v1/auth/login", public(authTimeout, auth))
	mux.Handle("POST /v1/auth/refresh", public(authTimeout, auth))
	// PINs on trusted phones: before there's a token, so public.
	mux.Handle("POST /v1/auth/signup", public(authTimeout, auth))
	mux.Handle("POST /v1/auth/phone/start", public(authTimeout, auth))
	mux.Handle("POST /v1/auth/phone/verify", public(authTimeout, auth))
	mux.Handle("POST /v1/auth/phone/complete", public(authTimeout, auth))
	mux.Handle("POST /v1/auth/pin-login", public(authTimeout, auth))
	mux.Handle("POST /v1/auth/biometric-login", public(authTimeout, auth))
	mux.Handle("/v1/auth/", private(authTimeout, auth))

	wallet := &walletAPI{client: cfg.Wallet}
	if cfg.DevDeposits {
		mux.Handle("POST /v1/wallets", private(walletTimeout, rpc(wallet.create)))
		mux.Handle("POST /v1/wallets/{id}/deposits", private(walletTimeout, rpc(wallet.deposit)))
	}
	mux.Handle("GET /v1/wallets/{id}", private(walletTimeout, rpc(wallet.get)))
	mux.Handle("GET /v1/wallets/{id}/balance", private(walletTimeout, rpc(wallet.balance)))
	// Statements are files, not messages: the wallet's REST API streams them.
	mux.Handle("GET /v1/wallets/{id}/statement.csv", private(reportTimeout, newProxy(cfg.WalletAPI)))
	// Quotes and conversions: only our users call them, so they stay REST.
	mux.Handle("/v1/fx/", private(walletTimeout, newProxy(cfg.WalletAPI)))

	// The inbox behind the bell, at the notification service.
	notifications := newProxy(cfg.Notifications)
	mux.Handle("/v1/notifications", private(coreTimeout, notifications))
	mux.Handle("/v1/notifications/", private(coreTimeout, notifications))

	// Transfers are sagas now: the transfer service runs them.
	transfers := newProxy(cfg.Transfers)
	mux.Handle("POST /v1/transfers", private(transferTimeout, transfers))
	mux.Handle("GET /v1/transfers/{id}", private(transferTimeout, transfers))

	// Webhook endpoints and their deliveries: the webhook service checks the rest.
	mux.Handle("/v1/webhooks/", private(webhookTimeout, newProxy(cfg.Webhooks)))

	// Staff sign in, and admins manage staff, at the auth service.
	mux.Handle("POST /v1/staff/auth/login", public(authTimeout, auth))
	mux.Handle("POST /v1/staff/auth/refresh", public(authTimeout, auth))
	mux.Handle("POST /v1/staff/auth/logout", public(authTimeout, auth))
	mux.Handle("POST /v1/staff/auth/password", public(authTimeout, auth))
	mux.Handle("GET /v1/staff/auth/me", staff(authTimeout, auth))
	mux.Handle("GET /v1/staff/directory", staff(authTimeout, auth))
	mux.Handle("/v1/staff/users", staff(authTimeout, auth))
	mux.Handle("/v1/staff/users/", staff(authTimeout, auth))

	// Branches, customers and KYC, at the core service, which checks roles.
	core := newProxy(cfg.CoreURL)
	mux.Handle("GET /v1/branches", private(coreTimeout, core))
	mux.Handle("/v1/customers/", private(coreTimeout, core))
	mux.Handle(uploadRoute, slow(documentTimeout, private(documentTimeout, core)))
	mux.Handle("/v1/staff/branches", staff(coreTimeout, core))
	mux.Handle("/v1/staff/branches/", staff(coreTimeout, core))
	mux.Handle("/v1/staff/customers", staff(coreTimeout, core))
	mux.Handle("/v1/staff/customers/", staff(coreTimeout, core))
	mux.Handle("GET /v1/staff/customers/{id}/documents/{doc}", slow(documentTimeout, staff(documentTimeout, core)))

	// Accounts, tills, cash and approvals, at core too.
	mux.Handle("GET /v1/products", private(coreTimeout, core))
	mux.Handle("/v1/accounts", private(coreTimeout, core))
	mux.Handle("/v1/accounts/", private(coreTimeout, core))
	// Transfers, saved recipients and statements, for customers; reviews and
	// jobs, for staff. Statements are files, built on the way: slow routes.
	mux.Handle("/v1/transfers", private(coreTimeout, core))
	mux.Handle("/v1/beneficiaries", private(coreTimeout, core))
	mux.Handle("/v1/beneficiaries/", private(coreTimeout, core))
	mux.Handle("GET /v1/accounts/{id}/statement", slow(documentTimeout, private(documentTimeout, core)))
	mux.Handle("GET /v1/staff/accounts/{id}/statement", slow(documentTimeout, staff(documentTimeout, core)))
	// Payments out of the bank, over TIPS and to bills: core asks the rails.
	// Cash codes, and the agents and ATMs that pay them out.
	for _, p := range []string{"tips", "gepg", "billers", "payments", "withdrawals", "agents", "standing-orders", "requests", "cards"} {
		mux.Handle("/v1/"+p, private(coreTimeout, core))
		mux.Handle("/v1/"+p+"/", private(coreTimeout, core))
	}
	// Loans: products, quotes, applications and repayments for customers;
	// review, disbursement and the loan book for staff.
	mux.Handle("GET /v1/loan-products", private(coreTimeout, core))
	mux.Handle("/v1/loans", private(coreTimeout, core))
	mux.Handle("/v1/loans/", private(coreTimeout, core))
	for _, p := range []string{"products", "dashboard", "accounts", "tills", "cash", "approvals", "vaults", "transfers", "jobs", "loans", "loan-applications"} {
		mux.Handle("/v1/staff/"+p, staff(coreTimeout, core))
		mux.Handle("/v1/staff/"+p+"/", staff(coreTimeout, core))
	}
	// The support chat, and the queue staff answer it from. A chat message's
	// answer streams for up to a minute and a half: a slow route.
	if cfg.Assistant != nil {
		assistant := newProxy(cfg.Assistant)
		mux.Handle("/v1/assistant/", private(coreTimeout, assistant))
		mux.Handle("POST /v1/assistant/conversations/{id}/messages", slow(assistantTimeout, private(assistantTimeout, assistant)))
		mux.Handle("/v1/staff/support/", staff(coreTimeout, assistant))
	}
	mux.HandleFunc("/", httpx.NotFound)

	// Observe goes first. We face the internet, so a client's trace context
	// is only linked, never continued: nobody outside decides what we sample.
	edge := otelhttp.WithPublicEndpointFn(func(*http.Request) bool { return true })
	return httpx.Chain(httpx.Routes(mux),
		httpx.Observe(edge),
		httpx.RequestID,
		httpx.AccessLog(cfg.Logger),
		httpx.Recover(cfg.Logger),
		secureHeaders,
		cors(cfg.Origins),
		limitBody,
	)
}

// secureHeaders asks browsers to be strict with our answers: never sniff JSON
// into HTML, never frame it, run nothing in it, keep our URLs to ourselves,
// and only ever talk to us over HTTPS.
func secureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		h.Set("Referrer-Policy", "no-referrer")
		// Browsers only heed it over HTTPS, which our load balancer serves.
		h.Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
		next.ServeHTTP(w, r)
	})
}

// timeout gives each request a deadline, which its context carries upstream.
func timeout(d time.Duration) httpx.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := context.WithTimeout(r.Context(), d)
			defer cancel()
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// limitBody caps request bodies, the proxied ones too: at 64 KiB, or a
// little over 5 MiB for a document upload.
func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := int64(maxBody)
		if r.Method+" "+r.URL.Path == uploadRoute {
			n = maxDocumentBody
		}
		r.Body = http.MaxBytesReader(w, r.Body, n)
		next.ServeHTTP(w, r)
	})
}

// slow gives one route's requests longer than the server's own read and
// write deadlines, which are short on purpose: a document takes a while to
// send from a phone, or to download.
func slow(d time.Duration, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rc := http.NewResponseController(w)
		deadline := time.Now().Add(d)
		// Only fails for writers that can't set deadlines, like a test's
		// recorder: the server's own deadlines still hold then.
		_ = rc.SetReadDeadline(deadline)
		_ = rc.SetWriteDeadline(deadline.Add(5 * time.Second))
		next.ServeHTTP(w, r)
	})
}
