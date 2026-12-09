package install

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/klzn-labs/kalzone/app/observe/handlers/proxy"
	"github.com/klzn-labs/kalzone/pkg/config"
	"gopkg.in/yaml.v3"
)

const (
	grafanaAdminUser   = "admin"
	allowedPunctuation = "._~+/=@%^*!:,-"
)

var renderable = regexp.MustCompile(`^[A-Za-z0-9._~+/=@%^*!:,-]+$`)

type renderedSecret struct{ source, value, into string }

type handedFiles map[string]string

type consumerSecrets struct {
	dir   string
	uid   int
	files handedFiles
}

type derivedFiles struct{ natsConf, myCnf, keySet, controlplane, consoleURL string }

type controlplaneSettings struct {
	BaseURL        string            `yaml:"base_url"`
	AllowedDomains []string          `yaml:"allowed_domains"`
	DB             dsnSettings       `yaml:"db"`
	Databases      adminDSNSettings  `yaml:"databases"`
	Secrets        keySettings       `yaml:"secrets"`
	Agent          tokenSettings     `yaml:"agent"`
	Queues         tokenSettings     `yaml:"queues"`
	Grafana        grafanaSettings   `yaml:"grafana"`
	Telemetry      telemetrySettings `yaml:"telemetry"`
}

type dsnSettings struct {
	DSN string `yaml:"dsn"`
}

type adminDSNSettings struct {
	AdminDSN string `yaml:"admin_dsn"`
}

type keySettings struct {
	Key string `yaml:"key"`
}

type tokenSettings struct {
	Token string `yaml:"token"`
}

type grafanaSettings struct {
	URL           string `yaml:"url"`
	AdminUser     string `yaml:"admin_user"`
	AdminPassword string `yaml:"admin_password"`
	JWTKey        string `yaml:"jwt_key"`
}

type telemetrySettings struct {
	Key      string `yaml:"key"`
	AllToken string `yaml:"all_token"`
}

func HandOut(root string, s Settings, sec Secrets, chown Owner) error {
	if err := checkRenderable(sec); err != nil {
		return err
	}
	derived, err := deriveFiles(s, sec)
	if err != nil {
		return err
	}
	platform := filepath.Join(root, "secrets", "platform")
	if err := privateDir(platform, keepOwner, nil); err != nil {
		return err
	}
	for _, c := range consumers(sec, derived) {
		if err := handOutTo(filepath.Join(platform, c.dir), c, chown); err != nil {
			return err
		}
	}
	return writeStackEnv(filepath.Join(root, "stack"), s, sec, chown)
}

func checkRenderable(sec Secrets) error {
	for _, r := range []renderedSecret{
		{"exporter_password", sec.Exporter, "my.cnf"},
		{"nats_password", sec.NATS, "nats.conf"},
		{"grafana_admin_password", sec.GrafanaAdmin, "stack/.env"},
	} {
		if !renderable.MatchString(r.value) {
			return fmt.Errorf("%s cannot go into %s: it may hold only letters, digits and %s", r.source, r.into, allowedPunctuation)
		}
	}
	return nil
}

func consumers(sec Secrets, derived derivedFiles) []consumerSecrets {
	return []consumerSecrets{
		{"mysql", mysqlUID, handedFiles{"root_password": sec.MySQLRoot}},
		{"init", rootUID, handedFiles{
			"root_password": sec.MySQLRoot, "platform_db_password": sec.PlatformDB,
			"provisioner_password": sec.Provisioner, "exporter_password": sec.Exporter,
		}},
		{"exporter", exporterUID, handedFiles{"my.cnf": derived.myCnf}},
		{"nats", rootUID, handedFiles{"nats.conf": derived.natsConf}},
		{"grafana", grafanaUID, handedFiles{
			"admin_password": sec.GrafanaAdmin, "telemetry_all_token": sec.TelemetryAllToken,
			"jwt-keys.json": derived.keySet,
		}},
		{"controlplane", controlplaneUID, handedFiles{"config.yml": derived.controlplane}},
		{"agent", rootUID, handedFiles{"token": sec.AgentToken, "console_url": derived.consoleURL}},
		{"queued", queuedUID, handedFiles{"token": sec.QueuesToken, "nats_password": sec.NATS}},
	}
}

func handOutTo(dir string, c consumerSecrets, chown Owner) error {
	if err := privateDir(dir, c.uid, chown); err != nil {
		return err
	}
	for name, body := range c.files {
		if err := writeOwned(filepath.Join(dir, name), []byte(body), readableByOwner, c.uid, chown); err != nil {
			return err
		}
	}
	return nil
}

func deriveFiles(s Settings, sec Secrets) (derivedFiles, error) {
	var d derivedFiles
	var err error
	if d.natsConf, err = fromSecretTemplate("nats.conf", sec); err != nil {
		return d, err
	}
	if d.myCnf, err = fromSecretTemplate("my.cnf", sec); err != nil {
		return d, err
	}
	if d.keySet, err = grafanaKeySet(sec.GrafanaJWTKey); err != nil {
		return d, err
	}
	d.consoleURL = s.BaseURL()
	d.controlplane, err = controlplaneConfig(s, sec)
	return d, err
}

func fromSecretTemplate(name string, sec Secrets) (string, error) {
	body, err := fs.ReadFile(SecretTemplates, path.Join("secrets", name+templateSuffix))
	if err != nil {
		return "", err
	}
	out, err := execute(name, body, sec)
	return string(out), err
}

func grafanaKeySet(jwtKey string) (string, error) {
	signer, err := proxy.NewSigner(config.Config{Grafana: config.Grafana{JWTKey: jwtKey}})
	if err != nil {
		return "", err
	}
	if !signer.Enabled() {
		return "", errors.New("grafana_jwt_key is empty")
	}
	raw, err := json.Marshal(signer.KeySet())
	return string(raw), err
}

func controlplaneConfig(s Settings, sec Secrets) (string, error) {
	raw, err := yaml.Marshal(controlplaneSettings{
		BaseURL:        s.BaseURL(),
		AllowedDomains: []string{s.Domain},
		DB:             dsnSettings{DSN: "platform:" + sec.PlatformDB + "@tcp(mysql:3306)/platform"},
		Databases:      adminDSNSettings{AdminDSN: "kalzone_provisioner:" + sec.Provisioner + "@tcp(mysql:3306)/"},
		Secrets:        keySettings{Key: sec.SecretsKey},
		Agent:          tokenSettings{Token: sec.AgentToken},
		Queues:         tokenSettings{Token: sec.QueuesToken},
		Grafana: grafanaSettings{
			URL: "http://grafana:3000/grafana", AdminUser: grafanaAdminUser,
			AdminPassword: sec.GrafanaAdmin, JWTKey: sec.GrafanaJWTKey,
		},
		Telemetry: telemetrySettings{Key: sec.TelemetryKey, AllToken: sec.TelemetryAllToken},
	})
	return string(raw), err
}

func writeStackEnv(dir string, s Settings, sec Secrets, chown Owner) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	env := strings.Join([]string{
		"GRAFANA_URL=http://127.0.0.1:3000/grafana",
		"GRAFANA_ADMIN_USER=" + grafanaAdminUser,
		"GRAFANA_ADMIN_PASSWORD=" + sec.GrafanaAdmin,
		"DOMAIN=" + s.Domain,
		"PLATFORM_HOST=" + s.Host,
		"STACK_NAME=kalzone",
	}, "\n") + "\n"
	return writeOwned(filepath.Join(dir, ".env"), []byte(env), privateFileMode, rootUID, chown)
}
