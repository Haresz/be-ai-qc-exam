// Package service holds use cases and the interfaces they consume.
package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/ai-qc-exam/backend/internal/domain"
)

const (
	maxTitleLength     = 200
	maxSubjectLength   = 100
	maxClassNameLength = 50
	defaultListLimit   = 50
	maxListLimit       = 200
)

// ExamRepository is the persistence behavior ExamService needs.
type ExamRepository interface {
	Create(ctx context.Context, teacherID uuid.UUID, in domain.CreateExamInput) (*domain.Exam, error)
	Get(ctx context.Context, teacherID, id uuid.UUID) (*domain.Exam, error)
	List(ctx context.Context, teacherID uuid.UUID, filter domain.ListExamsFilter) ([]domain.Exam, error)
	Update(ctx context.Context, teacherID, id uuid.UUID, in domain.CreateExamInput) (*domain.Exam, error)
	Archive(ctx context.Context, teacherID, id uuid.UUID) (*domain.Exam, error)
}

// ExamService implements exam use cases.
type ExamService struct {
	repo ExamRepository
}

// NewExamService builds an exam service.
func NewExamService(repo ExamRepository) *ExamService {
	return &ExamService{repo: repo}
}

// Create validates and inserts a new draft exam.
func (s *ExamService) Create(ctx context.Context, teacherID uuid.UUID, in domain.CreateExamInput) (*domain.Exam, error) {
	in, err := normalizeCreateInput(in)
	if err != nil {
		return nil, err
	}
	exam, err := s.repo.Create(ctx, teacherID, in)
	if err != nil {
		return nil, fmt.Errorf("create exam: %w", err)
	}
	return exam, nil
}

// Get returns one teacher-owned exam.
func (s *ExamService) Get(ctx context.Context, teacherID, id uuid.UUID) (*domain.Exam, error) {
	exam, err := s.repo.Get(ctx, teacherID, id)
	if err != nil {
		return nil, fmt.Errorf("get exam %s: %w", id, err)
	}
	return exam, nil
}

// List validates the filter and returns teacher-owned exams.
func (s *ExamService) List(ctx context.Context, teacherID uuid.UUID, filter domain.ListExamsFilter) ([]domain.Exam, error) {
	filter, err := normalizeListFilter(filter)
	if err != nil {
		return nil, err
	}
	exams, err := s.repo.List(ctx, teacherID, filter)
	if err != nil {
		return nil, fmt.Errorf("list exams: %w", err)
	}
	return exams, nil
}

// Update merges a partial update into the current exam, validates, and persists it.
func (s *ExamService) Update(ctx context.Context, teacherID, id uuid.UUID, in domain.UpdateExamInput) (*domain.Exam, error) {
	if in.Title == nil && in.Subject == nil && in.ClassName == nil {
		return nil, &domain.ValidationError{Fields: map[string]string{"body": "at least one field is required"}}
	}

	current, err := s.repo.Get(ctx, teacherID, id)
	if err != nil {
		return nil, fmt.Errorf("get exam %s for update: %w", id, err)
	}

	merged := domain.CreateExamInput{
		Title:     current.Title,
		Subject:   current.Subject,
		ClassName: current.ClassName,
	}
	if in.Title != nil {
		merged.Title = *in.Title
	}
	if in.Subject != nil {
		merged.Subject = *in.Subject
	}
	if in.ClassName != nil {
		merged.ClassName = *in.ClassName
	}

	merged, err = normalizeCreateInput(merged)
	if err != nil {
		return nil, err
	}

	exam, err := s.repo.Update(ctx, teacherID, id, merged)
	if err != nil {
		return nil, fmt.Errorf("update exam %s: %w", id, err)
	}
	return exam, nil
}

// Archive soft-deletes a teacher-owned exam.
func (s *ExamService) Archive(ctx context.Context, teacherID, id uuid.UUID) (*domain.Exam, error) {
	exam, err := s.repo.Archive(ctx, teacherID, id)
	if err != nil {
		return nil, fmt.Errorf("archive exam %s: %w", id, err)
	}
	return exam, nil
}

func normalizeCreateInput(in domain.CreateExamInput) (domain.CreateExamInput, error) {
	fields := map[string]string{}

	in.Title = strings.TrimSpace(in.Title)
	in.Subject = strings.TrimSpace(in.Subject)
	in.ClassName = strings.TrimSpace(in.ClassName)

	if in.Title == "" {
		fields["title"] = "is required"
	} else if len([]rune(in.Title)) > maxTitleLength {
		fields["title"] = fmt.Sprintf("must be at most %d characters", maxTitleLength)
	}
	if len([]rune(in.Subject)) > maxSubjectLength {
		fields["subject"] = fmt.Sprintf("must be at most %d characters", maxSubjectLength)
	}
	if len([]rune(in.ClassName)) > maxClassNameLength {
		fields["class_name"] = fmt.Sprintf("must be at most %d characters", maxClassNameLength)
	}

	if len(fields) > 0 {
		return domain.CreateExamInput{}, &domain.ValidationError{Fields: fields}
	}
	return in, nil
}

func normalizeListFilter(filter domain.ListExamsFilter) (domain.ListExamsFilter, error) {
	fields := map[string]string{}

	if filter.Status != nil && !filter.Status.Valid() {
		fields["status"] = "must be one of draft, key_review, key_confirmed, archived"
	}
	if filter.Limit == 0 {
		filter.Limit = defaultListLimit
	}
	if filter.Limit < 1 || filter.Limit > maxListLimit {
		fields["limit"] = fmt.Sprintf("must be between 1 and %d", maxListLimit)
	}
	if filter.Offset < 0 {
		fields["offset"] = "must be zero or greater"
	}

	if len(fields) > 0 {
		return domain.ListExamsFilter{}, &domain.ValidationError{Fields: fields}
	}
	return filter, nil
}
