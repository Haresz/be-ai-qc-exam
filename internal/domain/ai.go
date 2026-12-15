package domain

// ExtractedKey is the AI extraction shape for an answer key. It is the same
// canonical shape as a teacher-confirmed key.
type ExtractedKey = AnswerKey

// ExtractedField is one student identifier read from a submission image.
type ExtractedField struct {
	Value  string       `json:"value"`
	Status AnswerStatus `json:"status"`
}

// ExtractedStudent is the student information read from a submission image.
type ExtractedStudent struct {
	Name      ExtractedField `json:"name"`
	Absen     ExtractedField `json:"absen"`
	ClassName ExtractedField `json:"class_name"`
}

// ExtractedSheet is the complete AI extraction of one student answer sheet.
type ExtractedSheet struct {
	Student  ExtractedStudent `json:"student"`
	Sections []AnswerSection  `json:"sections"`
}

// EssayQuestionInput is one essay question sent to the AI grader. MaxPoints is
// in whole points; the scoring package converts awarded quarters to centipoints.
type EssayQuestionInput struct {
	Number         int    `json:"number"`
	ExpectedAnswer string `json:"expected_answer"`
	StudentAnswer  string `json:"student_answer"`
	MaxPoints      int    `json:"max_points"`
}

// EssayGradeInput is one essay-grading request. Questions from one essay
// section are graded together.
type EssayGradeInput struct {
	Section    SectionType
	Strictness EssayStrictness
	Notes      string
	Questions  []EssayQuestionInput
}

// EssayGrade is the AI judgment for one essay question.
type EssayGrade struct {
	Section       SectionType `json:"section"`
	Number        int         `json:"number"`
	ScoreQuarters int         `json:"score_quarters"`
	Reason        string      `json:"reason"`
	MatchedPoints []string    `json:"matched_points"`
}
