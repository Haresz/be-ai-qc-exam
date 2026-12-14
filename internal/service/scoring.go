package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/ai-qc-exam/backend/internal/domain"
	"github.com/ai-qc-exam/backend/internal/scoring"
)

const maxScoringNotesLength = 2000

// ScoringRepository is the persistence behavior ScoringService needs.
type ScoringRepository interface {
	GetExamContext(ctx context.Context, teacherID, examID uuid.UUID) (*domain.ScoringContext, error)
	GetConfig(ctx context.Context, teacherID, examID uuid.UUID) (*domain.ScoringConfigRecord, error)
	UpsertConfig(
		ctx context.Context,
		teacherID, examID uuid.UUID,
		in domain.PutScoringConfigInput,
	) (*domain.ScoringConfigRecord, error)
}

// ScoringService implements scoring settings use cases.
type ScoringService struct {
	repo ScoringRepository
}

// NewScoringService builds a scoring service.
func NewScoringService(repo ScoringRepository) *ScoringService {
	return &ScoringService{repo: repo}
}

// Get returns the saved scoring configuration for one teacher-owned exam.
func (s *ScoringService) Get(ctx context.Context, teacherID, examID uuid.UUID) (*domain.ScoringConfigRecord, error) {
	record, err := s.repo.GetConfig(ctx, teacherID, examID)
	if err != nil {
		return nil, fmt.Errorf("get scoring config for exam %s: %w", examID, err)
	}
	return record, nil
}

// Put validates and saves the scoring configuration for one teacher-owned exam.
func (s *ScoringService) Put(
	ctx context.Context,
	teacherID, examID uuid.UUID,
	in domain.PutScoringConfigInput,
) (*domain.ScoringConfigRecord, error) {
	examContext, err := s.repo.GetExamContext(ctx, teacherID, examID)
	if err != nil {
		return nil, fmt.Errorf("get exam context for scoring %s: %w", examID, err)
	}

	in.Notes = normalizeScoringNotes(in.Notes)
	if err := validateScoringNotes(in.Notes); err != nil {
		return nil, err
	}
	if err := scoring.ValidateConfig(in.Config); err != nil {
		return nil, err
	}
	if examContext.ConfirmedKey != nil {
		if err := scoring.ValidateConfigAgainstKey(in.Config, *examContext.ConfirmedKey); err != nil {
			return nil, err
		}
	}

	record, err := s.repo.UpsertConfig(ctx, teacherID, examID, in)
	if err != nil {
		return nil, fmt.Errorf("upsert scoring config for exam %s: %w", examID, err)
	}
	return record, nil
}

func normalizeScoringNotes(notes *string) *string {
	if notes == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*notes)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func validateScoringNotes(notes *string) error {
	if notes == nil {
		return nil
	}
	if len([]rune(*notes)) > maxScoringNotesLength {
		return &domain.ValidationError{Fields: map[string]string{
			"notes": fmt.Sprintf("must be at most %d characters", maxScoringNotesLength),
		}}
	}
	return nil
}
