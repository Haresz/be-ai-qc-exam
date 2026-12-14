package scoring

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ai-qc-exam/backend/internal/domain"
)

func TestNormalize(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "case and punctuation", input: " A. ", want: "a"},
		{name: "sentence", input: "Kanguru berasal dari Australia.", want: "kanguru berasal dari australia"},
		{name: "hyphen", input: "well-known", want: "well known"},
		{name: "whitespace", input: "  ", want: ""},
		{name: "decimal", input: "3.14", want: "3 14"},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, Normalize(tc.input))
		})
	}
}

func TestEssayCentipoints(t *testing.T) {
	t.Parallel()

	tests := []struct {
		max      int
		quarters int
		want     int
	}{
		{max: 3333, quarters: 1, want: 833},
		{max: 3333, quarters: 2, want: 1667},
		{max: 3333, quarters: 3, want: 2500},
		{max: 3333, quarters: 4, want: 3333},
		{max: 2500, quarters: 1, want: 625},
		{max: 2500, quarters: 2, want: 1250},
		{max: 2500, quarters: 3, want: 1875},
		{max: 2500, quarters: 4, want: 2500},
		{max: 200, quarters: 1, want: 50},
		{max: 0, quarters: 3, want: 0},
	}
	for _, tc := range tests {
		require.Equal(t, tc.want, EssayCentipoints(tc.max, tc.quarters))
	}
}

func TestValidateConfig(t *testing.T) {
	t.Parallel()

	valid := domain.ScoringConfig{
		TargetTotal: 100,
		Sections: []domain.ScoringSection{
			{Type: domain.SectionMultipleChoice, QuestionCount: 2, PointsEach: 20},
			{Type: domain.SectionEssay, QuestionCount: 1, PointsEach: 60, Strictness: domain.StrictnessMedium},
		},
	}
	require.NoError(t, ValidateConfig(valid))

	withOverride := domain.ScoringConfig{
		TargetTotal: 120,
		Sections: []domain.ScoringSection{
			{Type: domain.SectionEssay, QuestionCount: 2, PointsEach: 40, PerQuestionPoints: map[string]int{"1": 80}},
		},
	}
	require.NoError(t, ValidateConfig(withOverride))

	tests := []struct {
		name   string
		config domain.ScoringConfig
		check  func(t *testing.T, err error)
	}{
		{
			name:   "no sections",
			config: domain.ScoringConfig{TargetTotal: 100},
			check:  requireValidationField("sections"),
		},
		{
			name: "negative target",
			config: domain.ScoringConfig{TargetTotal: -1, Sections: []domain.ScoringSection{
				{Type: domain.SectionMultipleChoice, QuestionCount: 1, PointsEach: 1},
			}},
			check: requireValidationField("target_total"),
		},
		{
			name: "zero question count",
			config: domain.ScoringConfig{TargetTotal: 0, Sections: []domain.ScoringSection{
				{Type: domain.SectionMultipleChoice, QuestionCount: 0, PointsEach: 0},
			}},
			check: requireValidationField("sections[0].question_count"),
		},
		{
			name: "negative points",
			config: domain.ScoringConfig{TargetTotal: 0, Sections: []domain.ScoringSection{
				{Type: domain.SectionMultipleChoice, QuestionCount: 1, PointsEach: -1},
			}},
			check: requireValidationField("sections[0].points_each"),
		},
		{
			name: "negative penalty",
			config: domain.ScoringConfig{TargetTotal: 100, Sections: []domain.ScoringSection{
				{Type: domain.SectionMultipleChoice, QuestionCount: 1, PointsEach: 100, PenaltyEach: -1},
			}},
			check: requireValidationField("sections[0].penalty_each"),
		},
		{
			name: "unknown type",
			config: domain.ScoringConfig{TargetTotal: 100, Sections: []domain.ScoringSection{
				{Type: "matching", QuestionCount: 1, PointsEach: 100},
			}},
			check: requireValidationField("sections[0].type"),
		},
		{
			name: "duplicate type",
			config: domain.ScoringConfig{TargetTotal: 100, Sections: []domain.ScoringSection{
				{Type: domain.SectionMultipleChoice, QuestionCount: 1, PointsEach: 50},
				{Type: domain.SectionMultipleChoice, QuestionCount: 1, PointsEach: 50},
			}},
			check: requireValidationField("sections[1].type"),
		},
		{
			name: "bad strictness",
			config: domain.ScoringConfig{TargetTotal: 100, Sections: []domain.ScoringSection{
				{Type: domain.SectionEssay, QuestionCount: 1, PointsEach: 100, Strictness: "harsh"},
			}},
			check: requireValidationField("sections[0].strictness"),
		},
		{
			name: "bad override number",
			config: domain.ScoringConfig{TargetTotal: 100, Sections: []domain.ScoringSection{
				{Type: domain.SectionEssay, QuestionCount: 1, PointsEach: 100, PerQuestionPoints: map[string]int{"2": 100}},
			}},
			check: requireValidationField("sections[0].per_question_points.2"),
		},
		{
			name: "negative override",
			config: domain.ScoringConfig{TargetTotal: 100, Sections: []domain.ScoringSection{
				{Type: domain.SectionEssay, QuestionCount: 1, PointsEach: 100, PerQuestionPoints: map[string]int{"1": -1}},
			}},
			check: requireValidationField("sections[0].per_question_points.1"),
		},
		{
			name: "total mismatch",
			config: domain.ScoringConfig{TargetTotal: 100, Sections: []domain.ScoringSection{
				{Type: domain.SectionMultipleChoice, QuestionCount: 2, PointsEach: 20},
				{Type: domain.SectionEssay, QuestionCount: 1, PointsEach: 59},
			}},
			check: func(t *testing.T, err error) {
				t.Helper()
				var mismatch *domain.ScoringTotalMismatchError
				require.ErrorAs(t, err, &mismatch)
				require.Equal(t, 100, mismatch.TargetTotal)
				require.Equal(t, 99, mismatch.ActualTotal)
			},
		},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tc.check(t, ValidateConfig(tc.config))
		})
	}
}

