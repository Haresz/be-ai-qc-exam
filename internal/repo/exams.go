package repo

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ai-qc-exam/backend/internal/domain"
	sqlcgen "github.com/ai-qc-exam/backend/internal/repo/sqlc"
)

// ExamRepo is the teacher-scoped persistence for exams.
type ExamRepo struct {
	q *sqlcgen.Queries
}

// NewExamRepo builds an exam repository over db.
func NewExamRepo(db sqlcgen.DBTX) *ExamRepo {
	return &ExamRepo{q: sqlcgen.New(db)}
}

// Create inserts a draft exam for teacherID.
func (r *ExamRepo) Create(ctx context.Context, teacherID uuid.UUID, in domain.CreateExamInput) (*domain.Exam, error) {
	row, err := r.q.CreateExam(ctx, sqlcgen.CreateExamParams{
		TeacherID: teacherID,
		Title:     in.Title,
		Subject:   nilIfEmpty(in.Subject),
		ClassName: nilIfEmpty(in.ClassName),
	})
	if err != nil {
		return nil, fmt.Errorf("insert exam: %w", err)
	}
	return toDomainExam(row), nil
}

// Get returns one exam owned by teacherID or domain.ErrNotFound.
func (r *ExamRepo) Get(ctx context.Context, teacherID, id uuid.UUID) (*domain.Exam, error) {
	row, err := r.q.GetExam(ctx, sqlcgen.GetExamParams{ID: id, TeacherID: teacherID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("query exam %s: %w", id, err)
	}
	return toDomainExam(row), nil
}

// List returns exams owned by teacherID, newest first.
func (r *ExamRepo) List(ctx context.Context, teacherID uuid.UUID, filter domain.ListExamsFilter) ([]domain.Exam, error) {
	var status *string
	if filter.Status != nil {
		value := string(*filter.Status)
		status = &value
	}
	rows, err := r.q.ListExams(ctx, sqlcgen.ListExamsParams{
		TeacherID: teacherID,
		Status:    status,
		Limit:     clampInt32(filter.Limit),
		Offset:    clampInt32(filter.Offset),
	})
	if err != nil {
		return nil, fmt.Errorf("list exams: %w", err)
	}
	exams := make([]domain.Exam, 0, len(rows))
	for _, row := range rows {
		exams = append(exams, *toDomainExam(row))
	}
	return exams, nil
}

// Update replaces the editable fields of an exam owned by teacherID.
func (r *ExamRepo) Update(ctx context.Context, teacherID, id uuid.UUID, in domain.CreateExamInput) (*domain.Exam, error) {
	row, err := r.q.UpdateExam(ctx, sqlcgen.UpdateExamParams{
		ID:        id,
		TeacherID: teacherID,
		Title:     in.Title,
		Subject:   nilIfEmpty(in.Subject),
		ClassName: nilIfEmpty(in.ClassName),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("update exam %s: %w", id, err)
	}
	return toDomainExam(row), nil
}

// Delete permanently removes an exam and returns all image paths that were
// attached to its answer key and submissions.
func (r *ExamRepo) Delete(ctx context.Context, teacherID, id uuid.UUID) ([]string, error) {
	paths, err := r.q.DeleteExam(ctx, sqlcgen.DeleteExamParams{ID: id, TeacherID: teacherID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("delete exam %s: %w", id, err)
	}
	return paths, nil
}

// Archive soft-deletes an exam owned by teacherID.
func (r *ExamRepo) Archive(ctx context.Context, teacherID, id uuid.UUID) (*domain.Exam, error) {
	row, err := r.q.ArchiveExam(ctx, sqlcgen.ArchiveExamParams{ID: id, TeacherID: teacherID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("archive exam %s: %w", id, err)
	}
	return toDomainExam(row), nil
}

func toDomainExam(row sqlcgen.Exam) *domain.Exam {
	return &domain.Exam{
		ID:        row.ID,
		TeacherID: row.TeacherID,
		Title:     row.Title,
		Subject:   derefString(row.Subject),
		ClassName: derefString(row.ClassName),
		Status:    domain.ExamStatus(row.Status),
		CreatedAt: row.CreatedAt.Time,
		UpdatedAt: row.UpdatedAt.Time,
	}
}

func nilIfEmpty(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func clampInt32(value int) int32 {
	if value < 0 {
		return 0
	}
	const maxInt32 = int(^uint32(0) >> 1)
	if value > maxInt32 {
		return int32(maxInt32)
	}
	return int32(value)
}
