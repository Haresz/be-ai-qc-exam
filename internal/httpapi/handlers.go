package httpapi

import (
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/ai-qc-exam/backend/internal/auth"
	"github.com/ai-qc-exam/backend/internal/domain"
	"github.com/ai-qc-exam/backend/internal/service"
)

// Handler holds the HTTP dependencies for exam and scoring endpoints.
type Handler struct {
	exams       *service.ExamService
	scoring     *service.ScoringService
	answerKeys  *service.AnswerKeyService
	submissions *service.SubmissionService
	log         *slog.Logger
}

func (h *Handler) listExams(w http.ResponseWriter, r *http.Request) {
	filter, err := parseListFilter(r)
	if err != nil {
		h.writeError(w, r, err)
		return
	}

	exams, err := h.exams.List(r.Context(), auth.TeacherID(r.Context()), filter)
	if err != nil {
		h.writeError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, ExamListResponse{
		Exams:  toExamResponses(exams),
		Limit:  filter.Limit,
		Offset: filter.Offset,
	})
}

func (h *Handler) createExam(w http.ResponseWriter, r *http.Request) {
	var req CreateExamRequest
	if err := decodeJSON(w, r, &req); err != nil {
		h.writeError(w, r, err)
		return
	}

	exam, err := h.exams.Create(r.Context(), auth.TeacherID(r.Context()), domain.CreateExamInput{
		Title:     req.Title,
		Subject:   req.Subject,
		ClassName: req.ClassName,
	})
	if err != nil {
		h.writeError(w, r, err)
		return
	}

	writeJSON(w, http.StatusCreated, toExamResponse(exam))
}

func (h *Handler) getExam(w http.ResponseWriter, r *http.Request) {
	id, err := uuidParam(r, "id")
	if err != nil {
		h.writeError(w, r, err)
		return
	}

	exam, err := h.exams.Get(r.Context(), auth.TeacherID(r.Context()), id)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toExamResponse(exam))
}

func (h *Handler) updateExam(w http.ResponseWriter, r *http.Request) {
	id, err := uuidParam(r, "id")
	if err != nil {
		h.writeError(w, r, err)
		return
	}

	var req UpdateExamRequest
	if err := decodeJSON(w, r, &req); err != nil {
		h.writeError(w, r, err)
		return
	}

	exam, err := h.exams.Update(r.Context(), auth.TeacherID(r.Context()), id, domain.UpdateExamInput{
		Title:     req.Title,
		Subject:   req.Subject,
		ClassName: req.ClassName,
	})
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toExamResponse(exam))
}

func (h *Handler) archiveExam(w http.ResponseWriter, r *http.Request) {
	if wantsPermanentDelete(r) {
		h.deleteExamPermanent(w, r)
		return
	}
	id, err := uuidParam(r, "id")
	if err != nil {
		h.writeError(w, r, err)
		return
	}

	exam, err := h.exams.Archive(r.Context(), auth.TeacherID(r.Context()), id)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toExamResponse(exam))
}

func (h *Handler) deleteExamPermanent(w http.ResponseWriter, r *http.Request) {
	id, err := uuidParam(r, "id")
	if err != nil {
		h.writeError(w, r, err)
		return
	}

	if err := h.exams.DeletePermanent(r.Context(), auth.TeacherID(r.Context()), id); err != nil {
		h.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func wantsPermanentDelete(r *http.Request) bool {
	for _, key := range []string{"permanent", "hard"} {
		value, err := strconv.ParseBool(r.URL.Query().Get(key))
		if err == nil && value {
			return true
		}
	}
	return false
}

func (h *Handler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	writeError(w, r, h.log, err)
}

func parseListFilter(r *http.Request) (domain.ListExamsFilter, error) {
	query := r.URL.Query()
	filter := domain.ListExamsFilter{Limit: 50}
	fields := map[string]string{}

	if raw := query.Get("status"); raw != "" {
		status := domain.ExamStatus(raw)
		filter.Status = &status
	}
	if raw := query.Get("limit"); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil {
			fields["limit"] = "must be an integer"
		} else {
			filter.Limit = limit
		}
	}
	if raw := query.Get("offset"); raw != "" {
		offset, err := strconv.Atoi(raw)
		if err != nil {
			fields["offset"] = "must be an integer"
		} else {
			filter.Offset = offset
		}
	}

	if len(fields) > 0 {
		return domain.ListExamsFilter{}, &domain.ValidationError{Fields: fields}
	}
	return filter, nil
}

func uuidParam(r *http.Request, name string) (uuid.UUID, error) {
	raw := chi.URLParam(r, name)
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, &domain.ValidationError{Fields: map[string]string{name: "must be a valid UUID"}}
	}
	return id, nil
}
