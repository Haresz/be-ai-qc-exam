package service

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/ai-qc-exam/backend/internal/domain"
	"github.com/ai-qc-exam/backend/internal/storage"
)

type stubExamRepo struct {
	exam *domain.Exam
	err  error
}

func (s stubExamRepo) Create(context.Context, uuid.UUID, domain.CreateExamInput) (*domain.Exam, error) {
	return nil, nil
}

func (s stubExamRepo) Get(context.Context, uuid.UUID, uuid.UUID) (*domain.Exam, error) {
	return s.exam, s.err
}

func (s stubExamRepo) List(context.Context, uuid.UUID, domain.ListExamsFilter) ([]domain.Exam, error) {
	return nil, nil
}

func (s stubExamRepo) Update(context.Context, uuid.UUID, uuid.UUID, domain.CreateExamInput) (*domain.Exam, error) {
	return nil, nil
}

func (s stubExamRepo) Archive(context.Context, uuid.UUID, uuid.UUID) (*domain.Exam, error) {
	return nil, nil
}

type stubAnswerKeyRepo struct {
	record    *domain.AnswerKeyRecord
	err       error
	retryErr  error
	manualErr error
}

func (s stubAnswerKeyRepo) StartExtraction(context.Context, uuid.UUID, uuid.UUID, []string) (*domain.AnswerKeyRecord, error) {
	return s.record, s.err
}

func (s stubAnswerKeyRepo) Retry(context.Context, uuid.UUID, uuid.UUID) (*domain.AnswerKeyRecord, error) {
	if s.retryErr != nil {
		return nil, s.retryErr
	}
	return s.record, s.err
}

func (s stubAnswerKeyRepo) SaveManual(context.Context, uuid.UUID, uuid.UUID, domain.AnswerKey) (*domain.AnswerKeyRecord, error) {
	if s.manualErr != nil {
		return nil, s.manualErr
	}
	return s.record, s.err
}

func (s stubAnswerKeyRepo) Get(context.Context, uuid.UUID, uuid.UUID) (*domain.AnswerKeyRecord, error) {
	return s.record, s.err
}

func (s stubAnswerKeyRepo) Confirm(context.Context, uuid.UUID, uuid.UUID, domain.AnswerKey) (*domain.AnswerKeyRecord, error) {
	return s.record, s.err
}

type stubUploadSigner struct{}

func (stubUploadSigner) CreateSignedUploadURL(context.Context, string) (storage.SignedUpload, error) {
	return storage.SignedUpload{}, nil
}

func TestConfirmedKeyForGradingRequiresConfirmedKey(t *testing.T) {
	t.Parallel()

	teacherID, examID := uuid.New(), uuid.New()
	exam := &domain.Exam{ID: examID, TeacherID: teacherID, Status: domain.ExamStatusDraft}
	confirmed := domain.AnswerKey{Sections: []domain.AnswerKeySection{
		{Type: domain.SectionMultipleChoice, Items: []domain.AnswerKeyItem{{Number: 1, Value: "a", Status: domain.AnswerStatusClear}}},
	}}

	tests := []struct {
		name    string
		record  *domain.AnswerKeyRecord
		err     error
		wantErr error
	}{
		{name: "no key row", err: domain.ErrNotFound, wantErr: domain.ErrKeyNotConfirmed},
		{name: "processing", record: &domain.AnswerKeyRecord{ExamStatus: domain.ExamStatusDraft, ExtractionStatus: domain.ExtractionStatusProcessing}, wantErr: domain.ErrKeyNotConfirmed},
		{name: "extracted but unconfirmed", record: &domain.AnswerKeyRecord{ExamStatus: domain.ExamStatusKeyReview, ExtractionStatus: domain.ExtractionStatusDone, Extracted: &confirmed}, wantErr: domain.ErrKeyNotConfirmed},
		{name: "confirmed", record: &domain.AnswerKeyRecord{ExamStatus: domain.ExamStatusKeyConfirmed, ExtractionStatus: domain.ExtractionStatusDone, Confirmed: &confirmed}},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			svc := NewAnswerKeyService(stubExamRepo{exam: exam}, stubAnswerKeyRepo{record: tc.record, err: tc.err}, stubUploadSigner{})
			got, err := svc.ConfirmedKeyForGrading(t.Context(), teacherID, examID)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, confirmed, got)
		})
	}
}

func TestStartExtractionRejectsForeignPaths(t *testing.T) {
	t.Parallel()

	teacherID, examID := uuid.New(), uuid.New()
	exam := &domain.Exam{ID: examID, TeacherID: teacherID, Status: domain.ExamStatusDraft}
	svc := NewAnswerKeyService(stubExamRepo{exam: exam}, stubAnswerKeyRepo{}, stubUploadSigner{})

	_, err := svc.StartExtraction(t.Context(), teacherID, examID, []string{uuid.NewString() + "/" + examID.String() + "/key.jpg"})
	require.ErrorIs(t, err, domain.ErrInvalidInput)
}

func TestRetryRejectsWhenNoImages(t *testing.T) {
	t.Parallel()

	teacherID, examID := uuid.New(), uuid.New()
	exam := &domain.Exam{ID: examID, TeacherID: teacherID, Status: domain.ExamStatusDraft}
	svc := NewAnswerKeyService(stubExamRepo{exam: exam}, stubAnswerKeyRepo{record: &domain.AnswerKeyRecord{
		ExamStatus:       domain.ExamStatusDraft,
		ExtractionStatus: domain.ExtractionStatusFailed,
		InputMethod:      domain.AnswerKeyInputAI,
		ImagePaths:       nil,
	}}, stubUploadSigner{})

	_, err := svc.Retry(t.Context(), teacherID, examID)
	require.ErrorIs(t, err, domain.ErrConflict)
}

func TestSaveManualRejectsWhileProcessing(t *testing.T) {
	t.Parallel()

	teacherID, examID := uuid.New(), uuid.New()
	exam := &domain.Exam{ID: examID, TeacherID: teacherID, Status: domain.ExamStatusDraft}
	svc := NewAnswerKeyService(stubExamRepo{exam: exam}, stubAnswerKeyRepo{record: &domain.AnswerKeyRecord{
		ExamStatus:       domain.ExamStatusDraft,
		ExtractionStatus: domain.ExtractionStatusProcessing,
		InputMethod:      domain.AnswerKeyInputAI,
	}}, stubUploadSigner{})

	_, err := svc.SaveManual(t.Context(), teacherID, examID, domain.AnswerKey{Sections: []domain.AnswerKeySection{
		{Type: domain.SectionMultipleChoice, Items: []domain.AnswerKeyItem{{Number: 1, Value: "a", Status: domain.AnswerStatusClear}}},
	}})
	require.ErrorIs(t, err, domain.ErrConflict)
}
