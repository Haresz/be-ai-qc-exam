package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ai-qc-exam/backend/internal/domain"
)

func TestMapError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{"validation", &domain.ValidationError{Fields: map[string]string{"title": "is required"}}, http.StatusBadRequest, "invalid_input"},
		{"invalid", fmt.Errorf("wrap: %w", domain.ErrInvalidInput), http.StatusBadRequest, "invalid_input"},
		{"payload too large", domain.ErrPayloadTooLarge, http.StatusRequestEntityTooLarge, "payload_too_large"},
		{"unauthorized", domain.ErrUnauthorized, http.StatusUnauthorized, "unauthorized"},
		{"not found", fmt.Errorf("wrap: %w", domain.ErrNotFound), http.StatusNotFound, "not_found"},
		{"conflict", domain.ErrConflict, http.StatusConflict, "conflict"},
		{"rate limited", domain.ErrTooManyRequests, http.StatusTooManyRequests, "rate_limited"},
		{"not ready", errNotReady, http.StatusServiceUnavailable, "not_ready"},
		{"method", errMethodNotAllowed, http.StatusMethodNotAllowed, "method_not_allowed"},
		{"internal", errors.New("boom"), http.StatusInternalServerError, "internal_error"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			status, code, message, _ := mapError(tc.err)
			require.Equal(t, tc.wantStatus, status)
			require.Equal(t, tc.wantCode, code)
			require.NotEmpty(t, message)
		})
	}
}