func TestValidateConfigAgainstKey(t *testing.T) {
	t.Parallel()

	config := domain.ScoringConfig{
		TargetTotal: 100,
		Sections: []domain.ScoringSection{
			{Type: domain.SectionMultipleChoice, QuestionCount: 2, PointsEach: 20},
			{Type: domain.SectionEssay, QuestionCount: 1, PointsEach: 60},
		},
	}
	key := domain.AnswerKey{Sections: []domain.AnswerKeySection{
		{Type: domain.SectionMultipleChoice, Items: []domain.AnswerKeyItem{
			{Number: 1, Value: "a", Status: domain.AnswerStatusClear},
			{Number: 2, Value: "b", Status: domain.AnswerStatusClear},
		}},
		{Type: domain.SectionEssay, Items: []domain.AnswerKeyItem{
			{Number: 1, Value: "Australia", Status: domain.AnswerStatusClear},
		}},
	}}
	require.NoError(t, ValidateConfigAgainstKey(config, key))

	t.Run("count mismatch", func(t *testing.T) {
		t.Parallel()
		bad := domain.ScoringConfig{
			TargetTotal: config.TargetTotal,
			Sections:    append([]domain.ScoringSection(nil), config.Sections...),
		}
		bad.Sections[0].QuestionCount = 3
		err := ValidateConfigAgainstKey(bad, key)
		requireValidationField("sections[0].question_count")(t, err)
	})

	t.Run("missing config section", func(t *testing.T) {
		t.Parallel()
		bad := domain.ScoringConfig{
			TargetTotal: config.TargetTotal,
			Sections:    append([]domain.ScoringSection(nil), config.Sections[:1]...),
		}
		err := ValidateConfigAgainstKey(bad, key)
		requireValidationField("sections.essay")(t, err)
	})
}

