package httpapi

import (
	"time"

	"github.com/ai-qc-exam/backend/internal/domain"
)

// CreateExamRequest is the JSON body for POST /v1/exams.
type CreateExamRequest struct {
	Title     string `json:"title"`
	Subject   string `json:"subject"`
	ClassName string `json:"class_name"`
}

// UpdateExamRequest is the JSON body for PATCH /v1/exams/{id}.
type UpdateExamRequest struct {
	Title     *string `json:"title"`
	Subject   *string `json:"subject"`
	ClassName *string `json:"class_name"`
}

// ExamResponse is the public exam representation.
type ExamResponse struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Subject   string    `json:"subject,omitempty"`
	ClassName string    `json:"class_name,omitempty"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ExamListResponse is the public exam list representation.
type ExamListResponse struct {
	Exams  []ExamResponse `json:"exams"`
	Limit  int            `json:"limit"`
	Offset int            `json:"offset"`
}

// ErrorResponse is the single error envelope used by every endpoint.
type ErrorResponse struct {
	Error ErrorDetail `json:"error"`
}

// ErrorDetail is the machine-readable error payload.
type ErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details any    `json:"details,omitempty"`
}

func toExamResponse(exam *domain.Exam) ExamResponse {
	return ExamResponse{
		ID:        exam.ID.String(),
		Title:     exam.Title,
		Subject:   exam.Subject,
		ClassName: exam.ClassName,
		Status:    string(exam.Status),
		CreatedAt: exam.CreatedAt,
		UpdatedAt: exam.UpdatedAt,
	}
}

func toExamResponses(exams []domain.Exam) []ExamResponse {
	out := make([]ExamResponse, 0, len(exams))
	for i := range exams {
		out = append(out, toExamResponse(&exams[i]))
	}
	return out
}
