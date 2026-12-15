package domain

import (
	"time"

	"github.com/google/uuid"
)

// ExtractionStatus is the lifecycle state of an answer-key extraction job.
type ExtractionStatus string

const (
	// ExtractionStatusIdle means no extraction has been requested.
	ExtractionStatusIdle ExtractionStatus = "idle"
	// ExtractionStatusProcessing means a worker is extracting the key.
	ExtractionStatusProcessing ExtractionStatus = "processing"
	// ExtractionStatusDone means extraction finished and the result is reviewable.
	ExtractionStatusDone ExtractionStatus = "done"
	// ExtractionStatusFailed means extraction failed with an error code.
	ExtractionStatusFailed ExtractionStatus = "failed"
)

// Valid reports whether s is a known extraction status.
func (s ExtractionStatus) Valid() bool {
	switch s {
	case ExtractionStatusIdle, ExtractionStatusProcessing, ExtractionStatusDone, ExtractionStatusFailed:
		return true
	default:
		return false
	}
}

// AnswerKeyRecord is the persisted answer-key state for one exam.
type AnswerKeyRecord struct {
	ID               uuid.UUID
	ExamID           uuid.UUID
	TeacherID        uuid.UUID
	ExamStatus       ExamStatus
	ImagePaths       []string
	ExtractionStatus ExtractionStatus
	ErrorCode        *string
	Attempts         int
	Extracted        *AnswerKey
	Confirmed        *AnswerKey
	ConfirmedAt      *time.Time
	Model            *string
	PromptVersion    *string
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// AnswerKeyJob is a claimed extraction job for the worker.
type AnswerKeyJob struct {
	ID         uuid.UUID
	ExamID     uuid.UUID
	TeacherID  uuid.UUID
	ImagePaths []string
	Attempts   int
}

// CompleteAnswerKeyInput is the worker result persisted for an extraction job.
type CompleteAnswerKeyInput struct {
	JobID         uuid.UUID
	TeacherID     uuid.UUID
	Extracted     AnswerKey
	Model         string
	PromptVersion string
}

// CreateAnswerKeyUploadInput is the validated request for a signed upload URL.
type CreateAnswerKeyUploadInput struct {
	FileName    string
	ContentType string
	SizeBytes   int64
}

// AnswerKeyUpload is a short-lived direct-upload target.
type AnswerKeyUpload struct {
	UploadURL string
	Path      string
	Token     string
}
