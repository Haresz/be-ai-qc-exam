package ai

import (
	"errors"
	"strings"
	"testing"

	"github.com/ai-qc-exam/backend/internal/domain"
)

func TestDecodeJSON(t *testing.T) {
	t.Parallel()

	type payload struct {
		Number int `json:"number"`
	}

	tests := []struct {
		name    string
		raw     string
		wantErr bool
	}{
		{name: "valid", raw: `{"number":1}`},
		{name: "unknown field", raw: `{"number":1,"extra":true}`, wantErr: true},
		{name: "trailing value", raw: `{"number":1} {"number":2}`, wantErr: true},
		{name: "not json", raw: `not json`, wantErr: true},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var got payload
			err := decodeJSON([]byte(tt.raw), &got)
			if tt.wantErr && err == nil {
				t.Fatal("expected error")
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestNormalizeKey(t *testing.T) {
	t.Parallel()

	key, err := normalizeKey(domain.ExtractedKey{
		Sections: []domain.AnswerKeySection{{
			Type: domain.SectionMultipleChoice,
			Items: []domain.AnswerKeyItem{
				{Number: 1, Value: "A", RawText: "A", Status: domain.AnswerStatusClear},
				{Number: 2, Value: "B", RawText: "B", Status: "not-a-status"},
			},
		}},
	})
	if err != nil {
		t.Fatalf("normalizeKey: %v", err)
	}
	if got := key.Sections[0].Items[1].Status; got != domain.AnswerStatusUnreadable {
		t.Fatalf("invalid status = %q, want unreadable", got)
	}
}

func TestNormalizeMarksEmptyClearAnswersUnreadable(t *testing.T) {
	t.Parallel()

	key, err := normalizeKey(domain.ExtractedKey{
		Sections: []domain.AnswerKeySection{{
			Type:  domain.SectionShortAnswer,
			Items: []domain.AnswerKeyItem{{Number: 1, Value: "  ", Status: domain.AnswerStatusClear}},
		}},
	})
	if err != nil {
		t.Fatalf("normalizeKey: %v", err)
	}
	if key.Sections[0].Items[0].Status != domain.AnswerStatusUnreadable {
		t.Fatalf("key item status = %q, want unreadable", key.Sections[0].Items[0].Status)
	}

	cfg := domain.ScoringConfig{Sections: []domain.ScoringSection{{Type: domain.SectionShortAnswer, QuestionCount: 1}}}
	sheet, err := normalizeSheet(domain.ExtractedSheet{
		Student: domain.ExtractedStudent{Name: domain.ExtractedField{Status: domain.AnswerStatusClear}},
		Sections: []domain.AnswerSection{{
			Type:  domain.SectionShortAnswer,
			Items: []domain.AnswerItem{{Number: 1, Status: domain.AnswerStatusClear}},
		}},
	}, cfg)
	if err != nil {
		t.Fatalf("normalizeSheet: %v", err)
	}
	if sheet.Sections[0].Items[0].Status != domain.AnswerStatusUnreadable {
		t.Fatalf("sheet item status = %q, want unreadable", sheet.Sections[0].Items[0].Status)
	}
	if sheet.Student.Name.Status != domain.AnswerStatusUnreadable {
		t.Fatalf("student name status = %q, want unreadable", sheet.Student.Name.Status)
	}
}

func TestNormalizeKeyRejectsInvalidShapes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		key  domain.ExtractedKey
	}{
		{name: "no sections"},
		{name: "unknown section", key: domain.ExtractedKey{Sections: []domain.AnswerKeySection{{Type: "matching", Items: []domain.AnswerKeyItem{{Number: 1, Status: domain.AnswerStatusClear}}}}}},
		{name: "duplicate section", key: domain.ExtractedKey{Sections: []domain.AnswerKeySection{
			{Type: domain.SectionEssay, Items: []domain.AnswerKeyItem{{Number: 1, Status: domain.AnswerStatusClear}}},
			{Type: domain.SectionEssay, Items: []domain.AnswerKeyItem{{Number: 2, Status: domain.AnswerStatusClear}}},
		}}},
		{name: "no items", key: domain.ExtractedKey{Sections: []domain.AnswerKeySection{{Type: domain.SectionEssay}}}},
		{name: "zero number", key: domain.ExtractedKey{Sections: []domain.AnswerKeySection{{Type: domain.SectionEssay, Items: []domain.AnswerKeyItem{{Number: 0, Status: domain.AnswerStatusClear}}}}}},
		{name: "duplicate number", key: domain.ExtractedKey{Sections: []domain.AnswerKeySection{{Type: domain.SectionEssay, Items: []domain.AnswerKeyItem{
			{Number: 1, Status: domain.AnswerStatusClear},
			{Number: 1, Status: domain.AnswerStatusClear},
		}}}}},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := normalizeKey(tt.key)
			if !errors.Is(err, domain.ErrAIInvalidResponse) {
				t.Fatalf("error = %v, want ErrAIInvalidResponse", err)
			}
		})
	}
}

