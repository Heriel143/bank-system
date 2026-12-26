package main

import (
	"log/slog"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/platform/config"
	"github.com/Heriel143/bank-system/backend/internal/platform/logging"
)

// Config is everything the vault reads from its environment.
type Config struct {
	Env             string // development or production
	HTTPAddr        string // health and metrics only: no card data
	InternalAddr    string // the API, for core alone, over mTLS
	ShutdownTimeout time.Duration
	DrainDelay      time.Duration
	LogLevel        slog.Level
	LogFormat       string
	DatabaseURL     string
	DBMaxConns      int
	TLSDir          string
	Key             string // seals card numbers, and hashes them
	CVK             string // works out CVVs
}

func loadConfig(env *config.Env) (Config, error) {
	c := Config{
		Env:             env.OneOf("APP_ENV", "development", "development", "production"),
		HTTPAddr:        env.String("VAULT_HTTP_ADDR", ":8089"),
		InternalAddr:    env.String("VAULT_INTERNAL_ADDR", ":9089"),
		ShutdownTimeout: env.Duration("VAULT_SHUTDOWN_TIMEOUT", 10*time.Second),
		DrainDelay:      env.Duration("VAULT_DRAIN_DELAY", 0),
		LogLevel:        config.Parse(env, "LOG_LEVEL", slog.LevelInfo, logging.ParseLevel),
		DatabaseURL:     env.Required("VAULT_DATABASE_URL"),
		DBMaxConns:      env.Int("VAULT_DB_MAX_CONNS", 5),
		TLSDir:          env.String("VAULT_TLS_DIR", "secrets/tls/vault"),
		Key:             env.String("VAULT_KEY", ""),
		CVK:             env.String("VAULT_CVK", ""),
	}
	format := "text"
	if c.Env == "production" {
		format = "json"
	}
	c.LogFormat = env.OneOf("LOG_FORMAT", format, "text", "json")
	if c.DBMaxConns < 1 || c.DBMaxConns > 100 {
		env.Invalid("VAULT_DB_MAX_CONNS", "must be between 1 and 100")
	}
	for _, k := range []struct {
		name string
		v    *string
	}{{"VAULT_KEY", &c.Key}, {"VAULT_CVK", &c.CVK}} {
		switch {
		case *k.v == "" && c.Env == "development":
			*k.v = "development only, not a secret: " + k.name
		case len(*k.v) < 32:
			env.Invalid(k.name, "must be at least 32 characters, outside development")
		}
	}
	return c, env.Err()
}
