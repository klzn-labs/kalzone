package install_test

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/joho/godotenv"
	"github.com/klzn-labs/kalzone/app/observe/handlers/proxy"
	"github.com/klzn-labs/kalzone/install"
	"github.com/klzn-labs/kalzone/pkg/config"
	"github.com/nats-io/nats-server/v2/conf"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/require"
)

type consumer struct {
	uid   int
	files []string
}

var handedOut = map[string]consumer{
	"mysql":        {999, []string{"root_password"}},
	"init":         {0, []string{"root_password", "platform_db_password", "provisioner_password", "exporter_password"}},
	"exporter":     {65534, []string{"my.cnf"}},
	"nats":         {0, []string{"nats.conf"}},
	"grafana":      {472, []string{"admin_password", "telemetry_all_token", "jwt-keys.json"}},
	"controlplane": {10001, []string{"config.yml"}},
	"agent":        {0, []string{"token", "console_url"}},
	"queued":       {10002, []string{"token", "nats_password"}},
}

var exampleSettings = install.Settings{Domain: "example.com", Host: "kalzone.example.com", HTTPS: true}

func handOutTo(t *testing.T, root string, s install.Settings, sec install.Secrets) []chownCall {
	t.Helper()
	var calls []chownCall
	err := install.HandOut(root, s, sec, func(path string, uid, gid int) error {
		calls = append(calls, chownCall{path, uid, gid})
		return nil
	})
	require.NoError(t, err)
	return calls
}

func handOut(t *testing.T, s install.Settings) (string, install.Secrets, []chownCall) {
	t.Helper()
	root := t.TempDir()
	sec := ensure(t, t.TempDir())
	return root, sec, handOutTo(t, root, s, sec)
}

func platformDir(root string) string {
	return filepath.Join(root, "secrets", "platform")
}

func wantedPaths() []string {
	var paths []string
	for name, want := range handedOut {
		paths = append(paths, name)
		for _, file := range want.files {
			paths = append(paths, filepath.Join(name, file))
		}
	}
	slices.Sort(paths)
	return paths
}

func pathsUnder(t *testing.T, dir string) []string {
	t.Helper()
	var paths []string
	err := filepath.WalkDir(dir, func(name string, _ fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(dir, name)
		if err == nil && rel != "." {
			paths = append(paths, rel)
		}
		return err
	})
	require.NoError(t, err)
	slices.Sort(paths)
	return paths
}

func ownersIn(calls []chownCall, dir string) []int {
	var owners []int
	for _, call := range calls {
		if filepath.Dir(call.path) == dir {
			owners = append(owners, call.uid, call.gid)
		}
	}
	return owners
}

func requireOwnedFiles(t *testing.T, dir string, want consumer, calls []chownCall) {
	t.Helper()
	requireMode(t, dir, 0o700)
	require.Contains(t, calls, chownCall{dir, want.uid, want.uid})
	for _, file := range want.files {
		requireMode(t, filepath.Join(dir, file), 0o400)
	}
	require.Equal(t, slices.Repeat([]int{want.uid}, 2*len(want.files)), ownersIn(calls, dir), dir)
}

func loadControlplaneConfig(t *testing.T, root string) config.Config {
	t.Helper()
	viper.Reset()
	t.Cleanup(viper.Reset)
	t.Setenv("PLATFORM_PATH", filepath.Join(platformDir(root), "controlplane"))
	cfg, err := config.LoadConfig()
	require.NoError(t, err)
	return cfg
}

func Test_HandOut_GivesEachContainerOnlyItsFiles(t *testing.T) {
	root, _, calls := handOut(t, exampleSettings)
	require.Equal(t, wantedPaths(), pathsUnder(t, platformDir(root)))
	for name, want := range handedOut {
		requireOwnedFiles(t, filepath.Join(platformDir(root), name), want, calls)
	}
}

func Test_HandOut_GivesTheAgentTheConsoleURL(t *testing.T) {
	for https, want := range map[bool]string{true: "https://kalzone.example.com", false: "http://kalzone.example.com"} {
		settings := exampleSettings
		settings.HTTPS = https
		root, _, _ := handOut(t, settings)
		require.Equal(t, want, read(t, platformDir(root), "agent", "console_url"), want)
	}
}

