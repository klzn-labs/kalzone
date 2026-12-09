package runtime

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/klzn-labs/kalzone/internal/deployctl/service"
	"github.com/stretchr/testify/require"
)

func TestReleaseEnvFeedsComposeFile(t *testing.T) {
	r := Release{
		Service:     service.Service{Name: "backend", Port: 8080, HealthPath: "/ping", MemLimit: "256m"},
		Colour:      "green",
		Image:       "img:abc",
		Version:     "abc+cfg.1",
		ConfigFile:  "/opt/plateful/config/backend.env",
		SecretsFile: "/opt/plateful/secrets/backend.env",
	}
	env := r.env()
	for _, want := range []string{"SERVICE=backend", "COLOUR=green", "IMAGE=img:abc", "PORT=8080", "HEALTH_PATH=/ping", "MEM_LIMIT=256m", "CONFIG_FILE=/opt/plateful/config/backend.env", "SECRETS_FILE=/opt/plateful/secrets/backend.env", "VERSION=abc+cfg.1"} {
		if !slices.Contains(env, want) {
			t.Fatalf("env %v missing %s", env, want)
		}
	}
}

func TestWorkersUseTheWorkerComposeFile(t *testing.T) {
	c := Compose{File: "app.yml", WorkerFile: "worker.yml"}
	if got := c.fileFor(service.Service{Kind: service.Worker}); got != "worker.yml" {
		t.Fatalf("worker file = %q", got)
	}
	if got := c.fileFor(service.Service{}); got != "app.yml" {
		t.Fatalf("app file = %q", got)
	}
}

func TestReleaseEnvCarriesTheWorkerCommand(t *testing.T) {
	r := Release{Service: service.Service{Name: "worker", Kind: service.Worker, Command: "./worker"}}
	if !slices.Contains(r.env(), "COMMAND=./worker") {
		t.Fatalf("env %v missing COMMAND", r.env())
	}
}

func fakeDocker(t *testing.T, stdout string) string {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "args")
	script := "#!/bin/sh\necho \"$@\" >> " + log + "\necho '" + stdout + "'\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o755))
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	return log
}

func Test_Up_NamesTheProjectAfterTheStack(t *testing.T) {
	log := fakeDocker(t, "")
	c := Compose{File: "app.yml", Project: "kalzone", Out: io.Discard}
	r := Release{Service: service.Service{Name: "api-dev"}, Colour: "blue"}
	require.NoError(t, c.Start(context.Background(), r))
	args, err := os.ReadFile(log)
	require.NoError(t, err)
	require.Contains(t, string(args), "-p kalzone-api-dev-blue")
}

func Test_Address_ReadsTheStackNetwork(t *testing.T) {
	log := fakeDocker(t, "10.0.0.7")
	c := Compose{Network: "kalzone", Out: io.Discard}
	ip, err := c.Address(context.Background(), "api-dev-blue")
	require.NoError(t, err)
	require.Equal(t, "10.0.0.7", ip)
	args, err := os.ReadFile(log)
	require.NoError(t, err)
	require.Contains(t, string(args), `Networks "kalzone"`)
}
