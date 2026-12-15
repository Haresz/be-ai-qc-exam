package fakeai

import (
	"context"
	"errors"
	"testing"

	"github.com/ai-qc-exam/backend/internal/domain"
)

func TestClientCallsAndClonesImages(t *testing.T) {
	t.Parallel()

	fake := New().OnExtractAnswerKey(func(_ context.Context, images [][]byte, _ string) (domain.ExtractedKey, error) {
		images[0][0] = 'X'
		return domain.ExtractedKey{}, nil
	})
	image := []byte("image")
	if _, err := fake.ExtractAnswerKey(context.Background(), [][]byte{image}, "hints"); err != nil {
		t.Fatalf("ExtractAnswerKey: %v", err)
	}
	if image[0] == 'X' {
		t.Fatal("fake mutated caller image")
	}
	key, submission, essay := fake.Calls()
	if key != 1 || submission != 0 || essay != 0 {
		t.Fatalf("calls = %d/%d/%d", key, submission, essay)
	}
}

func TestClientReturnsNotConfigured(t *testing.T) {
	t.Parallel()

	fake := New()
	if _, err := fake.GradeEssays(context.Background(), domain.EssayGradeInput{}); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("error = %v, want ErrNotConfigured", err)
	}
}