func TestGradeGolden(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input domain.ScoringInput
		want  *domain.ScoreResult
	}{
		{
			name: "all correct",
			input: domain.ScoringInput{
				Config: domain.ScoringConfig{
					TargetTotal: 100,
					Sections: []domain.ScoringSection{
						{Type: domain.SectionMultipleChoice, QuestionCount: 2, PointsEach: 20},
						{Type: domain.SectionShortAnswer, QuestionCount: 1, PointsEach: 10},
						{Type: domain.SectionEssay, QuestionCount: 1, PointsEach: 50},
					},
				},
				Key: domain.AnswerKey{Sections: []domain.AnswerKeySection{
					{Type: domain.SectionMultipleChoice, Items: []domain.AnswerKeyItem{
						{Number: 1, Value: "a", Status: domain.AnswerStatusClear},
						{Number: 2, Value: "b", Status: domain.AnswerStatusClear},
					}},
					{Type: domain.SectionShortAnswer, Items: []domain.AnswerKeyItem{
						{Number: 1, Value: "kanguru", Status: domain.AnswerStatusClear},
					}},
					{Type: domain.SectionEssay, Items: []domain.AnswerKeyItem{
						{Number: 1, Value: "Australia", Status: domain.AnswerStatusClear},
					}},
				}},
				Answers: []domain.AnswerSection{
					{Type: domain.SectionMultipleChoice, Items: []domain.AnswerItem{
						{Number: 1, Value: "A.", Status: domain.AnswerStatusClear},
						{Number: 2, Value: "B", Status: domain.AnswerStatusClear},
					}},
					{Type: domain.SectionShortAnswer, Items: []domain.AnswerItem{
						{Number: 1, Value: "  Kanguru! ", Status: domain.AnswerStatusClear},
					}},
					{Type: domain.SectionEssay, Items: []domain.AnswerItem{
						{Number: 1, Value: "Australia", Status: domain.AnswerStatusClear},
					}},
				},
				EssayScores: []domain.EssayScore{
					{Section: domain.SectionEssay, Number: 1, ScoreQuarters: 4},
				},
			},
			want: &domain.ScoreResult{
				Sections: []domain.ScoreSection{
					{Type: domain.SectionMultipleChoice, SubtotalCentipoints: 4000, MaxCentipoints: 4000, Items: []domain.ScoreItem{
						{Number: 1, Expected: "a", Given: "A.", AwardedCentipoints: 2000, MaxCentipoints: 2000, Status: domain.ScoreStatusCorrect},
						{Number: 2, Expected: "b", Given: "B", AwardedCentipoints: 2000, MaxCentipoints: 2000, Status: domain.ScoreStatusCorrect},
					}},
					{Type: domain.SectionShortAnswer, SubtotalCentipoints: 1000, MaxCentipoints: 1000, Items: []domain.ScoreItem{
						{Number: 1, Expected: "kanguru", Given: "  Kanguru! ", AwardedCentipoints: 1000, MaxCentipoints: 1000, Status: domain.ScoreStatusCorrect},
					}},
					{Type: domain.SectionEssay, SubtotalCentipoints: 5000, MaxCentipoints: 5000, Items: []domain.ScoreItem{
						{Number: 1, Expected: "Australia", Given: "Australia", AwardedCentipoints: 5000, MaxCentipoints: 5000, Status: domain.ScoreStatusCorrect},
					}},
				},
				TotalCentipoints: 10000,
				MaxCentipoints:   10000,
				WrongQuestions:   []domain.WrongQuestion{},
			},
		},
		{
			name: "all wrong with penalty floor",
			input: domain.ScoringInput{
				Config: domain.ScoringConfig{
					TargetTotal: 100,
					Sections: []domain.ScoringSection{
						{Type: domain.SectionMultipleChoice, QuestionCount: 2, PointsEach: 50, PenaltyEach: 60},
					},
				},
				Key: domain.AnswerKey{Sections: []domain.AnswerKeySection{
					{Type: domain.SectionMultipleChoice, Items: []domain.AnswerKeyItem{
						{Number: 1, Value: "a", Status: domain.AnswerStatusClear},
						{Number: 2, Value: "b", Status: domain.AnswerStatusClear},
					}},
				}},
				Answers: []domain.AnswerSection{
					{Type: domain.SectionMultipleChoice, Items: []domain.AnswerItem{
						{Number: 1, Value: "c", Status: domain.AnswerStatusClear},
						{Number: 2, Value: "d", Status: domain.AnswerStatusClear},
					}},
				},
			},
			want: &domain.ScoreResult{
				Sections: []domain.ScoreSection{
					{Type: domain.SectionMultipleChoice, SubtotalCentipoints: 0, MaxCentipoints: 10000, Items: []domain.ScoreItem{
						{Number: 1, Expected: "a", Given: "c", AwardedCentipoints: -6000, MaxCentipoints: 5000, Status: domain.ScoreStatusWrong},
						{Number: 2, Expected: "b", Given: "d", AwardedCentipoints: -6000, MaxCentipoints: 5000, Status: domain.ScoreStatusWrong},
					}},
				},
				TotalCentipoints: 0,
				MaxCentipoints:   10000,
				WrongQuestions: []domain.WrongQuestion{
					{Section: domain.SectionMultipleChoice, Number: 1},
					{Section: domain.SectionMultipleChoice, Number: 2},
				},
			},
		},
		{
			name: "blank has no penalty",
			input: domain.ScoringInput{
				Config: domain.ScoringConfig{
					TargetTotal: 100,
					Sections: []domain.ScoringSection{
						{Type: domain.SectionMultipleChoice, QuestionCount: 2, PointsEach: 50, PenaltyEach: 25},
					},
				},
				Key: domain.AnswerKey{Sections: []domain.AnswerKeySection{
					{Type: domain.SectionMultipleChoice, Items: []domain.AnswerKeyItem{
						{Number: 1, Value: "a", Status: domain.AnswerStatusClear},
						{Number: 2, Value: "b", Status: domain.AnswerStatusClear},
					}},
				}},
				Answers: []domain.AnswerSection{
					{Type: domain.SectionMultipleChoice, Items: []domain.AnswerItem{
						{Number: 1, Status: domain.AnswerStatusBlank},
						{Number: 2, Value: "b", Status: domain.AnswerStatusClear},
					}},
				},
			},
			want: &domain.ScoreResult{
				Sections: []domain.ScoreSection{
					{Type: domain.SectionMultipleChoice, SubtotalCentipoints: 5000, MaxCentipoints: 10000, Items: []domain.ScoreItem{
						{Number: 1, Expected: "a", AwardedCentipoints: 0, MaxCentipoints: 5000, Status: domain.ScoreStatusBlank},
						{Number: 2, Expected: "b", Given: "b", AwardedCentipoints: 5000, MaxCentipoints: 5000, Status: domain.ScoreStatusCorrect},
					}},
				},
				TotalCentipoints: 5000,
				MaxCentipoints:   10000,
				WrongQuestions: []domain.WrongQuestion{
					{Section: domain.SectionMultipleChoice, Number: 1},
				},
			},
		},
		{
			name: "partial essay credit",
			input: domain.ScoringInput{
				Config: domain.ScoringConfig{
					TargetTotal: 100,
					Sections: []domain.ScoringSection{
						{Type: domain.SectionEssay, QuestionCount: 4, PointsEach: 25},
					},
				},
				Key: domain.AnswerKey{Sections: []domain.AnswerKeySection{
					{Type: domain.SectionEssay, Items: []domain.AnswerKeyItem{
						{Number: 1, Value: "one", Status: domain.AnswerStatusClear},
						{Number: 2, Value: "two", Status: domain.AnswerStatusClear},
						{Number: 3, Value: "three", Status: domain.AnswerStatusClear},
						{Number: 4, Value: "four", Status: domain.AnswerStatusClear},
					}},
				}},
				Answers: []domain.AnswerSection{
					{Type: domain.SectionEssay, Items: []domain.AnswerItem{
						{Number: 1, Value: "one", Status: domain.AnswerStatusClear},
						{Number: 2, Value: "two", Status: domain.AnswerStatusClear},
						{Number: 3, Value: "three", Status: domain.AnswerStatusClear},
						{Number: 4, Value: "four", Status: domain.AnswerStatusClear},
					}},
				},
				EssayScores: []domain.EssayScore{
					{Section: domain.SectionEssay, Number: 1, ScoreQuarters: 1, Reason: "partly correct"},
					{Section: domain.SectionEssay, Number: 2, ScoreQuarters: 2, Reason: "partly correct"},
					{Section: domain.SectionEssay, Number: 3, ScoreQuarters: 3, Reason: "partly correct"},
					{Section: domain.SectionEssay, Number: 4, ScoreQuarters: 4},
				},
			},
			want: &domain.ScoreResult{
				Sections: []domain.ScoreSection{
					{Type: domain.SectionEssay, SubtotalCentipoints: 6250, MaxCentipoints: 10000, Items: []domain.ScoreItem{
						{Number: 1, Expected: "one", Given: "one", AwardedCentipoints: 625, MaxCentipoints: 2500, Status: domain.ScoreStatusPartial, Reason: stringPtr("partly correct")},
						{Number: 2, Expected: "two", Given: "two", AwardedCentipoints: 1250, MaxCentipoints: 2500, Status: domain.ScoreStatusPartial, Reason: stringPtr("partly correct")},
						{Number: 3, Expected: "three", Given: "three", AwardedCentipoints: 1875, MaxCentipoints: 2500, Status: domain.ScoreStatusPartial, Reason: stringPtr("partly correct")},
						{Number: 4, Expected: "four", Given: "four", AwardedCentipoints: 2500, MaxCentipoints: 2500, Status: domain.ScoreStatusCorrect},
					}},
				},
				TotalCentipoints: 6250,
				MaxCentipoints:   10000,
				WrongQuestions: []domain.WrongQuestion{
					{Section: domain.SectionEssay, Number: 1},
					{Section: domain.SectionEssay, Number: 2},
					{Section: domain.SectionEssay, Number: 3},
				},
			},
		},
		{
			name: "config per-question points override",
			input: domain.ScoringInput{
				Config: domain.ScoringConfig{
					TargetTotal: 120,
					Sections: []domain.ScoringSection{
						{Type: domain.SectionEssay, QuestionCount: 2, PointsEach: 40, PerQuestionPoints: map[string]int{"1": 80}},
					},
				},
				Key: domain.AnswerKey{Sections: []domain.AnswerKeySection{
					{Type: domain.SectionEssay, Items: []domain.AnswerKeyItem{
						{Number: 1, Value: "one", Status: domain.AnswerStatusClear},
						{Number: 2, Value: "two", Status: domain.AnswerStatusClear},
					}},
				}},
				Answers: []domain.AnswerSection{
					{Type: domain.SectionEssay, Items: []domain.AnswerItem{
						{Number: 1, Value: "one", Status: domain.AnswerStatusClear},
						{Number: 2, Value: "two", Status: domain.AnswerStatusClear},
					}},
				},
				EssayScores: []domain.EssayScore{
					{Section: domain.SectionEssay, Number: 1, ScoreQuarters: 4},
					{Section: domain.SectionEssay, Number: 2, ScoreQuarters: 0},
				},
			},
			want: &domain.ScoreResult{
				Sections: []domain.ScoreSection{
					{Type: domain.SectionEssay, SubtotalCentipoints: 8000, MaxCentipoints: 12000, Items: []domain.ScoreItem{
						{Number: 1, Expected: "one", Given: "one", AwardedCentipoints: 8000, MaxCentipoints: 8000, Status: domain.ScoreStatusCorrect},
						{Number: 2, Expected: "two", Given: "two", AwardedCentipoints: 0, MaxCentipoints: 4000, Status: domain.ScoreStatusWrong},
					}},
				},
				TotalCentipoints: 8000,
				MaxCentipoints:   12000,
				WrongQuestions: []domain.WrongQuestion{
					{Section: domain.SectionEssay, Number: 2},
				},
			},
		},
		{
			name: "teacher override",
			input: domain.ScoringInput{
				Config: domain.ScoringConfig{
					TargetTotal: 100,
					Sections: []domain.ScoringSection{
						{Type: domain.SectionMultipleChoice, QuestionCount: 1, PointsEach: 100},
					},
				},
				Key: domain.AnswerKey{Sections: []domain.AnswerKeySection{
					{Type: domain.SectionMultipleChoice, Items: []domain.AnswerKeyItem{
						{Number: 1, Value: "a", Status: domain.AnswerStatusClear},
					}},
				}},
				Answers: []domain.AnswerSection{
					{Type: domain.SectionMultipleChoice, Items: []domain.AnswerItem{
						{Number: 1, Value: "b", Status: domain.AnswerStatusClear},
					}},
				},
				Overrides: []domain.QuestionOverride{
					{Section: domain.SectionMultipleChoice, Number: 1, AwardedCentipoints: 2500},
				},
			},
			want: &domain.ScoreResult{
				Sections: []domain.ScoreSection{
					{Type: domain.SectionMultipleChoice, SubtotalCentipoints: 2500, MaxCentipoints: 10000, Items: []domain.ScoreItem{
						{Number: 1, Expected: "a", Given: "b", AwardedCentipoints: 2500, MaxCentipoints: 10000, Status: domain.ScoreStatusPartial, Overridden: true},
					}},
				},
				TotalCentipoints: 2500,
				MaxCentipoints:   10000,
				WrongQuestions: []domain.WrongQuestion{
					{Section: domain.SectionMultipleChoice, Number: 1},
				},
			},
		},
		{
			name: "unreadable has no penalty",
			input: domain.ScoringInput{
				Config: domain.ScoringConfig{
					TargetTotal: 100,
					Sections: []domain.ScoringSection{
						{Type: domain.SectionMultipleChoice, QuestionCount: 1, PointsEach: 100, PenaltyEach: 25},
					},
				},
				Key: domain.AnswerKey{Sections: []domain.AnswerKeySection{
					{Type: domain.SectionMultipleChoice, Items: []domain.AnswerKeyItem{
						{Number: 1, Value: "a", Status: domain.AnswerStatusClear},
					}},
				}},
				Answers: []domain.AnswerSection{
					{Type: domain.SectionMultipleChoice, Items: []domain.AnswerItem{
						{Number: 1, Status: domain.AnswerStatusUnreadable},
					}},
				},
			},
			want: &domain.ScoreResult{
				Sections: []domain.ScoreSection{
					{Type: domain.SectionMultipleChoice, SubtotalCentipoints: 0, MaxCentipoints: 10000, Items: []domain.ScoreItem{
						{Number: 1, Expected: "a", AwardedCentipoints: 0, MaxCentipoints: 10000, Status: domain.ScoreStatusUnreadable},
					}},
				},
				TotalCentipoints: 0,
				MaxCentipoints:   10000,
				WrongQuestions: []domain.WrongQuestion{
					{Section: domain.SectionMultipleChoice, Number: 1},
				},
			},
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := Grade(tc.input)
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestGradeRejectsBadOverride(t *testing.T) {
	t.Parallel()

	_, err := Grade(domain.ScoringInput{
		Config: domain.ScoringConfig{
			TargetTotal: 100,
			Sections: []domain.ScoringSection{
				{Type: domain.SectionMultipleChoice, QuestionCount: 1, PointsEach: 100},
			},
		},
		Key: domain.AnswerKey{Sections: []domain.AnswerKeySection{
			{Type: domain.SectionMultipleChoice, Items: []domain.AnswerKeyItem{
				{Number: 1, Value: "a", Status: domain.AnswerStatusClear},
			}},
		}},
		Overrides: []domain.QuestionOverride{
			{Section: domain.SectionMultipleChoice, Number: 1, AwardedCentipoints: 10001},
		},
	})
	require.Error(t, err)
}

func requireValidationField(field string) func(*testing.T, error) {
	return func(t *testing.T, err error) {
		t.Helper()
		var validation *domain.ValidationError
		require.ErrorAs(t, err, &validation)
		require.Contains(t, validation.Fields, field)
	}
}

func stringPtr(value string) *string {
	return &value
}
