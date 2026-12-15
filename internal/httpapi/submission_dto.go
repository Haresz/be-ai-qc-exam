package httpapi

import (
	"time"

	"github.com/ai-qc-exam/backend/internal/domain"
)

// SubmissionUploadURLRequest is the JSON body for POST /v1/exams/{id}/submissions/upload-url.
type SubmissionUploadURLRequest struct {
	FileName    string `json:"file_name"`
	ContentType string `json:"content_type"`
	SizeBytes   int64  `json:"size_bytes"`
}

// SubmissionUploadURLResponse is a short-lived direct-upload target.
type SubmissionUploadURLResponse struct {
	UploadURL string `json:"upload_url"`
	Path      string `json:"path"`
	Token     string `json:"token"`
}

// CreateSubmissionRequest is the JSON body for POST /v1/exams/{id}/submissions.
type CreateSubmissionRequest struct {
	UploadID    string   `json:"upload_id"`
	ImagePaths  []string `json:"image_paths"`
	StudentName *string  `json:"student_name"`
	Absen       *int     `json:"absen"`
	ClassName   *string  `json:"class_name"`
}

// UpdateSubmissionRequest is the JSON body for PATCH /v1/submissions/{id}.
type UpdateSubmissionRequest struct {
	StudentName *string `json:"student_name"`
	Absen       *int    `json:"absen"`
	ClassName   *string `json:"class_name"`
}

// FinalizeSubmissionRequest accepts the teacher-edited breakdown from the
// review screen. A compact overrides array is also accepted.
type FinalizeSubmissionRequest struct {
	Sections         []FinalizeSectionDTO  `json:"sections"`
	Overrides        []QuestionOverrideDTO `json:"overrides"`
	TotalCentipoints *int                  `json:"total_centipoints"`
	MaxCentipoints   *int                  `json:"max_centipoints"`
	WrongQuestions   []WrongQuestionDTO    `json:"wrong_questions"`
}

// FinalizeSectionDTO is one section of the edited breakdown.
type FinalizeSectionDTO struct {
	Type                string            `json:"type"`
	SubtotalCentipoints int               `json:"subtotal_centipoints"`
	MaxCentipoints      int               `json:"max_centipoints"`
	Items               []FinalizeItemDTO `json:"items"`
}

// FinalizeItemDTO accepts the canonical score item shape, though only number
// and awarded_centipoints are needed to recompute the final result.
type FinalizeItemDTO struct {
	Number             int     `json:"number"`
	Expected           string  `json:"expected"`
	Given              string  `json:"given"`
	AwardedCentipoints int     `json:"awarded_centipoints"`
	MaxCentipoints     int     `json:"max_centipoints"`
	Status             string  `json:"status"`
	Reason             *string `json:"reason"`
	Overridden         bool    `json:"overridden"`
}

// QuestionOverrideDTO is one compact manual override.
type QuestionOverrideDTO struct {
	Section            string `json:"section"`
	Number             int    `json:"number"`
	AwardedCentipoints int    `json:"awarded_centipoints"`
}

// SubmissionResponse is the public submission and result representation.
type SubmissionResponse struct {
	ID                    string             `json:"id"`
	ExamID                string             `json:"exam_id"`
	UploadID              string             `json:"upload_id"`
	StudentName           *string            `json:"student_name"`
	Absen                 *int               `json:"absen"`
	ClassName             *string            `json:"class_name"`
	ImagePaths            []string           `json:"image_paths"`
	Status                string             `json:"status"`
	ErrorCode             *string            `json:"error_code"`
	Attempts              int                `json:"attempts"`
	Extracted             *ExtractedSheetDTO `json:"extracted"`
	AIResult              *ScoreResultDTO    `json:"ai_result"`
	FinalResult           *ScoreResultDTO    `json:"final_result"`
	AITotalCentipoints    *int               `json:"ai_total_centipoints"`
	FinalTotalCentipoints *int               `json:"final_total_centipoints"`
	MaxCentipoints        *int               `json:"max_centipoints"`
	Model                 *string            `json:"model"`
	PromptVersion         *string            `json:"prompt_version"`
	FinalizedAt           *time.Time         `json:"finalized_at"`
	CreatedAt             time.Time          `json:"created_at"`
	UpdatedAt             time.Time          `json:"updated_at"`
}

