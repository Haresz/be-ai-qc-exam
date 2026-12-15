//go:build live

package ai

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/ai-qc-exam/backend/internal/domain"
)

func TestLiveGradeEssays(t *testing.T) {
	apiKey := os.Getenv("GEMINI_API_KEY")
	if apiKey == "" {
		t.Skip("GEMINI_API_KEY is not set")
	}
	model := os.Getenv("GEMINI_MODEL")
	if model == "" {
		model = "gemini-2.5-flash"
	}

	client, err := NewGeminiClient(context.Background(), GeminiConfig{
		APIKey:        apiKey,
		Model:         model,
		ThinkingLevel: "low",
		Retry:         RetryPolicy{MaxAttempts: 1},
	})
	if err != nil {
		t.Fatalf("NewGeminiClient: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	grades, err := client.GradeEssays(ctx, domain.EssayGradeInput{
		Section:    domain.SectionEssay,
		Strictness: domain.StrictnessMedium,
		Notes:      "Synthetic smoke test. No student data.",
		Questions: []domain.EssayQuestionInput{{
			Number:         1,
			ExpectedAnswer: "Fotosintesis mengubah energi cahaya menjadi energi kimia.",
			StudentAnswer:  "Tumbuhan memakai cahaya matahari untuk membuat makanan.",
			MaxPoints:      10,
		}},
	})
	if err != nil {
		t.Fatalf("GradeEssays: %v", err)
	}
	if len(grades) != 1 || grades[0].Number != 1 {
		t.Fatalf("grades = %#v", grades)
	}
	if grades[0].ScoreQuarters < 0 || grades[0].ScoreQuarters > 4 {
		t.Fatalf("score = %d, want 0..4", grades[0].ScoreQuarters)
	}
}
