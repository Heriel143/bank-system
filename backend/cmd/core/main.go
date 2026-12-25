// Command core runs the core service: branches, customers and KYC.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/Heriel143/bank-system/backend/db"
	"github.com/Heriel143/bank-system/backend/internal/core"
	"github.com/Heriel143/bank-system/backend/internal/core/coreevents"
	"github.com/Heriel143/bank-system/backend/internal/core/docstore"
	"github.com/Heriel143/bank-system/backend/internal/fx"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/Heriel143/bank-system/backend/internal/platform/config"
	"github.com/Heriel143/bank-system/backend/internal/platform/debug"
	"github.com/Heriel143/bank-system/backend/internal/platform/health"
	"github.com/Heriel143/bank-system/backend/internal/platform/httpx"
	"github.com/Heriel143/bank-system/backend/internal/platform/jobs"
	"github.com/Heriel143/bank-system/backend/internal/platform/logging"
	"github.com/Heriel143/bank-system/backend/internal/platform/mtls"
	"github.com/Heriel143/bank-system/backend/internal/platform/natsx"
	"github.com/Heriel143/bank-system/backend/internal/platform/outbox"
	"github.com/Heriel143/bank-system/backend/internal/platform/postgres"
	"github.com/Heriel143/bank-system/backend/internal/platform/redis"
	"github.com/Heriel143/bank-system/backend/internal/platform/telemetry"
	"github.com/Heriel143/bank-system/backend/internal/rails/railsclient"
	"github.com/Heriel143/bank-system/backend/internal/vault/vaultclient"
	"github.com/Heriel143/bank-system/backend/internal/transfer/risk"
	"github.com/Heriel143/bank-system/backend/internal/wallet/walletclient"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"google.golang.org/grpc/credentials"
)

// version is stamped at build time: go build -ldflags "-X main.version=v1.2.3".
var version = "dev"

