// Package config parses and validates the process environment once at boot.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"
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

	SupabaseURL        string
	SupabaseJWKSURL    string
	SupabaseJWTSecret  string
	SupabaseServiceKey string
	AuthMode           AuthMode

	GeminiAPIKey        string
	GeminiModel         string
	GeminiThinkingLevel ThinkingLevel
	AIConcurrency       int

	AllowedOrigin string
	LogLevel      slog.Level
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

// Load parses and validates configuration from lookup.
func Load(lookup Lookup) (*Config, error) {
	var errs []error

	port := loadInt(lookup, "PORT", 8080, &errs)
	if port < 1 || port > 65535 {
		errs = append(errs, fmt.Errorf("PORT must be between 1 and 65535, got %d", port))
	}

	concurrency := loadInt(lookup, "AI_CONCURRENCY", 2, &errs)
	if concurrency < 1 || concurrency > 64 {
		errs = append(errs, fmt.Errorf("AI_CONCURRENCY must be between 1 and 64, got %d", concurrency))
	}

	databaseURL := required(lookup, "DATABASE_URL", &errs)
	if databaseURL != "" && !strings.HasPrefix(databaseURL, "postgres://") && !strings.HasPrefix(databaseURL, "postgresql://") {
		errs = append(errs, errors.New("DATABASE_URL must be a postgres:// or postgresql:// connection string"))
	}

	supabaseURL := required(lookup, "SUPABASE_URL", &errs)
	if supabaseURL != "" {
		validateHTTPURL("SUPABASE_URL", supabaseURL, &errs)
	}

	jwksURL := optional(lookup, "SUPABASE_JWKS_URL", "")
	if jwksURL != "" {
		validateHTTPURL("SUPABASE_JWKS_URL", jwksURL, &errs)
	}
	jwtSecret := optional(lookup, "SUPABASE_JWT_SECRET", "")

	authMode, authErr := selectAuthMode(jwksURL, jwtSecret)
	if authErr != nil {
		errs = append(errs, authErr)
	}

	allowedOrigin := required(lookup, "ALLOWED_ORIGIN", &errs)
	if allowedOrigin != "" && allowedOrigin != "*" {
		validateHTTPURL("ALLOWED_ORIGIN", allowedOrigin, &errs)
	}

	thinking, thinkingErr := parseThinkingLevel(optional(lookup, "GEMINI_THINKING_LEVEL", string(ThinkingLow)))
	if thinkingErr != nil {
		errs = append(errs, thinkingErr)
	}

	logLevel, logErr := parseLogLevel(optional(lookup, "LOG_LEVEL", "info"))
	if logErr != nil {
		errs = append(errs, logErr)
	}

	cfg := &Config{
		Port:                port,
		DatabaseURL:         databaseURL,
		SupabaseURL:         supabaseURL,
		SupabaseJWKSURL:     jwksURL,
		SupabaseJWTSecret:   jwtSecret,
		SupabaseServiceKey:  required(lookup, "SUPABASE_SERVICE_KEY", &errs),
		AuthMode:            authMode,
		GeminiAPIKey:        required(lookup, "GEMINI_API_KEY", &errs),
		GeminiModel:         required(lookup, "GEMINI_MODEL", &errs),
		GeminiThinkingLevel: thinking,
		AIConcurrency:       concurrency,
		AllowedOrigin:       allowedOrigin,
		LogLevel:            logLevel,
	}

	if len(errs) > 0 {
		return nil, fmt.Errorf("invalid configuration: %w", errors.Join(errs...))
	}
	return cfg, nil
}

func selectAuthMode(jwksURL, jwtSecret string) (AuthMode, error) {
	switch {
	case jwksURL != "" && jwtSecret != "":
		return "", errors.New("set exactly one of SUPABASE_JWKS_URL or SUPABASE_JWT_SECRET, not both")
	case jwksURL != "":
		return AuthModeJWKS, nil
	case jwtSecret != "":
		return AuthModeHS256, nil
	default:
		return "", errors.New("one of SUPABASE_JWKS_URL or SUPABASE_JWT_SECRET is required")
	}
}

func parseThinkingLevel(raw string) (ThinkingLevel, error) {
	level := ThinkingLevel(strings.ToLower(strings.TrimSpace(raw)))
	switch level {
	case ThinkingMinimal, ThinkingLow, ThinkingMedium, ThinkingHigh:
		return level, nil
	default:
		return "", fmt.Errorf("GEMINI_THINKING_LEVEL must be one of minimal, low, medium, high; got %q", raw)
	}
}

func parseLogLevel(raw string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("LOG_LEVEL must be one of debug, info, warn, error; got %q", raw)
	}
}

func validateHTTPURL(name, raw string, errs *[]error) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		*errs = append(*errs, fmt.Errorf("%s must be an absolute http(s) URL", name))
		return
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		*errs = append(*errs, fmt.Errorf("%s must use http or https", name))
	}
}

func required(lookup Lookup, key string, errs *[]error) string {
	value, ok := lookup(key)
	if !ok || strings.TrimSpace(value) == "" {
		*errs = append(*errs, fmt.Errorf("%s is required", key))
		return ""
	}
	return strings.TrimSpace(value)
}

func optional(lookup Lookup, key, fallback string) string {
	value, ok := lookup(key)
	if !ok || strings.TrimSpace(value) == "" {
		return fallback
	}
	return strings.TrimSpace(value)
}

func loadInt(lookup Lookup, key string, fallback int, errs *[]error) int {
	raw := optional(lookup, key, strconv.Itoa(fallback))
	value, err := strconv.Atoi(raw)
	if err != nil {
		*errs = append(*errs, fmt.Errorf("%s must be an integer, got %q", key, raw))
		return fallback
	}
	return value
}
