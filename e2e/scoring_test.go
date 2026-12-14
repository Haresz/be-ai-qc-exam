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

func TestScoringConfigCRUD(t *testing.T) {
	t.Parallel()

	app := testapp.Start(t)
	teacher := app.NewTeacher(t)
	exam := teacher.CreateExam(t, "Scoring CRUD")

	resp := teacher.Do(t, http.MethodGet, "/v1/exams/"+exam.ID+"/scoring", nil) //nolint:bodyclose // closed by requireErrorCode
	requireErrorCode(t, resp, http.StatusNotFound, "not_found")

	request := validScoringRequest()
	request.Notes = ptr("Essay answers focus on the main idea.")
	resp = teacher.Do(t, http.MethodPut, "/v1/exams/"+exam.ID+"/scoring", request) //nolint:bodyclose // closed by DecodeJSON
	require.Equal(t, http.StatusOK, resp.StatusCode)
	saved := testapp.DecodeJSON[httpapi.ScoringConfigResponse](t, resp)
	require.Equal(t, 100, saved.Config.TargetTotal)
	require.Len(t, saved.Config.Sections, 2)
	require.Equal(t, "multiple_choice", saved.Config.Sections[0].Type)
	require.Equal(t, 2, saved.Config.Sections[0].QuestionCount)
	require.Equal(t, 20, saved.Config.Sections[0].PointsEach)
	require.Equal(t, "essay", saved.Config.Sections[1].Type)
	require.Equal(t, 60, saved.Config.Sections[1].PointsEach)
	require.NotNil(t, saved.Notes)
	require.Equal(t, "Essay answers focus on the main idea.", *saved.Notes)
	require.False(t, saved.UpdatedAt.IsZero())

	resp = teacher.Do(t, http.MethodGet, "/v1/exams/"+exam.ID+"/scoring", nil) //nolint:bodyclose // closed by DecodeJSON
	require.Equal(t, http.StatusOK, resp.StatusCode)
	got := testapp.DecodeJSON[httpapi.ScoringConfigResponse](t, resp)
	require.Equal(t, saved.Config, got.Config)
	require.Equal(t, saved.Notes, got.Notes)

	updated := httpapi.PutScoringConfigRequest{
		Config: httpapi.ScoringConfigDTO{
			TargetTotal: 100,
			Sections: []httpapi.ScoringSectionDTO{
				{
					Type:          "essay",
					QuestionCount: 2,
					PointsEach:    40,
					Strictness:    "strict",
					PerQuestionPoints: map[string]int{
						"1": 60,
					},
				},
			},
		},
	}
	resp = teacher.Do(t, http.MethodPut, "/v1/exams/"+exam.ID+"/scoring", updated) //nolint:bodyclose // closed by DecodeJSON
	require.Equal(t, http.StatusOK, resp.StatusCode)
	saved = testapp.DecodeJSON[httpapi.ScoringConfigResponse](t, resp)
	require.Len(t, saved.Config.Sections, 1)
	require.Equal(t, "strict", saved.Config.Sections[0].Strictness)
	require.Equal(t, 60, saved.Config.Sections[0].PerQuestionPoints["1"])
	require.Nil(t, saved.Notes)

	resp = teacher.Do(t, http.MethodGet, "/v1/exams/"+exam.ID+"/scoring", nil) //nolint:bodyclose // closed by DecodeJSON
	require.Equal(t, http.StatusOK, resp.StatusCode)
	got = testapp.DecodeJSON[httpapi.ScoringConfigResponse](t, resp)
	require.Equal(t, saved.Config, got.Config)
}