func main() {
	healthcheck := flag.Bool("healthcheck", false, "exit 0 if the service is ready: for Docker")
	migrate := flag.Bool("migrate", false, "apply the database migrations, and exit")
	flag.Parse()
	cfg, err := loadConfig(config.New(os.LookupEnv))
	if err != nil {
		// There's no logger yet: its settings are part of the configuration.
		fmt.Fprintln(os.Stderr, "core:", err)
		os.Exit(2)
	}
	// Docker's health check: the binary checks itself, then exits.
	if *healthcheck {
		if err := health.Probe(cfg.HTTPAddr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	logger := logging.New(os.Stdout, logging.Options{
		Service: "core",
		Version: version,
		Level:   cfg.LogLevel,
		Format:  cfg.LogFormat,
	})
	slog.SetDefault(logger)
	logger.Info("starting", "env", cfg.Env, "log_level", cfg.LogLevel.String())

	// Apply the migrations, then exit: the one-shot step before a new version starts.
	if *migrate {
		version, err := postgres.Migrate(cfg.DatabaseURL, db.Migrations("core"))
		if err != nil {
			logger.Error("migrate", "err", err)
			os.Exit(1)
		}
		logger.Info("database migrated", "schema_version", version)
		return
	}

	stopTracing, err := telemetry.Setup(context.Background(),
		telemetry.Options{Service: "core", Version: version, Env: cfg.Env})
	if err != nil {
		logger.Error("telemetry", "err", err)
		os.Exit(1)
	}

	pool, err := postgres.NewPool(context.Background(), cfg.DatabaseURL, int32(cfg.DBMaxConns))
	if err != nil {
		logger.Error("connect to postgres", "err", err)
		os.Exit(1)
	}
	logger.Info("connected to postgres", "max_conns", pool.Config().MaxConns)
	outbox.RegisterMetrics(pool)
	postgres.RegisterMetrics("main", pool)

	// NATS, for events: the stream has to exist before anyone publishes.
	nc, err := natsx.Connect(cfg.NATSURL, "core", logger)
	if err != nil {
		logger.Error("connect to nats", "err", err)
		os.Exit(1)
	}
	logger.Info("connected to nats", "url", nc.ConnectedUrl())
	js, err := jetstream.New(nc)
	if err != nil {
		logger.Error("jetstream", "err", err)
		os.Exit(1)
	}
	if err := natsx.EnsureStream(context.Background(), js, coreevents.StreamConfig(cfg.NATSReplicas)); err != nil {
		logger.Error("create stream", "err", err)
		os.Exit(1)
	}

	docs, err := docstore.NewDisk(cfg.DocsDir)
	if err != nil {
		logger.Error("document store", "err", err)
		os.Exit(1)
	}

	// The auth service's public key checks both kinds of token: customers'
	// and staff, each for its own audience.
	pub, err := authn.ReadPublicKey(cfg.PublicKeyFile)
	if err != nil {
		logger.Error("read auth public key", "err", err)
		os.Exit(1)
	}
	certs, err := mtls.Load(cfg.TLSDir)
	if err != nil {
		logger.Error("load certificates", "err", err)
		os.Exit(1)
	}
	// The ledger, in the wallet service, over mTLS: every account's money.
	wallet, err := walletclient.New(cfg.WalletAddr, credentials.NewTLS(certs.Client("wallet")), 5*time.Second)
	if err != nil {
		logger.Error("wallet client", "err", err)
		os.Exit(1)
	}

	// Ready with its database. NATS isn't checked: events wait in the outbox.
	probes := health.New(logger, map[string]health.Check{"postgres": pool.Ping})
	mux := http.NewServeMux()
	probes.Register(mux)
	mux.Handle("GET /metrics", promhttp.Handler())

	// Redis keeps the transfer rules' velocity counters. Like the transfer
	// service, it's never a reason to be unready: without it, transfers that
	// need it go to review.
	rdb, err := redis.NewClient(cfg.RedisURL)
	if err != nil {
		logger.Error("redis", "err", err)
		os.Exit(1)
	}
	rates, err := fx.DevRates(cfg.Env)
	if err != nil {
		logger.Error("fx rates", "err", err)
		os.Exit(1)
	}
	// The outside world, over mTLS: payments out wait in the database while
	// it can't be reached, and are retried.
	rails := &railsclient.Client{BaseURL: cfg.RailsURL, HTTP: &http.Client{
		Timeout:   10 * time.Second,
		Transport: otelhttp.NewTransport(&http.Transport{TLSClientConfig: certs.Client("rails")}),
	}}
	// Card numbers, over mTLS: cards can't be issued or used while it's down.
	cardVault := &vaultclient.Client{BaseURL: cfg.VaultURL, HTTP: &http.Client{
		Timeout:   5 * time.Second,
		Transport: otelhttp.NewTransport(&http.Transport{TLSClientConfig: certs.Client("vault")}),
	}}
	svc := core.NewService(pool, docs, core.NewGRPCLedger(wallet)).
		WithRisk(cfg.Risk, risk.NewVelocity(rdb, cfg.Risk.CountWindow, cfg.Risk.AmountWindow), rates).
		WithRails(rails).
		WithCardVault(cardVault).
		WithCardlessKey([]byte(cfg.CardlessKey))
	// Only in development may an admin run jobs as of another day.
	svc.TimeTravel = cfg.Env == "development"
	api := http.NewServeMux()
	handler := core.NewHandler(svc,
		authn.NewVerifier(pub, authn.Audience),
		authn.NewVerifier(pub, authn.StaffAudience),
	).RequireConfirm(authn.NewVerifier(pub, authn.ConfirmAudience), core.RedisConfirmations{Client: rdb})
	handler.Register(api)
	api.HandleFunc("/", httpx.NotFound)
	mux.Handle("/v1/", httpx.Routes(api))
	// Go's profiler, for our ops tools: over mTLS, on the internal port.
	mux.Handle("/internal/debug/", mtls.Allow("ops")(debug.Handler()))
	// Who an account belongs to, over mTLS: only the auth service may ask.
	internal := http.NewServeMux()
	handler.RegisterInternal(internal)
	internal.HandleFunc("/", httpx.NotFound)
	mux.Handle("/internal/customers/", mtls.Allow("auth")(httpx.Routes(internal)))
	// A cash code paid out, over mTLS: only rails, the agents and ATMs, may ask.
	fromRails := http.NewServeMux()
	handler.RegisterRails(fromRails)
	fromRails.HandleFunc("/", httpx.NotFound)
	mux.Handle("/internal/withdrawals/", mtls.Allow("rails")(httpx.Routes(fromRails)))
	// The card network, simulated by rails: authorize, settle, reverse, refund.
	mux.Handle("/internal/cards/", mtls.Allow("rails")(httpx.Routes(fromRails)))
	mux.HandleFunc("/", httpx.NotFound)

	srv := &http.Server{
		Addr: cfg.HTTPAddr,
		Handler: httpx.Chain(httpx.Routes(mux),
			httpx.Observe(),
			httpx.RequestID,
			httpx.AccessLog(logger),
			httpx.Recover(logger),
		),
		ReadHeaderTimeout: 5 * time.Second,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// The outbox relay publishes our events, and stops after the server drains.
	relayCtx, stopRelay := context.WithCancel(context.Background())
	var relay sync.WaitGroup
	relay.Go(func() { outbox.NewRelay(pool, js, logger).Run(relayCtx) })
	// Interest, month-end and dormancy: every replica campaigns, the leader
	// runs them, in Dar es Salaam's day.
	jobCtx, stopJobs := context.WithCancel(context.Background())
	var leader sync.WaitGroup
	runner := jobs.NewRunner(pool, logger, svc.ScheduledJobs()...)
	leader.Go(func() { jobs.NewElector(cfg.DatabaseURL, "core-jobs", logger).Run(jobCtx, runner.Run) })

	// Cash postings left unfinished, by a crash or a ledger out of reach,
	// are retried: under their own keys, so the ledger posts each once.
	relay.Go(func() {
		tick := time.NewTicker(15 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-relayCtx.Done():
				return
			case <-tick.C:
				if n, err := svc.RetryPostings(relayCtx); err != nil {
					logger.Warn("retry cash postings", "finished", n, "err", err)
				} else if n > 0 {
					logger.Info("cash postings finished on retry", "finished", n)
				}
			}
		}
	})

	go func() {
		logger.Info("core service listening", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server failed", "err", err)
			os.Exit(1)
		}
	}()
	// The internal port: the same routes, over mTLS.
	go func() {
		lis, err := tls.Listen("tcp", cfg.InternalAddr, certs.Server())
		if err == nil {
			err = srv.Serve(lis)
		}
		if !errors.Is(err, http.ErrServerClosed) {
			logger.Error("internal server failed", "err", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down gracefully")
	probes.Drain(cfg.DrainDelay)

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("shutdown failed", "err", err)
	}
	logger.Info("server stopped")
	stopJobs()
	leader.Wait()
	stopRelay()
	relay.Wait()
	logger.Info("outbox relay stopped")

	nc.Close()
	wallet.Close()
	rdb.Close()
	pool.Close()
	logger.Info("nats and database pool closed")
	if err := stopTracing(shutdownCtx); err != nil {
		logger.Error("flush traces", "err", err)
	}
}
