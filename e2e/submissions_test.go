package e2e

import (
	"context"
	"encoding/json"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/ai-qc-exam/backend/internal/domain"
	"github.com/ai-qc-exam/backend/internal/httpapi"
	"github.com/ai-qc-exam/backend/internal/repo"
	"github.com/ai-qc-exam/backend/internal/testkit/fakeai"
	"github.com/ai-qc-exam/backend/internal/testkit/fakestorage"
	"github.com/ai-qc-exam/backend/internal/testkit/testapp"
)

func submissionSheet() domain.ExtractedSheet {
	return domain.ExtractedSheet{
		Student: domain.ExtractedStudent{
			Name:      domain.ExtractedField{Value: "Budi", Status: domain.AnswerStatusClear},
			Absen:     domain.ExtractedField{Value: "7", Status: domain.AnswerStatusClear},
			ClassName: domain.ExtractedField{Value: "6A", Status: domain.AnswerStatusClear},
		},
		Sections: []domain.AnswerSection{
			{Type: domain.SectionMultipleChoice, Items: []domain.AnswerItem{
				{Number: 1, Value: "A", RawText: "A", Status: domain.AnswerStatusClear},
				{Number: 2, Value: "C", RawText: "C", Status: domain.AnswerStatusClear},
			}},
			{Type: domain.SectionEssay, Items: []domain.AnswerItem{
				{Number: 1, Value: "main idea", RawText: "main idea", Status: domain.AnswerStatusClear},
			}},
		},
	}
}

