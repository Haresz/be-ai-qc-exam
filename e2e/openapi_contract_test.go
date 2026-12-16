package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/ai-qc-exam/backend/internal/domain"
	"github.com/ai-qc-exam/backend/internal/httpapi"
	"github.com/ai-qc-exam/backend/internal/testkit/fakeai"
	"github.com/ai-qc-exam/backend/internal/testkit/fakestorage"
	"github.com/ai-qc-exam/backend/internal/testkit/testapp"
)

func loadOpenAPIDoc(t *testing.T) *openapi3.T {
	t.Helper()

	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromFile(filepath.Join("..", "openapi.yaml"))
	require.NoError(t, err)
	require.NoError(t, doc.Validate(t.Context()))
	return doc
}

func TestOpenAPISpecValid(t *testing.T) {
	t.Parallel()

	doc := loadOpenAPIDoc(t)
	require.NotEmpty(t, doc.Paths.Map())
}

func TestOpenAPIContract(t *testing.T) {
	t.Parallel()

	doc := loadOpenAPIDoc(t)
	doc.Servers = nil
	router, err := gorillamux.NewRouter(doc)
	require.NoError(t, err)

	fakeAI := fakeai.New().OnExtractAnswerKey(func(context.Context, [][]byte, string) (domain.ExtractedKey, error) {
		return answerKeyResponse(""), nil
	}).OnExtractSubmission(func(context.Context, [][]byte, domain.ScoringConfig) (domain.ExtractedSheet, error) {
		return submissionSheet(), nil
	}).OnGradeEssays(func(context.Context, domain.EssayGradeInput) ([]domain.EssayGrade, error) {
		return []domain.EssayGrade{{Section: domain.SectionEssay, Number: 1, ScoreQuarters: 4, Reason: "Tepat."}}, nil
	})
	store := fakestorage.New()
	app := testapp.Start(t, testapp.WithAI(fakeAI), testapp.WithStorage(store))
	teacher := app.NewTeacher(t)

	doContract := func(method, path, token string, body any) (int, []byte) {
		t.Helper()

		var rawBody []byte
		if body != nil {
			var err error
			rawBody, err = json.Marshal(body)
			require.NoError(t, err)
		}

		req, err := http.NewRequestWithContext(t.Context(), method, app.Server.URL+path, bytes.NewReader(rawBody))
		require.NoError(t, err)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}

		route, pathParams, err := router.FindRoute(req)
		require.NoError(t, err, "route not found in openapi.yaml: %s %s", method, path)

		reqInput := &openapi3filter.RequestValidationInput{
			Request:    req,
			PathParams: pathParams,
			Route:      route,
			Options: &openapi3filter.Options{
				AuthenticationFunc: openapi3filter.NoopAuthenticationFunc,
			},
		}
		require.NoError(t, openapi3filter.ValidateRequest(t.Context(), reqInput))

		// Rewind body after request validation consumed it.
		if body != nil {
			req.Body = io.NopCloser(bytes.NewReader(rawBody))
		} else {
			req.Body = http.NoBody
		}

		resp, err := app.Server.Client().Do(req)
		require.NoError(t, err)
		defer func() { _ = resp.Body.Close() }()

		respBytes, err := io.ReadAll(resp.Body)
		require.NoError(t, err)

		respInput := &openapi3filter.ResponseValidationInput{
			RequestValidationInput: reqInput,
			Status:                 resp.StatusCode,
			Header:                 resp.Header,
			Body:                   io.NopCloser(bytes.NewReader(respBytes)),
			Options: &openapi3filter.Options{
				IncludeResponseStatus: true,
			},
		}
		require.NoError(t, openapi3filter.ValidateResponse(t.Context(), respInput),
			"response contract mismatch for %s %s (%d): %s", method, path, resp.StatusCode, string(respBytes))
		return resp.StatusCode, respBytes
	}

	status, _ := doContract(http.MethodGet, "/healthz", "", nil)
	require.Equal(t, http.StatusOK, status)
	status, _ = doContract(http.MethodGet, "/readyz", "", nil)
	require.Equal(t, http.StatusOK, status)

	status, raw := doContract(http.MethodPost, "/v1/exams", teacher.Token, httpapi.CreateExamRequest{Title: "Contract Exam"})
	require.Equal(t, http.StatusCreated, status)
	var exam httpapi.ExamResponse
	require.NoError(t, json.Unmarshal(raw, &exam))

	status, _ = doContract(http.MethodGet, "/v1/exams", teacher.Token, nil)
	require.Equal(t, http.StatusOK, status)
	status, _ = doContract(http.MethodGet, "/v1/exams/"+exam.ID, teacher.Token, nil)
	require.Equal(t, http.StatusOK, status)
	status, _ = doContract(http.MethodPatch, "/v1/exams/"+exam.ID, teacher.Token, httpapi.UpdateExamRequest{Subject: ptr("Matematika")})
	require.Equal(t, http.StatusOK, status)

	status, _ = doContract(http.MethodPut, "/v1/exams/"+exam.ID+"/scoring", teacher.Token, validScoringRequest())
	require.Equal(t, http.StatusOK, status)
	status, _ = doContract(http.MethodGet, "/v1/exams/"+exam.ID+"/scoring", teacher.Token, nil)
	require.Equal(t, http.StatusOK, status)

	status, raw = doContract(http.MethodPost, "/v1/exams/"+exam.ID+"/answer-key/upload-url", teacher.Token, httpapi.AnswerKeyUploadURLRequest{
		FileName: "key.jpg", ContentType: "image/jpeg", SizeBytes: 1024,
	})
	require.Equal(t, http.StatusOK, status)
	var keyUpload httpapi.AnswerKeyUploadURLResponse
	require.NoError(t, json.Unmarshal(raw, &keyUpload))
	store.Put(keyUpload.Path, []byte("synthetic-key"))

	status, _ = doContract(http.MethodPost, "/v1/exams/"+exam.ID+"/answer-key/extract", teacher.Token, httpapi.ExtractAnswerKeyRequest{
		ImagePaths: []string{keyUpload.Path},
	})
	require.Equal(t, http.StatusAccepted, status)

	var key httpapi.AnswerKeyResponse
	require.Eventually(t, func() bool {
		st, body := doContract(http.MethodGet, "/v1/exams/"+exam.ID+"/answer-key", teacher.Token, nil)
		if st != http.StatusOK {
			return false
		}
		require.NoError(t, json.Unmarshal(body, &key))
		return key.ExtractionStatus == "done"
	}, 10*time.Second, 50*time.Millisecond)

	status, _ = doContract(http.MethodPut, "/v1/exams/"+exam.ID+"/answer-key/confirm", teacher.Token, httpapi.ConfirmAnswerKeyRequest{
		Sections: key.Extracted.Sections,
	})
	require.Equal(t, http.StatusOK, status)

	status, raw = doContract(http.MethodPost, "/v1/exams/"+exam.ID+"/submissions/upload-url", teacher.Token, httpapi.SubmissionUploadURLRequest{
		FileName: "sub.jpg", ContentType: "image/jpeg", SizeBytes: 1024,
	})
	require.Equal(t, http.StatusOK, status)
	var subUpload httpapi.SubmissionUploadURLResponse
	require.NoError(t, json.Unmarshal(raw, &subUpload))
	store.Put(subUpload.Path, []byte("synthetic-sub"))

	status, raw = doContract(http.MethodPost, "/v1/exams/"+exam.ID+"/submissions", teacher.Token, httpapi.CreateSubmissionRequest{
		UploadID: uuid.NewString(), ImagePaths: []string{subUpload.Path},
	})
	require.Equal(t, http.StatusAccepted, status)
	var sub httpapi.SubmissionResponse
	require.NoError(t, json.Unmarshal(raw, &sub))

	require.Eventually(t, func() bool {
		st, body := doContract(http.MethodGet, "/v1/submissions/"+sub.ID, teacher.Token, nil)
		if st != http.StatusOK {
			return false
		}
		require.NoError(t, json.Unmarshal(body, &sub))
		return sub.Status == "graded"
	}, 10*time.Second, 50*time.Millisecond)

	status, _ = doContract(http.MethodGet, "/v1/exams/"+exam.ID+"/submissions", teacher.Token, nil)
	require.Equal(t, http.StatusOK, status)

	status, _ = doContract(http.MethodDelete, "/v1/exams/"+exam.ID, teacher.Token, nil)
	require.Equal(t, http.StatusOK, status)
	status, _ = doContract(http.MethodDelete, "/v1/exams/"+exam.ID+"/permanent", teacher.Token, nil)
	require.Equal(t, http.StatusNoContent, status)
	status, _ = doContract(http.MethodGet, "/v1/exams/"+exam.ID, teacher.Token, nil)
	require.Equal(t, http.StatusNotFound, status)
}