// SubmissionListResponse is the public list representation.
type SubmissionListResponse struct {
	Submissions []SubmissionResponse `json:"submissions"`
	Limit       int                  `json:"limit"`
	Offset      int                  `json:"offset"`
}

// ExtractedSheetDTO is the AI reading of a student answer sheet.
type ExtractedSheetDTO struct {
	Student  ExtractedStudentDTO          `json:"student"`
	Sections []SubmissionAnswerSectionDTO `json:"sections"`
}

// ExtractedStudentDTO is the identity read from the sheet.
type ExtractedStudentDTO struct {
	Name      ExtractedFieldDTO `json:"name"`
	Absen     ExtractedFieldDTO `json:"absen"`
	ClassName ExtractedFieldDTO `json:"class_name"`
}

// ExtractedFieldDTO is one extracted identity field.
type ExtractedFieldDTO struct {
	Value  string `json:"value"`
	Status string `json:"status"`
}

// SubmissionAnswerSectionDTO groups a student's extracted answers.
type SubmissionAnswerSectionDTO struct {
	Type  string                `json:"type"`
	Items []SubmissionAnswerDTO `json:"items"`
}

// SubmissionAnswerDTO is one extracted answer.
type SubmissionAnswerDTO struct {
	Number  int    `json:"number"`
	Value   string `json:"value"`
	RawText string `json:"raw_text,omitempty"`
	Status  string `json:"status"`
}

// ScoreResultDTO is the canonical scoring breakdown.
type ScoreResultDTO struct {
	Sections         []ScoreSectionDTO  `json:"sections"`
	TotalCentipoints int                `json:"total_centipoints"`
	MaxCentipoints   int                `json:"max_centipoints"`
	WrongQuestions   []WrongQuestionDTO `json:"wrong_questions"`
}

// ScoreSectionDTO groups a scoring breakdown by section.
type ScoreSectionDTO struct {
	Type                string         `json:"type"`
	SubtotalCentipoints int            `json:"subtotal_centipoints"`
	MaxCentipoints      int            `json:"max_centipoints"`
	Items               []ScoreItemDTO `json:"items"`
}

// ScoreItemDTO is one scored question.
type ScoreItemDTO struct {
	Number             int     `json:"number"`
	Expected           string  `json:"expected"`
	Given              string  `json:"given"`
	AwardedCentipoints int     `json:"awarded_centipoints"`
	MaxCentipoints     int     `json:"max_centipoints"`
	Status             string  `json:"status"`
	Reason             *string `json:"reason"`
	Overridden         bool    `json:"overridden"`
}

// WrongQuestionDTO identifies a question that did not earn full credit.
type WrongQuestionDTO struct {
	Section string `json:"section"`
	Number  int    `json:"number"`
}

func toSubmissionResponse(record *domain.Submission) SubmissionResponse {
	response := SubmissionResponse{
		ID:          record.ID.String(),
		ExamID:      record.ExamID.String(),
		UploadID:    record.UploadID.String(),
		StudentName: record.StudentName,
		Absen:       record.Absen,
		ClassName:   record.ClassName,
		ImagePaths:  record.ImagePaths,
		Status:      string(record.Status),
		ErrorCode:   record.ErrorCode,
		Attempts:    record.Attempts,
		CreatedAt:   record.CreatedAt,
		UpdatedAt:   record.UpdatedAt,
	}
	if record.Result != nil {
		response.Extracted = toExtractedSheetDTO(record.Result.Extracted)
		response.AIResult = toScoreResultDTO(record.Result.AIResult)
		response.FinalResult = toScoreResultDTO(record.Result.FinalResult)
		response.AITotalCentipoints = record.Result.AITotalCentipoints
		response.FinalTotalCentipoints = record.Result.FinalTotalCentipoints
		response.MaxCentipoints = record.Result.MaxCentipoints
		response.Model = record.Result.Model
		response.PromptVersion = record.Result.PromptVersion
		response.FinalizedAt = record.Result.FinalizedAt
	}
	return response
}

