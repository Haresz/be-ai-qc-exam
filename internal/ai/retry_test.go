package ai

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/ai-qc-exam/backend/internal/domain"
)

func TestDoWithRetryRetriesTransientErrors(t *testing.T) {
	t.Parallel()

	attempts := 0
	var sleeps []time.Duration
	policy := RetryPolicy{
		MaxAttempts: 3,
		BaseDelay:   time.Millisecond,
		MaxDelay:    2 * time.Millisecond,
		Sleep: func(_ context.Context, delay time.Duration) error {
			sleeps = append(sleeps, delay)
			return nil
		},
	}

	got, err := doWithRetry(context.Background(), policy, func(context.Context) (string, error) {
		attempts++
		if attempts < 3 {
			return "", &callError{err: domain.ErrRateLimited, retryable: true}
		}
		return "ok", nil
	})
	if err != nil {
		t.Fatalf("doWithRetry: %v", err)
	}
	if got != "ok" || attempts != 3 || len(sleeps) != 2 {
		t.Fatalf("got=%q attempts=%d sleeps=%v", got, attempts, sleeps)
	}
}

func TestDoWithRetryStopsOnNonRetryableError(t *testing.T) {
	t.Parallel()

	attempts := 0
	_, err := doWithRetry(context.Background(), RetryPolicy{MaxAttempts: 4}, func(context.Context) (string, error) {
		attempts++
		return "", &callError{err: domain.ErrAIUnavailable}
	})
	if !errors.Is(err, domain.ErrAIUnavailable) {
		t.Fatalf("error = %v, want ErrAIUnavailable", err)
	}
	if attempts != 1 {
		t.Fatalf("attempts = %d, want 1", attempts)
	}
}

func TestDoWithRetryStopsAtMaxAttempts(t *testing.T) {
	t.Parallel()

	attempts := 0
	policy := RetryPolicy{
		MaxAttempts: 2,
		BaseDelay:   time.Millisecond,
		Sleep:       func(context.Context, time.Duration) error { return nil },
	}
	_, err := doWithRetry(context.Background(), policy, func(context.Context) (string, error) {
		attempts++
		return "", &callError{err: domain.ErrRateLimited, retryable: true}
	})
	if !errors.Is(err, domain.ErrRateLimited) {
		t.Fatalf("error = %v, want ErrRateLimited", err)
	}
	if attempts != 2 {
		t.Fatalf("attempts = %d, want 2", attempts)
	}
}

func TestDoWithRetryStopsWhenSleepIsCanceled(t *testing.T) {
	t.Parallel()

	attempts := 0
	policy := RetryPolicy{
		MaxAttempts: 4,
		BaseDelay:   time.Millisecond,
		Sleep: func(context.Context, time.Duration) error {
			return context.Canceled
		},
	}
	_, err := doWithRetry(context.Background(), policy, func(context.Context) (string, error) {
		attempts++
		return "", &callError{err: domain.ErrRateLimited, retryable: true}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if attempts != 1 {
		t.Fatalf("attempts = %d, want 1", attempts)
	}
}

func TestParseRetryAfter(t *testing.T) {
	t.Parallel()

	if got := parseRetryAfter("3"); got != 3*time.Second {
		t.Fatalf("seconds = %v, want 3s", got)
	}
	if got := parseRetryAfter("not-a-date"); got != 0 {
		t.Fatalf("invalid = %v, want 0", got)
	}
	future := time.Now().Add(5 * time.Second).UTC().Format(http.TimeFormat)
	if got := parseRetryAfter(future); got <= 0 || got > 6*time.Second {
		t.Fatalf("date = %v, want about 5s", got)
	}
}
