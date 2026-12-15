// Package fakeai provides a programmable in-memory ai.Client for tests.
package fakeai

import (
	"context"
	"errors"
	"sync"

	"github.com/ai-qc-exam/backend/internal/ai"
	"github.com/ai-qc-exam/backend/internal/domain"
)

// ErrNotConfigured is returned when a fake method has no response configured.
var ErrNotConfigured = errors.New("fakeai: response not configured")

// Client is a thread-safe fake ai.Client.
type Client struct {
	mu sync.Mutex

	extractKeyFn        func(context.Context, [][]byte, string) (domain.ExtractedKey, error)
	extractSubmissionFn func(context.Context, [][]byte, domain.ScoringConfig) (domain.ExtractedSheet, error)
	gradeEssaysFn       func(context.Context, domain.EssayGradeInput) ([]domain.EssayGrade, error)

	keyCalls        int
	submissionCalls int
	essayCalls      int
}

var _ ai.Client = (*Client)(nil)

// New returns an unconfigured fake. Configure only the methods each test uses.
func New() *Client {
	return &Client{}
}

// OnExtractAnswerKey sets the answer-key response.
func (c *Client) OnExtractAnswerKey(fn func(context.Context, [][]byte, string) (domain.ExtractedKey, error)) *Client {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.extractKeyFn = fn
	return c
}

// OnExtractSubmission sets the submission response.
func (c *Client) OnExtractSubmission(fn func(context.Context, [][]byte, domain.ScoringConfig) (domain.ExtractedSheet, error)) *Client {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.extractSubmissionFn = fn
	return c
}

// OnGradeEssays sets the essay-grading response.
func (c *Client) OnGradeEssays(fn func(context.Context, domain.EssayGradeInput) ([]domain.EssayGrade, error)) *Client {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gradeEssaysFn = fn
	return c
}

// Calls returns how many times each method has been called.
func (c *Client) Calls() (key, submission, essay int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.keyCalls, c.submissionCalls, c.essayCalls
}

// ExtractAnswerKey calls the configured handler.
func (c *Client) ExtractAnswerKey(ctx context.Context, images [][]byte, hints string) (domain.ExtractedKey, error) {
	c.mu.Lock()
	c.keyCalls++
	fn := c.extractKeyFn
	c.mu.Unlock()
	if fn == nil {
		return domain.ExtractedKey{}, ErrNotConfigured
	}
	return fn(ctx, cloneImages(images), hints)
}

// ExtractSubmission calls the configured handler.
func (c *Client) ExtractSubmission(ctx context.Context, images [][]byte, cfg domain.ScoringConfig) (domain.ExtractedSheet, error) {
	c.mu.Lock()
	c.submissionCalls++
	fn := c.extractSubmissionFn
	c.mu.Unlock()
	if fn == nil {
		return domain.ExtractedSheet{}, ErrNotConfigured
	}
	return fn(ctx, cloneImages(images), cfg)
}

// GradeEssays calls the configured handler.
func (c *Client) GradeEssays(ctx context.Context, in domain.EssayGradeInput) ([]domain.EssayGrade, error) {
	c.mu.Lock()
	c.essayCalls++
	fn := c.gradeEssaysFn
	c.mu.Unlock()
	if fn == nil {
		return nil, ErrNotConfigured
	}
	return fn(ctx, in)
}

func cloneImages(images [][]byte) [][]byte {
	if images == nil {
		return nil
	}
	cloned := make([][]byte, len(images))
	for i, image := range images {
		cloned[i] = append([]byte(nil), image...)
	}
	return cloned
}
