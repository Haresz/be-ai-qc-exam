package service_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/ai-qc-exam/backend/internal/domain"
	"github.com/ai-qc-exam/backend/internal/service"
)

type fakeExamRepo struct {
	deletePaths []string
	deleteErr   error
	deletedID   uuid.UUID
}

func (f *fakeExamRepo) Create(context.Context, uuid.UUID, domain.CreateExamInput) (*domain.Exam, error) {
	return nil, errors.New("unexpected")
}

func (f *fakeExamRepo) Get(context.Context, uuid.UUID, uuid.UUID) (*domain.Exam, error) {
	return nil, errors.New("unexpected")
}

func (f *fakeExamRepo) List(context.Context, uuid.UUID, domain.ListExamsFilter) ([]domain.Exam, error) {
	return nil, errors.New("unexpected")
}

func (f *fakeExamRepo) Update(context.Context, uuid.UUID, uuid.UUID, domain.CreateExamInput) (*domain.Exam, error) {
	return nil, errors.New("unexpected")
}

func (f *fakeExamRepo) Archive(context.Context, uuid.UUID, uuid.UUID) (*domain.Exam, error) {
	return nil, errors.New("unexpected")
}

func (f *fakeExamRepo) Delete(_ context.Context, _ uuid.UUID, id uuid.UUID) ([]string, error) {
	f.deletedID = id
	if f.deleteErr != nil {
		return nil, f.deleteErr
	}
	return f.deletePaths, nil
}

type fakeObjectDeleter struct {
	deleted []string
	err     error
}

func (f *fakeObjectDeleter) DeleteObjects(_ context.Context, paths []string) error {
	f.deleted = append([]string(nil), paths...)
	return f.err
}

func TestExamServiceDeletePermanent(t *testing.T) {
	t.Parallel()

	teacherID := uuid.New()
	examID := uuid.New()

	repo := &fakeExamRepo{deletePaths: []string{"t/e/key.jpg", "", "t/e/sub.jpg", "t/e/key.jpg"}}
	objects := &fakeObjectDeleter{}
	svc := service.NewExamService(repo, service.ExamCleanup{Deleter: repo, Objects: objects})

	require.NoError(t, svc.DeletePermanent(t.Context(), teacherID, examID))
	require.Equal(t, examID, repo.deletedID)
	require.Equal(t, []string{"t/e/key.jpg", "t/e/sub.jpg"}, objects.deleted)

	// Storage error is surfaced to caller.
	objects.err = errors.New("storage down")
	err := svc.DeletePermanent(t.Context(), teacherID, examID)
	require.ErrorContains(t, err, "storage down")

	// Missing cleanup configuration fails explicitly.
	unconfigured := service.NewExamService(repo)
	err = unconfigured.DeletePermanent(t.Context(), teacherID, examID)
	require.ErrorContains(t, err, "not configured")
}
