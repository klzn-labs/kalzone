package install

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

type Settings struct {
	Domain       string
	Host         string
	HTTPS        bool
	ACMEEmail    string
	AlertWebhook string
	Tracing      bool
}

var bareDomain = regexp.MustCompile(`^[a-z0-9-]+(\.[a-z0-9-]+)+$`)

func SettingsFromEnv(getenv func(string) string) (Settings, error) {
	domain := getenv("KALZONE_DOMAIN")
	if !bareDomain.MatchString(domain) {
		return Settings{}, errors.New("KALZONE_DOMAIN must be a domain name like example.com")
	}
	https, err := parseHTTPS(getenv("KALZONE_HTTPS"))
	if err != nil {
		return Settings{}, err
	}
	host, err := consoleHost(getenv("KALZONE_HOST"), domain)
	if err != nil {
		return Settings{}, err
	}
	return Settings{
		Domain: domain, Host: host, HTTPS: https,
		ACMEEmail: getenv("KALZONE_ACME_EMAIL"), AlertWebhook: getenv("KALZONE_ALERT_WEBHOOK"),
		Tracing: hasProfile(getenv("KALZONE_PROFILES"), "tracing"),
	}, nil
}

func consoleHost(host, domain string) (string, error) {
	if host == "" {
		return "kalzone." + domain, nil
	}
	if !bareDomain.MatchString(host) {
		return "", errors.New("KALZONE_HOST must be a host name like kalzone.example.com")
	}
	return host, nil
}

func parseHTTPS(value string) (bool, error) {
	switch strings.ToLower(value) {
	case "", "on", "true":
		return true, nil
	case "off", "false":
		return false, nil
	}
	return false, fmt.Errorf("KALZONE_HTTPS must be on or off, got %q", value)
}

func (s Settings) BaseURL() string {
	if s.HTTPS {
		return "https://" + s.Host
	}
	return "http://" + s.Host
}

func hasProfile(profiles, name string) bool {
	for _, profile := range strings.Split(profiles, ",") {
		if strings.TrimSpace(profile) == name {
			return true
		}
	}
	return false
}
