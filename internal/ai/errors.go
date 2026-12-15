package ai

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"google.golang.org/genai/interactions/models/apierrors"

	"github.com/ai-qc-exam/backend/internal/domain"
)

// callError keeps retry metadata separate from the stable domain error.
type callError struct {
	err        error
	cause      error
	statusCode int
	retryable  bool
	retryAfter time.Duration
}

func (e *callError) Error() string {
	if e == nil || e.err == nil {
		return ""
	}
	return e.err.Error()
}

func (e *callError) Unwrap() []error {
	if e == nil {
		return nil
	}
	errs := []error{e.err}
	if e.cause != nil {
		errs = append(errs, e.cause)
	}
	return errs
}

func retryable(err error) bool {
	var callErr *callError
	if errors.As(err, &callErr) {
		return callErr.retryable
	}
	return false
}

func retryDelay(err error) time.Duration {
	var callErr *callError
	if errors.As(err, &callErr) {
		return callErr.retryAfter
	}
	return 0
}

func invalidResponse(cause error) error {
	return &callError{
		err:   domain.ErrAIInvalidResponse,
		cause: cause,
	}
}

func wrapSDKError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return &callError{err: err, cause: err}
	}

	var apiErr *apierrors.APIError
	if errors.As(err, &apiErr) {
		wrapped := &callError{
			err:        domain.ErrAIUnavailable,
			cause:      err,
			statusCode: apiErr.StatusCode,
		}
		switch {
		case apiErr.StatusCode == http.StatusTooManyRequests:
			wrapped.err = domain.ErrRateLimited
			wrapped.retryable = true
		case apiErr.StatusCode == http.StatusRequestTimeout:
			wrapped.retryable = true
		case apiErr.StatusCode >= http.StatusInternalServerError:
			wrapped.retryable = true
		}
		if apiErr.RawResponse != nil {
			wrapped.retryAfter = parseRetryAfter(apiErr.RawResponse.Header.Get("Retry-After"))
		}
		return wrapped
	}

	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return &callError{err: domain.ErrAIUnavailable, cause: err, retryable: true}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &callError{err: domain.ErrAIUnavailable, cause: err, retryable: true}
	}

	return &callError{err: domain.ErrAIUnavailable, cause: err}
}

func parseRetryAfter(raw string) time.Duration {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(raw); err == nil {
		if seconds < 0 {
			return 0
		}
		return time.Duration(seconds) * time.Second
	}
	if when, err := http.ParseTime(raw); err == nil {
		delay := time.Until(when)
		if delay > 0 {
			return delay
		}
	}
	return 0
}

func wrapImageError(index int, err error) error {
	return fmt.Errorf("image %d: %w", index+1, err)
}
