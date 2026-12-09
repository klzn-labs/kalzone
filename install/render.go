package install

import (
	"bytes"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"text/template"
)

type Owner func(path string, uid, gid int) error

const (
	contactPointsFile  = "grafana/provisioning/alerting/contact-points.yml.tmpl"
	controlplaneRoute  = "dynamic/controlplane.yml.tmpl"
	templateSuffix     = ".tmpl"
	readableByEveryone = 0o644
)

func Render(root string, s Settings, chown Owner) error {
	for _, dir := range []string{"stack", "config", "secrets", "dynamic", "state"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			return err
		}
	}
	return fs.WalkDir(Stack, "stack", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		return renderFile(root, strings.TrimPrefix(name, "stack/"), s, chown)
	})
}

func renderFile(root, rel string, s Settings, chown Owner) error {
	if rel == contactPointsFile && s.AlertWebhook == "" {
		return removeStale(targetPath(root, rel))
	}
	body, err := fs.ReadFile(Stack, path.Join("stack", rel))
	if err != nil {
		return err
	}
	if strings.HasSuffix(rel, templateSuffix) {
		if body, err = execute(rel, body, s); err != nil {
			return err
		}
	}
	target := targetPath(root, rel)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	mode, uid := renderedOwnership(rel)
	return writeOwned(target, body, mode, uid, chown)
}

func renderedOwnership(rel string) (os.FileMode, int) {
	if rel == contactPointsFile {
		return readableByOwner, grafanaUID
	}
	return readableByEveryone, keepOwner
}

func targetPath(root, rel string) string {
	rel = strings.TrimSuffix(rel, templateSuffix)
	if rel == strings.TrimSuffix(controlplaneRoute, templateSuffix) {
		return filepath.Join(root, rel)
	}
	return filepath.Join(root, "stack", rel)
}

func execute(name string, body []byte, data any) ([]byte, error) {
	t, err := template.New(name).Option("missingkey=error").Parse(string(body))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := t.Execute(&out, data); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func removeStale(target string) error {
	if err := os.Remove(target); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
