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

// ExamDeleter permanently removes an exam and returns its image paths.
type ExamDeleter interface {
	Delete(ctx context.Context, teacherID, id uuid.UUID) ([]string, error)
}

// ObjectDeleter removes stored image objects during exam deletion.
type ObjectDeleter interface {
	DeleteObjects(ctx context.Context, objectPaths []string) error
}

// ExamCleanup holds retention-deletion dependencies.
type ExamCleanup struct {
	Deleter ExamDeleter
	Objects ObjectDeleter
}

// ExamService implements exam use cases.
type ExamService struct {
	repo    ExamRepository
	deleter ExamDeleter
	objects ObjectDeleter
}

// NewExamService builds an exam service. Cleanup is optional so lighter units
// can keep using only the repository interface.
func NewExamService(repo ExamRepository, cleanup ...ExamCleanup) *ExamService {
	s := &ExamService{repo: repo}
	if len(cleanup) > 0 {
		s.deleter = cleanup[0].Deleter
		s.objects = cleanup[0].Objects
	}
	return s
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

// DeletePermanent hard-deletes an exam and removes every attached image from
// object storage. Object paths are deleted after the database transaction so a
// stale storage error cannot resurrect the exam.
func (s *ExamService) DeletePermanent(ctx context.Context, teacherID, id uuid.UUID) error {
	if s.deleter == nil {
		return fmt.Errorf("delete exam %s: permanent deletion is not configured", id)
	}
	paths, err := s.deleter.Delete(ctx, teacherID, id)
	if err != nil {
		return fmt.Errorf("delete exam %s: %w", id, err)
	}
	if s.objects == nil || len(paths) == 0 {
		return nil
	}
	if err := s.objects.DeleteObjects(ctx, uniqueStrings(paths)); err != nil {
		return fmt.Errorf("delete exam %s objects: %w", id, err)
	}
	return nil
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}
