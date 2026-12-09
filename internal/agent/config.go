package agent

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/klzn-labs/kalzone/internal/envfile"
)

type Config struct {
	PlatformURL string
	ConsoleURL  string
	Token       string
	Name        string
	Version     string
	Root        string
	Deployctl   string
	Docker      string
	Poll        time.Duration
	DriftEvery  time.Duration
	StatusEvery time.Duration
	HTTPS       bool

	InternalEntrypoints map[string]string
}

var errMissing = errors.New("agent: AGENT_PLATFORM_URL and AGENT_TOKEN are required")

func LoadConfig(version string) (Config, error) {
	cfg, err := baseConfig(version)
	if err != nil {
		return Config{}, err
	}
	if cfg.PlatformURL == "" || cfg.Token == "" {
		return Config{}, errMissing
	}
	return withDurations(cfg)
}

func baseConfig(version string) (Config, error) {
	hostname, _ := os.Hostname()
	token, consoleURL, err := fromFiles()
	return Config{
		PlatformURL: os.Getenv("AGENT_PLATFORM_URL"), ConsoleURL: consoleURL, Token: token,
		Name: env("AGENT_NAME", strings.ToLower(hostname)), Version: version,
		Root: env("AGENT_ROOT", "/opt/kalzone"), Deployctl: env("AGENT_DEPLOYCTL", "/usr/local/bin/deployctl"),
		Docker: env("AGENT_DOCKER", "docker"),
	}, err
}

func withDurations(cfg Config) (Config, error) {
	var pollErr, driftErr, statusErr, entrypointsErr, httpsErr error
	cfg.Poll, pollErr = time.ParseDuration(env("AGENT_POLL", "5s"))
	cfg.DriftEvery, driftErr = time.ParseDuration(env("AGENT_DRIFT_EVERY", "60s"))
	cfg.StatusEvery, statusErr = time.ParseDuration(env("AGENT_STATUS_EVERY", "15s"))
	cfg.InternalEntrypoints, entrypointsErr = parseEntrypoints(os.Getenv("AGENT_INTERNAL_ENTRYPOINTS"))
	cfg.HTTPS, httpsErr = parseHTTPS(os.Getenv("AGENT_HTTPS"))
	return cfg, errors.Join(pollErr, driftErr, statusErr, entrypointsErr, httpsErr)
}

func fromFiles() (string, string, error) {
	token, tokenErr := envfile.Get("AGENT_TOKEN")
	consoleURL, consoleErr := envfile.Get("AGENT_CONSOLE_URL")
	return token, consoleURL, errors.Join(tokenErr, consoleErr)
}

func parseHTTPS(raw string) (bool, error) {
	switch strings.ToLower(raw) {
	case "", "on", "true":
		return true, nil
	case "off", "false":
		return false, nil
	}
	return true, fmt.Errorf("agent: AGENT_HTTPS wants on or off, got %q", raw)
}

func parseEntrypoints(raw string) (map[string]string, error) {
	result := map[string]string{}
	for _, pair := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' }) {
		environment, entrypoint, ok := strings.Cut(strings.TrimSpace(pair), "=")
		if !ok || environment == "" || entrypoint == "" {
			return nil, fmt.Errorf("agent: AGENT_INTERNAL_ENTRYPOINTS wants env=entrypoint pairs, got %q", pair)
		}
		result[environment] = entrypoint
	}
	return result, nil
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
