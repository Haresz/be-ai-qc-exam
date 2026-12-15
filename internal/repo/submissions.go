package repo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/ai-qc-exam/backend/internal/domain"
	sqlcgen "github.com/ai-qc-exam/backend/internal/repo/sqlc"
)

// SubmissionRepo is the teacher-scoped persistence for submissions, results,
// and grading jobs.
type SubmissionRepo struct {
	q *sqlcgen.Queries
}

// NewSubmissionRepo builds a submission repository over db.
func NewSubmissionRepo(db sqlcgen.DBTX) *SubmissionRepo {
	return &SubmissionRepo{q: sqlcgen.New(db)}
}

// CreateOrGet inserts a submission or returns the existing row for the same
// teacher and upload_id. The boolean reports whether a row was inserted.
func (r *SubmissionRepo) CreateOrGet(
	ctx context.Context,
	teacherID, examID uuid.UUID,
	in domain.CreateSubmissionInput,
) (*domain.Submission, bool, error) {
	row, err := r.q.CreateSubmission(ctx, sqlcgen.CreateSubmissionParams{
		ExamID:      examID,
		TeacherID:   teacherID,
		UploadID:    in.UploadID,
		StudentName: in.StudentName,
		Absen:       int32Pointer(in.Absen),
		ClassName:   in.ClassName,
		ImagePaths:  in.ImagePaths,
	})
	created := err == nil
	if errors.Is(err, pgx.ErrNoRows) {
		id, lookupErr := r.q.GetSubmissionIDByUploadID(ctx, sqlcgen.GetSubmissionIDByUploadIDParams{
			TeacherID: teacherID,
			UploadID:  in.UploadID,
		})
		if errors.Is(lookupErr, pgx.ErrNoRows) {
			return nil, false, domain.ErrNotFound
		}
		if lookupErr != nil {
			return nil, false, fmt.Errorf("get submission by upload id %s: %w", in.UploadID, lookupErr)
		}
		record, getErr := r.Get(ctx, teacherID, id)
		return record, false, getErr
	}
	if err != nil {
		return nil, false, fmt.Errorf("insert submission for exam %s: %w", examID, err)
	}
	record, err := r.Get(ctx, teacherID, row.ID)
	return record, created, err
}

