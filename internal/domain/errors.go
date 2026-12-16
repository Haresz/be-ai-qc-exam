// Package domain holds entities, value types, and errors with no I/O dependencies.
package domain

import "errors"

var (
	// ErrInvalidInput marks a request that failed validation.
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnauthorized marks a missing or invalid credential.
	ErrUnauthorized = errors.New("unauthorized")
	// ErrNotFound marks a missing resource or one owned by another teacher.
	ErrNotFound = errors.New("not found")
	// ErrConflict marks a uniqueness or state conflict.
	ErrConflict = errors.New("conflict")
	// ErrPayloadTooLarge marks a request body over the configured limit.
	ErrPayloadTooLarge = errors.New("payload too large")
	// ErrScoringTotalMismatch marks a scoring config whose total does not match its target.
	ErrScoringTotalMismatch = errors.New("scoring total mismatch")
	// ErrAIUnavailable marks a Gemini outage, timeout, or non-retryable upstream error.
	ErrAIUnavailable = errors.New("ai unavailable")
	// ErrRateLimited marks a Gemini rate-limit response.
	ErrRateLimited = errors.New("rate limited")
	// ErrUnreadableImage marks an image that cannot be sent to Gemini.
	ErrUnreadableImage = errors.New("unreadable image")
	// ErrAIInvalidResponse marks structurally or semantically invalid model output.
	ErrAIInvalidResponse = errors.New("ai invalid response")
	// ErrKeyNotConfirmed marks grading attempted before the answer key is confirmed.
	ErrKeyNotConfirmed = errors.New("key not confirmed")
	// ErrTooManyRequests marks a per-teacher rate limit rejection.
	ErrTooManyRequests = errors.New("too many requests")
)

// ScoringTotalMismatchError reports the configured and actual scoring totals.
type ScoringTotalMismatchError struct {
	TargetTotal int
	ActualTotal int
}

// Error implements error.
func (e *ScoringTotalMismatchError) Error() string {
	return ErrScoringTotalMismatch.Error()
}

// Is lets errors.Is(err, ErrScoringTotalMismatch) succeed.
func (e *ScoringTotalMismatchError) Is(target error) bool {
	return target == ErrScoringTotalMismatch
}

// ValidationError carries per-field messages for the API error envelope.
type ValidationError struct {
	Fields map[string]string
}

// Error implements error.
func (e *ValidationError) Error() string {
	return ErrInvalidInput.Error()
}

// Unwrap lets errors.Is(err, ErrInvalidInput) succeed.
func (e *ValidationError) Unwrap() error {
	return ErrInvalidInput
}
