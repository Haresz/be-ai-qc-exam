package domain

import (
	"time"

	"github.com/google/uuid"
)

// SubmissionStatus is the lifecycle state of a student answer-sheet job.
type SubmissionStatus string

const (
	// SubmissionStatusProcessing means a worker is extracting or grading the sheet.
	SubmissionStatusProcessing SubmissionStatus = "processing"
	// SubmissionStatusReviewNeeded means grading finished but some items need review.
	SubmissionStatusReviewNeeded SubmissionStatus = "review_needed"
	// SubmissionStatusGraded means grading finished cleanly.
	SubmissionStatusGraded SubmissionStatus = "graded"
	// SubmissionStatusFailed means processing failed with an error code.
	SubmissionStatusFailed SubmissionStatus = "failed"
)

// Valid reports whether s is a known submission status.
func (s SubmissionStatus) Valid() bool {
	switch s {
	case SubmissionStatusProcessing, SubmissionStatusReviewNeeded, SubmissionStatusGraded, SubmissionStatusFailed:
		return true
	default:
		return false
	}
}

// Submission is one student answer sheet with its AI and final results.
type Submission struct {
	ID          uuid.UUID
	ExamID      uuid.UUID
	TeacherID   uuid.UUID
	ExamStatus  ExamStatus
	UploadID    uuid.UUID
	StudentName *string
	Absen       *int
	ClassName   *string
	ImagePaths  []string
	Status      SubmissionStatus
	ErrorCode   *string
	Attempts    int
	Result      *SubmissionResult
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// SubmissionResult keeps the raw extraction, AI grading, and teacher-final
// grading distinct.
type SubmissionResult struct {
	ID                    uuid.UUID
	SubmissionID          uuid.UUID
	TeacherID             uuid.UUID
	Extracted             *ExtractedSheet
	AIResult              *ScoreResult
	FinalResult           *ScoreResult
	AITotalCentipoints    *int
	FinalTotalCentipoints *int
	MaxCentipoints        *int
	Model                 *string
	PromptVersion         *string
	FinalizedAt           *time.Time
	CreatedAt             time.Time
	UpdatedAt             time.Time
}

// SubmissionJob is a claimed grading job for the worker.
type SubmissionJob struct {
	ID         uuid.UUID
	ExamID     uuid.UUID
	TeacherID  uuid.UUID
	ImagePaths []string
	Attempts   int
}

// CompleteSubmissionInput is the worker result persisted for a grading job.
type CompleteSubmissionInput struct {
	SubmissionID       uuid.UUID
	TeacherID          uuid.UUID
	Status             SubmissionStatus
	Extracted          ExtractedSheet
	AIResult           ScoreResult
	AITotalCentipoints int
	MaxCentipoints     int
	StudentName        *string
	Absen              *int
	ClassName          *string
	Model              string
	PromptVersion      string
}

// CreateSubmissionInput is the validated payload for creating a submission.
type CreateSubmissionInput struct {
	UploadID    uuid.UUID
	ImagePaths  []string
	StudentName *string
	Absen       *int
	ClassName   *string
}

// CreateSubmissionUploadInput is the validated request for a sheet upload URL.
type CreateSubmissionUploadInput struct {
	FileName    string
	ContentType string
	SizeBytes   int64
}

// UpdateSubmissionInput is a partial student-info update. Nil leaves a field
// unchanged; an empty string clears a textual field.
type UpdateSubmissionInput struct {
	StudentName *string
	Absen       *int
	ClassName   *string
}

// ListSubmissionsFilter narrows a submission list query.
type ListSubmissionsFilter struct {
	Status *SubmissionStatus
	Limit  int
	Offset int
}

// FinalizeItemInput is one teacher-proposed awarded score.
type FinalizeItemInput struct {
	Section            SectionType
	Number             int
	AwardedCentipoints int
}

// FinalizeSubmissionInput carries the teacher's edited awarded points.
type FinalizeSubmissionInput struct {
	Items     []FinalizeItemInput
	Overrides []QuestionOverride
}
