package e2e

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ai-qc-exam/backend/internal/testkit/testdb"
)

func TestMigrations(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	ctx := context.Background()

	tables := []string{"exams", "answer_keys", "scoring_configs", "submissions", "submission_results"}
	for _, table := range tables {
		var exists bool
		err := db.Pool.QueryRow(ctx,
			`select exists (
				select 1 from information_schema.tables
				where table_schema = 'public' and table_name = $1
			)`, table).Scan(&exists)
		require.NoError(t, err)
		require.True(t, exists, "table %s should exist", table)

		var rls bool
		err = db.Pool.QueryRow(ctx,
			`select rowsecurity from pg_tables where schemaname = 'public' and tablename = $1`, table).Scan(&rls)
		require.NoError(t, err)
		require.True(t, rls, "RLS should be enabled on %s", table)
	}

	var bucket string
	err := db.Pool.QueryRow(ctx, `select id from storage.buckets where id = 'exam-images'`).Scan(&bucket)
	require.NoError(t, err)
	require.Equal(t, "exam-images", bucket)

	var uploadUnique bool
	err = db.Pool.QueryRow(ctx,
		`select exists (
			select 1 from pg_constraint
			where conrelid = 'public.submissions'::regclass
			  and contype = 'u'
			  and conname = 'submissions_teacher_id_upload_id_key'
		)`).Scan(&uploadUnique)
	require.NoError(t, err)
	require.True(t, uploadUnique)
}
