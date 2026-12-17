package repo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/ai-qc-exam/backend/internal/domain"
	sqlcgen "github.com/ai-qc-exam/backend/internal/repo/sqlc"
)

// AnswerKeyRepo is the teacher-scoped persistence for answer keys and their
// extraction jobs.
type AnswerKeyRepo struct {
	q *sqlcgen.Queries
}

// NewAnswerKeyRepo builds an answer-key repository over db.
func NewAnswerKeyRepo(db sqlcgen.DBTX) *AnswerKeyRepo {
	return &AnswerKeyRepo{q: sqlcgen.New(db)}
}

// StartExtraction marks an answer key as processing and queues a fresh job.
func (r *AnswerKeyRepo) StartExtraction(
	ctx context.Context,
	teacherID, examID uuid.UUID,
	imagePaths []string,
) (*domain.AnswerKeyRecord, error) {
	row, err := r.q.UpsertAnswerKeyExtraction(ctx, sqlcgen.UpsertAnswerKeyExtractionParams{
		ExamID:     examID,
		TeacherID:  teacherID,
		ImagePaths: imagePaths,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrConflict
	}
	if err != nil {
		return nil, fmt.Errorf("start answer-key extraction for exam %s: %w", examID, err)
	}
	return toDomainAnswerKeyRow(row)
}

// Retry re-queues a failed extraction using its existing image paths.
func (r *AnswerKeyRepo) Retry(
	ctx context.Context,
	teacherID, examID uuid.UUID,
) (*domain.AnswerKeyRecord, error) {
	row, err := r.q.RetryAnswerKeyExtraction(ctx, sqlcgen.RetryAnswerKeyExtractionParams{
		ExamID: examID, TeacherID: teacherID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrConflict
	}
	if err != nil {
		return nil, fmt.Errorf("retry answer-key extraction for exam %s: %w", examID, err)
	}
	return toDomainAnswerKeyRecord(answerKeyRow{
		ID: row.ID, ExamID: row.ExamID, TeacherID: row.TeacherID,
		ImagePaths: row.ImagePaths, ExtractionStatus: row.ExtractionStatus,
		InputMethod: row.InputMethod, ErrorCode: row.ErrorCode, Attempts: row.Attempts,
		Extracted: row.Extracted, Confirmed: row.Confirmed, ConfirmedAt: row.ConfirmedAt,
		Model: row.Model, PromptVersion: row.PromptVersion,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, ExamStatus: row.ExamStatus,
	})
}

// SaveManual stores a teacher-entered key without changing the raw AI extraction.
func (r *AnswerKeyRepo) SaveManual(
	ctx context.Context,
	teacherID, examID uuid.UUID,
	key domain.AnswerKey,
) (*domain.AnswerKeyRecord, error) {
	raw, err := json.Marshal(key)
	if err != nil {
		return nil, fmt.Errorf("encode manual answer key for exam %s: %w", examID, err)
	}
	row, err := r.q.SaveManualAnswerKey(ctx, sqlcgen.SaveManualAnswerKeyParams{
		ExamID: examID, TeacherID: teacherID, Column3: raw,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrConflict
	}
	if err != nil {
		return nil, fmt.Errorf("save manual answer key for exam %s: %w", examID, err)
	}
	return toDomainAnswerKeyRecord(answerKeyRow{
		ID: row.ID, ExamID: row.ExamID, TeacherID: row.TeacherID,
		ImagePaths: row.ImagePaths, ExtractionStatus: row.ExtractionStatus,
		InputMethod: row.InputMethod, ErrorCode: row.ErrorCode, Attempts: row.Attempts,
		Extracted: row.Extracted, Confirmed: row.Confirmed, ConfirmedAt: row.ConfirmedAt,
		Model: row.Model, PromptVersion: row.PromptVersion,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, ExamStatus: row.ExamStatus,
	})
}

// Get returns the answer key for one teacher-owned exam.
func (r *AnswerKeyRepo) Get(ctx context.Context, teacherID, examID uuid.UUID) (*domain.AnswerKeyRecord, error) {
	row, err := r.q.GetAnswerKey(ctx, sqlcgen.GetAnswerKeyParams{
		ExamID:    examID,
		TeacherID: teacherID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get answer key for exam %s: %w", examID, err)
	}
	return toDomainAnswerKeyRecord(answerKeyRow{
		ID: row.ID, ExamID: row.ExamID, TeacherID: row.TeacherID,
		ImagePaths: row.ImagePaths, ExtractionStatus: row.ExtractionStatus,
		InputMethod: row.InputMethod, ErrorCode: row.ErrorCode, Attempts: row.Attempts,
		Extracted: row.Extracted, Confirmed: row.Confirmed, ConfirmedAt: row.ConfirmedAt,
		Model: row.Model, PromptVersion: row.PromptVersion,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, ExamStatus: row.ExamStatus,
	})
}

// Confirm stores a teacher-approved key and moves the exam to key_confirmed.
func (r *AnswerKeyRepo) Confirm(
	ctx context.Context,
	teacherID, examID uuid.UUID,
	key domain.AnswerKey,
) (*domain.AnswerKeyRecord, error) {
	raw, err := json.Marshal(key)
	if err != nil {
		return nil, fmt.Errorf("encode confirmed answer key for exam %s: %w", examID, err)
	}
	row, err := r.q.ConfirmAnswerKey(ctx, sqlcgen.ConfirmAnswerKeyParams{
		ExamID:    examID,
		TeacherID: teacherID,
		Column3:   raw,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("confirm answer key for exam %s: %w", examID, err)
	}
	return toDomainAnswerKeyConfirmRow(row)
}

// Claim leases one unlocked processing job, skipping rows locked by another
// worker. It returns domain.ErrNotFound when the queue is empty.
func (r *AnswerKeyRepo) Claim(ctx context.Context, lease time.Duration) (*domain.AnswerKeyJob, error) {
	seconds := int32(lease.Seconds())
	if seconds < 1 {
		seconds = 1
	}
	row, err := r.q.ClaimAnswerKeyExtraction(ctx, seconds)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("claim answer-key extraction: %w", err)
	}
	return &domain.AnswerKeyJob{
		ID:         row.ID,
		ExamID:     row.ExamID,
		TeacherID:  row.TeacherID,
		ImagePaths: row.ImagePaths,
		Attempts:   int(row.Attempts),
	}, nil
}

// Complete stores the extraction result and moves the exam to key_review.
func (r *AnswerKeyRepo) Complete(
	ctx context.Context,
	in domain.CompleteAnswerKeyInput,
) (*domain.AnswerKeyRecord, error) {
	raw, err := json.Marshal(in.Extracted)
	if err != nil {
		return nil, fmt.Errorf("encode extracted answer key for job %s: %w", in.JobID, err)
	}
	row, err := r.q.CompleteAnswerKeyExtraction(ctx, sqlcgen.CompleteAnswerKeyExtractionParams{
		ID:            in.JobID,
		TeacherID:     in.TeacherID,
		Column3:       raw,
		Model:         &in.Model,
		PromptVersion: &in.PromptVersion,
		Attempts:      int32(in.Attempts),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("complete answer-key extraction for job %s: %w", in.JobID, err)
	}
	return toDomainAnswerKeyCompleteRow(row)
}

// Fail records a stable error code for a claimed extraction job.
func (r *AnswerKeyRepo) Fail(ctx context.Context, teacherID, jobID uuid.UUID, attempts int, errorCode string) error {
	_, err := r.q.FailAnswerKeyExtraction(ctx, sqlcgen.FailAnswerKeyExtractionParams{
		ID:        jobID,
		TeacherID: teacherID,
		Attempts:  int32(attempts),
		ErrorCode: &errorCode,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("fail answer-key extraction for job %s: %w", jobID, err)
	}
	return nil
}

type answerKeyRow struct {
	ID               uuid.UUID
	ExamID           uuid.UUID
	TeacherID        uuid.UUID
	ImagePaths       []string
	ExtractionStatus string
	InputMethod      string
	ErrorCode        *string
	Attempts         int32
	Extracted        []byte
	Confirmed        []byte
	ConfirmedAt      pgtype.Timestamptz
	Model            *string
	PromptVersion    *string
	CreatedAt        pgtype.Timestamptz
	UpdatedAt        pgtype.Timestamptz
	ExamStatus       string
}

func toDomainAnswerKeyRow(row sqlcgen.UpsertAnswerKeyExtractionRow) (*domain.AnswerKeyRecord, error) {
	return toDomainAnswerKeyRecord(answerKeyRow{
		ID: row.ID, ExamID: row.ExamID, TeacherID: row.TeacherID,
		ImagePaths: row.ImagePaths, ExtractionStatus: row.ExtractionStatus,
		InputMethod: row.InputMethod, ErrorCode: row.ErrorCode, Attempts: row.Attempts,
		Extracted: row.Extracted, Confirmed: row.Confirmed, ConfirmedAt: row.ConfirmedAt,
		Model: row.Model, PromptVersion: row.PromptVersion,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, ExamStatus: row.ExamStatus,
	})
}

func toDomainAnswerKeyConfirmRow(row sqlcgen.ConfirmAnswerKeyRow) (*domain.AnswerKeyRecord, error) {
	return toDomainAnswerKeyRecord(answerKeyRow{
		ID: row.ID, ExamID: row.ExamID, TeacherID: row.TeacherID,
		ImagePaths: row.ImagePaths, ExtractionStatus: row.ExtractionStatus,
		InputMethod: row.InputMethod, ErrorCode: row.ErrorCode, Attempts: row.Attempts,
		Extracted: row.Extracted, Confirmed: row.Confirmed, ConfirmedAt: row.ConfirmedAt,
		Model: row.Model, PromptVersion: row.PromptVersion,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, ExamStatus: row.ExamStatus,
	})
}

func toDomainAnswerKeyCompleteRow(row sqlcgen.CompleteAnswerKeyExtractionRow) (*domain.AnswerKeyRecord, error) {
	return toDomainAnswerKeyRecord(answerKeyRow{
		ID: row.ID, ExamID: row.ExamID, TeacherID: row.TeacherID,
		ImagePaths: row.ImagePaths, ExtractionStatus: row.ExtractionStatus,
		InputMethod: row.InputMethod, ErrorCode: row.ErrorCode, Attempts: row.Attempts,
		Extracted: row.Extracted, Confirmed: row.Confirmed, ConfirmedAt: row.ConfirmedAt,
		Model: row.Model, PromptVersion: row.PromptVersion,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, ExamStatus: row.ExamStatus,
	})
}

func toDomainAnswerKeyRecord(row answerKeyRow) (*domain.AnswerKeyRecord, error) {
	record := &domain.AnswerKeyRecord{
		ID:               row.ID,
		ExamID:           row.ExamID,
		TeacherID:        row.TeacherID,
		ExamStatus:       domain.ExamStatus(row.ExamStatus),
		ImagePaths:       row.ImagePaths,
		ExtractionStatus: domain.ExtractionStatus(row.ExtractionStatus),
		InputMethod:      domain.AnswerKeyInputMethod(row.InputMethod),
		ErrorCode:        row.ErrorCode,
		Attempts:         int(row.Attempts),
		Model:            row.Model,
		PromptVersion:    row.PromptVersion,
		CreatedAt:        row.CreatedAt.Time,
		UpdatedAt:        row.UpdatedAt.Time,
	}
	if row.ConfirmedAt.Valid {
		confirmedAt := row.ConfirmedAt.Time
		record.ConfirmedAt = &confirmedAt
	}
	if len(row.Extracted) > 0 {
		var key domain.AnswerKey
		if err := json.Unmarshal(row.Extracted, &key); err != nil {
			return nil, fmt.Errorf("decode extracted answer key for exam %s: %w", row.ExamID, err)
		}
		record.Extracted = &key
	}
	if len(row.Confirmed) > 0 {
		var key domain.AnswerKey
		if err := json.Unmarshal(row.Confirmed, &key); err != nil {
			return nil, fmt.Errorf("decode confirmed answer key for exam %s: %w", row.ExamID, err)
		}
		record.Confirmed = &key
	}
	return record, nil
}
