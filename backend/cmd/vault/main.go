// Command vault keeps card numbers, sealed, apart from the rest of the bank.
// Only core may call it, over mTLS; its plain port serves health and metrics.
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
	"syscall"
	"time"

	"github.com/Heriel143/bank-system/backend/db"
	"github.com/Heriel143/bank-system/backend/internal/platform/config"
	"github.com/Heriel143/bank-system/backend/internal/platform/health"
	"github.com/Heriel143/bank-system/backend/internal/platform/httpx"
	"github.com/Heriel143/bank-system/backend/internal/platform/logging"
	"github.com/Heriel143/bank-system/backend/internal/platform/mtls"
	"github.com/Heriel143/bank-system/backend/internal/platform/postgres"
	"github.com/Heriel143/bank-system/backend/internal/platform/telemetry"
	"github.com/Heriel143/bank-system/backend/internal/vault"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

var version = "dev"

func main() {
	healthcheck := flag.Bool("healthcheck", false, "exit 0 if the service is ready: for Docker")
	migrate := flag.Bool("migrate", false, "apply the database migrations, and exit")
	flag.Parse()
	cfg, err := loadConfig(config.New(os.LookupEnv))
	if err != nil {
		fmt.Fprintln(os.Stderr, "vault:", err)
		os.Exit(2)
	}
	if *healthcheck {
		if err := health.Probe(cfg.HTTPAddr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	logger := logging.New(os.Stdout, logging.Options{Service: "vault", Version: version, Level: cfg.LogLevel, Format: cfg.LogFormat})
	slog.SetDefault(logger)
	logger.Info("starting", "env", cfg.Env)

	if *migrate {
		v, err := postgres.Migrate(cfg.DatabaseURL, db.Migrations("vault"))
		if err != nil {
			logger.Error("migrate", "err", err)
			os.Exit(1)
		}
		logger.Info("database migrated", "schema_version", v)
		return
	}

	stopTracing, err := telemetry.Setup(context.Background(), telemetry.Options{Service: "vault", Version: version, Env: cfg.Env})
	if err != nil {
		logger.Error("telemetry", "err", err)
		os.Exit(1)
	}
	pool, err := postgres.NewPool(context.Background(), cfg.DatabaseURL, int32(cfg.DBMaxConns))
	if err != nil {
		logger.Error("connect to postgres", "err", err)
		os.Exit(1)
	}
	certs, err := mtls.Load(cfg.TLSDir)
	if err != nil {
		logger.Error("load certificates", "err", err)
		os.Exit(1)
	}

	probes := health.New(logger, map[string]health.Check{"postgres": pool.Ping})
	mux := http.NewServeMux()
	probes.Register(mux)
	mux.Handle("GET /metrics", promhttp.Handler())
	mux.HandleFunc("/", httpx.NotFound)
	svc, err := vault.New(pool, []byte(cfg.Key), []byte(cfg.CVK))
	if err != nil {
		logger.Error("vault", "err", err)
		os.Exit(1)
	}
	// The card API only on the mTLS port, and there only for core.
	api := http.NewServeMux()
	vault.NewHandler(svc).Register(api)
	api.HandleFunc("/", httpx.NotFound)
	internal := &http.Server{
		Handler: httpx.Chain(httpx.Routes(api),
			httpx.Observe(),
			httpx.RequestID,
			httpx.AccessLog(logger),
			httpx.Recover(logger),
		),
		ReadHeaderTimeout: 5 * time.Second,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}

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

	go func() {
		logger.Info("vault listening", "addr", srv.Addr, "internal", cfg.InternalAddr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server failed", "err", err)
			os.Exit(1)
		}
	}()
	go func() {
		lis, err := tls.Listen("tcp", cfg.InternalAddr, certs.Server())
		if err == nil {
			err = internal.Serve(lis)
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
		logger.Error("http shutdown failed", "err", err)
	}
	if err := internal.Shutdown(shutdownCtx); err != nil {
		logger.Error("internal shutdown failed", "err", err)
	}
	pool.Close()
	if err := stopTracing(shutdownCtx); err != nil {
		logger.Error("flush traces", "err", err)
	}
	logger.Info("stopped")
}
