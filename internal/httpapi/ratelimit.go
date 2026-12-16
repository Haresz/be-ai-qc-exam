package httpapi

import (
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/ai-qc-exam/backend/internal/auth"
	"github.com/ai-qc-exam/backend/internal/domain"
)

const (
	defaultUploadsPerMinute = 60
	defaultJobsPerMinute    = 30
	bucketIdleTTL           = 10 * time.Minute
	bucketCleanupInterval   = 1024
)

type rateLimitClass string

const (
	rateLimitUpload rateLimitClass = "upload"
	rateLimitJob    rateLimitClass = "job"
)

type rateLimitKey struct {
	teacherID uuid.UUID
	class     rateLimitClass
}

type rateLimitBucket struct {
	tokens   float64
	last     time.Time
	lastSeen time.Time
}

// rateLimiter is an in-process token bucket per teacher and operation class.
// It protects the free Gemini/Storage quota; a multi-instance deployment would
// need a shared backing store.
type rateLimiter struct {
	mu            sync.Mutex
	buckets       map[rateLimitKey]*rateLimitBucket
	uploadsPerMin int
	jobsPerMin    int
	now           func() time.Time
	allowCalls    uint64
}

func newRateLimiter(uploadsPerMin, jobsPerMin int) *rateLimiter {
	if uploadsPerMin <= 0 {
		uploadsPerMin = defaultUploadsPerMinute
	}
	if jobsPerMin <= 0 {
		jobsPerMin = defaultJobsPerMinute
	}
	return &rateLimiter{
		buckets:       make(map[rateLimitKey]*rateLimitBucket),
		uploadsPerMin: uploadsPerMin,
		jobsPerMin:    jobsPerMin,
		now:           time.Now,
	}
}

func (l *rateLimiter) allow(teacherID uuid.UUID, class rateLimitClass) (bool, time.Duration) {
	limit := l.limit(class)
	now := l.now()
	key := rateLimitKey{teacherID: teacherID, class: class}

	l.mu.Lock()
	defer l.mu.Unlock()

	l.allowCalls++
	if l.allowCalls%bucketCleanupInterval == 0 {
		l.cleanup(now)
	}

	bucket, ok := l.buckets[key]
	if !ok {
		bucket = &rateLimitBucket{tokens: float64(limit), last: now}
		l.buckets[key] = bucket
	}

	elapsed := now.Sub(bucket.last).Seconds()
	if elapsed > 0 {
		bucket.tokens = math.Min(float64(limit), bucket.tokens+elapsed*float64(limit)/60)
		bucket.last = now
	}
	bucket.lastSeen = now

	if bucket.tokens >= 1 {
		bucket.tokens--
		return true, 0
	}

	seconds := int(math.Ceil((1 - bucket.tokens) * 60 / float64(limit)))
	if seconds < 1 {
		seconds = 1
	}
	return false, time.Duration(seconds) * time.Second
}

func (l *rateLimiter) limit(class rateLimitClass) int {
	if class == rateLimitUpload {
		return l.uploadsPerMin
	}
	return l.jobsPerMin
}

func (l *rateLimiter) cleanup(now time.Time) {
	for key, bucket := range l.buckets {
		if now.Sub(bucket.lastSeen) > bucketIdleTTL {
			delete(l.buckets, key)
		}
	}
}

func rateLimit(log *slog.Logger, limiter *rateLimiter, class rateLimitClass) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			allowed, retryAfter := limiter.allow(auth.TeacherID(r.Context()), class)
			if !allowed {
				seconds := int(math.Ceil(retryAfter.Seconds()))
				if seconds < 1 {
					seconds = 1
				}
				w.Header().Set("Retry-After", strconv.Itoa(seconds))
				writeError(w, r, log, domain.ErrTooManyRequests)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
