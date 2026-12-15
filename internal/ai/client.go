// Package ai contains the Gemini-backed perception layer. It returns validated
// domain types and never exposes SDK types to services.
package ai

import (
	"context"

	"github.com/ai-qc-exam/backend/internal/domain"
)

// PromptVersion identifies the embedded prompt/schema set. Store it with every
// AI result so prompt changes can be audited.
const PromptVersion = "v1"

// Client isolates all model calls from the rest of the application.
type Client interface {
	ExtractAnswerKey(ctx context.Context, images [][]byte, hints string) (domain.ExtractedKey, error)
	ExtractSubmission(ctx context.Context, images [][]byte, cfg domain.ScoringConfig) (domain.ExtractedSheet, error)
	GradeEssays(ctx context.Context, in domain.EssayGradeInput) ([]domain.EssayGrade, error)
}
