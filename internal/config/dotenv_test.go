package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func writeDotEnv(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), ".env")
	require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
	return path
}

func unsetAfter(t *testing.T, key string) {
	t.Helper()
	require.NoError(t, os.Unsetenv(key))
	t.Cleanup(func() { _ = os.Unsetenv(key) })
}

func TestLoadDotEnvMissingIgnored(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.env")
	require.NoError(t, LoadDotEnv(path))
}

func TestLoadDotEnvCRLF(t *testing.T) {
	const key = "AIQC_TEST_CRLF"
	unsetAfter(t, key)

	path := writeDotEnv(t, key+"=from-crlf\r\nSECOND=value\r\n")
	require.NoError(t, LoadDotEnv(path))
	require.Equal(t, "from-crlf", os.Getenv(key))
}

func TestLoadDotEnvBOM(t *testing.T) {
	const key = "AIQC_TEST_BOM"
	unsetAfter(t, key)

	path := writeDotEnv(t, "\xef\xbb\xbf"+key+"=from-bom\n")
	require.NoError(t, LoadDotEnv(path))
	require.Equal(t, "from-bom", os.Getenv(key))
}

func TestLoadDotEnvDoesNotOverride(t *testing.T) {
	const key = "AIQC_TEST_KEEP"
	t.Setenv(key, "existing")

	path := writeDotEnv(t, key+"=from-file\n")
	require.NoError(t, LoadDotEnv(path))
	require.Equal(t, "existing", os.Getenv(key))
}
