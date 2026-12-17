// Package config parses and validates the process environment once at boot.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"
)

// AuthMode selects how Supabase JWTs are verified.
type AuthMode string

const (
	// AuthModeHS256 verifies tokens with the shared Supabase JWT secret.
	AuthModeHS256 AuthMode = "hs256"
	// AuthModeJWKS verifies tokens against a Supabase JWKS endpoint.
	AuthModeJWKS AuthMode = "jwks"
)

// ThinkingLevel is the Gemini thinking budget hint.
type ThinkingLevel string

const (
	// ThinkingMinimal disables extended reasoning where the model supports it.
	ThinkingMinimal ThinkingLevel = "minimal"
	// ThinkingLow keeps latency and quota use low.
	ThinkingLow ThinkingLevel = "low"
	// ThinkingMedium trades more latency for deeper reasoning.
	ThinkingMedium ThinkingLevel = "medium"
	// ThinkingHigh maximizes reasoning depth.
	ThinkingHigh ThinkingLevel = "high"
)

// Config is the fully validated runtime configuration.
type Config struct {
	Port        int
	DatabaseURL string

	SupabaseURL            string
	SupabaseJWKSURL        string
	SupabaseJWTSecret      string
	SupabaseSecretKey      string
	SupabasePublishableKey string
	AuthMode               AuthMode

	GeminiAPIKey        string
	GeminiModel         string
	GeminiThinkingLevel ThinkingLevel
	AIConcurrency       int
	AIRequestTimeout    time.Duration
	AIJobTimeout        time.Duration

	AllowedOrigin string
	LogLevel      slog.Level

	RateLimitUploadsPerMinute int
	RateLimitJobsPerMinute    int
}

// SupabaseIssuer is the expected "iss" claim of Supabase access tokens.
func (c *Config) SupabaseIssuer() string {
	if c.SupabaseURL == "" {
		return ""
	}
	return strings.TrimRight(c.SupabaseURL, "/") + "/auth/v1"
}

// Lookup is the subset of os.LookupEnv used by Load, which keeps tests hermetic.
type Lookup func(key string) (string, bool)

// FromEnv loads the configuration from the process environment.
func FromEnv() (*Config, error) {
	return Load(os.LookupEnv)
}

// Load parses and validates configuration for the current phase.
func Load(lookup Lookup) (*Config, error) {
	return LoadForPhase(lookup, CurrentPhase)
}

// LoadForPhase parses and validates configuration for an explicit phase.
func LoadForPhase(lookup Lookup, phase Phase) (*Config, error) {
	var errs []error
	values := make(map[string]string, len(envSpecs))

	for _, spec := range envSpecs {
		raw, ok := lookup(spec.Name)
		raw = strings.TrimSpace(raw)
		if !ok || raw == "" {
			if spec.RequiredFrom != 0 && phase >= spec.RequiredFrom {
				errs = append(errs, requiredError(spec))
			}
			continue
		}
		values[spec.Name] = raw
		if err := validateValue(spec, raw); err != nil {
			errs = append(errs, err)
		}
	}

	authMode, authErr := selectAuthMode(values["SUPABASE_JWKS_URL"], values["SUPABASE_JWT_SECRET"])
	if authErr != nil {
		errs = append(errs, authErr)
	}

	cfg := &Config{
		Port:                      intValue(values["PORT"], 8080),
		DatabaseURL:               values["DATABASE_URL"],
		SupabaseURL:               values["SUPABASE_URL"],
		SupabaseJWKSURL:           values["SUPABASE_JWKS_URL"],
		SupabaseJWTSecret:         values["SUPABASE_JWT_SECRET"],
		SupabaseSecretKey:         values["SUPABASE_SECRET_KEY"],
		SupabasePublishableKey:    values["SUPABASE_PUBLISHABLE_KEY"],
		AuthMode:                  authMode,
		GeminiAPIKey:              values["GEMINI_API_KEY"],
		GeminiModel:               values["GEMINI_MODEL"],
		GeminiThinkingLevel:       parseThinkingLevel(values["GEMINI_THINKING_LEVEL"]),
		AIConcurrency:             intValue(values["AI_CONCURRENCY"], 2),
		AIRequestTimeout:          time.Duration(intValue(values["AI_REQUEST_TIMEOUT_SECONDS"], 60)) * time.Second,
		AIJobTimeout:              time.Duration(intValue(values["AI_JOB_TIMEOUT_SECONDS"], 300)) * time.Second,
		AllowedOrigin:             values["ALLOWED_ORIGIN"],
		LogLevel:                  parseLogLevel(values["LOG_LEVEL"]),
		RateLimitUploadsPerMinute: intValue(values["RATE_LIMIT_UPLOADS_PER_MINUTE"], 60),
		RateLimitJobsPerMinute:    intValue(values["RATE_LIMIT_JOBS_PER_MINUTE"], 30),
	}

	if len(errs) > 0 {
		return nil, fmt.Errorf("invalid configuration:\n%w", errors.Join(errs...))
	}
	return cfg, nil
}

func selectAuthMode(jwksURL, jwtSecret string) (AuthMode, error) {
	switch {
	case jwksURL != "" && jwtSecret != "":
		return "", errors.New("set exactly one of SUPABASE_JWKS_URL or SUPABASE_JWT_SECRET, not both (Phase 1: JWT verification)")
	case jwksURL != "":
		return AuthModeJWKS, nil
	case jwtSecret != "":
		return AuthModeHS256, nil
	default:
		return "", errors.New("one of SUPABASE_JWKS_URL or SUPABASE_JWT_SECRET is required (Phase 1: JWT verification)")
	}
}

func parseThinkingLevel(raw string) ThinkingLevel {
	level := ThinkingLevel(strings.ToLower(strings.TrimSpace(raw)))
	switch level {
	case ThinkingMinimal, ThinkingLow, ThinkingMedium, ThinkingHigh:
		return level
	default:
		return ThinkingLow
	}
}

func parseLogLevel(raw string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func intValue(raw string, fallback int) int {
	value, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return fallback
	}
	return value
}
