package httpapi

import (
	"time"

	"github.com/ai-qc-exam/backend/internal/domain"
)

// PutScoringConfigRequest is the JSON body for PUT /v1/exams/{id}/scoring.
type PutScoringConfigRequest struct {
	Config ScoringConfigDTO `json:"config"`
	Notes  *string          `json:"notes"`
}

// ScoringConfigResponse is the public scoring configuration representation.
type ScoringConfigResponse struct {
	Config    ScoringConfigDTO `json:"config"`
	Notes     *string          `json:"notes"`
	UpdatedAt time.Time        `json:"updated_at"`
}

// ScoringConfigDTO is the canonical, array-based scoring configuration shape.
type ScoringConfigDTO struct {
	TargetTotal int                 `json:"target_total"`
	Sections    []ScoringSectionDTO `json:"sections"`
}

// ScoringSectionDTO configures one section.
type ScoringSectionDTO struct {
	Type              string         `json:"type"`
	QuestionCount     int            `json:"question_count"`
	PointsEach        int            `json:"points_each"`
	PenaltyEach       int            `json:"penalty_each,omitempty"`
	Strictness        string         `json:"strictness,omitempty"`
	PerQuestionPoints map[string]int `json:"per_question_points,omitempty"`
}

func toDomainScoringConfig(dto ScoringConfigDTO) domain.ScoringConfig {
	sections := make([]domain.ScoringSection, 0, len(dto.Sections))
	for _, section := range dto.Sections {
		sections = append(sections, domain.ScoringSection{
			Type:              domain.SectionType(section.Type),
			QuestionCount:     section.QuestionCount,
			PointsEach:        section.PointsEach,
			PenaltyEach:       section.PenaltyEach,
			Strictness:        domain.EssayStrictness(section.Strictness),
			PerQuestionPoints: section.PerQuestionPoints,
		})
	}
	return domain.ScoringConfig{
		TargetTotal: dto.TargetTotal,
		Sections:    sections,
	}
}

func toScoringConfigResponse(record *domain.ScoringConfigRecord) ScoringConfigResponse {
	sections := make([]ScoringSectionDTO, 0, len(record.Config.Sections))
	for _, section := range record.Config.Sections {
		sections = append(sections, ScoringSectionDTO{
			Type:              string(section.Type),
			QuestionCount:     section.QuestionCount,
			PointsEach:        section.PointsEach,
			PenaltyEach:       section.PenaltyEach,
			Strictness:        string(section.Strictness),
			PerQuestionPoints: section.PerQuestionPoints,
		})
	}
	return ScoringConfigResponse{
		Config: ScoringConfigDTO{
			TargetTotal: record.Config.TargetTotal,
			Sections:    sections,
		},
		Notes:     record.Notes,
		UpdatedAt: record.UpdatedAt,
	}
}
