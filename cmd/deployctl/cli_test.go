package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/klzn-labs/kalzone/internal/deployctl/deploy"
	"github.com/klzn-labs/kalzone/internal/deployctl/state"
	"github.com/stretchr/testify/require"
)

func TestImageTag(t *testing.T) {
	cases := map[string]string{
		"adrianozdp/plateful-backend:abc123": "abc123",
		"registry.local:5000/team/app:v1.2":  "v1.2",
		"registry.local:5000/team/app":       "latest",
		"plain":                              "latest",
	}
	for image, want := range cases {
		if got := imageTag(image); got != want {
			t.Errorf("imageTag(%q) = %q, want %q", image, got, want)
		}
	}
}

func TestResolveImageUsesLiveImageForCurrent(t *testing.T) {
	root := t.TempDir()
	store := state.Store{Dir: filepath.Join(root, "state")}
	if err := store.Save("backend", state.State{Colour: "blue", Image: "img:live"}); err != nil {
		t.Fatal(err)
	}
	image, version, err := resolveImage(options{service: "backend", image: currentImage, root: root})
	if err != nil || image != "img:live" || version != "live" {
		t.Fatalf("got %q %q %v", image, version, err)
	}
}

func TestResolveImageCurrentWithoutStateFails(t *testing.T) {
	if _, _, err := resolveImage(options{service: "backend", image: currentImage, root: t.TempDir()}); err == nil {
		t.Fatal("expected error")
	}
}

func TestResolveImagePrefersExplicitVersion(t *testing.T) {
	_, version, err := resolveImage(options{image: "img:sha", version: "v2"})
	if err != nil || version != "v2" {
		t.Fatalf("got %q %v", version, err)
	}
}

func TestParseDeployRequiresServiceAndImage(t *testing.T) {
	for _, args := range [][]string{{}, {"-service", "backend"}, {"-image", "img:1"}} {
		if _, err := parseDeploy(args); err == nil {
			t.Errorf("parseDeploy(%v) accepted missing flags", args)
		}
	}
	opts, err := parseDeploy([]string{"-service", "backend", "-image", "img:1"})
	if err != nil || opts.strategy != "canary" || opts.root != "/opt/kalzone" {
		t.Fatalf("opts = %+v, err = %v", opts, err)
	}
}

func TestBuildRequestStampsConfigHash(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "config", "backend.env"), "PORT=8080\n")
	writeFile(t, filepath.Join(root, "stack", "deploy", "backend.yml"), "name: backend\nrollout:\n  steps: [50]\n  bake: 1m\n  poll: 5s\n")
	opts := options{service: "backend", image: "img:abc", strategy: "bluegreen", root: root}
	req, err := buildRequest(opts, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(req.Version, "abc+cfg.") || len(req.Version) != len("abc+cfg.")+8 {
		t.Fatalf("version = %q", req.Version)
	}
	if req.SecretsFile != filepath.Join(root, "secrets", "backend.env") || req.Strategy != "bluegreen" {
		t.Fatalf("req = %+v", req)
	}
}

func TestRunRejectsUnknownCommand(t *testing.T) {
	if err := run(context.Background(), []string{"rollback"}); err == nil {
		t.Fatal("expected usage error")
	}
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestExitCodesNameTheFailingStep(t *testing.T) {
	cases := map[deploy.Step]int{deploy.StepStart: 10, deploy.StepSmoke: 11, deploy.StepGate: 12, deploy.StepOther: 13, deploy.StepReady: 14}
	for step, want := range cases {
		if got := exitCode(&deploy.StepError{Step: step, Err: errors.New("x")}); got != want {
			t.Errorf("step %v: exit %d, want %d", step, got, want)
		}
	}
	if got := exitCode(errors.New("bad flag")); got != 13 {
		t.Errorf("plain error: exit %d", got)
	}
}

func TestParseRemoveTakesOnlyAPlainWorkloadName(t *testing.T) {
	opts, err := parseRemove([]string{"-service", "api-dev", "-root", "/srv"})
	if err != nil || opts.service != "api-dev" || opts.root != "/srv" {
		t.Fatalf("opts = %+v, err = %v", opts, err)
	}
	for _, bad := range []string{"", "../secrets/x", "a/b", ".hidden"} {
		if _, err := parseRemove([]string{"-service", bad}); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func Test_ParseDeploy_DefaultsTheRootToOptKalzone(t *testing.T) {
	opts, err := parseDeploy([]string{"-service", "api-dev", "-image", "img:1"})
	require.NoError(t, err)
	require.Equal(t, "/opt/kalzone", opts.root)
	removeOpts, err := parseRemove([]string{"-service", "api-dev"})
	require.NoError(t, err)
	require.Equal(t, "/opt/kalzone", removeOpts.root)
}

func Test_NewRuntime_TakesTheStackNameFromTheEnv(t *testing.T) {
	unset := newRuntime(options{root: "/r"}, map[string]string{})
	require.Equal(t, "kalzone", unset.Project)
	require.Equal(t, "kalzone", unset.Network)
	named := newRuntime(options{root: "/r"}, map[string]string{"STACK_NAME": "plateful"})
	require.Equal(t, "plateful", named.Project)
	require.Equal(t, "plateful", named.Network)
}
