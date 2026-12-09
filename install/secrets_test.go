package install_test

import (
	"encoding/base64"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/klzn-labs/kalzone/app/observe/handlers/proxy"
	"github.com/klzn-labs/kalzone/install"
	"github.com/klzn-labs/kalzone/pkg/config"
	"github.com/stretchr/testify/require"
)

var (
	urlSafeToken = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	longAgo      = time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	knownKey     = base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
)

func sourceDir(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "secrets", "platform", "source")
}

func ensure(t *testing.T, dir string) install.Secrets {
	t.Helper()
	sec, err := install.EnsureSecrets(dir)
	require.NoError(t, err)
	return sec
}

func preSeed(t *testing.T, dir, name, body string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(dir, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600))
}

func secretFiles(sec install.Secrets) map[string]string {
	return map[string]string{
		"mysql_root_password":    sec.MySQLRoot,
		"platform_db_password":   sec.PlatformDB,
		"provisioner_password":   sec.Provisioner,
		"exporter_password":      sec.Exporter,
		"nats_password":          sec.NATS,
		"secrets_key":            sec.SecretsKey,
		"grafana_admin_password": sec.GrafanaAdmin,
		"grafana_jwt_key":        sec.GrafanaJWTKey,
		"agent_token":            sec.AgentToken,
		"queues_token":           sec.QueuesToken,
		"telemetry_key":          sec.TelemetryKey,
		"telemetry_all_token":    sec.TelemetryAllToken,
	}
}

func secretNamesExcept(sec install.Secrets, left string) []string {
	files := secretFiles(sec)
	delete(files, left)
	return slices.Collect(maps.Keys(files))
}

func requireMode(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, mode, info.Mode().Perm(), path)
}

func backdate(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	for _, entry := range entries {
		require.NoError(t, os.Chtimes(filepath.Join(dir, entry.Name()), longAgo, longAgo))
	}
}

func requireUntouched(t *testing.T, dir string, names []string) {
	t.Helper()
	for _, name := range names {
		info, err := os.Stat(filepath.Join(dir, name))
		require.NoError(t, err)
		require.True(t, info.ModTime().Equal(longAgo), name)
	}
}

func requireTokenShapes(t *testing.T, sec install.Secrets) {
	t.Helper()
	for _, token := range []string{
		sec.MySQLRoot, sec.PlatformDB, sec.Provisioner, sec.Exporter, sec.NATS,
		sec.GrafanaAdmin, sec.AgentToken, sec.QueuesToken, sec.TelemetryKey, sec.TelemetryAllToken,
	} {
		require.Regexp(t, urlSafeToken, token)
	}
}

func requireUsableKeys(t *testing.T, sec install.Secrets) {
	t.Helper()
	key, err := base64.StdEncoding.DecodeString(sec.SecretsKey)
	require.NoError(t, err)
	require.Len(t, key, 32)
	signer, err := proxy.NewSigner(config.Config{Grafana: config.Grafana{JWTKey: sec.GrafanaJWTKey}})
	require.NoError(t, err)
	require.True(t, signer.Enabled())
}

func Test_EnsureSecrets_GeneratesEveryOneOnAnEmptyDirectory(t *testing.T) {
	dir := sourceDir(t)
	sec := ensure(t, dir)
	requireMode(t, dir, 0o700)
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 12)
	distinct := map[string]bool{}
	for name, value := range secretFiles(sec) {
		requireMode(t, filepath.Join(dir, name), 0o600)
		require.Equal(t, value, read(t, dir, name), name)
		distinct[value] = true
	}
	require.Len(t, distinct, 12)
	requireTokenShapes(t, sec)
	requireUsableKeys(t, sec)
}

func Test_EnsureSecrets_KeepsWhatIsThere(t *testing.T) {
	dir := sourceDir(t)
	first := ensure(t, dir)
	backdate(t, dir)
	require.Equal(t, first, ensure(t, dir))
	requireUntouched(t, dir, slices.Collect(maps.Keys(secretFiles(first))))
}

func Test_EnsureSecrets_FillsInOnlyTheMissingOne(t *testing.T) {
	dir := sourceDir(t)
	first := ensure(t, dir)
	require.NoError(t, os.Remove(filepath.Join(dir, "queues_token")))
	preSeed(t, dir, "secrets_key", knownKey)
	backdate(t, dir)
	second := ensure(t, dir)
	require.Equal(t, knownKey, second.SecretsKey)
	require.Equal(t, knownKey, read(t, dir, "secrets_key"))
	require.Regexp(t, urlSafeToken, second.QueuesToken)
	require.NotEqual(t, first.QueuesToken, second.QueuesToken)
	require.Equal(t, second.QueuesToken, read(t, dir, "queues_token"))
	first.SecretsKey, first.QueuesToken = knownKey, second.QueuesToken
	require.Equal(t, first, second)
	requireUntouched(t, dir, secretNamesExcept(second, "queues_token"))
}

func Test_EnsureSecrets_TrimsAPreSeededNewline(t *testing.T) {
	dir := sourceDir(t)
	preSeed(t, dir, "secrets_key", knownKey+"\n")
	sec := ensure(t, dir)
	require.Equal(t, knownKey, sec.SecretsKey)
	require.Equal(t, knownKey+"\n", read(t, dir, "secrets_key"))
}

func Test_EnsureSecrets_GeneratesWhenAFileIsEmpty(t *testing.T) {
	dir := sourceDir(t)
	preSeed(t, dir, "agent_token", " \n")
	sec := ensure(t, dir)
	require.Regexp(t, urlSafeToken, sec.AgentToken)
	require.Equal(t, sec.AgentToken, read(t, dir, "agent_token"))
	requireMode(t, filepath.Join(dir, "agent_token"), 0o600)
}

func Test_EnsureSecrets_StopsOnAFileItCannotRead(t *testing.T) {
	dir := sourceDir(t)
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "secrets_key"), 0o700))
	_, err := install.EnsureSecrets(dir)
	require.Error(t, err)
	require.DirExists(t, filepath.Join(dir, "secrets_key"))
}

func Test_EnsureSecrets_NarrowsExistingPlatformAndSourceDirectories(t *testing.T) {
	dir := sourceDir(t)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.Chmod(filepath.Dir(dir), 0o755))
	require.NoError(t, os.Chmod(dir, 0o755))
	ensure(t, dir)
	requireMode(t, filepath.Dir(dir), 0o700)
	requireMode(t, dir, 0o700)
}
