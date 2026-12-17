package main

import (
	"log/slog"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/platform/config"
	"github.com/Heriel143/bank-system/backend/internal/platform/logging"
)

// Config is everything the rails service reads from its environment.
type Config struct {
	Env             string // development or production
	HTTPAddr        string // health, metrics and the dev page
	InternalAddr    string // the API, for core, over mTLS
	ShutdownTimeout time.Duration
	DrainDelay      time.Duration
	LogLevel        slog.Level
	LogFormat       string
	DatabaseURL     string
	DBMaxConns      int
	TLSDir          string  // our certificate and key, and our CA's
	FailRate        float64 // the share of payments the other side declines: to show refunds
	CoreURL         string  // core's internal port, over mTLS: agents ask it to pay codes out
}

func loadConfig(env *config.Env) (Config, error) {
	c := Config{
		Env:             env.OneOf("APP_ENV", "development", "development", "production"),
		HTTPAddr:        env.String("RAILS_HTTP_ADDR", ":8087"),
		InternalAddr:    env.String("RAILS_INTERNAL_ADDR", ":9087"),
		ShutdownTimeout: env.Duration("RAILS_SHUTDOWN_TIMEOUT", 10*time.Second),
		DrainDelay:      env.Duration("RAILS_DRAIN_DELAY", 0),
		LogLevel:        config.Parse(env, "LOG_LEVEL", slog.LevelInfo, logging.ParseLevel),
		DatabaseURL:     env.Required("RAILS_DATABASE_URL"),
		DBMaxConns:      env.Int("RAILS_DB_MAX_CONNS", 5),
		TLSDir:          env.String("RAILS_TLS_DIR", "secrets/tls/rails"),
		CoreURL:         env.String("RAILS_CORE_URL", "https://localhost:9096"),
	}
	c.FailRate = config.Parse(env, "RAILS_FAIL_RATE", 0.0, parseRate)

	format := "text"
	if c.Env == "production" {
		format = "json"
	}
	c.LogFormat = env.OneOf("LOG_FORMAT", format, "text", "json")
	if c.DBMaxConns < 1 || c.DBMaxConns > 100 {
		env.Invalid("RAILS_DB_MAX_CONNS", "must be between 1 and 100")
	}
	return c, env.Err()
}
