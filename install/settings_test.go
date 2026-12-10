package install_test

import (
	"testing"

	"github.com/klzn-labs/kalzone/install"
	"github.com/stretchr/testify/require"
)

func envOf(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func Test_SettingsFromEnv_DefaultsTheConsoleHost(t *testing.T) {
	s, err := install.SettingsFromEnv(envOf(map[string]string{"KALZONE_DOMAIN": "example.com"}))
	require.NoError(t, err)
	require.Equal(t, "kalzone.example.com", s.Host)
	require.True(t, s.HTTPS)
	require.Equal(t, "https://kalzone.example.com", s.BaseURL())
}

func Test_SettingsFromEnv_RefusesADomainThatIsNotABareName(t *testing.T) {
	for _, domain := range []string{"https://example.com", "example.com/", "Example.com", "example.com.", "example.com:8080", "localhost", ""} {
		_, err := install.SettingsFromEnv(envOf(map[string]string{"KALZONE_DOMAIN": domain}))
		require.EqualError(t, err, "KALZONE_DOMAIN must be a domain name like example.com", domain)
	}
}

func Test_SettingsFromEnv_AcceptsLocaltestMe(t *testing.T) {
	_, err := install.SettingsFromEnv(envOf(map[string]string{"KALZONE_DOMAIN": "localtest.me"}))
	require.NoError(t, err)
}

func Test_SettingsFromEnv_TakesAnExplicitHostAndHTTPOff(t *testing.T) {
	s, err := install.SettingsFromEnv(envOf(map[string]string{
		"KALZONE_DOMAIN": "kalz.one", "KALZONE_HOST": "platform.kalz.one", "KALZONE_HTTPS": "off",
		"KALZONE_ACME_EMAIL": "ops@kalz.one", "KALZONE_ALERT_WEBHOOK": "https://hook.example/x",
	}))
	require.NoError(t, err)
	require.Equal(t, "platform.kalz.one", s.Host)
	require.False(t, s.HTTPS)
	require.Equal(t, "http://platform.kalz.one", s.BaseURL())
	require.Equal(t, "ops@kalz.one", s.ACMEEmail)
	require.Equal(t, "https://hook.example/x", s.AlertWebhook)
}

func Test_SettingsFromEnv_ReadsHTTPSCaseInsensitively(t *testing.T) {
	cases := map[string]bool{"": true, "on": true, "TRUE": true, "Off": false, "false": false}
	for value, want := range cases {
		s, err := install.SettingsFromEnv(envOf(map[string]string{"KALZONE_DOMAIN": "example.com", "KALZONE_HTTPS": value}))
		require.NoError(t, err, value)
		require.Equal(t, want, s.HTTPS, value)
	}
}

func Test_SettingsFromEnv_RefusesAnUnknownHTTPSValue(t *testing.T) {
	_, err := install.SettingsFromEnv(envOf(map[string]string{"KALZONE_DOMAIN": "example.com", "KALZONE_HTTPS": "maybe"}))
	require.ErrorContains(t, err, "KALZONE_HTTPS")
}

func Test_SettingsFromEnv_RefusesAHostThatIsNotABareName(t *testing.T) {
	for _, host := range []string{"https://kalzone.example.com", "kalzone.example.com/", "Kalzone.example.com"} {
		_, err := install.SettingsFromEnv(envOf(map[string]string{"KALZONE_DOMAIN": "example.com", "KALZONE_HOST": host}))
		require.EqualError(t, err, "KALZONE_HOST must be a host name like kalzone.example.com", host)
	}
}

func Test_SettingsFromEnv_AcceptsAConsoleHost(t *testing.T) {
	s, err := install.SettingsFromEnv(envOf(map[string]string{"KALZONE_DOMAIN": "example.com", "KALZONE_HOST": "console.example.com"}))
	require.NoError(t, err)
	require.Equal(t, "console.example.com", s.Host)
}

func Test_SettingsFromEnv_TurnsTracingOnWithTheTracingProfile(t *testing.T) {
	cases := map[string]bool{"": false, "tracing": true, "debug, tracing": true, "debug,tracing": true, "tracingx": false, "debug": false}
	for profiles, want := range cases {
		s, err := install.SettingsFromEnv(envOf(map[string]string{"KALZONE_DOMAIN": "example.com", "KALZONE_PROFILES": profiles}))
		require.NoError(t, err, profiles)
		require.Equal(t, want, s.Tracing, profiles)
	}
}