func toSubmissionResponses(records []domain.Submission) []SubmissionResponse {
	out := make([]SubmissionResponse, 0, len(records))
	for i := range records {
		out = append(out, toSubmissionResponse(&records[i]))
	}
	return out
}

func toExtractedSheetDTO(sheet *domain.ExtractedSheet) *ExtractedSheetDTO {
	if sheet == nil {
		return nil
	}
	sections := make([]SubmissionAnswerSectionDTO, 0, len(sheet.Sections))
	for _, section := range sheet.Sections {
		items := make([]SubmissionAnswerDTO, 0, len(section.Items))
		for _, item := range section.Items {
			items = append(items, SubmissionAnswerDTO{
				Number: item.Number, Value: item.Value, RawText: item.RawText, Status: string(item.Status),
			})
		}
		sections = append(sections, SubmissionAnswerSectionDTO{Type: string(section.Type), Items: items})
	}
	return &ExtractedSheetDTO{
		Student: ExtractedStudentDTO{
			Name:      ExtractedFieldDTO{Value: sheet.Student.Name.Value, Status: string(sheet.Student.Name.Status)},
			Absen:     ExtractedFieldDTO{Value: sheet.Student.Absen.Value, Status: string(sheet.Student.Absen.Status)},
			ClassName: ExtractedFieldDTO{Value: sheet.Student.ClassName.Value, Status: string(sheet.Student.ClassName.Status)},
		},
		Sections: sections,
	}
}

func toScoreResultDTO(result *domain.ScoreResult) *ScoreResultDTO {
	if result == nil {
		return nil
	}
	sections := make([]ScoreSectionDTO, 0, len(result.Sections))
	for _, section := range result.Sections {
		items := make([]ScoreItemDTO, 0, len(section.Items))
		for _, item := range section.Items {
			items = append(items, ScoreItemDTO{
				Number: item.Number, Expected: item.Expected, Given: item.Given,
				AwardedCentipoints: item.AwardedCentipoints, MaxCentipoints: item.MaxCentipoints,
				Status: string(item.Status), Reason: item.Reason, Overridden: item.Overridden,
			})
		}
		sections = append(sections, ScoreSectionDTO{
			Type: string(section.Type), SubtotalCentipoints: section.SubtotalCentipoints,
			MaxCentipoints: section.MaxCentipoints, Items: items,
		})
	}
	wrong := make([]WrongQuestionDTO, 0, len(result.WrongQuestions))
	for _, item := range result.WrongQuestions {
		wrong = append(wrong, WrongQuestionDTO{Section: string(item.Section), Number: item.Number})
	}
	return &ScoreResultDTO{
		Sections: sections, TotalCentipoints: result.TotalCentipoints,
		MaxCentipoints: result.MaxCentipoints, WrongQuestions: wrong,
	}
}

func toFinalizeInput(req FinalizeSubmissionRequest) domain.FinalizeSubmissionInput {
	items := make([]domain.FinalizeItemInput, 0)
	for _, section := range req.Sections {
		for _, item := range section.Items {
			items = append(items, domain.FinalizeItemInput{
				Section: domain.SectionType(section.Type), Number: item.Number,
				AwardedCentipoints: item.AwardedCentipoints,
			})
		}
	}
	overrides := make([]domain.QuestionOverride, 0, len(req.Overrides))
	for _, override := range req.Overrides {
		overrides = append(overrides, domain.QuestionOverride{
			Section: domain.SectionType(override.Section), Number: override.Number,
			AwardedCentipoints: override.AwardedCentipoints,
		})
	}
	return domain.FinalizeSubmissionInput{Items: items, Overrides: overrides}
}
