package e2e

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ai-qc-exam/backend/internal/domain"
	"github.com/ai-qc-exam/backend/internal/httpapi"
	"github.com/ai-qc-exam/backend/internal/repo"
	"github.com/ai-qc-exam/backend/internal/testkit/fakeai"
	"github.com/ai-qc-exam/backend/internal/testkit/fakestorage"
	"github.com/ai-qc-exam/backend/internal/testkit/testapp"
)

func answerKeyResponse(seed string) domain.ExtractedKey {
	return domain.ExtractedKey{Sections: []domain.AnswerKeySection{
		{Type: domain.SectionMultipleChoice, Items: []domain.AnswerKeyItem{
			{Number: 1, Value: "a", RawText: seed + "1", Status: domain.AnswerStatusClear},
			{Number: 2, Value: "b", RawText: seed + "2", Status: domain.AnswerStatusClear},
		}},
		{Type: domain.SectionEssay, Items: []domain.AnswerKeyItem{
			{Number: 1, Value: "main idea", RawText: seed + "essay", Status: domain.AnswerStatusClear},
		}},
	}}
}

func TestAnswerKeyFlow(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	fakeAI := fakeai.New().OnExtractAnswerKey(func(context.Context, [][]byte, string) (domain.ExtractedKey, error) {
		key := answerKeyResponse("")
		if calls.Add(1) == 2 {
			key.Sections[0].Items[1].Value = "x"
		}
		return key, nil
	})
	store := fakestorage.New()
	app := testapp.Start(t, testapp.WithAI(fakeAI), testapp.WithStorage(store))
	teacher := app.NewTeacher(t)
	exam := teacher.CreateExam(t, "Answer Key Flow")

	resp := teacher.Do(t, http.MethodPost, "/v1/exams/"+exam.ID+"/answer-key/upload-url", httpapi.AnswerKeyUploadURLRequest{ //nolint:bodyclose // closed by DecodeJSON
		FileName:    "kunci.jpg",
		ContentType: "image/jpeg",
		SizeBytes:   2048,
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	upload := testapp.DecodeJSON[httpapi.AnswerKeyUploadURLResponse](t, resp)
	require.NotEmpty(t, upload.UploadURL)
	require.NotEmpty(t, upload.Token)
	require.True(t, strings.HasPrefix(upload.Path, teacher.ID.String()+"/"+exam.ID+"/"))
	store.Put(upload.Path, []byte("synthetic-image"))

	resp = teacher.Do(t, http.MethodPost, "/v1/exams/"+exam.ID+"/answer-key/extract", httpapi.ExtractAnswerKeyRequest{ //nolint:bodyclose // closed by DecodeJSON
		ImagePaths: []string{upload.Path},
	})
	require.Equal(t, http.StatusAccepted, resp.StatusCode)
	accepted := testapp.DecodeJSON[httpapi.AnswerKeyResponse](t, resp)
	require.Equal(t, "processing", accepted.ExtractionStatus)

	var got httpapi.AnswerKeyResponse
	require.Eventually(t, func() bool {
		resp := teacher.Do(t, http.MethodGet, "/v1/exams/"+exam.ID+"/answer-key", nil)
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			return false
		}
		got = testapp.DecodeJSON[httpapi.AnswerKeyResponse](t, resp)
		return got.ExtractionStatus == "done"
	}, 10*time.Second, 100*time.Millisecond)

	require.Equal(t, "key_review", got.ExamStatus)
	require.NotNil(t, got.Extracted)
	require.Nil(t, got.Confirmed)
	require.Equal(t, "a", got.Extracted.Sections[0].Items[0].Value)
	require.Equal(t, "clear", got.Extracted.Sections[0].Items[0].Status)
	require.Equal(t, "ambiguous", got.Extracted.Sections[0].Items[1].Status)
	require.Equal(t, "test-model", *got.Model)
	require.Equal(t, "v1", *got.PromptVersion)

	key, submission, essay := fakeAI.Calls()
	require.Equal(t, 2, key)
	require.Zero(t, submission)
	require.Zero(t, essay)

	got.Extracted.Sections[0].Items[1].Value = "b"
	got.Extracted.Sections[0].Items[1].RawText = ""
	got.Extracted.Sections[0].Items[1].Status = "clear"
	resp = teacher.Do(t, http.MethodPut, "/v1/exams/"+exam.ID+"/answer-key/confirm", httpapi.ConfirmAnswerKeyRequest{ //nolint:bodyclose // closed by DecodeJSON
		Sections: got.Extracted.Sections,
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	confirmed := testapp.DecodeJSON[httpapi.AnswerKeyResponse](t, resp)
	require.Equal(t, "key_confirmed", confirmed.ExamStatus)
	require.NotNil(t, confirmed.ConfirmedAt)
	require.NotNil(t, confirmed.Confirmed)
	require.Equal(t, "b", confirmed.Confirmed.Sections[0].Items[1].Value)
	require.Equal(t, "ambiguous", confirmed.Extracted.Sections[0].Items[1].Status)

	updatedExam := teacher.GetExam(t, exam.ID)
	require.Equal(t, "key_confirmed", updatedExam.Status)
}

func TestAnswerKeyTeacherIsolationAndState(t *testing.T) {
	t.Parallel()

	store := fakestorage.New()
	app := testapp.Start(t, testapp.WithStorage(store), testapp.WithoutWorker())
	teacherA := app.NewTeacher(t)
	teacherB := app.NewTeacher(t)
	examA := teacherA.CreateExam(t, "A's answer key")
	examB := teacherB.CreateExam(t, "B's exam")

	uploadRequest := httpapi.AnswerKeyUploadURLRequest{FileName: "key.png", ContentType: "image/png", SizeBytes: 1024}

	resp := teacherA.Do(t, http.MethodGet, "/v1/exams/"+examA.ID+"/answer-key", nil) //nolint:bodyclose // closed by requireErrorCode
	requireErrorCode(t, resp, http.StatusNotFound, "not_found")

	resp = teacherB.Do(t, http.MethodPost, "/v1/exams/"+examA.ID+"/answer-key/upload-url", uploadRequest) //nolint:bodyclose // closed by requireErrorCode
	requireErrorCode(t, resp, http.StatusNotFound, "not_found")

	resp = teacherA.Do(t, http.MethodPost, "/v1/exams/"+examA.ID+"/answer-key/upload-url", uploadRequest) //nolint:bodyclose // closed by DecodeJSON
	require.Equal(t, http.StatusOK, resp.StatusCode)
	upload := testapp.DecodeJSON[httpapi.AnswerKeyUploadURLResponse](t, resp)
	require.True(t, strings.HasPrefix(upload.Path, teacherA.ID.String()+"/"+examA.ID+"/"))

	resp = teacherB.Do(t, http.MethodPost, "/v1/exams/"+examA.ID+"/answer-key/extract", httpapi.ExtractAnswerKeyRequest{ //nolint:bodyclose // closed by requireErrorCode
		ImagePaths: []string{upload.Path},
	})
	requireErrorCode(t, resp, http.StatusNotFound, "not_found")

	resp = teacherA.Do(t, http.MethodPost, "/v1/exams/"+examA.ID+"/answer-key/extract", httpapi.ExtractAnswerKeyRequest{ //nolint:bodyclose // closed by DecodeJSON
		ImagePaths: []string{upload.Path},
	})
	require.Equal(t, http.StatusAccepted, resp.StatusCode)
	_ = testapp.DecodeJSON[httpapi.AnswerKeyResponse](t, resp)

	resp = teacherB.Do(t, http.MethodGet, "/v1/exams/"+examA.ID+"/answer-key", nil) //nolint:bodyclose // closed by requireErrorCode
	requireErrorCode(t, resp, http.StatusNotFound, "not_found")

	resp = teacherB.Do(t, http.MethodPut, "/v1/exams/"+examA.ID+"/answer-key/confirm", validConfirmRequest()) //nolint:bodyclose // closed by requireErrorCode
	requireErrorCode(t, resp, http.StatusNotFound, "not_found")

	resp = teacherA.Do(t, http.MethodPut, "/v1/exams/"+examA.ID+"/answer-key/confirm", validConfirmRequest()) //nolint:bodyclose // closed by requireErrorCode
	requireErrorCode(t, resp, http.StatusConflict, "conflict")

	before := teacherB.GetExam(t, examB.ID)
	require.Equal(t, "draft", before.Status)
}

func TestAnswerKeyValidation(t *testing.T) {
	t.Parallel()

	store := fakestorage.New()
	app := testapp.Start(t, testapp.WithStorage(store), testapp.WithoutWorker())
	teacher := app.NewTeacher(t)
	exam := teacher.CreateExam(t, "Answer Key Validation")

	t.Run("bad content type", func(t *testing.T) {
		t.Parallel()
		resp := teacher.Do(t, http.MethodPost, "/v1/exams/"+exam.ID+"/answer-key/upload-url", httpapi.AnswerKeyUploadURLRequest{ //nolint:bodyclose // closed by requireErrorCode
			FileName: "key.pdf", ContentType: "application/pdf", SizeBytes: 1024,
		})
		body := requireErrorCode(t, resp, http.StatusBadRequest, "invalid_input")
		fields, ok := body.Error.Details.(map[string]any)
		require.True(t, ok)
		require.Contains(t, fields, "content_type")
	})

	t.Run("oversized upload", func(t *testing.T) {
		t.Parallel()
		resp := teacher.Do(t, http.MethodPost, "/v1/exams/"+exam.ID+"/answer-key/upload-url", httpapi.AnswerKeyUploadURLRequest{ //nolint:bodyclose // closed by requireErrorCode
			FileName: "key.jpg", ContentType: "image/jpeg", SizeBytes: 10<<20 + 1,
		})
		body := requireErrorCode(t, resp, http.StatusBadRequest, "invalid_input")
		fields, ok := body.Error.Details.(map[string]any)
		require.True(t, ok)
		require.Contains(t, fields, "size_bytes")
	})

	t.Run("empty image paths", func(t *testing.T) {
		t.Parallel()
		resp := teacher.Do(t, http.MethodPost, "/v1/exams/"+exam.ID+"/answer-key/extract", httpapi.ExtractAnswerKeyRequest{}) //nolint:bodyclose // closed by requireErrorCode
		requireErrorCode(t, resp, http.StatusBadRequest, "invalid_input")
	})

	t.Run("foreign image path", func(t *testing.T) {
		t.Parallel()
		resp := teacher.Do(t, http.MethodPost, "/v1/exams/"+exam.ID+"/answer-key/extract", httpapi.ExtractAnswerKeyRequest{ //nolint:bodyclose // closed by requireErrorCode
			ImagePaths: []string{teacher.ID.String() + "/" + exam.ID + "/../other.jpg"},
		})
		requireErrorCode(t, resp, http.StatusBadRequest, "invalid_input")
	})

	t.Run("auth required", func(t *testing.T) {
		t.Parallel()
		resp := rawRequest(t, app, http.MethodPost, "/v1/exams/"+exam.ID+"/answer-key/upload-url", "")
		requireErrorCode(t, resp, http.StatusUnauthorized, "unauthorized")
	})
}

func validConfirmRequest() httpapi.ConfirmAnswerKeyRequest {
	return httpapi.ConfirmAnswerKeyRequest{Sections: []httpapi.AnswerKeySectionDTO{
		{Type: "multiple_choice", Items: []httpapi.AnswerKeyItemDTO{{Number: 1, Value: "a", Status: "clear"}}},
	}}
}

func TestAnswerKeyExtractionFailure(t *testing.T) {
	t.Parallel()

	fakeAI := fakeai.New().OnExtractAnswerKey(func(context.Context, [][]byte, string) (domain.ExtractedKey, error) {
		return domain.ExtractedKey{}, domain.ErrAIUnavailable
	})
	store := fakestorage.New()
	app := testapp.Start(t, testapp.WithAI(fakeAI), testapp.WithStorage(store))
	teacher := app.NewTeacher(t)
	exam := teacher.CreateExam(t, "Answer Key Failure")

	resp := teacher.Do(t, http.MethodPost, "/v1/exams/"+exam.ID+"/answer-key/upload-url", httpapi.AnswerKeyUploadURLRequest{ //nolint:bodyclose // closed by DecodeJSON
		ContentType: "image/png", SizeBytes: 1024,
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	upload := testapp.DecodeJSON[httpapi.AnswerKeyUploadURLResponse](t, resp)
	store.Put(upload.Path, []byte("synthetic-image"))

	resp = teacher.Do(t, http.MethodPost, "/v1/exams/"+exam.ID+"/answer-key/extract", httpapi.ExtractAnswerKeyRequest{ //nolint:bodyclose // closed by DecodeJSON
		ImagePaths: []string{upload.Path},
	})
	require.Equal(t, http.StatusAccepted, resp.StatusCode)
	_ = testapp.DecodeJSON[httpapi.AnswerKeyResponse](t, resp)

	var got httpapi.AnswerKeyResponse
	require.Eventually(t, func() bool {
		resp := teacher.Do(t, http.MethodGet, "/v1/exams/"+exam.ID+"/answer-key", nil)
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			return false
		}
		got = testapp.DecodeJSON[httpapi.AnswerKeyResponse](t, resp)
		return got.ExtractionStatus == "failed"
	}, 10*time.Second, 100*time.Millisecond)

	require.Equal(t, "draft", got.ExamStatus)
	require.NotNil(t, got.ErrorCode)
	require.Equal(t, "ai_unavailable", *got.ErrorCode)
	require.Nil(t, got.Extracted)
}

func TestAnswerKeyClaimLockAndCrashRecovery(t *testing.T) {
	t.Parallel()

	app := testapp.Start(t, testapp.WithStorage(fakestorage.New()), testapp.WithoutWorker())
	teacher := app.NewTeacher(t)
	exam := teacher.CreateExam(t, "Answer Key Claims")

	_, err := app.DB.Pool.Exec(t.Context(),
		`insert into public.answer_keys (exam_id, teacher_id, extraction_status)
		 values ($1, $2, 'processing')`, exam.ID, teacher.ID)
	require.NoError(t, err)

	jobs := repo.NewAnswerKeyRepo(app.DB.Pool)
	first, err := jobs.Claim(t.Context(), time.Minute)
	require.NoError(t, err)
	require.Equal(t, 1, first.Attempts)

	_, err = jobs.Claim(t.Context(), time.Minute)
	require.ErrorIs(t, err, domain.ErrNotFound)

	_, err = app.DB.Pool.Exec(t.Context(),
		`update public.answer_keys set locked_until = now() - interval '1 second' where exam_id = $1`, exam.ID)
	require.NoError(t, err)

	recovered, err := jobs.Claim(t.Context(), time.Minute)
	require.NoError(t, err)
	require.Equal(t, first.ID, recovered.ID)
	require.Equal(t, 2, recovered.Attempts)
}
