// Package testdb provisions disposable Postgres databases for e2e tests.
package testdb

import (
	"context"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/ai-qc-exam/backend/supabase"
)

const templateDB = "aiqc_template"

var (
	manager     *Manager
	unavailable bool
)

// DB is a disposable database with a live pool.
type DB struct {
	Pool *pgxpool.Pool
	URL  string
}

// RunMain starts the shared Postgres container, runs the tests, and cleans up.
// Call it from TestMain in an e2e package.
//
// Set TEST_DATABASE_URL to use an existing Postgres instead of Docker. The
// database must allow CREATE DATABASE and the template database is disposable.
func RunMain(m *testing.M) int {
	ctx := context.Background()

	var (
		mgr *Manager
		err error
	)
	if external := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL")); external != "" {
		mgr, err = startExternal(ctx, external)
	} else if dockerAvailable() {
		mgr, err = startContainer(ctx)
	} else {
		if os.Getenv("REQUIRE_E2E") == "1" {
			fmt.Fprintln(os.Stderr, "testdb: Docker or TEST_DATABASE_URL is required (REQUIRE_E2E=1)")
			return 1
		}
		unavailable = true
		fmt.Fprintln(os.Stderr, "testdb: Docker unavailable; e2e tests will be skipped (set TEST_DATABASE_URL or REQUIRE_E2E=1)")
		return m.Run()
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "testdb: start: %v\n", err)
		return 1
	}
	manager = mgr

	code := m.Run()

	if err := mgr.Close(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "testdb: close: %v\n", err)
	}
	return code
}

// New creates a fresh database cloned from the migrated template.
func New(t *testing.T) *DB {
	t.Helper()

	if unavailable {
		t.Skip("Docker/Postgres unavailable; skipping e2e test")
	}
	if manager == nil {
		t.Fatal("testdb.New called without testdb.RunMain in TestMain")
	}

	ctx := context.Background()
	name := "test_" + strings.ReplaceAll(uuid.NewString(), "-", "")

	admin, err := pgx.Connect(ctx, manager.adminURL)
	if err != nil {
		t.Fatalf("connect admin database: %v", err)
	}
	if _, err := admin.Exec(ctx, "create database "+pgx.Identifier{name}.Sanitize()+" template "+pgx.Identifier{templateDB}.Sanitize()); err != nil {
		_ = admin.Close(ctx)
		t.Fatalf("create test database: %v", err)
	}
	if err := admin.Close(ctx); err != nil {
		t.Fatalf("close admin connection: %v", err)
	}

	databaseURL := withDatabase(manager.baseURL, name)
	poolCfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		t.Fatalf("parse pool config: %v", err)
	}
	// Keep in sync with repo.NewPool: pooled connections need unnamed
	// statements because Supabase's transaction pooler cannot keep prepared
	// statements on a stable backend.
	poolCfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		t.Fatalf("create pool: %v", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		t.Fatalf("ping test database: %v", err)
	}

	t.Cleanup(func() {
		pool.Close()
		dropCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		admin, err := pgx.Connect(dropCtx, manager.adminURL)
		if err != nil {
			return
		}
		_, _ = admin.Exec(dropCtx, "drop database if exists "+pgx.Identifier{name}.Sanitize()+" with (force)")
		_ = admin.Close(dropCtx)
	})

	return &DB{Pool: pool, URL: databaseURL}
}

// Manager owns the shared container and template database.
type Manager struct {
	container testcontainers.Container
	adminURL  string
	baseURL   *url.URL
}

func startContainer(ctx context.Context) (*Manager, error) {
	container, err := postgres.Run(ctx, "postgres:16-alpine",
		postgres.WithDatabase("postgres"),
		postgres.WithUsername("postgres"),
		postgres.WithPassword("postgres"),
	)
	if err != nil {
		return nil, fmt.Errorf("run postgres container: %w", err)
	}

	connString, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		_ = container.Terminate(ctx)
		return nil, fmt.Errorf("postgres connection string: %w", err)
	}

	mgr, err := prepare(ctx, connString)
	if err != nil {
		_ = container.Terminate(ctx)
		return nil, err
	}
	mgr.container = container
	return mgr, nil
}

