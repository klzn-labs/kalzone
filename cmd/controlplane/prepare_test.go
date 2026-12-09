package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func noOwner(string, int, int) error { return nil }

func envOf(vars map[string]string) func(string) string {
	return func(name string) string { return vars[name] }
}

func prepareIn(t *testing.T, root string, vars map[string]string, args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	vars["KALZONE_ROOT"] = root
	code := runPrepare(args, envOf(vars), noOwner, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func sourceFiles(t *testing.T, root string) map[string]string {
	files := map[string]string{}
	dir := filepath.Join(root, "secrets", "platform", "source")
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		body, readErr := os.ReadFile(path)
		files[path] = string(body)
		return readErr
	})
	require.NoError(t, err)
	return files
}

func Test_RunPrepare_PreparesAnEmptyRoot(t *testing.T) {
	root := t.TempDir()

	code, stdout, stderr := prepareIn(t, root, map[string]string{"KALZONE_DOMAIN": "example.com"})

	require.Equal(t, 0, code, stderr)
	require.Equal(t, "prepared "+root+" for https://kalzone.example.com\n", stdout)
	for _, rel := range []string{"stack/.env", "dynamic/controlplane.yml", "secrets/platform/controlplane/config.yml"} {
		require.FileExists(t, filepath.Join(root, rel))
	}
}

func Test_RunPrepare_IsIdempotent(t *testing.T) {
	root := t.TempDir()
	vars := map[string]string{"KALZONE_DOMAIN": "example.com"}

	prepareIn(t, root, vars)
	first := sourceFiles(t, root)
	code, _, stderr := prepareIn(t, root, vars)

	require.Equal(t, 0, code, stderr)
	require.NotEmpty(t, first)
	require.Equal(t, first, sourceFiles(t, root))
}

func Test_RunPrepare_ExplainsAMissingDomain(t *testing.T) {
	code, _, stderr := prepareIn(t, t.TempDir(), map[string]string{})

	require.Equal(t, 1, code)
	require.Contains(t, stderr, "prepare: ")
	require.Contains(t, stderr, "KALZONE_DOMAIN")
}

func Test_RunPrepare_RefusesArguments(t *testing.T) {
	code, stdout, stderr := prepareIn(t, t.TempDir(), map[string]string{"KALZONE_DOMAIN": "example.com"}, "now")

	require.Equal(t, 2, code)
	require.Empty(t, stdout)
	require.Equal(t, "usage: controlplane prepare\n", stderr)
}
