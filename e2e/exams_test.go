package e2e

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ai-qc-exam/backend/internal/httpapi"
	"github.com/ai-qc-exam/backend/internal/testkit/testapp"
	"github.com/ai-qc-exam/backend/internal/testkit/testauth"
)

func ptr[T any](value T) *T {
	return &value
}

func requireErrorCode(t *testing.T, resp *http.Response, status int, code string) httpapi.ErrorResponse {
	t.Helper()
	require.Equal(t, status, resp.StatusCode)
	body := testapp.DecodeJSON[httpapi.ErrorResponse](t, resp)
	require.Equal(t, code, body.Error.Code)
	require.NotEmpty(t, body.Error.Message)
	return body
}

func rawRequest(t *testing.T, app *testapp.App, method, path, authorization string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, app.Server.URL+path, nil)
	require.NoError(t, err)
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	resp, err := app.Server.Client().Do(req)
	require.NoError(t, err)
	return resp
}

func TestExamCRUD(t *testing.T) {
	t.Parallel()

	app := testapp.Start(t)
	teacher := app.NewTeacher(t)

	created := teacher.CreateExam(t, "  Ulangan Harian 3  ")
	require.NotEmpty(t, created.ID)
	require.Equal(t, "Ulangan Harian 3", created.Title)
	require.Equal(t, "draft", created.Status)
	require.False(t, created.CreatedAt.IsZero())
	require.False(t, created.UpdatedAt.IsZero())

	got := teacher.GetExam(t, created.ID)
	require.Equal(t, created.ID, got.ID)
	require.Equal(t, created.Title, got.Title)

	resp := teacher.Do(t, http.MethodPatch, "/v1/exams/"+created.ID, httpapi.UpdateExamRequest{ //nolint:bodyclose // closed by DecodeJSON
		Title:     ptr("Ulangan Harian 4"),
		Subject:   ptr("IPA"),
		ClassName: ptr("6A"),
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	updated := testapp.DecodeJSON[httpapi.ExamResponse](t, resp)
	require.Equal(t, "Ulangan Harian 4", updated.Title)
	require.Equal(t, "IPA", updated.Subject)
	require.Equal(t, "6A", updated.ClassName)

	resp = teacher.Do(t, http.MethodDelete, "/v1/exams/"+created.ID, nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	archived := testapp.DecodeJSON[httpapi.ExamResponse](t, resp)
	require.Equal(t, "archived", archived.Status)

	got = teacher.GetExam(t, created.ID)
	require.Equal(t, "archived", got.Status)
}

func TestExamList(t *testing.T) {
	t.Parallel()

	app := testapp.Start(t)
	teacher := app.NewTeacher(t)

	first := teacher.CreateExam(t, "First")
	teacher.CreateExam(t, "Second")
	third := teacher.CreateExam(t, "Third")

	resp := teacher.Do(t, http.MethodGet, "/v1/exams", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	list := testapp.DecodeJSON[httpapi.ExamListResponse](t, resp)
	require.Len(t, list.Exams, 3)
	require.Equal(t, 50, list.Limit)
	require.Equal(t, 0, list.Offset)

	resp = teacher.Do(t, http.MethodGet, "/v1/exams?limit=1&offset=1", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	page := testapp.DecodeJSON[httpapi.ExamListResponse](t, resp)
	require.Len(t, page.Exams, 1)
	require.Equal(t, 1, page.Limit)
	require.Equal(t, 1, page.Offset)

	resp = teacher.Do(t, http.MethodDelete, "/v1/exams/"+third.ID, nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	_ = testapp.DecodeJSON[httpapi.ExamResponse](t, resp)

	resp = teacher.Do(t, http.MethodGet, "/v1/exams?status=archived", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	archived := testapp.DecodeJSON[httpapi.ExamListResponse](t, resp)
	require.Len(t, archived.Exams, 1)
	require.Equal(t, third.ID, archived.Exams[0].ID)

	resp = teacher.Do(t, http.MethodGet, "/v1/exams?status=draft", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	drafts := testapp.DecodeJSON[httpapi.ExamListResponse](t, resp)
	require.Len(t, drafts.Exams, 2)
	draftIDs := map[string]bool{}
	for _, exam := range drafts.Exams {
		draftIDs[exam.ID] = true
	}
	require.True(t, draftIDs[first.ID])
}

func TestExamAuth(t *testing.T) {
	t.Parallel()

	app := testapp.Start(t)
	teacher := app.NewTeacher(t)
	exam := teacher.CreateExam(t, "Auth")

	tests := []struct {
		name          string
		authorization string
	}{
		{"missing", ""},
		{"malformed", "Bearer not-a-jwt"},
		{"expired", "Bearer " + testauth.ExpiredToken(teacher.ID)},
		{"wrong signature", "Bearer " + testauth.WrongSignatureToken(teacher.ID)},
		{"wrong scheme", "Token " + teacher.Token},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			resp := rawRequest(t, app, http.MethodGet, "/v1/exams/"+exam.ID, tc.authorization)
			requireErrorCode(t, resp, http.StatusUnauthorized, "unauthorized")
		})
	}
}

func TestExamValidation(t *testing.T) {
	t.Parallel()

	app := testapp.Start(t)
	teacher := app.NewTeacher(t)
	exam := teacher.CreateExam(t, "Validation")

	t.Run("missing title", func(t *testing.T) {
		t.Parallel()
		resp := teacher.Do(t, http.MethodPost, "/v1/exams", httpapi.CreateExamRequest{})
		body := requireErrorCode(t, resp, http.StatusBadRequest, "invalid_input")
		details, ok := body.Error.Details.(map[string]any)
		require.True(t, ok)
		require.Contains(t, details, "title")
	})

	t.Run("unknown field", func(t *testing.T) {
		t.Parallel()
		resp := teacher.Do(t, http.MethodPost, "/v1/exams", map[string]any{
			"title": "Nope",
			"bogus": true,
		})
		requireErrorCode(t, resp, http.StatusBadRequest, "invalid_input")
	})

	t.Run("title too long", func(t *testing.T) {
		t.Parallel()
		resp := teacher.Do(t, http.MethodPost, "/v1/exams", httpapi.CreateExamRequest{
			Title: strings.Repeat("a", 201),
		})
		requireErrorCode(t, resp, http.StatusBadRequest, "invalid_input")
	})

	t.Run("bad uuid", func(t *testing.T) {
		t.Parallel()
		resp := teacher.Do(t, http.MethodGet, "/v1/exams/not-a-uuid", nil)
		requireErrorCode(t, resp, http.StatusBadRequest, "invalid_input")
	})

	t.Run("bad status filter", func(t *testing.T) {
		t.Parallel()
		resp := teacher.Do(t, http.MethodGet, "/v1/exams?status=unknown", nil)
		requireErrorCode(t, resp, http.StatusBadRequest, "invalid_input")
	})

	t.Run("bad limit", func(t *testing.T) {
		t.Parallel()
		resp := teacher.Do(t, http.MethodGet, "/v1/exams?limit=201", nil)
		requireErrorCode(t, resp, http.StatusBadRequest, "invalid_input")
	})

	t.Run("negative offset", func(t *testing.T) {
		t.Parallel()
		resp := teacher.Do(t, http.MethodGet, "/v1/exams?offset=-1", nil)
		requireErrorCode(t, resp, http.StatusBadRequest, "invalid_input")
	})

	t.Run("empty patch", func(t *testing.T) {
		t.Parallel()
		resp := teacher.Do(t, http.MethodPatch, "/v1/exams/"+exam.ID, map[string]any{})
		requireErrorCode(t, resp, http.StatusBadRequest, "invalid_input")
	})

	t.Run("payload too large", func(t *testing.T) {
		t.Parallel()
		resp := teacher.Do(t, http.MethodPost, "/v1/exams", map[string]any{
			"title": strings.Repeat("a", 1<<20+1),
		})
		requireErrorCode(t, resp, http.StatusRequestEntityTooLarge, "payload_too_large")
	})
}

func TestExamTeacherIsolation(t *testing.T) {
	t.Parallel()

	app := testapp.Start(t)
	teacherA := app.NewTeacher(t)
	teacherB := app.NewTeacher(t)

	examA := teacherA.CreateExam(t, "A's exam")
	examB := teacherB.CreateExam(t, "B's exam")

	t.Run("get", func(t *testing.T) {
		t.Parallel()
		resp := teacherB.Do(t, http.MethodGet, "/v1/exams/"+examA.ID, nil)
		requireErrorCode(t, resp, http.StatusNotFound, "not_found")
	})

	t.Run("patch", func(t *testing.T) {
		t.Parallel()
		resp := teacherB.Do(t, http.MethodPatch, "/v1/exams/"+examA.ID, httpapi.UpdateExamRequest{Title: ptr("stolen")})
		requireErrorCode(t, resp, http.StatusNotFound, "not_found")
	})

	t.Run("archive", func(t *testing.T) {
		t.Parallel()
		resp := teacherB.Do(t, http.MethodDelete, "/v1/exams/"+examA.ID, nil)
		requireErrorCode(t, resp, http.StatusNotFound, "not_found")
	})

	t.Run("list", func(t *testing.T) {
		t.Parallel()
		resp := teacherB.Do(t, http.MethodGet, "/v1/exams", nil)
		require.Equal(t, http.StatusOK, resp.StatusCode)
		list := testapp.DecodeJSON[httpapi.ExamListResponse](t, resp)
		require.Len(t, list.Exams, 1)
		require.Equal(t, examB.ID, list.Exams[0].ID)
	})

	t.Run("owner still sees exam", func(t *testing.T) {
		t.Parallel()
		got := teacherA.GetExam(t, examA.ID)
		require.Equal(t, examA.ID, got.ID)
		require.Equal(t, "draft", got.Status)
	})
}

func TestExamNotFound(t *testing.T) {
	t.Parallel()

	app := testapp.Start(t)
	teacher := app.NewTeacher(t)

	resp := teacher.Do(t, http.MethodGet, "/v1/exams/00000000-0000-0000-0000-000000000000", nil)
	requireErrorCode(t, resp, http.StatusNotFound, "not_found")
}

func TestUnknownRoute(t *testing.T) {
	t.Parallel()

	app := testapp.Start(t)
	teacher := app.NewTeacher(t)

	resp := teacher.Do(t, http.MethodGet, "/v1/nope", nil)
	requireErrorCode(t, resp, http.StatusNotFound, "not_found")
}
