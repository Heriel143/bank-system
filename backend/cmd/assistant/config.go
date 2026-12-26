package main

import (
	"log/slog"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/platform/config"
	"github.com/Heriel143/bank-system/backend/internal/platform/logging"
)

// Config is everything the assistant reads from its environment.
type Config struct {
	Env             string // development or production
	HTTPAddr        string // the chat API, health and metrics
	ShutdownTimeout time.Duration
	DrainDelay      time.Duration
	LogLevel        slog.Level
	LogFormat       string
	DatabaseURL     string
	DBMaxConns      int
	PublicKeyFile   string // the auth service's public key: customers' and staff tokens
	NATSURL         string
	NATSReplicas    int
	RedisURL        string
	CoreURL         string // core's public API: the customer's data, read with their token
	AuthURL         string // auth's public API: staff names
	Provider        string // ollama, or scripted for a demo without a GPU
	OllamaURL       string
	Model           string // an Ollama model with tool calling, like qwen3.5
	Warm            bool   // load the model at start, so the first chat doesn't wait
}

func loadConfig(env *config.Env) (Config, error) {
	c := Config{
		Env:             env.OneOf("APP_ENV", "development", "development", "production"),
		HTTPAddr:        env.String("ASSISTANT_HTTP_ADDR", ":8088"),
		ShutdownTimeout: env.Duration("ASSISTANT_SHUTDOWN_TIMEOUT", 70*time.Second), // an answer can take a minute
		DrainDelay:      env.Duration("ASSISTANT_DRAIN_DELAY", 0),
		LogLevel:        config.Parse(env, "LOG_LEVEL", slog.LevelInfo, logging.ParseLevel),
		DatabaseURL:     env.Required("ASSISTANT_DATABASE_URL"),
		DBMaxConns:      env.Int("ASSISTANT_DB_MAX_CONNS", 10),
		PublicKeyFile:   env.Required("ASSISTANT_AUTH_PUBLIC_KEY_FILE"),
		NATSURL:         env.String("ASSISTANT_NATS_URL", "nats://localhost:4222"),
		NATSReplicas:    env.Int("ASSISTANT_NATS_REPLICAS", 1),
		RedisURL:        env.String("ASSISTANT_REDIS_URL", "redis://localhost:6379/0"),
		CoreURL:         env.String("ASSISTANT_CORE_URL", "http://localhost:8086"),
		AuthURL:         env.String("ASSISTANT_AUTH_URL", "http://localhost:8082"),
		Provider:        env.OneOf("ASSISTANT_PROVIDER", "ollama", "ollama", "scripted"),
		OllamaURL:       env.String("ASSISTANT_OLLAMA_URL", "http://localhost:11434"),
		Model:           env.String("ASSISTANT_MODEL", "qwen3.5"),
		Warm:            env.OneOf("ASSISTANT_WARM", "true", "true", "false") == "true",
	}
	format := "text"
	if c.Env == "production" {
		format = "json"
	}
	c.LogFormat = env.OneOf("LOG_FORMAT", format, "text", "json")
	if c.DBMaxConns < 1 || c.DBMaxConns > 100 {
		env.Invalid("ASSISTANT_DB_MAX_CONNS", "must be between 1 and 100")
	}
	return c, env.Err()
}
