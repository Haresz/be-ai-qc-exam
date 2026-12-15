package ai

import (
	"context"
	"math/rand/v2"
	"time"
)

// RetryPolicy controls retry behavior for transient Gemini failures. Jitter is
// the maximum extra random delay; zero defaults to half of BaseDelay. A
// negative Jitter disables jitter.
type RetryPolicy struct {
	MaxAttempts int
	BaseDelay   time.Duration
	MaxDelay    time.Duration
	Jitter      time.Duration
	Sleep       func(context.Context, time.Duration) error
}

func (p RetryPolicy) withDefaults() RetryPolicy {
	if p.MaxAttempts <= 0 {
		p.MaxAttempts = 4
	}
	if p.BaseDelay <= 0 {
		p.BaseDelay = 500 * time.Millisecond
	}
	if p.MaxDelay <= 0 {
		p.MaxDelay = 8 * time.Second
	}
	if p.Jitter == 0 {
		p.Jitter = p.BaseDelay / 2
	}
	if p.Sleep == nil {
		p.Sleep = sleepContext
	}
	return p
}

func (p RetryPolicy) delay(attempt int) time.Duration {
	delay := p.BaseDelay
	for i := 1; i < attempt; i++ {
		delay *= 2
		if delay >= p.MaxDelay {
			return p.MaxDelay
		}
	}
	if p.Jitter > 0 {
		delay += time.Duration(rand.Int64N(int64(p.Jitter))) //nolint:gosec // retry jitter is not security-sensitive
	}
	if delay > p.MaxDelay {
		return p.MaxDelay
	}
	return delay
}

func doWithRetry[T any](ctx context.Context, policy RetryPolicy, fn func(context.Context) (T, error)) (T, error) {
	var zero T
	policy = policy.withDefaults()

	for attempt := 1; ; attempt++ {
		value, err := fn(ctx)
		if err == nil {
			return value, nil
		}
		if ctx.Err() != nil {
			return zero, ctx.Err()
		}
		if attempt >= policy.MaxAttempts || !retryable(err) {
			return zero, err
		}
		delay := policy.delay(attempt)
		if serverDelay := retryDelay(err); serverDelay > 0 {
			delay = serverDelay
		}
		if err := policy.Sleep(ctx, delay); err != nil {
			return zero, err
		}
	}
}

func sleepContext(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
			return nil
		}
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
