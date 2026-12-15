package domain

import (
	"time"

	"github.com/google/uuid"
)

// SectionType identifies a group of questions in an exam.
type SectionType string

const (
	// SectionMultipleChoice is a multiple-choice section.
	SectionMultipleChoice SectionType = "multiple_choice"
	// SectionShortAnswer is a short-answer section.
	SectionShortAnswer SectionType = "short_answer"
	// SectionEssay is an essay section.
	SectionEssay SectionType = "essay"
)

// Valid reports whether t is a known section type.
func (t SectionType) Valid() bool {
	switch t {
	case SectionMultipleChoice, SectionShortAnswer, SectionEssay:
		return true
	default:
		return false
	}
}

// EssayStrictness controls the AI essay-grading prompt preset.
type EssayStrictness string

const (
	// StrictnessStrict grades essays strictly.
	StrictnessStrict EssayStrictness = "strict"
	// StrictnessMedium is the default essay strictness.
	StrictnessMedium EssayStrictness = "medium"
	// StrictnessLenient grades essays leniently.
	StrictnessLenient EssayStrictness = "lenient"
)

// Valid reports whether s is a known essay strictness.
func (s EssayStrictness) Valid() bool {
	switch s {
	case StrictnessStrict, StrictnessMedium, StrictnessLenient:
		return true
	default:
		return false
	}
}

// AnswerStatus is the extraction confidence of an answer item.
type AnswerStatus string

const (
	// AnswerStatusClear means the answer was read confidently.
	AnswerStatusClear AnswerStatus = "clear"
	// AnswerStatusAmbiguous means the answer was readable but uncertain.
	AnswerStatusAmbiguous AnswerStatus = "ambiguous"
	// AnswerStatusBlank means no answer was written.
	AnswerStatusBlank AnswerStatus = "blank"
	// AnswerStatusUnreadable means the answer could not be read.
	AnswerStatusUnreadable AnswerStatus = "unreadable"
)

// Valid reports whether s is a known answer status.
func (s AnswerStatus) Valid() bool {
	switch s {
	case AnswerStatusClear, AnswerStatusAmbiguous, AnswerStatusBlank, AnswerStatusUnreadable:
		return true
	default:
		return false
	}
}

// ScoringConfig is the teacher-owned scoring configuration for one exam.
// The API stores points in whole points; scoring converts them to centipoints.
type ScoringConfig struct {
	TargetTotal int              `json:"target_total"`
	Sections    []ScoringSection `json:"sections"`
}

// ScoringSection configures one section of an exam.
type ScoringSection struct {
	Type              SectionType     `json:"type"`
	QuestionCount     int             `json:"question_count"`
	PointsEach        int             `json:"points_each"`
	PenaltyEach       int             `json:"penalty_each,omitempty"`
	Strictness        EssayStrictness `json:"strictness,omitempty"`
	PerQuestionPoints map[string]int  `json:"per_question_points,omitempty"`
}

// ScoringConfigRecord is a stored scoring configuration with metadata.
type ScoringConfigRecord struct {
	ExamID    uuid.UUID
	Config    ScoringConfig
	Notes     *string
	UpdatedAt time.Time
}

// PutScoringConfigInput is the validated payload for saving scoring settings.
type PutScoringConfigInput struct {
	Config ScoringConfig
	Notes  *string
}

// ScoringContext is the exam state needed to validate scoring settings.
type ScoringContext struct {
	ExamStatus   ExamStatus
	ConfirmedKey *AnswerKey
}

// AnswerKey is the canonical array-based answer key shape.
type AnswerKey struct {
	Sections []AnswerKeySection `json:"sections"`
}

// AnswerKeySection groups answer key items by section type.
type AnswerKeySection struct {
	Type  SectionType     `json:"type"`
	Items []AnswerKeyItem `json:"items"`
}

// AnswerKeyItem is one expected answer.
type AnswerKeyItem struct {
	Number     int          `json:"number"`
	Value      string       `json:"value"`
	RawText    string       `json:"raw_text,omitempty"`
	Status     AnswerStatus `json:"status"`
	Alternates []string     `json:"alternates,omitempty"`
}

// AnswerSection groups a submission's extracted answers by section type.
type AnswerSection struct {
	Type  SectionType  `json:"type"`
	Items []AnswerItem `json:"items"`
}

// AnswerItem is one extracted student answer.
type AnswerItem struct {
	Number  int          `json:"number"`
	Value   string       `json:"value"`
	RawText string       `json:"raw_text,omitempty"`
	Status  AnswerStatus `json:"status"`
}

// EssayScore is the AI or teacher score for one essay question.
type EssayScore struct {
	Section       SectionType
	Number        int
	ScoreQuarters int
	Reason        string
}

// QuestionOverride is a teacher's manual awarded-points override.
type QuestionOverride struct {
	Section            SectionType
	Number             int
	AwardedCentipoints int
}

// ScoringInput is the pure input to a scoring run.
type ScoringInput struct {
	Config      ScoringConfig
	Key         AnswerKey
	Answers     []AnswerSection
	EssayScores []EssayScore
	Overrides   []QuestionOverride
}

// ScoreStatus is the outcome for one scored item.
type ScoreStatus string

const (
	// ScoreStatusCorrect means the item earned full credit.
	ScoreStatusCorrect ScoreStatus = "correct"
	// ScoreStatusWrong means the item earned no credit.
	ScoreStatusWrong ScoreStatus = "wrong"
	// ScoreStatusBlank means the item was blank and earned no credit.
	ScoreStatusBlank ScoreStatus = "blank"
	// ScoreStatusPartial means the item earned some but not full credit.
	ScoreStatusPartial ScoreStatus = "partial"
	// ScoreStatusUnreadable means the item could not be read.
	ScoreStatusUnreadable ScoreStatus = "unreadable"
)

// ScoreResult is the full scoring breakdown returned to clients.
type ScoreResult struct {
	Sections         []ScoreSection  `json:"sections"`
	TotalCentipoints int             `json:"total_centipoints"`
	MaxCentipoints   int             `json:"max_centipoints"`
	WrongQuestions   []WrongQuestion `json:"wrong_questions"`
}

// ScoreSection is one section of a scoring breakdown.
type ScoreSection struct {
	Type                SectionType `json:"type"`
	SubtotalCentipoints int         `json:"subtotal_centipoints"`
	MaxCentipoints      int         `json:"max_centipoints"`
	Items               []ScoreItem `json:"items"`
}

// ScoreItem is one scored question.
type ScoreItem struct {
	Number             int         `json:"number"`
	Expected           string      `json:"expected"`
	Given              string      `json:"given"`
	AwardedCentipoints int         `json:"awarded_centipoints"`
	MaxCentipoints     int         `json:"max_centipoints"`
	Status             ScoreStatus `json:"status"`
	Reason             *string     `json:"reason"`
	Overridden         bool        `json:"overridden"`
}

// WrongQuestion identifies a question that did not earn full credit.
type WrongQuestion struct {
	Section SectionType `json:"section"`
	Number  int         `json:"number"`
}
