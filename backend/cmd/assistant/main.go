// Command assistant runs the BOT Assistant: the app's support chat, answered
// by an open-source model on Ollama, and handed to a person when it can't
// help. It reads core's API with the customer's own token, and only reads.
package main

import (
	"context"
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
	"github.com/Heriel143/bank-system/backend/internal/assistant"
	"github.com/Heriel143/bank-system/backend/internal/assistant/assistantevents"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/Heriel143/bank-system/backend/internal/platform/config"
	"github.com/Heriel143/bank-system/backend/internal/platform/health"
	"github.com/Heriel143/bank-system/backend/internal/platform/httpx"
	"github.com/Heriel143/bank-system/backend/internal/platform/logging"
	"github.com/Heriel143/bank-system/backend/internal/platform/natsx"
	"github.com/Heriel143/bank-system/backend/internal/platform/outbox"
	"github.com/Heriel143/bank-system/backend/internal/platform/postgres"
	"github.com/Heriel143/bank-system/backend/internal/platform/redis"
	"github.com/Heriel143/bank-system/backend/internal/platform/telemetry"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

var version = "dev"

func main() {
	healthcheck := flag.Bool("healthcheck", false, "exit 0 if the service is ready: for Docker")
	migrate := flag.Bool("migrate", false, "apply the database migrations, and exit")
	flag.Parse()
	cfg, err := loadConfig(config.New(os.LookupEnv))
	if err != nil {
		fmt.Fprintln(os.Stderr, "assistant:", err)
		os.Exit(2)
	}
	if *healthcheck {
		if err := health.Probe(cfg.HTTPAddr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	logger := logging.New(os.Stdout, logging.Options{Service: "assistant", Version: version, Level: cfg.LogLevel, Format: cfg.LogFormat})
	slog.SetDefault(logger)
	logger.Info("starting", "env", cfg.Env, "provider", cfg.Provider, "model", cfg.Model)

	if *migrate {
		v, err := postgres.Migrate(cfg.DatabaseURL, db.Migrations("assistant"))
		if err != nil {
			logger.Error("migrate", "err", err)
			os.Exit(1)
		}
		logger.Info("database migrated", "schema_version", v)
		return
	}

	stopTracing, err := telemetry.Setup(context.Background(), telemetry.Options{Service: "assistant", Version: version, Env: cfg.Env})
	if err != nil {
		logger.Error("telemetry", "err", err)
		os.Exit(1)
	}
	pool, err := postgres.NewPool(context.Background(), cfg.DatabaseURL, int32(cfg.DBMaxConns))
	if err != nil {
		logger.Error("connect to postgres", "err", err)
		os.Exit(1)
	}
	pub, err := authn.ReadPublicKey(cfg.PublicKeyFile)
	if err != nil {
		logger.Error("read auth public key", "err", err)
		os.Exit(1)
	}
	rdb, err := redis.NewClient(cfg.RedisURL)
	if err != nil {
		logger.Error("connect to redis", "err", err)
		os.Exit(1)
	}
	// NATS, for our events: the stream has to exist before the relay publishes.
	nc, err := natsx.Connect(cfg.NATSURL, "assistant", logger)
	if err != nil {
		logger.Error("connect to nats", "err", err)
		os.Exit(1)
	}
	js, err := jetstream.New(nc)
	if err != nil {
		logger.Error("jetstream", "err", err)
		os.Exit(1)
	}
	if err := natsx.EnsureStream(context.Background(), js, assistantevents.StreamConfig(cfg.NATSReplicas)); err != nil {
		logger.Error("ensure stream", "err", err)
		os.Exit(1)
	}

	var model assistant.Provider
	switch cfg.Provider {
	case "scripted":
		model = assistant.NewScripted()
	default:
		o := assistant.NewOllama(cfg.OllamaURL, cfg.Model)
		model = o
		if cfg.Warm {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
				defer cancel()
				start := time.Now()
				if err := o.Warm(ctx); err != nil {
					logger.Warn("model not warmed: the first chat will wait for it", "err", err)
					return
				}
				logger.Info("model loaded", "model", cfg.Model, "took", time.Since(start).Round(time.Millisecond))
			}()
		}
	}
	svc := assistant.New(pool, model, assistant.NewCoreClient(cfg.CoreURL), assistant.NewStaffClient(cfg.AuthURL), assistant.RedisLimiter{Client: rdb}, logger)

	// Ready with its database and Redis. The model isn't checked: without it
	// the chat still opens, and offers a person.
	probes := health.New(logger, map[string]health.Check{"postgres": pool.Ping, "redis": func(ctx context.Context) error { return rdb.Ping(ctx).Err() }})
	mux := http.NewServeMux()
	probes.Register(mux)
	mux.Handle("GET /metrics", promhttp.Handler())
	assistant.NewHandler(svc, authn.NewVerifier(pub, authn.Audience), authn.NewVerifier(pub, authn.StaffAudience)).Register(mux)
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

	outbox.RegisterMetrics(pool)
	relayCtx, stopRelay := context.WithCancel(context.Background())
	var background sync.WaitGroup
	background.Go(func() { outbox.NewRelay(pool, js, logger).Run(relayCtx) })
	// Retention, daily. Every replica may run it: deleting twice is harmless.
	background.Go(func() {
		t := time.NewTicker(24 * time.Hour)
		defer t.Stop()
		for {
			if err := svc.Retention(relayCtx); err != nil && !errors.Is(err, context.Canceled) {
				logger.Error("retention", "err", err)
			}
			select {
			case <-relayCtx.Done():
				return
			case <-t.C:
			}
		}
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		logger.Info("assistant listening", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server failed", "err", err)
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
	stopRelay()
	background.Wait()
	nc.Close()
	_ = rdb.Close()
	pool.Close()
	if err := stopTracing(shutdownCtx); err != nil {
		logger.Error("flush traces", "err", err)
	}
	logger.Info("stopped")
}