func TestScoringConfigValidation(t *testing.T) {
	t.Parallel()

	app := testapp.Start(t)
	teacher := app.NewTeacher(t)
	exam := teacher.CreateExam(t, "Scoring Validation")

	t.Run("total mismatch", func(t *testing.T) {
		t.Parallel()
		request := validScoringRequest()
		request.Config.Sections[1].PointsEach = 59
		resp := teacher.Do(t, http.MethodPut, "/v1/exams/"+exam.ID+"/scoring", request) //nolint:bodyclose // closed by requireErrorCode
		body := requireErrorCode(t, resp, http.StatusBadRequest, "scoring_total_mismatch")
		details, ok := body.Error.Details.(map[string]any)
		require.True(t, ok)
		require.EqualValues(t, 100, details["target_total"])
		require.EqualValues(t, 99, details["actual_total"])
	})

	t.Run("negative points", func(t *testing.T) {
		t.Parallel()
		request := validScoringRequest()
		request.Config.Sections[0].PointsEach = -1
		resp := teacher.Do(t, http.MethodPut, "/v1/exams/"+exam.ID+"/scoring", request) //nolint:bodyclose // closed by requireErrorCode
		body := requireErrorCode(t, resp, http.StatusBadRequest, "invalid_input")
		fields, ok := body.Error.Details.(map[string]any)
		require.True(t, ok)
		require.Contains(t, fields, "sections[0].points_each")
	})

	t.Run("unknown section type", func(t *testing.T) {
		t.Parallel()
		request := validScoringRequest()
		request.Config.Sections[0].Type = "matching"
		resp := teacher.Do(t, http.MethodPut, "/v1/exams/"+exam.ID+"/scoring", request) //nolint:bodyclose // closed by requireErrorCode
		body := requireErrorCode(t, resp, http.StatusBadRequest, "invalid_input")
		fields, ok := body.Error.Details.(map[string]any)
		require.True(t, ok)
		require.Contains(t, fields, "sections[0].type")
	})

	t.Run("zero question count", func(t *testing.T) {
		t.Parallel()
		request := validScoringRequest()
		request.Config.Sections[0].QuestionCount = 0
		resp := teacher.Do(t, http.MethodPut, "/v1/exams/"+exam.ID+"/scoring", request) //nolint:bodyclose // closed by requireErrorCode
		body := requireErrorCode(t, resp, http.StatusBadRequest, "invalid_input")
		fields, ok := body.Error.Details.(map[string]any)
		require.True(t, ok)
		require.Contains(t, fields, "sections[0].question_count")
	})

	t.Run("bad per-question override", func(t *testing.T) {
		t.Parallel()
		request := validScoringRequest()
		request.Config.Sections[1].PerQuestionPoints = map[string]int{"2": 60}
		resp := teacher.Do(t, http.MethodPut, "/v1/exams/"+exam.ID+"/scoring", request) //nolint:bodyclose // closed by requireErrorCode
		body := requireErrorCode(t, resp, http.StatusBadRequest, "invalid_input")
		fields, ok := body.Error.Details.(map[string]any)
		require.True(t, ok)
		require.Contains(t, fields, "sections[1].per_question_points.2")
	})

	t.Run("notes too long", func(t *testing.T) {
		t.Parallel()
		request := validScoringRequest()
		request.Notes = ptr(strings.Repeat("a", 2001))
		resp := teacher.Do(t, http.MethodPut, "/v1/exams/"+exam.ID+"/scoring", request) //nolint:bodyclose // closed by requireErrorCode
		body := requireErrorCode(t, resp, http.StatusBadRequest, "invalid_input")
		fields, ok := body.Error.Details.(map[string]any)
		require.True(t, ok)
		require.Contains(t, fields, "notes")
	})

	t.Run("unknown field", func(t *testing.T) {
		t.Parallel()
		resp := teacher.Do(t, http.MethodPut, "/v1/exams/"+exam.ID+"/scoring", map[string]any{ //nolint:bodyclose // closed by requireErrorCode
			"config": validScoringRequest().Config,
			"bogus":  true,
		})
		requireErrorCode(t, resp, http.StatusBadRequest, "invalid_input")
	})
}

func TestScoringConfigTeacherIsolation(t *testing.T) {
	t.Parallel()

	app := testapp.Start(t)
	teacherA := app.NewTeacher(t)
	teacherB := app.NewTeacher(t)
	examA := teacherA.CreateExam(t, "A's scoring exam")

	resp := teacherA.Do(t, http.MethodPut, "/v1/exams/"+examA.ID+"/scoring", validScoringRequest()) //nolint:bodyclose // closed by DecodeJSON
	require.Equal(t, http.StatusOK, resp.StatusCode)
	_ = testapp.DecodeJSON[httpapi.ScoringConfigResponse](t, resp)

	t.Run("get", func(t *testing.T) {
		t.Parallel()
		resp := teacherB.Do(t, http.MethodGet, "/v1/exams/"+examA.ID+"/scoring", nil) //nolint:bodyclose // closed by requireErrorCode
		requireErrorCode(t, resp, http.StatusNotFound, "not_found")
	})

	t.Run("put", func(t *testing.T) {
		t.Parallel()
		resp := teacherB.Do(t, http.MethodPut, "/v1/exams/"+examA.ID+"/scoring", validScoringRequest()) //nolint:bodyclose // closed by requireErrorCode
		requireErrorCode(t, resp, http.StatusNotFound, "not_found")
	})
}

