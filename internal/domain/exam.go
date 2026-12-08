package domain

import (
	"time"

	"github.com/google/uuid"
)

// ExamStatus is the lifecycle state of an exam.
type ExamStatus string

const (
	// ExamStatusDraft is a newly created exam with no processed answer key.
	ExamStatusDraft ExamStatus = "draft"
	// ExamStatusKeyReview means the answer key was extracted and awaits teacher review.
	ExamStatusKeyReview ExamStatus = "key_review"
	// ExamStatusKeyConfirmed means the teacher approved the answer key.
	ExamStatusKeyConfirmed ExamStatus = "key_confirmed"
	// ExamStatusArchived is the soft-deleted state.
	ExamStatusArchived ExamStatus = "archived"
)

// Valid reports whether s is a known exam status.
func (s ExamStatus) Valid() bool {
	switch s {
	case ExamStatusDraft, ExamStatusKeyReview, ExamStatusKeyConfirmed, ExamStatusArchived:
		return true
	default:
		return false
	}
}

// Exam is a teacher-owned exam.
type Exam struct {
	ID        uuid.UUID
	TeacherID uuid.UUID
	Title     string
	Subject   string
	ClassName string
	Status    ExamStatus
	CreatedAt time.Time
	UpdatedAt time.Time
}

// CreateExamInput is the validated payload for creating an exam.
type CreateExamInput struct {
	Title     string
	Subject   string
	ClassName string
}

// UpdateExamInput is a partial update; nil fields are left unchanged.
type UpdateExamInput struct {
	Title     *string
	Subject   *string
	ClassName *string
}

// ListExamsFilter narrows an exam list query.
type ListExamsFilter struct {
	Status *ExamStatus
	Limit  int
	Offset int
}
