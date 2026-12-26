package main

import (
	"log/slog"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/core"
	"github.com/Heriel143/bank-system/backend/internal/platform/config"
	"github.com/Heriel143/bank-system/backend/internal/platform/logging"
	"github.com/Heriel143/bank-system/backend/internal/transfer/risk"
)

// Config is everything the core service reads from its environment.
type Config struct {
	Env             string // development or production
	HTTPAddr        string
	ShutdownTimeout time.Duration
	DrainDelay      time.Duration // how long readiness fails before we stop
	LogLevel        slog.Level
	LogFormat       string
	DatabaseURL     string
	DBMaxConns      int
	PublicKeyFile   string // the auth service's, to check customers' and staff tokens
	WalletAddr      string // the wallet's gRPC API: the ledger
	RedisURL        string // the transfer rules' velocity counters
	Risk            risk.Limits
	NATSURL         string
	NATSReplicas    int    // copies of the CORE stream: 1 locally, 3 in production
	DocsDir         string // where uploaded documents are kept
	TLSDir          string // our certificate and key, and our CA's: for mTLS
	InternalAddr    string // the internal routes, over mTLS
	RailsURL        string // the outside world, simulated: TIPS, GePG and billers, over mTLS
	VaultURL        string // card numbers, over mTLS
	CardlessKey     string // hashes cash codes; a fixed one in development
}

// loadConfig reads the configuration. Everything has a sensible default except
// secrets, and every missing or invalid variable is reported at once.
func loadConfig(env *config.Env) (Config, error) {
	c := Config{
		Env:             env.OneOf("APP_ENV", "development", "development", "production"),
		HTTPAddr:        env.String("CORE_HTTP_ADDR", ":8086"),
		ShutdownTimeout: env.Duration("CORE_SHUTDOWN_TIMEOUT", 10*time.Second),
		DrainDelay:      env.Duration("CORE_DRAIN_DELAY", 0),
		LogLevel:        config.Parse(env, "LOG_LEVEL", slog.LevelInfo, logging.ParseLevel),
		DatabaseURL:     env.Required("CORE_DATABASE_URL"),
		DBMaxConns:      env.Int("CORE_DB_MAX_CONNS", 10),
		PublicKeyFile:   env.Required("CORE_AUTH_PUBLIC_KEY_FILE"),
		WalletAddr:      env.String("CORE_WALLET_ADDR", "dns:///localhost:9081"),
		RedisURL:        env.String("CORE_REDIS_URL", "redis://localhost:6379/0"),
		// The transfer rules' thresholds, in US cents: the risk team tunes them.
		Risk: risk.Limits{
			MaxCount:       env.Int("CORE_RISK_MAX_COUNT", core.DefaultRiskLimits.MaxCount),
			CountWindow:    env.Duration("CORE_RISK_COUNT_WINDOW", core.DefaultRiskLimits.CountWindow),
			MaxAmount:      int64(env.Int("CORE_RISK_MAX_AMOUNT", int(core.DefaultRiskLimits.MaxAmount))),
			AmountWindow:   env.Duration("CORE_RISK_AMOUNT_WINDOW", core.DefaultRiskLimits.AmountWindow),
			ReviewAbove:    int64(env.Int("CORE_RISK_REVIEW_ABOVE", int(core.DefaultRiskLimits.ReviewAbove))),
			FirstTimeAbove: int64(env.Int("CORE_RISK_FIRST_TIME_ABOVE", int(core.DefaultRiskLimits.FirstTimeAbove))),
			NewWalletAge:   env.Duration("CORE_RISK_NEW_ACCOUNT_AGE", core.DefaultRiskLimits.NewWalletAge),
		},
		NATSURL:      env.String("CORE_NATS_URL", "nats://localhost:4222"),
		NATSReplicas: env.Int("CORE_NATS_REPLICAS", 1),
		DocsDir:      env.String("CORE_DOCS_DIR", "data/kyc-documents"),
		TLSDir:       env.String("CORE_TLS_DIR", "secrets/tls/core"),
		InternalAddr: env.String("CORE_INTERNAL_ADDR", ":9096"),
		RailsURL:     env.String("CORE_RAILS_URL", "https://localhost:9087"),
		VaultURL:     env.String("CORE_VAULT_URL", "https://localhost:9089"),
		CardlessKey:  env.String("CORE_CARDLESS_KEY", ""),
	}

	// Text logs for humans in development, JSON for log collectors in production.
	format := "text"
	if c.Env == "production" {
		format = "json"
	}
	c.LogFormat = env.OneOf("LOG_FORMAT", format, "text", "json")

	if c.DBMaxConns < 1 || c.DBMaxConns > 100 {
		env.Invalid("CORE_DB_MAX_CONNS", "must be between 1 and 100")
	}
	switch {
	case c.CardlessKey == "" && c.Env == "development":
		c.CardlessKey = "development only: not a secret"
	case len(c.CardlessKey) < 32:
		env.Invalid("CORE_CARDLESS_KEY", "must be at least 32 characters, outside development")
	}
	if c.NATSReplicas < 1 || c.NATSReplicas > 5 {
		env.Invalid("CORE_NATS_REPLICAS", "must be between 1 and 5")
	}
	return c, env.Err()
}
