package agent_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/klzn-labs/kalzone/internal/agent"
	"github.com/stretchr/testify/require"
)

func Test_LoadConfig_ReadsInternalEntrypointsPerEnvironment(t *testing.T) {
	t.Setenv("AGENT_PLATFORM_URL", "https://platform")
	t.Setenv("AGENT_TOKEN", "token")
	t.Setenv("AGENT_INTERNAL_ENTRYPOINTS", "prod=backend, dev=backend-dev")

	cfg, err := agent.LoadConfig("v1")

	require.NoError(t, err)
	require.Equal(t, map[string]string{"prod": "backend", "dev": "backend-dev"}, cfg.InternalEntrypoints)
}

func Test_LoadConfig_RejectsAMalformedEntrypointPair(t *testing.T) {
	t.Setenv("AGENT_PLATFORM_URL", "https://platform")
	t.Setenv("AGENT_TOKEN", "token")
	t.Setenv("AGENT_INTERNAL_ENTRYPOINTS", "prod")

	_, err := agent.LoadConfig("v1")

	require.ErrorContains(t, err, "AGENT_INTERNAL_ENTRYPOINTS")
}

func Test_LoadConfig_ReadsTheTokenFromAFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	require.NoError(t, os.WriteFile(path, []byte("from-file\n"), 0o600))
	t.Setenv("AGENT_PLATFORM_URL", "https://platform")
	t.Setenv("AGENT_TOKEN_FILE", path)

	cfg, err := agent.LoadConfig("v1")

	require.NoError(t, err)
	require.Equal(t, "from-file", cfg.Token)
}

func Test_LoadConfig_DefaultsToTheComposeInstall(t *testing.T) {
	t.Setenv("AGENT_PLATFORM_URL", "https://platform")
	t.Setenv("AGENT_TOKEN", "token")

	cfg, err := agent.LoadConfig("v1")

	require.NoError(t, err)
	require.Equal(t, "/opt/kalzone", cfg.Root)
	require.Equal(t, "/usr/local/bin/deployctl", cfg.Deployctl)
	require.True(t, cfg.HTTPS)
}

func Test_LoadConfig_TurnsHTTPSOff(t *testing.T) {
	t.Setenv("AGENT_PLATFORM_URL", "https://platform")
	t.Setenv("AGENT_TOKEN", "token")
	t.Setenv("AGENT_HTTPS", "off")

	cfg, err := agent.LoadConfig("v1")

	require.NoError(t, err)
	require.False(t, cfg.HTTPS)
}

func Test_LoadConfig_RejectsAnUnknownHTTPSValue(t *testing.T) {
	t.Setenv("AGENT_PLATFORM_URL", "https://platform")
	t.Setenv("AGENT_TOKEN", "token")
	t.Setenv("AGENT_HTTPS", "maybe")

	_, err := agent.LoadConfig("v1")

	require.ErrorContains(t, err, "AGENT_HTTPS")
}

func Test_LoadConfig_ReadsTheConsoleURLFromAFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "console_url")
	require.NoError(t, os.WriteFile(path, []byte("http://kalzone.localtest.me\n"), 0o400))
	t.Setenv("AGENT_PLATFORM_URL", "http://127.0.0.1:8095")
	t.Setenv("AGENT_TOKEN", "token")
	t.Setenv("AGENT_CONSOLE_URL_FILE", path)

	cfg, err := agent.LoadConfig("v1")

	require.NoError(t, err)
	require.Equal(t, "http://kalzone.localtest.me", cfg.ConsoleURL)
}

func Test_LoadConfig_FailsWhenTheConsoleURLFileIsMissing(t *testing.T) {
	t.Setenv("AGENT_PLATFORM_URL", "http://127.0.0.1:8095")
	t.Setenv("AGENT_TOKEN", "token")
	t.Setenv("AGENT_CONSOLE_URL_FILE", filepath.Join(t.TempDir(), "missing"))

	_, err := agent.LoadConfig("v1")

	require.ErrorContains(t, err, "AGENT_CONSOLE_URL_FILE")
}