func startExternal(ctx context.Context, connString string) (*Manager, error) {
	return prepare(ctx, connString)
}

func prepare(ctx context.Context, connString string) (*Manager, error) {
	baseURL, err := url.Parse(connString)
	if err != nil {
		return nil, fmt.Errorf("parse postgres url: %w", err)
	}

	admin, err := pgx.Connect(ctx, connString)
	if err != nil {
		return nil, fmt.Errorf("connect admin: %w", err)
	}
	defer func() { _ = admin.Close(ctx) }()

	if _, err := admin.Exec(ctx, "drop database if exists "+pgx.Identifier{templateDB}.Sanitize()+" with (force)"); err != nil {
		return nil, fmt.Errorf("drop stale template database: %w", err)
	}
	if _, err := admin.Exec(ctx, "create database "+pgx.Identifier{templateDB}.Sanitize()); err != nil {
		return nil, fmt.Errorf("create template database: %w", err)
	}

	templateURL := withDatabase(baseURL, templateDB)
	templateConn, err := connectSimpleProtocol(ctx, templateURL)
	if err != nil {
		return nil, fmt.Errorf("connect template database: %w", err)
	}
	defer func() { _ = templateConn.Close(ctx) }()

	if err := applySupabaseShim(ctx, templateConn); err != nil {
		return nil, err
	}
	if err := applyMigrations(ctx, templateConn); err != nil {
		return nil, err
	}

	return &Manager{adminURL: connString, baseURL: baseURL}, nil
}

// Close terminates the shared container.
func (m *Manager) Close(ctx context.Context) error {
	if m == nil || m.container == nil {
		return nil
	}
	return m.container.Terminate(ctx)
}

func dockerAvailable() bool {
	if _, err := exec.LookPath("docker"); err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "docker", "info").Run() == nil
}

func withDatabase(base *url.URL, name string) string {
	copied := *base
	copied.Path = path.Join("/", name)
	return copied.String()
}

func connectSimpleProtocol(ctx context.Context, databaseURL string) (*pgx.Conn, error) {
	cfg, err := pgx.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse database config: %w", err)
	}
	cfg.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connect with simple protocol: %w", err)
	}
	return conn, nil
}

// applySupabaseShim creates the Supabase-owned objects the real migration
// references. It exists only in tests; production Supabase provides them.
func applySupabaseShim(ctx context.Context, conn *pgx.Conn) error {
	const shim = `
do $$
begin
  if not exists (select 1 from pg_roles where rolname = 'authenticated') then
    create role authenticated nologin;
  end if;
end
$$;
create schema auth;
create table auth.users (id uuid primary key);
create or replace function auth.uid() returns uuid
language sql stable
as $$ select nullif(current_setting('request.jwt.claim.sub', true), '')::uuid $$;

create schema storage;
create table storage.buckets (
  id text primary key,
  name text not null,
  public boolean not null default false,
  file_size_limit bigint,
  allowed_mime_types text[]
);
create table storage.objects (
  id uuid primary key default gen_random_uuid(),
  bucket_id text not null,
  name text not null
);
create or replace function storage.foldername(text) returns text[]
language sql immutable
as $$ select string_to_array($1, '/') $$;
`
	if _, err := conn.Exec(ctx, shim); err != nil {
		return fmt.Errorf("apply supabase shim: %w", err)
	}
	return nil
}

func applyMigrations(ctx context.Context, conn *pgx.Conn) error {
	names, err := fs.Glob(supabase.Migrations, "migrations/*.sql")
	if err != nil {
		return fmt.Errorf("list migrations: %w", err)
	}
	sort.Strings(names)
	if len(names) == 0 {
		return fmt.Errorf("no migrations found")
	}

	for _, name := range names {
		body, err := fs.ReadFile(supabase.Migrations, name)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", name, err)
		}
		if _, err := conn.Exec(ctx, string(body)); err != nil {
			return fmt.Errorf("apply migration %s: %w", name, err)
		}
	}
	return nil
}
