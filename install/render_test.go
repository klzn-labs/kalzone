package install_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/klzn-labs/kalzone/install"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

type chownCall struct {
	path     string
	uid, gid int
}

func renderWith(t *testing.T, s install.Settings) (string, []chownCall) {
	t.Helper()
	root := t.TempDir()
	var calls []chownCall
	err := install.Render(root, s, func(path string, uid, gid int) error {
		calls = append(calls, chownCall{path, uid, gid})
		return nil
	})
	require.NoError(t, err)
	return root, calls
}

func read(t *testing.T, parts ...string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(parts...))
	require.NoError(t, err)
	return string(raw)
}

func Test_Render_WritesTheConsoleRoute(t *testing.T) {
	root, _ := renderWith(t, install.Settings{Domain: "example.com", Host: "kalzone.example.com", HTTPS: true})
	route := read(t, root, "dynamic", "controlplane.yml")
	require.Contains(t, route, "Host(`kalzone.example.com`) && !Path(`/metrics`)")
	require.Contains(t, route, "entryPoints: [websecure]")
	require.Contains(t, route, "certResolver: le")
	require.Contains(t, route, "http://controlplane:8080")
}

func Test_Render_WritesTheConsoleRouteOnPlainHTTP(t *testing.T) {
	root, _ := renderWith(t, install.Settings{Domain: "example.com", Host: "kalzone.example.com"})
	route := read(t, root, "dynamic", "controlplane.yml")
	require.Contains(t, route, "entryPoints: [web]")
	require.NotContains(t, route, "tls")
}

func Test_Render_WritesTraefikWithACMEWhenHTTPSIsOn(t *testing.T) {
	root, _ := renderWith(t, install.Settings{Host: "h.example.com", HTTPS: true, ACMEEmail: "ops@example.com"})
	traefik := read(t, root, "stack", "traefik", "traefik.yml")
	require.Contains(t, traefik, "certificatesResolvers")
	require.Contains(t, traefik, "email: ops@example.com")
	require.Contains(t, traefik, "to: websecure")
	require.Contains(t, traefik, "otel-collector:4317")
	require.Contains(t, traefik, ":8083")
}

func Test_Render_LeavesTheACMEEmailOutWhenUnset(t *testing.T) {
	root, _ := renderWith(t, install.Settings{Host: "h.example.com", HTTPS: true})
	require.NotContains(t, read(t, root, "stack", "traefik", "traefik.yml"), "email")
}

func Test_Render_WritesTraefikWithoutACMEWhenHTTPSIsOff(t *testing.T) {
	root, _ := renderWith(t, install.Settings{Host: "h.example.com"})
	traefik := read(t, root, "stack", "traefik", "traefik.yml")
	require.NotContains(t, traefik, "certificatesResolvers")
	require.NotContains(t, traefik, "redirections")
	require.NotContains(t, traefik, "websecure")
}

func Test_Render_WritesGrafanaRootURL(t *testing.T) {
	root, _ := renderWith(t, install.Settings{Host: "kalzone.example.com", HTTPS: true})
	ini := read(t, root, "stack", "grafana", "grafana.ini")
	require.Contains(t, ini, "root_url = https://kalzone.example.com/grafana/")
	require.Contains(t, ini, "serve_from_sub_path = true")
}

func Test_Render_LeavesContactPointsOutWithoutAWebhook(t *testing.T) {
	root, calls := renderWith(t, install.Settings{Host: "h.example.com"})
	require.NoFileExists(t, filepath.Join(root, "stack", "grafana", "provisioning", "alerting", "contact-points.yml"))
	require.Empty(t, calls)
}

func Test_Render_WritesContactPointsForGrafanaWithAWebhook(t *testing.T) {
	root, calls := renderWith(t, install.Settings{Host: "h.example.com", AlertWebhook: "https://hook.example/x"})
	file := filepath.Join(root, "stack", "grafana", "provisioning", "alerting", "contact-points.yml")
	info, err := os.Stat(file)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o400), info.Mode().Perm())
	require.Len(t, calls, 1)
	require.Equal(t, filepath.Dir(file), filepath.Dir(calls[0].path))
	require.Equal(t, 472, calls[0].uid)
	body := read(t, file)
	require.Contains(t, body, "https://hook.example/x")
	require.Contains(t, body, `{{ template "kalzone.rollback.title" . }}`)
	require.NotContains(t, body, "signups")
}

func Test_Render_RemovesStaleContactPointsWhenTheWebhookIsRemoved(t *testing.T) {
	root := t.TempDir()
	noChown := func(string, int, int) error { return nil }
	file := filepath.Join(root, "stack", "grafana", "provisioning", "alerting", "contact-points.yml")
	require.NoError(t, install.Render(root, install.Settings{Host: "h.example.com", AlertWebhook: "https://hook.example/x"}, noChown))
	require.FileExists(t, file)
	require.NoError(t, install.Render(root, install.Settings{Host: "h.example.com"}, noChown))
	require.NoFileExists(t, file)
}

