package envfile_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/klzn-labs/kalzone/internal/envfile"
	"github.com/stretchr/testify/require"
)

func fileWith(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "value")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func Test_Get_PrefersTheVariable(t *testing.T) {
	t.Setenv("X", "a")
	t.Setenv("X_FILE", fileWith(t, "b"))

	value, err := envfile.Get("X")

	require.NoError(t, err)
	require.Equal(t, "a", value)
}

func Test_Get_ReadsTheFileWithoutItsTrailingNewline(t *testing.T) {
	t.Setenv("X_FILE", fileWith(t, "secret\n"))

	value, err := envfile.Get("X")

	require.NoError(t, err)
	require.Equal(t, "secret", value)
}

func Test_Get_IsEmptyWhenNeitherIsSet(t *testing.T) {
	value, err := envfile.Get("X")

	require.NoError(t, err)
	require.Empty(t, value)
}

func Test_Get_FailsWhenTheFileIsMissing(t *testing.T) {
	t.Setenv("X_FILE", filepath.Join(t.TempDir(), "missing"))

	_, err := envfile.Get("X")

	require.ErrorContains(t, err, "X_FILE")
}
