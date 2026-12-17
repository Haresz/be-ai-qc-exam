package httpapi

import (
	"time"

	"github.com/ai-qc-exam/backend/internal/domain"
)

// AnswerKeyUploadURLRequest is the JSON body for POST /v1/exams/{id}/answer-key/upload-url.
type AnswerKeyUploadURLRequest struct {
	FileName    string `json:"file_name"`
	ContentType string `json:"content_type"`
	SizeBytes   int64  `json:"size_bytes"`
}

// AnswerKeyUploadURLResponse is a short-lived direct-upload target.
type AnswerKeyUploadURLResponse struct {
	UploadURL string `json:"upload_url"`
	Path      string `json:"path"`
	Token     string `json:"token"`
}

// ExtractAnswerKeyRequest is the JSON body for POST /v1/exams/{id}/answer-key/extract.
type ExtractAnswerKeyRequest struct {
	ImagePaths []string `json:"image_paths"`
}

// ConfirmAnswerKeyRequest is the teacher-approved key body for PUT /v1/exams/{id}/answer-key/confirm.
type ConfirmAnswerKeyRequest struct {
	Sections []AnswerKeySectionDTO `json:"sections"`
}

// AnswerKeyResponse is the public answer-key state.
type AnswerKeyResponse struct {
	ExamID           string        `json:"exam_id"`
	ExamStatus       string        `json:"exam_status"`
	ExtractionStatus string        `json:"extraction_status"`
	InputMethod      string        `json:"input_method"`
	ImagePaths       []string      `json:"image_paths"`
	Extracted        *AnswerKeyDTO `json:"extracted"`
	Confirmed        *AnswerKeyDTO `json:"confirmed"`
	ConfirmedAt      *time.Time    `json:"confirmed_at"`
	ErrorCode        *string       `json:"error_code"`
	Attempts         int           `json:"attempts"`
	Model            *string       `json:"model"`
	PromptVersion    *string       `json:"prompt_version"`
	CreatedAt        time.Time     `json:"created_at"`
	UpdatedAt        time.Time     `json:"updated_at"`
}

// AnswerKeyDTO is the canonical array-based answer-key shape.
type AnswerKeyDTO struct {
	Sections []AnswerKeySectionDTO `json:"sections"`
}

// AnswerKeySectionDTO groups expected answers by section type.
type AnswerKeySectionDTO struct {
	Type  string             `json:"type"`
	Items []AnswerKeyItemDTO `json:"items"`
}

// AnswerKeyItemDTO is one expected answer.
type AnswerKeyItemDTO struct {
	Number     int      `json:"number"`
	Value      string   `json:"value"`
	RawText    string   `json:"raw_text,omitempty"`
	Status     string   `json:"status"`
	Alternates []string `json:"alternates,omitempty"`
}

func toDomainAnswerKey(dto AnswerKeyDTO) domain.AnswerKey {
	sections := make([]domain.AnswerKeySection, 0, len(dto.Sections))
	for _, section := range dto.Sections {
		items := make([]domain.AnswerKeyItem, 0, len(section.Items))
		for _, item := range section.Items {
			items = append(items, domain.AnswerKeyItem{
				Number:     item.Number,
				Value:      item.Value,
				RawText:    item.RawText,
				Status:     domain.AnswerStatus(item.Status),
				Alternates: item.Alternates,
			})
		}
		sections = append(sections, domain.AnswerKeySection{
			Type:  domain.SectionType(section.Type),
			Items: items,
		})
	}
	return domain.AnswerKey{Sections: sections}
}

func toAnswerKeyDTO(key *domain.AnswerKey) *AnswerKeyDTO {
	if key == nil {
		return nil
	}
	sections := make([]AnswerKeySectionDTO, 0, len(key.Sections))
	for _, section := range key.Sections {
		items := make([]AnswerKeyItemDTO, 0, len(section.Items))
		for _, item := range section.Items {
			items = append(items, AnswerKeyItemDTO{
				Number:     item.Number,
				Value:      item.Value,
				RawText:    item.RawText,
				Status:     string(item.Status),
				Alternates: item.Alternates,
			})
		}
		sections = append(sections, AnswerKeySectionDTO{
			Type:  string(section.Type),
			Items: items,
		})
	}
	return &AnswerKeyDTO{Sections: sections}
}

func toAnswerKeyResponse(record *domain.AnswerKeyRecord) AnswerKeyResponse {
	return AnswerKeyResponse{
		ExamID:           record.ExamID.String(),
		ExamStatus:       string(record.ExamStatus),
		ExtractionStatus: string(record.ExtractionStatus),
		InputMethod:      string(record.InputMethod),
		ImagePaths:       record.ImagePaths,
		Extracted:        toAnswerKeyDTO(record.Extracted),
		Confirmed:        toAnswerKeyDTO(record.Confirmed),
		ConfirmedAt:      record.ConfirmedAt,
		ErrorCode:        record.ErrorCode,
		Attempts:         record.Attempts,
		Model:            record.Model,
		PromptVersion:    record.PromptVersion,
		CreatedAt:        record.CreatedAt,
		UpdatedAt:        record.UpdatedAt,
	}
}