func TestNormalizeSheetFillsMissingQuestionsInConfigOrder(t *testing.T) {
	t.Parallel()

	cfg := domain.ScoringConfig{Sections: []domain.ScoringSection{
		{Type: domain.SectionMultipleChoice, QuestionCount: 3},
		{Type: domain.SectionEssay, QuestionCount: 1},
	}}
	sheet := domain.ExtractedSheet{
		Student: domain.ExtractedStudent{
			Name:  domain.ExtractedField{Value: "Ani", Status: "bad"},
			Absen: domain.ExtractedField{Value: "12", Status: domain.AnswerStatusClear},
		},
		Sections: []domain.AnswerSection{
			{Type: domain.SectionEssay, Items: []domain.AnswerItem{{Number: 1, Value: "jawaban", RawText: "jawaban", Status: domain.AnswerStatusClear}}},
			{Type: domain.SectionMultipleChoice, Items: []domain.AnswerItem{
				{Number: 1, Value: "A", RawText: "A", Status: domain.AnswerStatusClear},
				{Number: 3, Value: "C", RawText: "C", Status: domain.AnswerStatusAmbiguous},
			}},
		},
	}

	got, err := normalizeSheet(sheet, cfg)
	if err != nil {
		t.Fatalf("normalizeSheet: %v", err)
	}
	if len(got.Sections) != 2 || got.Sections[0].Type != domain.SectionMultipleChoice || got.Sections[1].Type != domain.SectionEssay {
		t.Fatalf("sections = %#v, want config order", got.Sections)
	}
	if len(got.Sections[0].Items) != 3 {
		t.Fatalf("multiple-choice items = %d, want 3", len(got.Sections[0].Items))
	}
	missing := got.Sections[0].Items[1]
	if missing.Number != 2 || missing.Status != domain.AnswerStatusUnreadable || missing.Value != "" {
		t.Fatalf("missing item = %#v, want unreadable question 2", missing)
	}
	if got.Sections[0].Items[2].RawText != "C" {
		t.Fatalf("raw text lost: %#v", got.Sections[0].Items[2])
	}
	if got.Student.Name.Status != domain.AnswerStatusUnreadable {
		t.Fatalf("student name status = %q, want unreadable", got.Student.Name.Status)
	}
}