func Test_HandOut_WritesEachSecretIntoItsFile(t *testing.T) {
	root, sec, _ := handOut(t, exampleSettings)
	for file, value := range map[string]string{
		"mysql/root_password": sec.MySQLRoot, "init/root_password": sec.MySQLRoot,
		"init/platform_db_password": sec.PlatformDB, "init/provisioner_password": sec.Provisioner,
		"init/exporter_password": sec.Exporter, "grafana/admin_password": sec.GrafanaAdmin,
		"grafana/telemetry_all_token": sec.TelemetryAllToken, "agent/token": sec.AgentToken,
		"queued/token": sec.QueuesToken, "queued/nats_password": sec.NATS,
		"exporter/my.cnf": "[client]\nuser=exporter\npassword=" + sec.Exporter + "\n",
	} {
		require.Equal(t, value, read(t, platformDir(root), file), file)
	}
}

func Test_HandOut_GivesGrafanaThePublicKeySet(t *testing.T) {
	root, sec, _ := handOut(t, exampleSettings)
	signer, err := proxy.NewSigner(config.Config{Grafana: config.Grafana{JWTKey: sec.GrafanaJWTKey}})
	require.NoError(t, err)
	want, err := json.Marshal(signer.KeySet())
	require.NoError(t, err)
	require.JSONEq(t, string(want), read(t, platformDir(root), "grafana", "jwt-keys.json"))
}

func Test_HandOut_WritesANATSConfigThatParsesWhateverThePassword(t *testing.T) {
	root, sec := t.TempDir(), ensure(t, t.TempDir())
	sec.NATS = "-0starts-with_a-dash"
	handOutTo(t, root, exampleSettings, sec)
	parsed, err := conf.Parse(read(t, platformDir(root), "nats", "nats.conf"))
	require.NoError(t, err)
	require.Equal(t, "kalzone", parsed["server_name"])
	users := parsed["authorization"].(map[string]any)["users"]
	require.Equal(t, []any{map[string]any{"user": "queued", "password": sec.NATS}}, users)
}

func Test_HandOut_WritesTheControlplaneSettings(t *testing.T) {
	root, sec, _ := handOut(t, exampleSettings)
	cfg := loadControlplaneConfig(t, root)
	require.Equal(t, "https://kalzone.example.com", cfg.BaseURL)
	require.Equal(t, []string{"example.com"}, cfg.AllowedDomains)
	require.Equal(t, "platform:"+sec.PlatformDB+"@tcp(mysql:3306)/platform", cfg.DB.DSN)
	require.Equal(t, "kalzone_provisioner:"+sec.Provisioner+"@tcp(mysql:3306)/", cfg.Databases.AdminDSN)
	require.Equal(t, "http://grafana:3000/grafana", cfg.Grafana.URL)
	require.Equal(t, "admin", cfg.Grafana.AdminUser)
	require.Equal(t, sec.GrafanaAdmin, cfg.Grafana.AdminPassword)
	require.Equal(t, sec.GrafanaJWTKey, cfg.Grafana.JWTKey)
	require.Equal(t, sec.SecretsKey, cfg.Secrets.Key)
	require.Equal(t, sec.AgentToken, cfg.Agent.Token)
	require.Equal(t, sec.QueuesToken, cfg.Queues.Token)
	require.Equal(t, sec.TelemetryKey, cfg.Telemetry.Key)
	require.Equal(t, sec.TelemetryAllToken, cfg.Telemetry.AllToken)
}

func Test_HandOut_WritesAPlainHTTPBaseURLWhenHTTPSIsOff(t *testing.T) {
	root, _, _ := handOut(t, install.Settings{Domain: "example.com", Host: "kalzone.example.com"})
	require.Equal(t, "http://kalzone.example.com", loadControlplaneConfig(t, root).BaseURL)
}

func Test_HandOut_WritesDeployctlsStackEnv(t *testing.T) {
	root, sec, calls := handOut(t, exampleSettings)
	file := filepath.Join(root, "stack", ".env")
	env, err := godotenv.Read(file)
	require.NoError(t, err)
	require.Equal(t, map[string]string{
		"GRAFANA_URL": "http://127.0.0.1:3000/grafana", "GRAFANA_ADMIN_USER": "admin",
		"GRAFANA_ADMIN_PASSWORD": sec.GrafanaAdmin, "DOMAIN": "example.com",
		"PLATFORM_HOST": "kalzone.example.com", "STACK_NAME": "kalzone",
	}, env)
	requireMode(t, file, 0o600)
	require.Equal(t, []int{0, 0}, ownersIn(calls, filepath.Dir(file)))
}