func Test_Render_ReplacesContactPointsOverAnExistingReadOnlyFile(t *testing.T) {
	root := t.TempDir()
	noChown := func(string, int, int) error { return nil }
	file := filepath.Join(root, "stack", "grafana", "provisioning", "alerting", "contact-points.yml")
	require.NoError(t, install.Render(root, install.Settings{Host: "h.example.com", AlertWebhook: "https://hook.example/one"}, noChown))
	require.NoError(t, install.Render(root, install.Settings{Host: "h.example.com", AlertWebhook: "https://hook.example/two"}, noChown))
	info, err := os.Stat(file)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o400), info.Mode().Perm())
	require.Contains(t, read(t, file), "https://hook.example/two")
	require.NotContains(t, read(t, file), "https://hook.example/one")
}

func Test_Render_CopiesEveryStackFile(t *testing.T) {
	root, _ := renderWith(t, install.Settings{Domain: "example.com", Host: "kalzone.example.com", HTTPS: true})
	err := fs.WalkDir(install.Stack, "stack", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || strings.HasSuffix(name, ".tmpl") {
			return err
		}
		want, err := fs.ReadFile(install.Stack, name)
		require.NoError(t, err)
		require.Equal(t, string(want), read(t, root, name))
		return nil
	})
	require.NoError(t, err)
}

func Test_Render_LeavesNoTemplateNameOrPlatefulBehind(t *testing.T) {
	root, _ := renderWith(t, install.Settings{Domain: "example.com", Host: "kalzone.example.com", HTTPS: true, AlertWebhook: "https://hook.example/x"})
	for _, dir := range []string{"stack", "dynamic"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(name string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			require.NotContains(t, name, ".tmpl")
			require.NotContains(t, strings.ToLower(read(t, name)), "plateful", name)
			return nil
		})
		require.NoError(t, err)
	}
}

func Test_Render_CreatesTheRootLayout(t *testing.T) {
	root, _ := renderWith(t, install.Settings{Host: "h.example.com"})
	for _, dir := range []string{"stack", "config", "secrets", "dynamic", "state"} {
		require.DirExists(t, filepath.Join(root, dir))
	}
}

func Test_Stack_AppComposeFilesHaveNoHealthCheck(t *testing.T) {
	for _, name := range []string{"compose.app.yml", "compose.worker.yml"} {
		raw, err := fs.ReadFile(install.Stack, "stack/"+name)
		require.NoError(t, err)
		require.NotContains(t, string(raw), "healthcheck", name)
	}
}

var tracingFiles = [][]string{
	{"stack", "otel-collector", "config.yml"},
	{"stack", "prometheus", "prometheus.yml"},
	{"stack", "grafana", "provisioning", "datasources", "datasources.yml"},
}

func requireValidYAML(t *testing.T, root string) {
	t.Helper()
	for _, file := range tracingFiles {
		var out map[string]any
		path := append([]string{root}, file...)
		require.NoError(t, yaml.Unmarshal([]byte(read(t, path...)), &out), file[len(file)-1])
	}
}

func Test_Render_LeavesTempoOutWithoutTracing(t *testing.T) {
	root, _ := renderWith(t, install.Settings{Host: "h.example.com"})
	requireValidYAML(t, root)
	collector := read(t, root, "stack", "otel-collector", "config.yml")
	require.NotContains(t, collector, "tempo")
	require.Contains(t, collector, "exporters: [spanmetrics]")
	require.NotContains(t, read(t, root, "stack", "prometheus", "prometheus.yml"), "tempo:3200")
	datasources := read(t, root, "stack", "grafana", "provisioning", "datasources", "datasources.yml")
	require.NotContains(t, datasources, "http://tempo:3200")
	require.Contains(t, datasources, "deleteDatasources")
}

func Test_Render_SendsTracesToTempoWithTracing(t *testing.T) {
	root, _ := renderWith(t, install.Settings{Host: "h.example.com", Tracing: true})
	requireValidYAML(t, root)
	collector := read(t, root, "stack", "otel-collector", "config.yml")
	require.Contains(t, collector, "exporters: [otlp/tempo, spanmetrics]")
	require.Contains(t, collector, "endpoint: tempo:4317")
	require.Contains(t, read(t, root, "stack", "prometheus", "prometheus.yml"), "tempo:3200")
	datasources := read(t, root, "stack", "grafana", "provisioning", "datasources", "datasources.yml")
	require.Contains(t, datasources, "http://tempo:3200")
	require.NotContains(t, datasources, "deleteDatasources")
}
