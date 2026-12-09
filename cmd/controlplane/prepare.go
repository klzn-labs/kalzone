package main

import (
	"fmt"
	"io"
	"path/filepath"

	"github.com/klzn-labs/kalzone/install"
)

const (
	prepareCommand     = "prepare"
	defaultKalzoneRoot = "/opt/kalzone"
)

func runPrepare(args []string, getenv func(string) string, chown install.Owner, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		fmt.Fprintln(stderr, "usage: controlplane "+prepareCommand)
		return 2
	}
	root := rootFrom(getenv)
	settings, err := install.SettingsFromEnv(getenv)
	if err == nil {
		err = prepareRoot(root, settings, chown)
	}
	if err != nil {
		fmt.Fprintf(stderr, "prepare: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "prepared %s for %s\n", root, settings.BaseURL())
	return 0
}

func rootFrom(getenv func(string) string) string {
	if root := getenv("KALZONE_ROOT"); root != "" {
		return root
	}
	return defaultKalzoneRoot
}

func prepareRoot(root string, settings install.Settings, chown install.Owner) error {
	if err := install.Render(root, settings, chown); err != nil {
		return err
	}
	secrets, err := install.EnsureSecrets(filepath.Join(root, "secrets", "platform", "source"))
	if err != nil {
		return err
	}
	return install.HandOut(root, settings, secrets, chown)
}
