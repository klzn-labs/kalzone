package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const frontend = `name: frontend
port: 80
health_path: /api/health
mem_limit: 256m
entrypoint: websecure
rule: Host(` + "`${APP_HOST}`" + `)
tls: true
rollout:
  steps: [10, 50, 100]
  bake: 2m
  poll: 15s
limits:
  min_requests: 30
  max_error_ratio: 0.01
  max_p95: 1500ms
  latency_slack: 250ms
`

func writeService(t *testing.T, name, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name+".yml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestLoad(t *testing.T) {
	dir := writeService(t, "frontend", frontend)
	svc, err := Load(dir, "frontend", map[string]string{"APP_HOST": "app.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if svc.Rule != "Host(`app.example.com`)" {
		t.Fatalf("rule = %q", svc.Rule)
	}
	policy := svc.Policy()
	if policy.Bake != 2*time.Minute || policy.Poll != 15*time.Second {
		t.Fatalf("policy = %+v", policy)
	}
	if policy.Limits.MaxP95 != 1500*time.Millisecond || policy.Limits.LatencySlack != 250*time.Millisecond {
		t.Fatalf("limits = %+v", policy.Limits)
	}
	if !svc.TLS || svc.Port != 80 || len(svc.Rollout.Steps) != 3 {
		t.Fatalf("service = %+v", svc)
	}
}

func TestLoadRejectsInvalidFiles(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"name mismatch", strings.Replace(frontend, "name: frontend", "name: backend", 1), "declares name"},
		{"missing bake", strings.Replace(frontend, "  bake: 2m\n", "", 1), "rollout.bake"},
		{"missing steps", strings.Replace(frontend, "  steps: [10, 50, 100]\n", "", 1), "rollout.steps"},
		{"bad duration", strings.Replace(frontend, "bake: 2m", "bake: soon", 1), "parse service"},
		{"unknown kind", frontend + "kind: batch\n", "unknown kind"},
		{"worker without command", "name: frontend\nkind: worker\n", "needs a command"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { assertLoadFails(t, tc.body, tc.want) })
	}
}

func assertLoadFails(t *testing.T, body, want string) {
	t.Helper()
	_, err := Load(writeService(t, "frontend", body), "frontend", nil)
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("err = %v, want %q", err, want)
	}
}

func TestLoadMissingFile(t *testing.T) {
	if _, err := Load(t.TempDir(), "nope", nil); err == nil {
		t.Fatal("expected error")
	}
}

const worker = `name: worker
port: 8081
health_path: /ping
mem_limit: 128m
kind: worker
command: ./worker
`

func TestLoadWorkerNeedsNoRollout(t *testing.T) {
	svc, err := Load(writeService(t, "worker", worker), "worker", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !svc.IsWorker() || svc.Command != "./worker" {
		t.Fatalf("service = %+v", svc)
	}
}
