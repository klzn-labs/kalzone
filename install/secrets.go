package install

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

type Secrets struct {
	MySQLRoot, PlatformDB, Provisioner, Exporter, NATS, SecretsKey, GrafanaAdmin, GrafanaJWTKey, AgentToken, QueuesToken, TelemetryKey, TelemetryAllToken string
}

type secretField struct {
	file     string
	value    *string
	generate func() (string, error)
}

func (s *Secrets) fields() []secretField {
	return []secretField{
		{"mysql_root_password", &s.MySQLRoot, newToken},
		{"platform_db_password", &s.PlatformDB, newToken},
		{"provisioner_password", &s.Provisioner, newToken},
		{"exporter_password", &s.Exporter, newToken},
		{"nats_password", &s.NATS, newToken},
		{"secrets_key", &s.SecretsKey, newSecretsKey},
		{"grafana_admin_password", &s.GrafanaAdmin, newToken},
		{"grafana_jwt_key", &s.GrafanaJWTKey, newGrafanaJWTKey},
		{"agent_token", &s.AgentToken, newToken},
		{"queues_token", &s.QueuesToken, newToken},
		{"telemetry_key", &s.TelemetryKey, newToken},
		{"telemetry_all_token", &s.TelemetryAllToken, newToken},
	}
}

func EnsureSecrets(dir string) (Secrets, error) {
	for _, private := range []string{filepath.Dir(dir), dir} {
		if err := privateDir(private, keepOwner, nil); err != nil {
			return Secrets{}, err
		}
	}
	var sec Secrets
	for _, field := range sec.fields() {
		value, err := ensureSecret(filepath.Join(dir, field.file), field.generate)
		if err != nil {
			return Secrets{}, err
		}
		*field.value = value
	}
	return sec, nil
}

func ensureSecret(path string, generate func() (string, error)) (string, error) {
	existing, err := readSecret(path)
	if err != nil || existing != "" {
		return existing, err
	}
	value, err := generate()
	if err != nil {
		return "", err
	}
	if err := writeOwned(path, []byte(value), privateFileMode, keepOwner, nil); err != nil {
		return "", err
	}
	return value, nil
}

func readSecret(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(raw)), nil
}

func newToken() (string, error) {
	raw, err := randomBytes()
	return base64.RawURLEncoding.EncodeToString(raw), err
}

func newSecretsKey() (string, error) {
	raw, err := randomBytes()
	return base64.StdEncoding.EncodeToString(raw), err
}

func randomBytes() ([]byte, error) {
	raw := make([]byte, 32)
	_, err := rand.Read(raw)
	return raw, err
}

func newGrafanaJWTKey() (string, error) {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", err
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return "", err
	}
	block := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	return base64.StdEncoding.EncodeToString(block), nil
}
