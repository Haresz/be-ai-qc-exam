package repo

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func TestNewPoolUsesExecMode(t *testing.T) {
	t.Parallel()

	pool, err := NewPool(context.Background(), "postgres://user:pass@localhost:5432/postgres?default_query_exec_mode=cache_statement")
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	require.Equal(t, pgx.QueryExecModeExec, pool.Config().ConnConfig.DefaultQueryExecMode)
}
