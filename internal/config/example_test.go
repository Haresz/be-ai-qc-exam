package config

import (
	"bufio"
	"bytes"
	"os"
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"
)

var exampleAssignment = regexp.MustCompile(`^\s*#?\s*([A-Z][A-Z0-9_]*)\s*=`)

func TestExampleEnvNamesAreKnown(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile("../../.env.example")
	require.NoError(t, err)
	require.NotContains(t, string(raw), "SUPABASE_SERVICE_KEY")

	scanner := bufio.NewScanner(bytes.NewReader(raw))
	for scanner.Scan() {
		match := exampleAssignment.FindStringSubmatch(scanner.Text())
		if match == nil {
			continue
		}
		_, known := findSpec(match[1])
		require.True(t, known, "unknown variable in .env.example: %s", match[1])
	}
	require.NoError(t, scanner.Err())
}
