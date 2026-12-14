package repo

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func TestNewPoolUsesExecMode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		databaseURL string
	}{
		{
			name:        "overrides cache_statement URL parameter",
			databaseURL: "postgres://localhost:5432/postgres?default_query_exec_mode=cache_statement",
		},
		{
			name:        "defaults to exec without URL parameter",
			databaseURL: "postgres://localhost:5432/postgres",
		},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			pool, err := NewPool(context.Background(), tc.databaseURL)
			require.NoError(t, err)
			t.Cleanup(pool.Close)

			require.Equal(t, pgx.QueryExecModeExec, pool.Config().ConnConfig.DefaultQueryExecMode)
		})
	}
}