func TestNormalizeSheetRejectsInvalidShapes(t *testing.T) {
	t.Parallel()

	cfg := domain.ScoringConfig{Sections: []domain.ScoringSection{{Type: domain.SectionMultipleChoice, QuestionCount: 2}}}
	tests := []struct {
		name    string
		sheet   domain.ExtractedSheet
		wantErr error
	}{
		{name: "empty config", sheet: domain.ExtractedSheet{}, wantErr: domain.ErrInvalidInput},
		{name: "no sections", sheet: domain.ExtractedSheet{}, wantErr: domain.ErrAIInvalidResponse},
		{name: "unknown section", sheet: domain.ExtractedSheet{Sections: []domain.AnswerSection{{Type: domain.SectionEssay}}}, wantErr: domain.ErrAIInvalidResponse},
		{name: "out of range", sheet: domain.ExtractedSheet{Sections: []domain.AnswerSection{{Type: domain.SectionMultipleChoice, Items: []domain.AnswerItem{{Number: 3, Status: domain.AnswerStatusClear}}}}}, wantErr: domain.ErrAIInvalidResponse},
		{name: "duplicate question", sheet: domain.ExtractedSheet{Sections: []domain.AnswerSection{{Type: domain.SectionMultipleChoice, Items: []domain.AnswerItem{
			{Number: 1, Status: domain.AnswerStatusClear},
			{Number: 1, Status: domain.AnswerStatusClear},
		}}}}, wantErr: domain.ErrAIInvalidResponse},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			testCfg := cfg
			if tt.name == "empty config" {
				testCfg = domain.ScoringConfig{}
			}
			_, err := normalizeSheet(tt.sheet, testCfg)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestNormalizeSheetRejectsDuplicateProvidedSection(t *testing.T) {
	t.Parallel()

	cfg := domain.ScoringConfig{Sections: []domain.ScoringSection{{Type: domain.SectionMultipleChoice, QuestionCount: 1}}}
	sheet := domain.ExtractedSheet{Sections: []domain.AnswerSection{
		{Type: domain.SectionMultipleChoice, Items: []domain.AnswerItem{{Number: 1, Status: domain.AnswerStatusClear}}},
		{Type: domain.SectionMultipleChoice, Items: []domain.AnswerItem{{Number: 1, Status: domain.AnswerStatusClear}}},
	}}
	_, err := normalizeSheet(sheet, cfg)
	if !errors.Is(err, domain.ErrAIInvalidResponse) {
		t.Fatalf("error = %v, want ErrAIInvalidResponse", err)
	}
}

func TestValidateEssayInput(t *testing.T) {
	t.Parallel()

	valid := domain.EssayGradeInput{
		Section:    domain.SectionEssay,
		Strictness: domain.StrictnessMedium,
		Questions:  []domain.EssayQuestionInput{{Number: 1, MaxPoints: 10}},
	}

	tests := []struct {
		name    string
		in      domain.EssayGradeInput
		wantErr bool
	}{
		{name: "valid", in: valid},
		{name: "non essay", in: domain.EssayGradeInput{Section: domain.SectionShortAnswer, Questions: valid.Questions}, wantErr: true},
		{name: "invalid strictness", in: domain.EssayGradeInput{Section: domain.SectionEssay, Strictness: "hard", Questions: valid.Questions}, wantErr: true},
		{name: "no questions", in: domain.EssayGradeInput{Section: domain.SectionEssay}, wantErr: true},
		{name: "zero number", in: domain.EssayGradeInput{Section: domain.SectionEssay, Questions: []domain.EssayQuestionInput{{Number: 0, MaxPoints: 10}}}, wantErr: true},
		{name: "zero points", in: domain.EssayGradeInput{Section: domain.SectionEssay, Questions: []domain.EssayQuestionInput{{Number: 1, MaxPoints: 0}}}, wantErr: true},
		{name: "duplicate", in: domain.EssayGradeInput{Section: domain.SectionEssay, Questions: []domain.EssayQuestionInput{{Number: 1, MaxPoints: 10}, {Number: 1, MaxPoints: 10}}}, wantErr: true},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := validateEssayInput(tt.in)
			if tt.wantErr && err == nil {
				t.Fatal("expected error")
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestNormalizeEssayGrades(t *testing.T) {
	t.Parallel()

	in := domain.EssayGradeInput{
		Section: domain.SectionEssay,
		Questions: []domain.EssayQuestionInput{
			{Number: 2, MaxPoints: 10},
			{Number: 1, MaxPoints: 10},
		},
	}
	got, err := normalizeEssayGrades([]domain.EssayGrade{
		{Section: domain.SectionShortAnswer, Number: 1, ScoreQuarters: 4, Reason: "  Benar.  ", MatchedPoints: []string{"poin", " "}},
		{Section: domain.SectionShortAnswer, Number: 2, ScoreQuarters: 2, Reason: "Sebagian.", MatchedPoints: nil},
	}, in)
	if err != nil {
		t.Fatalf("normalizeEssayGrades: %v", err)
	}
	if got[0].Number != 2 || got[1].Number != 1 {
		t.Fatalf("grades not in input order: %#v", got)
	}
	if got[1].Reason != "Benar." || len(got[1].MatchedPoints) != 1 || got[1].Section != domain.SectionEssay {
		t.Fatalf("grade normalization failed: %#v", got[1])
	}
}

func TestNormalizeEssayGradesRejectsInvalid(t *testing.T) {
	t.Parallel()

	in := domain.EssayGradeInput{Section: domain.SectionEssay, Questions: []domain.EssayQuestionInput{{Number: 1, MaxPoints: 10}}}
	tests := []struct {
		name   string
		grades []domain.EssayGrade
	}{
		{name: "missing"},
		{name: "unexpected", grades: []domain.EssayGrade{{Number: 2, ScoreQuarters: 4, Reason: "Benar."}}},
		{name: "duplicate", grades: []domain.EssayGrade{{Number: 1, ScoreQuarters: 4, Reason: "Benar."}, {Number: 1, ScoreQuarters: 3, Reason: "Benar."}}},
		{name: "score too low", grades: []domain.EssayGrade{{Number: 1, ScoreQuarters: -1, Reason: "Benar."}}},
		{name: "score too high", grades: []domain.EssayGrade{{Number: 1, ScoreQuarters: 5, Reason: "Benar."}}},
		{name: "empty reason", grades: []domain.EssayGrade{{Number: 1, ScoreQuarters: 4, Reason: "  "}}},
		{name: "too many sentences", grades: []domain.EssayGrade{{Number: 1, ScoreQuarters: 4, Reason: "Satu. Dua. Tiga."}}},
		{name: "too long", grades: []domain.EssayGrade{{Number: 1, ScoreQuarters: 4, Reason: strings.Repeat("a", maxReasonRunes+1)}}},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := normalizeEssayGrades(tt.grades, in)
			if !errors.Is(err, domain.ErrAIInvalidResponse) {
				t.Fatalf("error = %v, want ErrAIInvalidResponse", err)
			}
		})
	}
}

func TestCountSentences(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		in   string
		want int
	}{
		{"", 0},
		{"Benar", 1},
		{"Benar.", 1},
		{"Benar. Kurang lengkap.", 2},
		{"Satu! Dua? Tiga.", 3},
	} {
		if got := countSentences(tt.in); got != tt.want {
			t.Fatalf("countSentences(%q) = %d, want %d", tt.in, got, tt.want)
		}
	}
}