func setupSubmissionExam(
	t *testing.T,
	teacher *testapp.Teacher,
	fakeAI *fakeai.Client,
	store *fakestorage.Client,
) httpapi.ExamResponse {
	t.Helper()

	fakeAI.OnExtractAnswerKey(func(context.Context, [][]byte, string) (domain.ExtractedKey, error) {
		return answerKeyResponse(""), nil
	})
	exam := teacher.CreateExam(t, "Submission Flow")

	resp := teacher.Do(t, http.MethodPost, "/v1/exams/"+exam.ID+"/answer-key/upload-url", httpapi.AnswerKeyUploadURLRequest{ //nolint:bodyclose // closed by DecodeJSON
		FileName: "key.png", ContentType: "image/png", SizeBytes: 1024,
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	upload := testapp.DecodeJSON[httpapi.AnswerKeyUploadURLResponse](t, resp)
	store.Put(upload.Path, []byte("synthetic-key"))

	resp = teacher.Do(t, http.MethodPost, "/v1/exams/"+exam.ID+"/answer-key/extract", httpapi.ExtractAnswerKeyRequest{ //nolint:bodyclose // closed by DecodeJSON
		ImagePaths: []string{upload.Path},
	})
	require.Equal(t, http.StatusAccepted, resp.StatusCode)
	_ = testapp.DecodeJSON[httpapi.AnswerKeyResponse](t, resp)

	var key httpapi.AnswerKeyResponse
	require.Eventually(t, func() bool {
		resp := teacher.Do(t, http.MethodGet, "/v1/exams/"+exam.ID+"/answer-key", nil)
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			return false
		}
		key = testapp.DecodeJSON[httpapi.AnswerKeyResponse](t, resp)
		return key.ExtractionStatus == "done"
	}, 10*time.Second, 50*time.Millisecond)
	require.NotNil(t, key.Extracted)

	resp = teacher.Do(t, http.MethodPut, "/v1/exams/"+exam.ID+"/answer-key/confirm", httpapi.ConfirmAnswerKeyRequest{ //nolint:bodyclose // closed by DecodeJSON
		Sections: key.Extracted.Sections,
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	_ = testapp.DecodeJSON[httpapi.AnswerKeyResponse](t, resp)

	resp = teacher.Do(t, http.MethodPut, "/v1/exams/"+exam.ID+"/scoring", validScoringRequest()) //nolint:bodyclose // closed by DecodeJSON
	require.Equal(t, http.StatusOK, resp.StatusCode)
	_ = testapp.DecodeJSON[httpapi.ScoringConfigResponse](t, resp)
	return exam
}

func addSubmission(
	t *testing.T,
	teacher *testapp.Teacher,
	store *fakestorage.Client,
	examID string,
	uploadID string,
) httpapi.SubmissionResponse {
	t.Helper()

	resp := teacher.Do(t, http.MethodPost, "/v1/exams/"+examID+"/submissions/upload-url", httpapi.SubmissionUploadURLRequest{ //nolint:bodyclose // closed by DecodeJSON
		FileName: "sheet.jpg", ContentType: "image/jpeg", SizeBytes: 2048,
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	upload := testapp.DecodeJSON[httpapi.SubmissionUploadURLResponse](t, resp)
	store.Put(upload.Path, []byte("synthetic-sheet"))

	resp = teacher.Do(t, http.MethodPost, "/v1/exams/"+examID+"/submissions", httpapi.CreateSubmissionRequest{ //nolint:bodyclose // closed by DecodeJSON
		UploadID: uploadID, ImagePaths: []string{upload.Path},
	})
	require.Equal(t, http.StatusAccepted, resp.StatusCode)
	return testapp.DecodeJSON[httpapi.SubmissionResponse](t, resp)
}

func waitForSubmission(
	t *testing.T,
	teacher *testapp.Teacher,
	id string,
	want string,
) httpapi.SubmissionResponse {
	t.Helper()

	var got httpapi.SubmissionResponse
	require.Eventually(t, func() bool {
		resp := teacher.Do(t, http.MethodGet, "/v1/submissions/"+id, nil)
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			return false
		}
		got = testapp.DecodeJSON[httpapi.SubmissionResponse](t, resp)
		return got.Status == want
	}, 10*time.Second, 50*time.Millisecond)
	return got
}

func TestSubmissionFullFlow(t *testing.T) {
	t.Parallel()

	fakeAI := fakeai.New().OnExtractSubmission(func(context.Context, [][]byte, domain.ScoringConfig) (domain.ExtractedSheet, error) {
		return submissionSheet(), nil
	}).OnGradeEssays(func(_ context.Context, in domain.EssayGradeInput) ([]domain.EssayGrade, error) {
		require.Equal(t, domain.SectionEssay, in.Section)
		require.Equal(t, domain.StrictnessMedium, in.Strictness)
		require.Len(t, in.Questions, 1)
		return []domain.EssayGrade{{
			Section: domain.SectionEssay, Number: 1, ScoreQuarters: 3,
			Reason: "Jawaban tepat.",
		}}, nil
	})
	store := fakestorage.New()
	app := testapp.Start(t, testapp.WithAI(fakeAI), testapp.WithStorage(store))
	teacher := app.NewTeacher(t)
	exam := setupSubmissionExam(t, teacher, fakeAI, store)

	created := addSubmission(t, teacher, store, exam.ID, uuid.NewString())
	require.Equal(t, "processing", created.Status)
	require.Equal(t, "Budi", *created.StudentName)
	require.Equal(t, 7, *created.Absen)

	got := waitForSubmission(t, teacher, created.ID, "graded")
	require.NotNil(t, got.Extracted)
	require.NotNil(t, got.AIResult)
	require.Nil(t, got.FinalResult)
	require.Equal(t, 6500, *got.AITotalCentipoints)
	require.Equal(t, 10000, *got.MaxCentipoints)
	require.Equal(t, "test-model", *got.Model)
	require.Equal(t, "v1", *got.PromptVersion)
	require.False(t, got.AIResult.Sections[0].Items[1].Overridden)

	resp := teacher.Do(t, http.MethodPut, "/v1/submissions/"+created.ID+"/final", httpapi.FinalizeSubmissionRequest{ //nolint:bodyclose // closed by DecodeJSON
		Sections: []httpapi.FinalizeSectionDTO{
			{Type: "multiple_choice", Items: []httpapi.FinalizeItemDTO{
				{Number: 1, AwardedCentipoints: 2000},
				{Number: 2, AwardedCentipoints: 2000},
			}},
			{Type: "essay", Items: []httpapi.FinalizeItemDTO{
				{Number: 1, AwardedCentipoints: 4500},
			}},
		},
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	final := testapp.DecodeJSON[httpapi.SubmissionResponse](t, resp)
	require.Equal(t, "graded", final.Status)
	require.NotNil(t, final.FinalResult)
	require.NotNil(t, final.FinalizedAt)
	require.Equal(t, 8500, *final.FinalTotalCentipoints)
	require.Equal(t, 8500, final.FinalResult.TotalCentipoints)
	require.True(t, final.FinalResult.Sections[0].Items[1].Overridden)
	require.False(t, final.FinalResult.Sections[0].Items[0].Overridden)
	require.False(t, final.FinalResult.Sections[1].Items[0].Overridden)
	require.Equal(t, 0, final.AIResult.Sections[0].Items[1].AwardedCentipoints)
	require.False(t, final.AIResult.Sections[0].Items[1].Overridden)

	persisted, err := repo.NewSubmissionRepo(app.DB.Pool).Get(t.Context(), teacher.ID, uuid.MustParse(created.ID))
	require.NoError(t, err)
	require.NotNil(t, persisted.Result)
	require.Equal(t, 6500, *persisted.Result.AITotalCentipoints)
	require.Equal(t, 8500, *persisted.Result.FinalTotalCentipoints)
	require.NotNil(t, persisted.Result.Extracted)
	require.NotNil(t, persisted.Result.AIResult)
	require.NotNil(t, persisted.Result.FinalResult)
	require.Equal(t, 0, persisted.Result.AIResult.Sections[0].Items[1].AwardedCentipoints)
	require.Equal(t, 2000, persisted.Result.FinalResult.Sections[0].Items[1].AwardedCentipoints)

	resp = teacher.Do(t, http.MethodGet, "/v1/exams/"+exam.ID+"/submissions", nil) //nolint:bodyclose // closed by DecodeJSON
	require.Equal(t, http.StatusOK, resp.StatusCode)
	list := testapp.DecodeJSON[httpapi.SubmissionListResponse](t, resp)
	require.Len(t, list.Submissions, 1)
	require.Equal(t, 8500, *list.Submissions[0].FinalTotalCentipoints)

	keyCalls, submissionCalls, essayCalls := fakeAI.Calls()
	require.Equal(t, 2, keyCalls)
	require.Equal(t, 1, submissionCalls)
	require.Equal(t, 1, essayCalls)
}

func TestSubmissionAIUnavailableThenManualRetry(t *testing.T) {
	t.Parallel()

	var failSubmission atomic.Bool
	failSubmission.Store(true)
	fakeAI := fakeai.New().OnExtractSubmission(func(context.Context, [][]byte, domain.ScoringConfig) (domain.ExtractedSheet, error) {
		if failSubmission.Load() {
			return domain.ExtractedSheet{}, domain.ErrAIUnavailable
		}
		return submissionSheet(), nil
	}).OnGradeEssays(func(context.Context, domain.EssayGradeInput) ([]domain.EssayGrade, error) {
		return []domain.EssayGrade{{Number: 1, ScoreQuarters: 3, Reason: "Jawaban tepat."}}, nil
	})
	store := fakestorage.New()
	app := testapp.Start(t, testapp.WithAI(fakeAI), testapp.WithStorage(store))
	teacher := app.NewTeacher(t)
	exam := setupSubmissionExam(t, teacher, fakeAI, store)
	created := addSubmission(t, teacher, store, exam.ID, uuid.NewString())

	failed := waitForSubmission(t, teacher, created.ID, "failed")
	require.NotNil(t, failed.ErrorCode)
	require.Equal(t, "ai_unavailable", *failed.ErrorCode)
	require.Nil(t, failed.AIResult)
	_, submissionCalls, _ := fakeAI.Calls()
	require.Equal(t, 4, submissionCalls)

	failSubmission.Store(false)
	resp := teacher.Do(t, http.MethodPost, "/v1/submissions/"+created.ID+"/retry", nil) //nolint:bodyclose // closed by DecodeJSON
	require.Equal(t, http.StatusAccepted, resp.StatusCode)
	retried := testapp.DecodeJSON[httpapi.SubmissionResponse](t, resp)
	require.Equal(t, "processing", retried.Status)
	require.Nil(t, retried.ErrorCode)
	require.Zero(t, retried.Attempts)

	graded := waitForSubmission(t, teacher, created.ID, "graded")
	require.NotNil(t, graded.AIResult)
	require.Equal(t, 6500, *graded.AITotalCentipoints)
	_, submissionCalls, _ = fakeAI.Calls()
	require.Equal(t, 5, submissionCalls)
}

func TestSubmissionRateLimitRetriesAutomatically(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	fakeAI := fakeai.New().OnExtractSubmission(func(context.Context, [][]byte, domain.ScoringConfig) (domain.ExtractedSheet, error) {
		if calls.Add(1) == 1 {
			return domain.ExtractedSheet{}, domain.ErrRateLimited
		}
		return submissionSheet(), nil
	}).OnGradeEssays(func(context.Context, domain.EssayGradeInput) ([]domain.EssayGrade, error) {
		return []domain.EssayGrade{{Number: 1, ScoreQuarters: 3, Reason: "Jawaban tepat."}}, nil
	})
	store := fakestorage.New()
	app := testapp.Start(t, testapp.WithAI(fakeAI), testapp.WithStorage(store))
	teacher := app.NewTeacher(t)
	exam := setupSubmissionExam(t, teacher, fakeAI, store)
	created := addSubmission(t, teacher, store, exam.ID, uuid.NewString())

	graded := waitForSubmission(t, teacher, created.ID, "graded")
	require.Equal(t, 6500, *graded.AITotalCentipoints)
	require.Equal(t, int32(2), calls.Load())
}

func TestSubmissionIdempotencyClaimAndCrashRecovery(t *testing.T) {
	t.Parallel()

	store := fakestorage.New()
	app := testapp.Start(t, testapp.WithStorage(store), testapp.WithoutWorker())
	teacher := app.NewTeacher(t)
	exam := teacher.CreateExam(t, "Submission Claims")
	insertConfirmedKey(t, app, teacher.ID, uuid.MustParse(exam.ID))

	uploadID := uuid.NewString()
	first := addSubmission(t, teacher, store, exam.ID, uploadID)
	resp := teacher.Do(t, http.MethodPost, "/v1/exams/"+exam.ID+"/submissions", httpapi.CreateSubmissionRequest{ //nolint:bodyclose // closed by DecodeJSON
		UploadID: uploadID, ImagePaths: first.ImagePaths,
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	duplicate := testapp.DecodeJSON[httpapi.SubmissionResponse](t, resp)
	require.Equal(t, first.ID, duplicate.ID)

	var count int
	err := app.DB.Pool.QueryRow(t.Context(), `select count(*) from public.submissions where exam_id = $1`, exam.ID).Scan(&count)
	require.NoError(t, err)
	require.Equal(t, 1, count)

	submissions := repo.NewSubmissionRepo(app.DB.Pool)
	job, err := submissions.Claim(t.Context(), time.Minute)
	require.NoError(t, err)
	require.Equal(t, 1, job.Attempts)
	_, err = submissions.Claim(t.Context(), time.Minute)
	require.ErrorIs(t, err, domain.ErrNotFound)

	_, err = app.DB.Pool.Exec(t.Context(),
		`update public.submissions set locked_until = now() - interval '1 second' where id = $1`,
		job.ID)
	require.NoError(t, err)
	recovered, err := submissions.Claim(t.Context(), time.Minute)
	require.NoError(t, err)
	require.Equal(t, job.ID, recovered.ID)
	require.Equal(t, 2, recovered.Attempts)

	input := domain.CompleteSubmissionInput{
		SubmissionID: recovered.ID, TeacherID: teacher.ID, Status: domain.SubmissionStatusGraded,
		Extracted: submissionSheet(),
		AIResult: domain.ScoreResult{
			Sections:       []domain.ScoreSection{{Type: domain.SectionMultipleChoice, Items: []domain.ScoreItem{}}},
			WrongQuestions: []domain.WrongQuestion{},
		},
		AITotalCentipoints: 100, MaxCentipoints: 100,
		Model: "test-model", PromptVersion: "v1",
	}
	require.NoError(t, submissions.Complete(t.Context(), input))

	_, err = app.DB.Pool.Exec(t.Context(),
		`update public.submissions set status = 'processing', locked_until = null where id = $1`,
		recovered.ID)
	require.NoError(t, err)
	again, err := submissions.Claim(t.Context(), time.Minute)
	require.NoError(t, err)
	input.SubmissionID = again.ID
	input.AITotalCentipoints = 200
	require.NoError(t, submissions.Complete(t.Context(), input))

	var resultCount, total int
	err = app.DB.Pool.QueryRow(t.Context(),
		`select count(*), coalesce(max(ai_total_centipoints), 0)
		 from public.submission_results where submission_id = $1`,
		recovered.ID).Scan(&resultCount, &total)
	require.NoError(t, err)
	require.Equal(t, 1, resultCount)
	require.Equal(t, 200, total)
}

func TestSubmissionIsolationAndValidation(t *testing.T) {
	t.Parallel()

	store := fakestorage.New()
	app := testapp.Start(t, testapp.WithStorage(store), testapp.WithoutWorker())
	teacherA := app.NewTeacher(t)
	teacherB := app.NewTeacher(t)
	examA := teacherA.CreateExam(t, "A's submissions")
	examB := teacherB.CreateExam(t, "B's submissions")

	resp := teacherB.Do(t, http.MethodPost, "/v1/exams/"+examA.ID+"/submissions/upload-url", httpapi.SubmissionUploadURLRequest{ //nolint:bodyclose // closed by requireErrorCode
		ContentType: "image/png", SizeBytes: 1024,
	})
	requireErrorCode(t, resp, http.StatusNotFound, "not_found")

	resp = teacherB.Do(t, http.MethodGet, "/v1/exams/"+examA.ID+"/submissions", nil) //nolint:bodyclose // closed by requireErrorCode
	requireErrorCode(t, resp, http.StatusNotFound, "not_found")

	resp = teacherA.Do(t, http.MethodPost, "/v1/exams/"+examA.ID+"/submissions", httpapi.CreateSubmissionRequest{ //nolint:bodyclose // closed by requireErrorCode
		UploadID: uuid.NewString(), ImagePaths: []string{teacherA.ID.String() + "/" + examA.ID + "/sheet.jpg"},
	})
	requireErrorCode(t, resp, http.StatusConflict, "key_not_confirmed")

	insertConfirmedKey(t, app, teacherA.ID, uuid.MustParse(examA.ID))
	sub := addSubmission(t, teacherA, store, examA.ID, uuid.NewString())

	resp = teacherB.Do(t, http.MethodPost, "/v1/exams/"+examA.ID+"/submissions", httpapi.CreateSubmissionRequest{ //nolint:bodyclose // closed by requireErrorCode
		UploadID: uuid.NewString(), ImagePaths: sub.ImagePaths,
	})
	requireErrorCode(t, resp, http.StatusNotFound, "not_found")

	for _, tc := range []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodGet, "/v1/submissions/" + sub.ID, nil},
		{http.MethodPatch, "/v1/submissions/" + sub.ID, httpapi.UpdateSubmissionRequest{StudentName: ptr("Mallory")}},
		{http.MethodPut, "/v1/submissions/" + sub.ID + "/final", httpapi.FinalizeSubmissionRequest{Overrides: []httpapi.QuestionOverrideDTO{{Section: "multiple_choice", Number: 1, AwardedCentipoints: 2000}}}},
		{http.MethodPost, "/v1/submissions/" + sub.ID + "/retry", nil},
	} {
		resp := teacherB.Do(t, tc.method, tc.path, tc.body)
		requireErrorCode(t, resp, http.StatusNotFound, "not_found")
	}

	t.Run("invalid upload id", func(t *testing.T) {
		t.Parallel()
		resp := teacherA.Do(t, http.MethodPost, "/v1/exams/"+examA.ID+"/submissions", httpapi.CreateSubmissionRequest{ //nolint:bodyclose // closed by requireErrorCode
			UploadID: "not-a-uuid", ImagePaths: sub.ImagePaths,
		})
		body := requireErrorCode(t, resp, http.StatusBadRequest, "invalid_input")
		fields, ok := body.Error.Details.(map[string]any)
		require.True(t, ok)
		require.Contains(t, fields, "upload_id")
	})

	t.Run("foreign image path", func(t *testing.T) {
		t.Parallel()
		resp := teacherA.Do(t, http.MethodPost, "/v1/exams/"+examA.ID+"/submissions", httpapi.CreateSubmissionRequest{ //nolint:bodyclose // closed by requireErrorCode
			UploadID: uuid.NewString(), ImagePaths: []string{teacherB.ID.String() + "/" + examA.ID + "/sheet.jpg"},
		})
		requireErrorCode(t, resp, http.StatusBadRequest, "invalid_input")
	})

	t.Run("unknown field", func(t *testing.T) {
		t.Parallel()
		resp := teacherA.Do(t, http.MethodPost, "/v1/exams/"+examA.ID+"/submissions", map[string]any{ //nolint:bodyclose // closed by requireErrorCode
			"upload_id": uuid.NewString(), "image_paths": sub.ImagePaths, "bogus": true,
		})
		requireErrorCode(t, resp, http.StatusBadRequest, "invalid_input")
	})

	t.Run("final before grading", func(t *testing.T) {
		t.Parallel()
		resp := teacherA.Do(t, http.MethodPut, "/v1/submissions/"+sub.ID+"/final", httpapi.FinalizeSubmissionRequest{ //nolint:bodyclose // closed by requireErrorCode
			Overrides: []httpapi.QuestionOverrideDTO{{Section: "multiple_choice", Number: 1, AwardedCentipoints: 2000}},
		})
		requireErrorCode(t, resp, http.StatusConflict, "conflict")
	})

	t.Run("retry before failure", func(t *testing.T) {
		t.Parallel()
		resp := teacherA.Do(t, http.MethodPost, "/v1/submissions/"+sub.ID+"/retry", nil) //nolint:bodyclose // closed by requireErrorCode
		requireErrorCode(t, resp, http.StatusConflict, "conflict")
	})

	t.Run("empty patch", func(t *testing.T) {
		t.Parallel()
		resp := teacherA.Do(t, http.MethodPatch, "/v1/submissions/"+sub.ID, httpapi.UpdateSubmissionRequest{}) //nolint:bodyclose // closed by requireErrorCode
		requireErrorCode(t, resp, http.StatusBadRequest, "invalid_input")
	})

	t.Run("auth required", func(t *testing.T) {
		t.Parallel()
		resp := rawRequest(t, app, http.MethodGet, "/v1/exams/"+examB.ID+"/submissions", "")
		requireErrorCode(t, resp, http.StatusUnauthorized, "unauthorized")
	})
}

func insertConfirmedKey(t *testing.T, app *testapp.App, teacherID, examID uuid.UUID) {
	t.Helper()

	key := answerKeyResponse("")
	raw, err := json.Marshal(key)
	require.NoError(t, err)
	_, err = app.DB.Pool.Exec(t.Context(),
		`insert into public.answer_keys (exam_id, teacher_id, extraction_status, extracted, confirmed, confirmed_at)
		 values ($1, $2, 'done', $3, $3, now())`,
		examID, teacherID, string(raw))
	require.NoError(t, err)
	_, err = app.DB.Pool.Exec(t.Context(),
		`update public.exams set status = 'key_confirmed' where id = $1 and teacher_id = $2`,
		examID, teacherID)
	require.NoError(t, err)
}

func TestSubmissionMissingEssayNeedsReviewAndFinalOverride(t *testing.T) {
	t.Parallel()

	fakeAI := fakeai.New().OnExtractSubmission(func(context.Context, [][]byte, domain.ScoringConfig) (domain.ExtractedSheet, error) {
		return submissionSheet(), nil
	}).OnGradeEssays(func(context.Context, domain.EssayGradeInput) ([]domain.EssayGrade, error) {
		return nil, nil
	})
	store := fakestorage.New()
	app := testapp.Start(t, testapp.WithAI(fakeAI), testapp.WithStorage(store))
	teacher := app.NewTeacher(t)
	exam := setupSubmissionExam(t, teacher, fakeAI, store)
	created := addSubmission(t, teacher, store, exam.ID, uuid.NewString())

	got := waitForSubmission(t, teacher, created.ID, "review_needed")
	require.NotNil(t, got.AIResult)
	require.Equal(t, 2000, *got.AITotalCentipoints)
	require.Equal(t, "unreadable", got.AIResult.Sections[1].Items[0].Status)
	require.Equal(t, "clear", got.Extracted.Sections[1].Items[0].Status)

	resp := teacher.Do(t, http.MethodPut, "/v1/submissions/"+created.ID+"/final", httpapi.FinalizeSubmissionRequest{ //nolint:bodyclose // closed by DecodeJSON
		Overrides: []httpapi.QuestionOverrideDTO{
			{Section: "essay", Number: 1, AwardedCentipoints: 4500},
		},
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	final := testapp.DecodeJSON[httpapi.SubmissionResponse](t, resp)
	require.Equal(t, "graded", final.Status)
	require.Equal(t, 6500, *final.FinalTotalCentipoints)
	require.True(t, final.FinalResult.Sections[1].Items[0].Overridden)
	require.Equal(t, "unreadable", final.AIResult.Sections[1].Items[0].Status)
}

func TestSubmissionInvalidExtractionFailsImmediately(t *testing.T) {
	t.Parallel()

	fakeAI := fakeai.New()
	store := fakestorage.New()
	app := testapp.Start(t, testapp.WithAI(fakeAI), testapp.WithStorage(store))
	teacher := app.NewTeacher(t)
	exam := setupSubmissionExam(t, teacher, fakeAI, store)
	fakeAI.OnExtractSubmission(func(context.Context, [][]byte, domain.ScoringConfig) (domain.ExtractedSheet, error) {
		return domain.ExtractedSheet{}, nil
	})
	created := addSubmission(t, teacher, store, exam.ID, uuid.NewString())

	failed := waitForSubmission(t, teacher, created.ID, "failed")
	require.NotNil(t, failed.ErrorCode)
	require.Equal(t, "ai_invalid_response", *failed.ErrorCode)
	require.Equal(t, 1, failed.Attempts)
	_, submissionCalls, essayCalls := fakeAI.Calls()
	require.Equal(t, 1, submissionCalls)
	require.Zero(t, essayCalls)
}

func TestSubmissionPersistentRateLimitFailsAsAIUnavailable(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	fakeAI := fakeai.New().OnExtractSubmission(func(context.Context, [][]byte, domain.ScoringConfig) (domain.ExtractedSheet, error) {
		calls.Add(1)
		return domain.ExtractedSheet{}, domain.ErrRateLimited
	})
	store := fakestorage.New()
	app := testapp.Start(t, testapp.WithAI(fakeAI), testapp.WithStorage(store))
	teacher := app.NewTeacher(t)
	exam := setupSubmissionExam(t, teacher, fakeAI, store)
	created := addSubmission(t, teacher, store, exam.ID, uuid.NewString())

	failed := waitForSubmission(t, teacher, created.ID, "failed")
	require.NotNil(t, failed.ErrorCode)
	require.Equal(t, "ai_unavailable", *failed.ErrorCode)
	require.Equal(t, int32(4), calls.Load())
}