func TestScoringConfigAuth(t *testing.T) {
	t.Parallel()

	app := testapp.Start(t)
	teacher := app.NewTeacher(t)
	exam := teacher.CreateExam(t, "Scoring Auth")

	tests := []struct {
		name          string
		authorization string
	}{
		{name: "missing", authorization: ""},
		{name: "malformed", authorization: "Bearer not-a-jwt"},
		{name: "expired", authorization: "Bearer " + testauth.ExpiredToken(teacher.ID)},
		{name: "wrong signature", authorization: "Bearer " + testauth.WrongSignatureToken(teacher.ID)},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			resp := rawRequest(t, app, http.MethodGet, "/v1/exams/"+exam.ID+"/scoring", tc.authorization)
			requireErrorCode(t, resp, http.StatusUnauthorized, "unauthorized")
		})
	}
}

func TestScoringConfigAgainstConfirmedKey(t *testing.T) {
	t.Parallel()

	app := testapp.Start(t)
	teacher := app.NewTeacher(t)
	exam := teacher.CreateExam(t, "Confirmed Key Scoring")

	key := []byte(`{"sections":[
		{"type":"multiple_choice","items":[
			{"number":1,"value":"a","status":"clear"},
			{"number":2,"value":"b","status":"clear"}
		]},
		{"type":"essay","items":[
			{"number":1,"value":"main idea","status":"clear"}
		]}
	]}`)
	_, err := app.DB.Pool.Exec(t.Context(),
		`insert into public.answer_keys (exam_id, teacher_id, extraction_status, confirmed, confirmed_at)
		 values ($1, $2, 'done', $3, now())`,
		exam.ID, teacher.ID, string(key),
	)
	require.NoError(t, err)

	t.Run("matching counts", func(t *testing.T) {
		t.Parallel()
		resp := teacher.Do(t, http.MethodPut, "/v1/exams/"+exam.ID+"/scoring", validScoringRequest()) //nolint:bodyclose // closed by DecodeJSON
		require.Equal(t, http.StatusOK, resp.StatusCode)
		_ = testapp.DecodeJSON[httpapi.ScoringConfigResponse](t, resp)
	})

	t.Run("count mismatch", func(t *testing.T) {
		t.Parallel()
		request := httpapi.PutScoringConfigRequest{
			Config: httpapi.ScoringConfigDTO{
				TargetTotal: 120,
				Sections: []httpapi.ScoringSectionDTO{
					{Type: "multiple_choice", QuestionCount: 3, PointsEach: 20},
					{Type: "essay", QuestionCount: 1, PointsEach: 60},
				},
			},
		}
		resp := teacher.Do(t, http.MethodPut, "/v1/exams/"+exam.ID+"/scoring", request) //nolint:bodyclose // closed by requireErrorCode
		body := requireErrorCode(t, resp, http.StatusBadRequest, "invalid_input")
		fields, ok := body.Error.Details.(map[string]any)
		require.True(t, ok)
		require.Contains(t, fields, "sections[0].question_count")
	})

	t.Run("missing key section", func(t *testing.T) {
		t.Parallel()
		request := httpapi.PutScoringConfigRequest{
			Config: httpapi.ScoringConfigDTO{
				TargetTotal: 40,
				Sections: []httpapi.ScoringSectionDTO{
					{Type: "multiple_choice", QuestionCount: 2, PointsEach: 20},
				},
			},
		}
		resp := teacher.Do(t, http.MethodPut, "/v1/exams/"+exam.ID+"/scoring", request) //nolint:bodyclose // closed by requireErrorCode
		body := requireErrorCode(t, resp, http.StatusBadRequest, "invalid_input")
		fields, ok := body.Error.Details.(map[string]any)
		require.True(t, ok)
		require.Contains(t, fields, "sections.essay")
	})
}

func validScoringRequest() httpapi.PutScoringConfigRequest {
	return httpapi.PutScoringConfigRequest{
		Config: httpapi.ScoringConfigDTO{
			TargetTotal: 100,
			Sections: []httpapi.ScoringSectionDTO{
				{Type: "multiple_choice", QuestionCount: 2, PointsEach: 20},
				{Type: "essay", QuestionCount: 1, PointsEach: 60, Strictness: "medium"},
			},
		},
	}
}
