package e2e

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/ai-qc-exam/backend/internal/config"
	"github.com/ai-qc-exam/backend/internal/domain"
	"github.com/ai-qc-exam/backend/internal/httpapi"
	"github.com/ai-qc-exam/backend/internal/testkit/fakeai"
	"github.com/ai-qc-exam/backend/internal/testkit/fakestorage"
	"github.com/ai-qc-exam/backend/internal/testkit/testapp"
)

func TestExamPermanentDeleteCleansDatabaseAndStorage(t *testing.T) {
	t.Parallel()

	fakeAI := fakeai.New().OnExtractSubmission(func(context.Context, [][]byte, domain.ScoringConfig) (domain.ExtractedSheet, error) {
		return submissionSheet(), nil
	}).OnGradeEssays(func(context.Context, domain.EssayGradeInput) ([]domain.EssayGrade, error) {
		return []domain.EssayGrade{{Section: domain.SectionEssay, Number: 1, ScoreQuarters: 4, Reason: "Tepat."}}, nil
	})
	store := fakestorage.New()
	app := testapp.Start(t, testapp.WithAI(fakeAI), testapp.WithStorage(store))
	teacherA := app.NewTeacher(t)
	teacherB := app.NewTeacher(t)

	exam := setupSubmissionExam(t, teacherA, fakeAI, store)
	sub := addSubmission(t, teacherA, store, exam.ID, uuid.NewString())
	_ = waitForSubmission(t, teacherA, sub.ID, "graded")

	// Collect all stored image paths from DB before deletion so we can assert
	// every single one is removed from object storage.
	var keyPaths, subPaths []string
	err := app.DB.Pool.QueryRow(t.Context(), "select image_paths from public.answer_keys where exam_id = $1", exam.ID).Scan(&keyPaths)
	require.NoError(t, err)
	err = app.DB.Pool.QueryRow(t.Context(), "select image_paths from public.submissions where id = $1", sub.ID).Scan(&subPaths)
	require.NoError(t, err)
	require.NotEmpty(t, keyPaths)
	require.NotEmpty(t, subPaths)
	for _, p := range append(keyPaths, subPaths...) {
		require.True(t, store.Has(p))
	}

	// Teacher isolation: another teacher cannot permanently delete teacherA's exam.
	resp := teacherB.Do(t, http.MethodDelete, "/v1/exams/"+exam.ID+"/permanent", nil) //nolint:bodyclose // closed by requireErrorCode
	requireErrorCode(t, resp, http.StatusNotFound, "not_found")

	resp = teacherA.Do(t, http.MethodDelete, "/v1/exams/"+exam.ID+"/permanent", nil)
	require.NoError(t, resp.Body.Close())
	require.Equal(t, http.StatusNoContent, resp.StatusCode)

	resp = teacherA.Do(t, http.MethodGet, "/v1/exams/"+exam.ID, nil) //nolint:bodyclose // closed by requireErrorCode
	requireErrorCode(t, resp, http.StatusNotFound, "not_found")

	for _, p := range append(keyPaths, subPaths...) {
		require.False(t, store.Has(p), "expected storage object %s to be deleted", p)
	}

	var count int
	err = app.DB.Pool.QueryRow(t.Context(), "select count(*) from public.exams where id = $1", exam.ID).Scan(&count)
	require.NoError(t, err)
	require.Zero(t, count)

	// Also verify query-parameter variant ?permanent=true.
	exam2 := teacherA.CreateExam(t, "Permanent via Query")
	resp = teacherA.Do(t, http.MethodDelete, "/v1/exams/"+exam2.ID+"?permanent=true", nil)
	require.NoError(t, resp.Body.Close())
	require.Equal(t, http.StatusNoContent, resp.StatusCode)

	resp = teacherA.Do(t, http.MethodDelete, "/v1/exams/"+exam2.ID+"?permanent=true", nil) //nolint:bodyclose // closed by requireErrorCode
	requireErrorCode(t, resp, http.StatusNotFound, "not_found")
}

func TestPerTeacherRateLimits(t *testing.T) {
	t.Parallel()

	store := fakestorage.New()
	app := testapp.Start(t,
		testapp.WithStorage(store),
		testapp.WithoutWorker(),
		testapp.WithConfig(func(cfg *config.Config) {
			cfg.RateLimitUploadsPerMinute = 1
			cfg.RateLimitJobsPerMinute = 1
		}),
	)
	teacherA := app.NewTeacher(t)
	teacherB := app.NewTeacher(t)

	examA := teacherA.CreateExam(t, "Rate Limit A")
	examB := teacherB.CreateExam(t, "Rate Limit B")

	uploadReq := httpapi.AnswerKeyUploadURLRequest{
		FileName:    "key.jpg",
		ContentType: "image/jpeg",
		SizeBytes:   1024,
	}

	resp := teacherA.Do(t, http.MethodPost, "/v1/exams/"+examA.ID+"/answer-key/upload-url", uploadReq) //nolint:bodyclose // closed by DecodeJSON
	require.Equal(t, http.StatusOK, resp.StatusCode)
	upload := testapp.DecodeJSON[httpapi.AnswerKeyUploadURLResponse](t, resp)

	// Second upload-url request for teacherA is rate limited.
	resp = teacherA.Do(t, http.MethodPost, "/v1/exams/"+examA.ID+"/answer-key/upload-url", uploadReq) //nolint:bodyclose // closed by requireErrorCode
	require.NotEmpty(t, resp.Header.Get("Retry-After"))
	requireErrorCode(t, resp, http.StatusTooManyRequests, "rate_limited")

	// TeacherB has an independent upload bucket.
	resp = teacherB.Do(t, http.MethodPost, "/v1/exams/"+examB.ID+"/answer-key/upload-url", uploadReq) //nolint:bodyclose // closed by DecodeJSON
	require.Equal(t, http.StatusOK, resp.StatusCode)
	_ = testapp.DecodeJSON[httpapi.AnswerKeyUploadURLResponse](t, resp)

	// Job bucket for teacherA is independent from upload bucket.
	extractReq := httpapi.ExtractAnswerKeyRequest{ImagePaths: []string{upload.Path}}
	resp = teacherA.Do(t, http.MethodPost, "/v1/exams/"+examA.ID+"/answer-key/extract", extractReq) //nolint:bodyclose // closed by DecodeJSON
	require.Equal(t, http.StatusAccepted, resp.StatusCode)
	_ = testapp.DecodeJSON[httpapi.AnswerKeyResponse](t, resp)

	resp = teacherA.Do(t, http.MethodPost, "/v1/exams/"+examA.ID+"/answer-key/extract", extractReq) //nolint:bodyclose // closed by requireErrorCode
	require.NotEmpty(t, resp.Header.Get("Retry-After"))
	requireErrorCode(t, resp, http.StatusTooManyRequests, "rate_limited")
}

func TestRequestSizeLimit(t *testing.T) {
	t.Parallel()

	app := testapp.Start(t)
	teacher := app.NewTeacher(t)

	oversized := `{"title":"` + strings.Repeat("a", (1<<20)+1024) + `"}`
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, app.Server.URL+"/v1/exams", bytes.NewBufferString(oversized))
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+teacher.Token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := app.Server.Client().Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	requireErrorCode(t, resp, http.StatusRequestEntityTooLarge, "payload_too_large")
}
