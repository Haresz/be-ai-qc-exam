package httpapi

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestRateLimiterPerTeacherAndRefill(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	limiter := newRateLimiter(2, 1)
	limiter.now = func() time.Time { return now }

	teacherA := uuid.New()
	teacherB := uuid.New()

	allowed, retry := limiter.allow(teacherA, rateLimitUpload)
	require.True(t, allowed)
	require.Zero(t, retry)

	allowed, retry = limiter.allow(teacherA, rateLimitUpload)
	require.True(t, allowed)
	require.Zero(t, retry)

	// Exhausted for teacherA upload, but teacherA job and teacherB upload remain available.
	allowed, retry = limiter.allow(teacherA, rateLimitUpload)
	require.False(t, allowed)
	require.Equal(t, 30*time.Second, retry)

	allowed, retry = limiter.allow(teacherA, rateLimitJob)
	require.True(t, allowed)
	require.Zero(t, retry)

	allowed, retry = limiter.allow(teacherB, rateLimitUpload)
	require.True(t, allowed)
	require.Zero(t, retry)

	// Refill 1 token after 30s at 2/minute.
	now = now.Add(30 * time.Second)
	allowed, retry = limiter.allow(teacherA, rateLimitUpload)
	require.True(t, allowed)
	require.Zero(t, retry)

	allowed, _ = limiter.allow(teacherA, rateLimitUpload)
	require.False(t, allowed)

	// Idle bucket cleanup removes stale entries.
	now = now.Add(bucketIdleTTL + time.Minute)
	limiter.mu.Lock()
	limiter.cleanup(now)
	remaining := len(limiter.buckets)
	limiter.mu.Unlock()
	require.Zero(t, remaining)
}