func Test_HandOut_RewritesFilesSoASettingsChangeReachesThem(t *testing.T) {
	root, sec, _ := handOut(t, exampleSettings)
	for name := range handedOut {
		backdate(t, filepath.Join(platformDir(root), name))
	}
	handOutTo(t, root, install.Settings{Domain: "example.com", Host: "console.example.com", HTTPS: true}, sec)
	require.Equal(t, "https://console.example.com", loadControlplaneConfig(t, root).BaseURL)
	for name, want := range handedOut {
		requireRewritten(t, filepath.Join(platformDir(root), name), want.files)
	}
}

func requireRewritten(t *testing.T, dir string, names []string) {
	t.Helper()
	for _, name := range names {
		info, err := os.Stat(filepath.Join(dir, name))
		require.NoError(t, err)
		require.False(t, info.ModTime().Equal(longAgo), name)
		require.Equal(t, os.FileMode(0o400), info.Mode().Perm(), name)
	}
}

func Test_HandOut_LeavesTheSourceSecretsAlone(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(platformDir(root), "source")
	sec := ensure(t, source)
	backdate(t, source)
	handOutTo(t, root, exampleSettings, sec)
	requireMode(t, source, 0o700)
	requireUntouched(t, source, secretNamesExcept(sec, ""))
	entries, err := os.ReadDir(source)
	require.NoError(t, err)
	require.Len(t, entries, 12)
}

func Test_HandOut_NarrowsExistingPlatformAndConsumerDirectories(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(platformDir(root), "grafana")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.Chmod(platformDir(root), 0o755))
	require.NoError(t, os.Chmod(dir, 0o755))
	handOutTo(t, root, exampleSettings, ensure(t, t.TempDir()))
	requireMode(t, platformDir(root), 0o700)
	requireMode(t, dir, 0o700)
}

func refusedHandOut(t *testing.T, file, value string) string {
	t.Helper()
	root := t.TempDir()
	source := filepath.Join(platformDir(root), "source")
	preSeed(t, source, file, value)
	err := install.HandOut(root, exampleSettings, ensure(t, source), func(string, int, int) error { return nil })
	require.Error(t, err)
	require.Contains(t, err.Error(), file)
	require.Contains(t, err.Error(), "._~+/=@%^*!:,-")
	require.NotContains(t, err.Error(), value)
	for name := range handedOut {
		require.NoDirExists(t, filepath.Join(platformDir(root), name))
	}
	require.NoFileExists(t, filepath.Join(root, "stack", ".env"))
	return err.Error()
}

func Test_HandOut_RefusesAnExporterPasswordMyCnfCannotHold(t *testing.T) {
	require.Contains(t, refusedHandOut(t, "exporter_password", "exporter#password"), "my.cnf")
}

func Test_HandOut_RefusesANATSPasswordNATSConfCannotHold(t *testing.T) {
	require.Contains(t, refusedHandOut(t, "nats_password", `nats"password`), "nats.conf")
}

func Test_HandOut_RefusesAGrafanaAdminPasswordTheStackEnvCannotHold(t *testing.T) {
	require.Contains(t, refusedHandOut(t, "grafana_admin_password", "grafana$password"), "stack/.env")
}

func Test_HandOut_CarriesEveryAllowedCharacterThroughTheRenderedFiles(t *testing.T) {
	root, allowed := t.TempDir(), "Az09._~+/=@%^*!:,-"
	source := filepath.Join(platformDir(root), "source")
	for _, file := range []string{"exporter_password", "nats_password", "grafana_admin_password"} {
		preSeed(t, source, file, allowed)
	}
	handOutTo(t, root, exampleSettings, ensure(t, source))
	require.Contains(t, read(t, platformDir(root), "exporter", "my.cnf"), "\npassword="+allowed+"\n")
	parsed, err := conf.Parse(read(t, platformDir(root), "nats", "nats.conf"))
	require.NoError(t, err)
	users := parsed["authorization"].(map[string]any)["users"]
	require.Equal(t, []any{map[string]any{"user": "queued", "password": allowed}}, users)
	env, err := godotenv.Read(filepath.Join(root, "stack", ".env"))
	require.NoError(t, err)
	require.Equal(t, allowed, env["GRAFANA_ADMIN_PASSWORD"])
}
