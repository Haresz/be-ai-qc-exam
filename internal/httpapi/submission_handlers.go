package httpapi

import (
	"net/http"
	"strconv"

	"github.com/ai-qc-exam/backend/internal/auth"
	"github.com/ai-qc-exam/backend/internal/domain"
	"github.com/ai-qc-exam/backend/internal/service"
)

func (h *Handler) createSubmissionUploadURL(w http.ResponseWriter, r *http.Request) {
	id, err := uuidParam(r, "id")
	if err != nil {
		h.writeError(w, r, err)
		return
	}

	var req SubmissionUploadURLRequest
	if err := decodeJSON(w, r, &req); err != nil {
		h.writeError(w, r, err)
		return
	}

	upload, err := h.submissions.CreateUploadURL(r.Context(), auth.TeacherID(r.Context()), id, domain.CreateSubmissionUploadInput{
		FileName: req.FileName, ContentType: req.ContentType, SizeBytes: req.SizeBytes,
	})
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, SubmissionUploadURLResponse{
		UploadURL: upload.UploadURL, Path: upload.Path, Token: upload.Token,
	})
}

func (h *Handler) createSubmission(w http.ResponseWriter, r *http.Request) {
	examID, err := uuidParam(r, "id")
	if err != nil {
		h.writeError(w, r, err)
		return
	}

	var req CreateSubmissionRequest
	if err := decodeJSON(w, r, &req); err != nil {
		h.writeError(w, r, err)
		return
	}
	uploadID, err := service.ParseSubmissionUploadID(req.UploadID)
	if err != nil {
		h.writeError(w, r, err)
		return
	}

	record, created, err := h.submissions.Create(r.Context(), auth.TeacherID(r.Context()), examID, domain.CreateSubmissionInput{
		UploadID: uploadID, ImagePaths: req.ImagePaths,
		StudentName: req.StudentName, Absen: req.Absen, ClassName: req.ClassName,
	})
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	status := http.StatusAccepted
	if !created {
		status = http.StatusOK
	}
	writeJSON(w, status, toSubmissionResponse(record))
}

func (h *Handler) listSubmissions(w http.ResponseWriter, r *http.Request) {
	examID, err := uuidParam(r, "id")
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	filter, err := parseSubmissionListFilter(r)
	if err != nil {
		h.writeError(w, r, err)
		return
	}

	records, err := h.submissions.List(r.Context(), auth.TeacherID(r.Context()), examID, filter)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, SubmissionListResponse{
		Submissions: toSubmissionResponses(records),
		Limit:       filter.Limit,
		Offset:      filter.Offset,
	})
}

func (h *Handler) getSubmission(w http.ResponseWriter, r *http.Request) {
	id, err := uuidParam(r, "id")
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	record, err := h.submissions.Get(r.Context(), auth.TeacherID(r.Context()), id)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toSubmissionResponse(record))
}

func (h *Handler) updateSubmission(w http.ResponseWriter, r *http.Request) {
	id, err := uuidParam(r, "id")
	if err != nil {
		h.writeError(w, r, err)
		return
	}

	var req UpdateSubmissionRequest
	if err := decodeJSON(w, r, &req); err != nil {
		h.writeError(w, r, err)
		return
	}
	if req.StudentName == nil && req.Absen == nil && req.ClassName == nil {
		h.writeError(w, r, &domain.ValidationError{Fields: map[string]string{
			"student_name": "at least one student field is required",
		}})
		return
	}

	record, err := h.submissions.UpdateStudent(r.Context(), auth.TeacherID(r.Context()), id, domain.UpdateSubmissionInput{
		StudentName: req.StudentName, Absen: req.Absen, ClassName: req.ClassName,
	})
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toSubmissionResponse(record))
}

func (h *Handler) finalizeSubmission(w http.ResponseWriter, r *http.Request) {
	id, err := uuidParam(r, "id")
	if err != nil {
		h.writeError(w, r, err)
		return
	}

	var req FinalizeSubmissionRequest
	if err := decodeJSON(w, r, &req); err != nil {
		h.writeError(w, r, err)
		return
	}
	record, err := h.submissions.Finalize(
		r.Context(), auth.TeacherID(r.Context()), id, toFinalizeInput(req),
	)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toSubmissionResponse(record))
}

func (h *Handler) retrySubmission(w http.ResponseWriter, r *http.Request) {
	id, err := uuidParam(r, "id")
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	record, err := h.submissions.Retry(r.Context(), auth.TeacherID(r.Context()), id)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, toSubmissionResponse(record))
}

func parseSubmissionListFilter(r *http.Request) (domain.ListSubmissionsFilter, error) {
	query := r.URL.Query()
	filter := domain.ListSubmissionsFilter{Limit: 50}
	fields := map[string]string{}

	if raw := query.Get("status"); raw != "" {
		status := domain.SubmissionStatus(raw)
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
		return domain.ListSubmissionsFilter{}, &domain.ValidationError{Fields: fields}
	}
	return filter, nil
}
