package config

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

//nolint:gosec // test fixtures, not real credentials
func validEnv() map[string]string {
	return map[string]string{
		"DATABASE_URL":        "postgres://user:pass@localhost:5432/postgres",
		"SUPABASE_URL":        "https://example.supabase.co",
		"SUPABASE_JWKS_URL":   "https://example.supabase.co/auth/v1/.well-known/jwks.json",
		"ALLOWED_ORIGIN":      "http://localhost:5173",
		"SUPABASE_SECRET_KEY": "sb_secret_test",
		"GEMINI_API_KEY":      "gemini-key",
		"GEMINI_MODEL":        "gemini-test",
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
	require.Equal(t, time.Minute, cfg.AIRequestTimeout)
	require.Equal(t, 5*time.Minute, cfg.AIJobTimeout)
	require.Equal(t, ThinkingLow, cfg.GeminiThinkingLevel)
	require.Equal(t, slog.LevelInfo, cfg.LogLevel)
	require.Equal(t, AuthModeJWKS, cfg.AuthMode)
	require.Equal(t, "sb_secret_test", cfg.SupabaseSecretKey)
	require.Empty(t, cfg.SupabasePublishableKey)
	require.Equal(t, "https://example.supabase.co/auth/v1", cfg.SupabaseIssuer())
	require.Equal(t, 60, cfg.RateLimitUploadsPerMinute)
	require.Equal(t, 30, cfg.RateLimitJobsPerMinute)
}

func TestLoadHS256Mode(t *testing.T) {
	t.Parallel()

	env := validEnv()
	delete(env, "SUPABASE_JWKS_URL")
	env["SUPABASE_JWT_SECRET"] = "super-secret-that-is-long-enough"

	cfg, err := Load(lookupFrom(env))
	require.NoError(t, err)
	require.Equal(t, AuthModeHS256, cfg.AuthMode)
}

func TestLoadRejectsBothAuthModes(t *testing.T) {
	t.Parallel()

	env := validEnv()
	env["SUPABASE_JWT_SECRET"] = "super-secret-that-is-long-enough"

	_, err := Load(lookupFrom(env))
	require.Error(t, err)
	require.Contains(t, err.Error(), "exactly one")
}

func TestLoadRejectsMissingAuthMode(t *testing.T) {
	t.Parallel()

	env := validEnv()
	delete(env, "SUPABASE_JWKS_URL")

	_, err := Load(lookupFrom(env))
	require.Error(t, err)
	require.Contains(t, err.Error(), "SUPABASE_JWKS_URL or SUPABASE_JWT_SECRET")
}

func TestLoadReportsAllMissingRequiredFields(t *testing.T) {
	t.Parallel()

	_, err := Load(lookupFrom(map[string]string{}))
	require.Error(t, err)
	for _, field := range []string{
		"DATABASE_URL", "SUPABASE_URL", "ALLOWED_ORIGIN",
	} {
		require.True(t, strings.Contains(err.Error(), field), "error should mention %s: %v", field, err)
	}
	require.Contains(t, err.Error(), "SUPABASE_JWKS_URL or SUPABASE_JWT_SECRET")
	require.Contains(t, err.Error(), "SUPABASE_SECRET_KEY")
	require.Contains(t, err.Error(), "GEMINI_API_KEY")
	require.Contains(t, err.Error(), "GEMINI_MODEL")
}

func TestLoadPhase1DoesNotRequireAIOrStorageKeys(t *testing.T) {
	t.Parallel()

	env := validEnv()
	delete(env, "SUPABASE_SECRET_KEY")
	delete(env, "GEMINI_API_KEY")
	delete(env, "GEMINI_MODEL")
	cfg, err := LoadForPhase(lookupFrom(env), Phase1)
	require.NoError(t, err)
	require.Empty(t, cfg.SupabaseSecretKey)
	require.Empty(t, cfg.GeminiAPIKey)
	require.Empty(t, cfg.GeminiModel)
}

func TestLoadPhase2RequiresSecretKey(t *testing.T) {
	t.Parallel()

	env := validEnv()
	delete(env, "SUPABASE_SECRET_KEY")
	_, err := LoadForPhase(lookupFrom(env), Phase2)
	require.Error(t, err)
	require.Contains(t, err.Error(), "SUPABASE_SECRET_KEY")
	require.NotContains(t, err.Error(), "GEMINI_API_KEY")

	env["SUPABASE_SECRET_KEY"] = "sb_secret_test"
	_, err = LoadForPhase(lookupFrom(env), Phase2)
	require.NoError(t, err)
}

func TestLoadPhase3RequiresGeminiKeys(t *testing.T) {
	t.Parallel()

	env := validEnv()
	delete(env, "GEMINI_API_KEY")
	delete(env, "GEMINI_MODEL")

	_, err := LoadForPhase(lookupFrom(env), Phase3)
	require.Error(t, err)
	require.Contains(t, err.Error(), "GEMINI_API_KEY")
	require.Contains(t, err.Error(), "GEMINI_MODEL")
	require.NotContains(t, err.Error(), "GEMINI_THINKING_LEVEL")
	require.NotContains(t, err.Error(), "AI_CONCURRENCY")

	env["GEMINI_API_KEY"] = "gemini-key"
	env["GEMINI_MODEL"] = "gemini-test"
	cfg, err := LoadForPhase(lookupFrom(env), Phase3)
	require.NoError(t, err)
	require.Equal(t, ThinkingLow, cfg.GeminiThinkingLevel)
	require.Equal(t, 2, cfg.AIConcurrency)
}

func TestLoadPhase4RequiresPhase3Values(t *testing.T) {
	t.Parallel()

	cfg, err := LoadForPhase(lookupFrom(validEnv()), Phase4)
	require.NoError(t, err)
	require.Equal(t, "gemini-key", cfg.GeminiAPIKey)
	require.Equal(t, "gemini-test", cfg.GeminiModel)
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
		{"non-integer concurrency", func(e map[string]string) { e["AI_CONCURRENCY"] = "many" }, "AI_CONCURRENCY"},
		{"bad upload rate limit", func(e map[string]string) { e["RATE_LIMIT_UPLOADS_PER_MINUTE"] = "0" }, "RATE_LIMIT_UPLOADS_PER_MINUTE"},
		{"bad job rate limit", func(e map[string]string) { e["RATE_LIMIT_JOBS_PER_MINUTE"] = "x" }, "RATE_LIMIT_JOBS_PER_MINUTE"},
		{"bad database url", func(e map[string]string) { e["DATABASE_URL"] = "mysql://x" }, "DATABASE_URL"},
		{"bad supabase url", func(e map[string]string) { e["SUPABASE_URL"] = "not-a-url" }, "SUPABASE_URL"},
		{"bad jwks url", func(e map[string]string) { e["SUPABASE_JWKS_URL"] = "not-a-url" }, "SUPABASE_JWKS_URL"},
		{"bad origin", func(e map[string]string) { e["ALLOWED_ORIGIN"] = "localhost" }, "ALLOWED_ORIGIN"},
		{"bad thinking", func(e map[string]string) { e["GEMINI_THINKING_LEVEL"] = "huge" }, "GEMINI_THINKING_LEVEL"},
		{"bad log level", func(e map[string]string) { e["LOG_LEVEL"] = "verbose" }, "LOG_LEVEL"},
		{"short jwt secret", func(e map[string]string) {
			delete(e, "SUPABASE_JWKS_URL")
			e["SUPABASE_JWT_SECRET"] = "short"
		}, "SUPABASE_JWT_SECRET"},
		{"bad secret key", func(e map[string]string) { e["SUPABASE_SECRET_KEY"] = "not-a-secret" }, "SUPABASE_SECRET_KEY"},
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

func TestErrorsNeverContainValues(t *testing.T) {
	t.Parallel()

	const sentinel = "SENTINEL_VALUE_9f3c"
	tests := []struct {
		name   string
		mutate func(map[string]string)
		value  string
	}{
		{"port", func(e map[string]string) { e["PORT"] = sentinel }, sentinel},
		{"concurrency", func(e map[string]string) { e["AI_CONCURRENCY"] = sentinel }, sentinel},
		{"log level", func(e map[string]string) { e["LOG_LEVEL"] = sentinel }, sentinel},
		{"thinking", func(e map[string]string) { e["GEMINI_THINKING_LEVEL"] = sentinel }, sentinel},
		{"database url", func(e map[string]string) { e["DATABASE_URL"] = sentinel }, sentinel},
		{"supabase url", func(e map[string]string) { e["SUPABASE_URL"] = sentinel }, sentinel},
		{"jwks url", func(e map[string]string) { e["SUPABASE_JWKS_URL"] = sentinel }, sentinel},
		{"origin", func(e map[string]string) { e["ALLOWED_ORIGIN"] = sentinel }, sentinel},
		{"secret key", func(e map[string]string) { e["SUPABASE_SECRET_KEY"] = sentinel }, sentinel},
		{"jwt secret", func(e map[string]string) {
			delete(e, "SUPABASE_JWKS_URL")
			e["SUPABASE_JWT_SECRET"] = "short-secret"
		}, "short-secret"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			env := validEnv()
			tc.mutate(env)
			_, err := Load(lookupFrom(env))
			require.Error(t, err)
			require.NotContains(t, err.Error(), tc.value)
		})
	}
}

func TestCheckEnvStatuses(t *testing.T) {
	t.Parallel()

	env := validEnv()
	env["PORT"] = "nope"
	env["SUPABASE_SECRET_KEY"] = "bad-secret"

	reports, err := CheckEnv(lookupFrom(env), Phase1, []string{
		"PORT", "DATABASE_URL", "UNKNOWN_VAR", "SUPABASE_SECRET_KEY", "GEMINI_API_KEY",
	})
	require.Error(t, err)
	require.NotContains(t, err.Error(), "bad-secret")

	want := map[string]EnvStatus{
		"PORT":                EnvInvalid,
		"DATABASE_URL":        EnvSet,
		"UNKNOWN_VAR":         EnvInvalid,
		"SUPABASE_SECRET_KEY": EnvInvalid,
		"GEMINI_API_KEY":      EnvSet,
	}
	require.Len(t, reports, len(want))
	for _, report := range reports {
		require.Equal(t, want[report.Name], report.Status, report.Name)
	}
}
