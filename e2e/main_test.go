package e2e

import (
	"os"
	"testing"

	"github.com/ai-qc-exam/backend/internal/testkit/testdb"
)

func TestMain(m *testing.M) {
	os.Exit(testdb.RunMain(m))
}
