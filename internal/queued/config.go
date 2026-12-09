package queued

import (
	"errors"
	"os"
	"time"

	"github.com/klzn-labs/kalzone/internal/envfile"
)

type Config struct {
	PlatformURL  string
	Token        string
	NATSURL      string
	NATSUser     string
	NATSPassword string
	Addr         string
	MetricsAddr  string
	Poll         time.Duration
	StatsEvery   time.Duration
	Adaptive     AdaptiveConfig
}

var errMissing = errors.New("queued: QUEUED_PLATFORM_URL, QUEUED_TOKEN and QUEUED_NATS_URL are required")

func LoadConfig() (Config, error) {
	token, tokenErr := envfile.Get("QUEUED_TOKEN")
	natsPassword, natsPasswordErr := envfile.Get("QUEUED_NATS_PASSWORD")
	cfg := Config{
		PlatformURL: os.Getenv("QUEUED_PLATFORM_URL"), Token: token,
		NATSURL: os.Getenv("QUEUED_NATS_URL"), NATSUser: os.Getenv("QUEUED_NATS_USER"), NATSPassword: natsPassword,
		Addr: env("QUEUED_ADDR", ":8080"), MetricsAddr: env("QUEUED_METRICS_ADDR", ":9090"),
	}
	var pollErr, statsErr, adaptiveErr error
	cfg.Adaptive, adaptiveErr = loadAdaptive()
	cfg.Poll, pollErr = time.ParseDuration(env("QUEUED_POLL", "5s"))
	cfg.StatsEvery, statsErr = time.ParseDuration(env("QUEUED_STATS_EVERY", "15s"))
	if err := errors.Join(tokenErr, natsPasswordErr); err != nil {
		return Config{}, err
	}
	if cfg.PlatformURL == "" || cfg.Token == "" || cfg.NATSURL == "" {
		return Config{}, errMissing
	}
	return cfg, errors.Join(pollErr, statsErr, adaptiveErr)
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
