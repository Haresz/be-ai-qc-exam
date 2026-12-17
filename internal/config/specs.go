package config

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// Phase is a delivery phase that determines which environment variables are
// required.
type Phase int

const (
	// Phase1 covers exam CRUD and authentication.
	Phase1 Phase = iota + 1
	// Phase2 covers answer-key upload and Storage admin calls.
	Phase2
	// Phase3 covers Gemini extraction and grading.
	Phase3
	// Phase4 covers the answer-key upload, extraction, and confirmation flow.
	Phase4
	// Phase5 covers student submission upload, extraction, grading, and review.
	Phase5
	// Phase6 covers hardening: rate limits, retention deletion, and contract checks.
	Phase6
)

// CurrentPhase is the phase whose requirements are enforced at boot. Change
// this single constant when a later phase starts.
const CurrentPhase = Phase6

// SupabaseAudience is the expected "aud" claim of Supabase access tokens.
const SupabaseAudience = "authenticated"

type varSpec struct {
	Name         string
	Feature      string
	RequiredFrom Phase
	check        func(string) string
}

var envSpecs = []varSpec{
	{Name: "PORT", Feature: "HTTP server", check: checkIntRange(1, 65535)},
	{Name: "ALLOWED_ORIGIN", Feature: "Phase 1: CORS", RequiredFrom: Phase1, check: checkOrigin},
	{Name: "LOG_LEVEL", Feature: "logging", check: checkEnum("debug", "info", "warn", "warning", "error")},
	{Name: "DATABASE_URL", Feature: "Phase 1: database access", RequiredFrom: Phase1, check: checkPostgresURL},
	{Name: "SUPABASE_URL", Feature: "Phase 1: JWT issuer", RequiredFrom: Phase1, check: checkHTTPURL},
	{Name: "SUPABASE_PUBLISHABLE_KEY", Feature: "client-side key (unused by backend)"},
	{Name: "SUPABASE_SECRET_KEY", Feature: "Phase 2: Storage admin via apikey header", RequiredFrom: Phase2, check: checkSecretKey},
	{Name: "SUPABASE_JWKS_URL", Feature: "Phase 1: JWT verification (JWKS default)", check: checkHTTPURL},
	{Name: "SUPABASE_JWT_SECRET", Feature: "Phase 1: JWT verification (HS256 alternative)", check: checkJWTSecret},
	{Name: "GEMINI_API_KEY", Feature: "Phase 3: AI grading", RequiredFrom: Phase3},
	{Name: "GEMINI_MODEL", Feature: "Phase 3: AI grading", RequiredFrom: Phase3},
	{Name: "GEMINI_THINKING_LEVEL", Feature: "Phase 3: AI grading", check: checkEnum("minimal", "low", "medium", "high")},
	{Name: "AI_CONCURRENCY", Feature: "Phase 3: AI grading", check: checkIntRange(1, 64)},
	{Name: "AI_REQUEST_TIMEOUT_SECONDS", Feature: "Phase 3: AI request timeout", check: checkIntRange(5, 600)},
	{Name: "AI_JOB_TIMEOUT_SECONDS", Feature: "Phase 3: AI job timeout", check: checkIntRange(30, 1800)},
	{Name: "RATE_LIMIT_UPLOADS_PER_MINUTE", Feature: "Phase 6: per-teacher upload rate limit", check: checkIntRange(1, 100000)},
	{Name: "RATE_LIMIT_JOBS_PER_MINUTE", Feature: "Phase 6: per-teacher extraction rate limit", check: checkIntRange(1, 100000)},
}

// EnvStatus is the result of checking one environment variable.
type EnvStatus string

const (
	// EnvSet means the variable is present and valid.
	EnvSet EnvStatus = "set"
	// EnvUnset means the variable is absent.
	EnvUnset EnvStatus = "unset"
	// EnvInvalid means the variable is present but malformed.
	EnvInvalid EnvStatus = "invalid"
)

// EnvReport is the status of one environment variable. It never contains the
// variable's value.
type EnvReport struct {
	Name   string
	Status EnvStatus
}

func findSpec(name string) (varSpec, bool) {
	for _, spec := range envSpecs {
		if spec.Name == name {
			return spec, true
		}
	}
	return varSpec{}, false
}

func validateValue(spec varSpec, raw string) error {
	if spec.check == nil {
		return nil
	}
	if reason := spec.check(raw); reason != "" {
		return fmt.Errorf("%s %s (%s)", spec.Name, reason, spec.Feature)
	}
	return nil
}

func requiredError(spec varSpec) error {
	return fmt.Errorf("%s is required (%s)", spec.Name, spec.Feature)
}

// CheckEnv reports the status of names and validates the full configuration.
// Error messages contain variable names only, never values.
func CheckEnv(lookup Lookup, phase Phase, names []string) ([]EnvReport, error) {
	reports := make([]EnvReport, 0, len(names))
	for _, name := range names {
		spec, known := findSpec(name)
		raw, ok := lookup(name)
		raw = strings.TrimSpace(raw)

		switch {
		case !known:
			reports = append(reports, EnvReport{Name: name, Status: EnvInvalid})
		case !ok || raw == "":
			reports = append(reports, EnvReport{Name: name, Status: EnvUnset})
		case validateValue(spec, raw) != nil:
			reports = append(reports, EnvReport{Name: name, Status: EnvInvalid})
		default:
			reports = append(reports, EnvReport{Name: name, Status: EnvSet})
		}
	}

	_, err := LoadForPhase(lookup, phase)
	return reports, err
}

func checkIntRange(minValue, maxValue int) func(string) string {
	return func(raw string) string {
		value, err := strconv.Atoi(raw)
		if err != nil {
			return "must be an integer"
		}
		if value < minValue || value > maxValue {
			return fmt.Sprintf("must be between %d and %d", minValue, maxValue)
		}
		return ""
	}
}

func checkEnum(values ...string) func(string) string {
	allowed := strings.Join(values, ", ")
	return func(raw string) string {
		value := strings.ToLower(strings.TrimSpace(raw))
		for _, candidate := range values {
			if value == candidate {
				return ""
			}
		}
		return fmt.Sprintf("must be one of %s", allowed)
	}
}

func checkPostgresURL(raw string) string {
	if !strings.HasPrefix(raw, "postgres://") && !strings.HasPrefix(raw, "postgresql://") {
		return "must be a postgres:// or postgresql:// connection string"
	}
	return ""
}

func checkHTTPURL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "must be an absolute http(s) URL"
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "must use http or https"
	}
	return ""
}

func checkOrigin(raw string) string {
	if raw == "*" {
		return ""
	}
	return checkHTTPURL(raw)
}

func checkJWTSecret(raw string) string {
	if len(raw) < 16 {
		return "must be at least 16 characters"
	}
	return ""
}

func checkSecretKey(raw string) string {
	if !strings.HasPrefix(raw, "sb_secret_") {
		return "must start with sb_secret_"
	}
	return ""
}
