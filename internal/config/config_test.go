package config

import (
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

//nolint:gosec // test fixtures, not real credentials
func validEnv() map[string]string {
	return map[string]string{
		"DATABASE_URL":         "postgres://user:pass@localhost:5432/postgres",
		"SUPABASE_URL":         "https://example.supabase.co",
		"SUPABASE_JWT_SECRET":  "super-secret",
		"SUPABASE_SERVICE_KEY": "service-key",
		"GEMINI_API_KEY":       "gemini-key",
		"GEMINI_MODEL":         "gemini-test",
		"ALLOWED_ORIGIN":       "http://localhost:5173",
	}
}

func lookupFrom(env map[string]string) Lookup {
	return func(key string) (string, bool) {
		value, ok := env[key]
		return value, ok
	}
}

func TestLoadDefaults(t *testing.T) {
	t.Parallel()

	cfg, err := Load(lookupFrom(validEnv()))
	require.NoError(t, err)

	require.Equal(t, 8080, cfg.Port)
	require.Equal(t, 2, cfg.AIConcurrency)
	require.Equal(t, ThinkingLow, cfg.GeminiThinkingLevel)
	require.Equal(t, slog.LevelInfo, cfg.LogLevel)
	require.Equal(t, AuthModeHS256, cfg.AuthMode)
	require.Equal(t, "https://example.supabase.co/auth/v1", cfg.SupabaseIssuer())
}

func TestLoadJWKSMode(t *testing.T) {
	t.Parallel()

	env := validEnv()
	delete(env, "SUPABASE_JWT_SECRET")
	env["SUPABASE_JWKS_URL"] = "https://example.supabase.co/auth/v1/.well-known/jwks.json"

	cfg, err := Load(lookupFrom(env))
	require.NoError(t, err)
	require.Equal(t, AuthModeJWKS, cfg.AuthMode)
}

func TestLoadRejectsBothAuthModes(t *testing.T) {
	t.Parallel()

	env := validEnv()
	env["SUPABASE_JWKS_URL"] = "https://example.supabase.co/auth/v1/.well-known/jwks.json"

	_, err := Load(lookupFrom(env))
	require.Error(t, err)
	require.Contains(t, err.Error(), "exactly one")
}

func TestLoadRejectsMissingAuthMode(t *testing.T) {
	t.Parallel()

	env := validEnv()
	delete(env, "SUPABASE_JWT_SECRET")

	_, err := Load(lookupFrom(env))
	require.Error(t, err)
	require.Contains(t, err.Error(), "SUPABASE_JWKS_URL or SUPABASE_JWT_SECRET")
}

func TestLoadReportsAllMissingRequiredFields(t *testing.T) {
	t.Parallel()

	_, err := Load(lookupFrom(map[string]string{}))
	require.Error(t, err)
	for _, field := range []string{
		"DATABASE_URL", "SUPABASE_URL", "SUPABASE_SERVICE_KEY",
		"GEMINI_API_KEY", "GEMINI_MODEL", "ALLOWED_ORIGIN",
	} {
		require.True(t, strings.Contains(err.Error(), field), "error should mention %s: %v", field, err)
	}
}

func TestLoadRejectsBadValues(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		mutate  func(map[string]string)
		wantErr string
	}{
		{"bad port", func(e map[string]string) { e["PORT"] = "nope" }, "PORT"},
		{"port range", func(e map[string]string) { e["PORT"] = "70000" }, "PORT"},
		{"bad concurrency", func(e map[string]string) { e["AI_CONCURRENCY"] = "0" }, "AI_CONCURRENCY"},
		{"bad database url", func(e map[string]string) { e["DATABASE_URL"] = "mysql://x" }, "DATABASE_URL"},
		{"bad supabase url", func(e map[string]string) { e["SUPABASE_URL"] = "not-a-url" }, "SUPABASE_URL"},
		{"bad origin", func(e map[string]string) { e["ALLOWED_ORIGIN"] = "localhost" }, "ALLOWED_ORIGIN"},
		{"bad thinking", func(e map[string]string) { e["GEMINI_THINKING_LEVEL"] = "huge" }, "GEMINI_THINKING_LEVEL"},
		{"bad log level", func(e map[string]string) { e["LOG_LEVEL"] = "verbose" }, "LOG_LEVEL"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			env := validEnv()
			tc.mutate(env)
			_, err := Load(lookupFrom(env))
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.wantErr)
		})
	}
}
