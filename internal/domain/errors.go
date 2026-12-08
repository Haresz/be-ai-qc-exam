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
)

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