// Get returns one teacher-owned submission with its result row, if present.
func (r *SubmissionRepo) Get(ctx context.Context, teacherID, id uuid.UUID) (*domain.Submission, error) {
	row, err := r.q.GetSubmission(ctx, sqlcgen.GetSubmissionParams{ID: id, TeacherID: teacherID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get submission %s: %w", id, err)
	}
	return toDomainSubmissionRow(submissionRow{
		ID: row.ID, ExamID: row.ExamID, TeacherID: row.TeacherID, UploadID: row.UploadID,
		StudentName: row.StudentName, Absen: row.Absen, ClassName: row.ClassName,
		ImagePaths: row.ImagePaths, Status: row.Status, ErrorCode: row.ErrorCode,
		Attempts: row.Attempts, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		ExamStatus: row.ExamStatus, ResultID: row.ResultID,
		ResultSubmissionID: row.ResultSubmissionID, ResultTeacherID: row.ResultTeacherID,
		ResultExtracted: row.ResultExtracted, ResultAIResult: row.ResultAiResult,
		ResultFinalResult: row.ResultFinalResult,
		ResultAITotal:     row.ResultAiTotalCentipoints,
		ResultFinalTotal:  row.ResultFinalTotalCentipoints,
		ResultMax:         row.ResultMaxCentipoints, ResultModel: row.ResultModel,
		ResultPromptVersion: row.ResultPromptVersion, ResultFinalizedAt: row.ResultFinalizedAt,
		ResultCreatedAt: row.ResultCreatedAt, ResultUpdatedAt: row.ResultUpdatedAt,
	})
}

// List returns submissions for one teacher-owned exam, newest first.
func (r *SubmissionRepo) List(
	ctx context.Context,
	teacherID, examID uuid.UUID,
	filter domain.ListSubmissionsFilter,
) ([]domain.Submission, error) {
	var status *string
	if filter.Status != nil {
		value := string(*filter.Status)
		status = &value
	}
	rows, err := r.q.ListSubmissions(ctx, sqlcgen.ListSubmissionsParams{
		ExamID:    examID,
		TeacherID: teacherID,
		Status:    status,
		Limit:     clampInt32(filter.Limit),
		Offset:    clampInt32(filter.Offset),
	})
	if err != nil {
		return nil, fmt.Errorf("list submissions for exam %s: %w", examID, err)
	}
	out := make([]domain.Submission, 0, len(rows))
	for _, row := range rows {
		record, err := toDomainSubmissionRow(submissionRow{
			ID: row.ID, ExamID: row.ExamID, TeacherID: row.TeacherID, UploadID: row.UploadID,
			StudentName: row.StudentName, Absen: row.Absen, ClassName: row.ClassName,
			ImagePaths: row.ImagePaths, Status: row.Status, ErrorCode: row.ErrorCode,
			Attempts: row.Attempts, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
			ExamStatus: row.ExamStatus, ResultID: row.ResultID,
			ResultSubmissionID: row.ResultSubmissionID, ResultTeacherID: row.ResultTeacherID,
			ResultExtracted: row.ResultExtracted, ResultAIResult: row.ResultAiResult,
			ResultFinalResult: row.ResultFinalResult,
			ResultAITotal:     row.ResultAiTotalCentipoints,
			ResultFinalTotal:  row.ResultFinalTotalCentipoints,
			ResultMax:         row.ResultMaxCentipoints, ResultModel: row.ResultModel,
			ResultPromptVersion: row.ResultPromptVersion, ResultFinalizedAt: row.ResultFinalizedAt,
			ResultCreatedAt: row.ResultCreatedAt, ResultUpdatedAt: row.ResultUpdatedAt,
		})
		if err != nil {
			return nil, err
		}
		out = append(out, *record)
	}
	return out, nil
}

// UpdateStudent replaces the student metadata fields on one submission.
func (r *SubmissionRepo) UpdateStudent(
	ctx context.Context,
	teacherID, id uuid.UUID,
	studentName *string,
	absen *int,
	className *string,
) (*domain.Submission, error) {
	_, err := r.q.UpdateSubmissionStudent(ctx, sqlcgen.UpdateSubmissionStudentParams{
		ID:          id,
		TeacherID:   teacherID,
		StudentName: studentName,
		Absen:       int32Pointer(absen),
		ClassName:   className,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("update student info for submission %s: %w", id, err)
	}
	return r.Get(ctx, teacherID, id)
}

// Finalize stores the teacher-final breakdown without modifying ai_result.
func (r *SubmissionRepo) Finalize(
	ctx context.Context,
	teacherID, id uuid.UUID,
	result domain.ScoreResult,
) (*domain.SubmissionResult, error) {
	raw, err := json.Marshal(result)
	if err != nil {
		return nil, fmt.Errorf("encode final result for submission %s: %w", id, err)
	}
	total, err := int32Value(result.TotalCentipoints)
	if err != nil {
		return nil, fmt.Errorf("final total for submission %s: %w", id, err)
	}
	row, err := r.q.FinalizeSubmission(ctx, sqlcgen.FinalizeSubmissionParams{
		ID:                    id,
		TeacherID:             teacherID,
		FinalResult:           raw,
		FinalTotalCentipoints: &total,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrConflict
	}
	if err != nil {
		return nil, fmt.Errorf("finalize submission %s: %w", id, err)
	}
	return toDomainSubmissionResultRow(row)
}

// Claim leases one unlocked processing submission job.
func (r *SubmissionRepo) Claim(ctx context.Context, lease time.Duration) (*domain.SubmissionJob, error) {
	seconds := int32(lease.Seconds())
	if seconds < 1 {
		seconds = 1
	}
	row, err := r.q.ClaimSubmission(ctx, seconds)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("claim submission: %w", err)
	}
	return &domain.SubmissionJob{
		ID:         row.ID,
		ExamID:     row.ExamID,
		TeacherID:  row.TeacherID,
		ImagePaths: row.ImagePaths,
		Attempts:   int(row.Attempts),
	}, nil
}

// Complete writes the extraction and AI result, then moves the submission to
// review_needed or graded. Re-running a crashed job overwrites the same result row.
func (r *SubmissionRepo) Complete(ctx context.Context, in domain.CompleteSubmissionInput) error {
	extracted, err := json.Marshal(in.Extracted)
	if err != nil {
		return fmt.Errorf("encode extracted sheet for submission %s: %w", in.SubmissionID, err)
	}
	aiResult, err := json.Marshal(in.AIResult)
	if err != nil {
		return fmt.Errorf("encode AI result for submission %s: %w", in.SubmissionID, err)
	}
	aiTotal, err := int32Value(in.AITotalCentipoints)
	if err != nil {
		return fmt.Errorf("AI total for submission %s: %w", in.SubmissionID, err)
	}
	maxPoints, err := int32Value(in.MaxCentipoints)
	if err != nil {
		return fmt.Errorf("max points for submission %s: %w", in.SubmissionID, err)
	}
	_, err = r.q.CompleteSubmission(ctx, sqlcgen.CompleteSubmissionParams{
		Status:             string(in.Status),
		StudentName:        in.StudentName,
		Absen:              int32Pointer(in.Absen),
		ClassName:          in.ClassName,
		ID:                 in.SubmissionID,
		TeacherID:          in.TeacherID,
		Extracted:          extracted,
		AiResult:           aiResult,
		AiTotalCentipoints: &aiTotal,
		MaxCentipoints:     &maxPoints,
		Model:              nilIfEmpty(in.Model),
		PromptVersion:      nilIfEmpty(in.PromptVersion),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("complete submission %s: %w", in.SubmissionID, err)
	}
	return nil
}

// Fail records a stable error code for a claimed submission job.
func (r *SubmissionRepo) Fail(ctx context.Context, teacherID, id uuid.UUID, errorCode string) error {
	_, err := r.q.FailSubmission(ctx, sqlcgen.FailSubmissionParams{
		ID:        id,
		TeacherID: teacherID,
		ErrorCode: &errorCode,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("fail submission %s: %w", id, err)
	}
	return nil
}

// Reschedule releases a claimed job after a retryable error and delays the
// next claim by delay. The row stays in processing.
func (r *SubmissionRepo) Reschedule(ctx context.Context, teacherID, id uuid.UUID, delay time.Duration) error {
	millis := delay.Milliseconds()
	if millis < 1 {
		millis = 1
	}
	_, err := r.q.RescheduleSubmission(ctx, sqlcgen.RescheduleSubmissionParams{
		DelayMs:   millis,
		ID:        id,
		TeacherID: teacherID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("reschedule submission %s: %w", id, err)
	}
	return nil
}

// Retry moves a failed submission back to processing with a fresh attempt count.
func (r *SubmissionRepo) Retry(ctx context.Context, teacherID, id uuid.UUID) (*domain.Submission, error) {
	_, err := r.q.RetrySubmission(ctx, sqlcgen.RetrySubmissionParams{ID: id, TeacherID: teacherID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrConflict
	}
	if err != nil {
		return nil, fmt.Errorf("retry submission %s: %w", id, err)
	}
	return r.Get(ctx, teacherID, id)
}

type submissionRow struct {
	ID                  uuid.UUID
	ExamID              uuid.UUID
	TeacherID           uuid.UUID
	UploadID            uuid.UUID
	StudentName         *string
	Absen               *int32
	ClassName           *string
	ImagePaths          []string
	Status              string
	ErrorCode           *string
	Attempts            int32
	CreatedAt           pgtype.Timestamptz
	UpdatedAt           pgtype.Timestamptz
	ExamStatus          string
	ResultID            pgtype.UUID
	ResultSubmissionID  pgtype.UUID
	ResultTeacherID     pgtype.UUID
	ResultExtracted     []byte
	ResultAIResult      []byte
	ResultFinalResult   []byte
	ResultAITotal       *int32
	ResultFinalTotal    *int32
	ResultMax           *int32
	ResultModel         *string
	ResultPromptVersion *string
	ResultFinalizedAt   pgtype.Timestamptz
	ResultCreatedAt     pgtype.Timestamptz
	ResultUpdatedAt     pgtype.Timestamptz
}

func toDomainSubmissionRow(row submissionRow) (*domain.Submission, error) {
	record := &domain.Submission{
		ID:          row.ID,
		ExamID:      row.ExamID,
		TeacherID:   row.TeacherID,
		ExamStatus:  domain.ExamStatus(row.ExamStatus),
		UploadID:    row.UploadID,
		StudentName: row.StudentName,
		Absen:       intPointer(row.Absen),
		ClassName:   row.ClassName,
		ImagePaths:  row.ImagePaths,
		Status:      domain.SubmissionStatus(row.Status),
		ErrorCode:   row.ErrorCode,
		Attempts:    int(row.Attempts),
		CreatedAt:   row.CreatedAt.Time,
		UpdatedAt:   row.UpdatedAt.Time,
	}
	if row.ResultID.Valid {
		result := &domain.SubmissionResult{
			ID:                    uuid.UUID(row.ResultID.Bytes),
			SubmissionID:          uuid.UUID(row.ResultSubmissionID.Bytes),
			TeacherID:             uuid.UUID(row.ResultTeacherID.Bytes),
			AITotalCentipoints:    intPointer(row.ResultAITotal),
			FinalTotalCentipoints: intPointer(row.ResultFinalTotal),
			MaxCentipoints:        intPointer(row.ResultMax),
			Model:                 row.ResultModel,
			PromptVersion:         row.ResultPromptVersion,
			CreatedAt:             row.ResultCreatedAt.Time,
			UpdatedAt:             row.ResultUpdatedAt.Time,
		}
		if row.ResultFinalizedAt.Valid {
			finalizedAt := row.ResultFinalizedAt.Time
			result.FinalizedAt = &finalizedAt
		}
		if len(row.ResultExtracted) > 0 {
			var sheet domain.ExtractedSheet
			if err := json.Unmarshal(row.ResultExtracted, &sheet); err != nil {
				return nil, fmt.Errorf("decode extracted sheet for submission %s: %w", row.ID, err)
			}
			result.Extracted = &sheet
		}
		if len(row.ResultAIResult) > 0 {
			var aiResult domain.ScoreResult
			if err := json.Unmarshal(row.ResultAIResult, &aiResult); err != nil {
				return nil, fmt.Errorf("decode AI result for submission %s: %w", row.ID, err)
			}
			result.AIResult = &aiResult
		}
		if len(row.ResultFinalResult) > 0 {
			var finalResult domain.ScoreResult
			if err := json.Unmarshal(row.ResultFinalResult, &finalResult); err != nil {
				return nil, fmt.Errorf("decode final result for submission %s: %w", row.ID, err)
			}
			result.FinalResult = &finalResult
		}
		record.Result = result
	}
	return record, nil
}

func toDomainSubmissionResultRow(row sqlcgen.SubmissionResult) (*domain.SubmissionResult, error) {
	result := &domain.SubmissionResult{
		ID:                    row.ID,
		SubmissionID:          row.SubmissionID,
		TeacherID:             row.TeacherID,
		AITotalCentipoints:    intPointer(row.AiTotalCentipoints),
		FinalTotalCentipoints: intPointer(row.FinalTotalCentipoints),
		MaxCentipoints:        intPointer(row.MaxCentipoints),
		Model:                 row.Model,
		PromptVersion:         row.PromptVersion,
		CreatedAt:             row.CreatedAt.Time,
		UpdatedAt:             row.UpdatedAt.Time,
	}
	if row.FinalizedAt.Valid {
		finalizedAt := row.FinalizedAt.Time
		result.FinalizedAt = &finalizedAt
	}
	if len(row.Extracted) > 0 {
		var sheet domain.ExtractedSheet
		if err := json.Unmarshal(row.Extracted, &sheet); err != nil {
			return nil, fmt.Errorf("decode extracted sheet for submission %s: %w", row.SubmissionID, err)
		}
		result.Extracted = &sheet
	}
	if len(row.AiResult) > 0 {
		var aiResult domain.ScoreResult
		if err := json.Unmarshal(row.AiResult, &aiResult); err != nil {
			return nil, fmt.Errorf("decode AI result for submission %s: %w", row.SubmissionID, err)
		}
		result.AIResult = &aiResult
	}
	if len(row.FinalResult) > 0 {
		var finalResult domain.ScoreResult
		if err := json.Unmarshal(row.FinalResult, &finalResult); err != nil {
			return nil, fmt.Errorf("decode final result for submission %s: %w", row.SubmissionID, err)
		}
		result.FinalResult = &finalResult
	}
	return result, nil
}

func intPointer(value *int32) *int {
	if value == nil {
		return nil
	}
	converted := int(*value)
	return &converted
}

func int32Pointer(value *int) *int32 {
	if value == nil {
		return nil
	}
	converted := int32(*value) //nolint:gosec // absen is validated against int32 bounds before persistence
	return &converted
}

func int32Value(value int) (int32, error) {
	if value < math.MinInt32 || value > math.MaxInt32 {
		return 0, fmt.Errorf("value %d is outside int32 range", value)
	}
	return int32(value), nil
}
