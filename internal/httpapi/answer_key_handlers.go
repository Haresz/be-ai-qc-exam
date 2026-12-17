package httpapi

import (
	"net/http"

	"github.com/ai-qc-exam/backend/internal/auth"
	"github.com/ai-qc-exam/backend/internal/domain"
)

func (h *Handler) createAnswerKeyUploadURL(w http.ResponseWriter, r *http.Request) {
	id, err := uuidParam(r, "id")
	if err != nil {
		h.writeError(w, r, err)
		return
	}

	var req AnswerKeyUploadURLRequest
	if err := decodeJSON(w, r, &req); err != nil {
		h.writeError(w, r, err)
		return
	}

	upload, err := h.answerKeys.CreateUploadURL(r.Context(), auth.TeacherID(r.Context()), id, domain.CreateAnswerKeyUploadInput{
		FileName:    req.FileName,
		ContentType: req.ContentType,
		SizeBytes:   req.SizeBytes,
	})
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, AnswerKeyUploadURLResponse{
		UploadURL: upload.UploadURL,
		Path:      upload.Path,
		Token:     upload.Token,
	})
}

func (h *Handler) extractAnswerKey(w http.ResponseWriter, r *http.Request) {
	id, err := uuidParam(r, "id")
	if err != nil {
		h.writeError(w, r, err)
		return
	}

	var req ExtractAnswerKeyRequest
	if err := decodeJSON(w, r, &req); err != nil {
		h.writeError(w, r, err)
		return
	}

	record, err := h.answerKeys.StartExtraction(r.Context(), auth.TeacherID(r.Context()), id, req.ImagePaths)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, toAnswerKeyResponse(record))
}

func (h *Handler) retryAnswerKey(w http.ResponseWriter, r *http.Request) {
	id, err := uuidParam(r, "id")
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	record, err := h.answerKeys.Retry(r.Context(), auth.TeacherID(r.Context()), id)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, toAnswerKeyResponse(record))
}

func (h *Handler) getAnswerKey(w http.ResponseWriter, r *http.Request) {
	id, err := uuidParam(r, "id")
	if err != nil {
		h.writeError(w, r, err)
		return
	}

	record, err := h.answerKeys.Get(r.Context(), auth.TeacherID(r.Context()), id)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toAnswerKeyResponse(record))
}

func (h *Handler) confirmAnswerKey(w http.ResponseWriter, r *http.Request) {
	id, err := uuidParam(r, "id")
	if err != nil {
		h.writeError(w, r, err)
		return
	}

	var req ConfirmAnswerKeyRequest
	if err := decodeJSON(w, r, &req); err != nil {
		h.writeError(w, r, err)
		return
	}

	record, err := h.answerKeys.Confirm(
		r.Context(),
		auth.TeacherID(r.Context()),
		id,
		toDomainAnswerKey(AnswerKeyDTO(req)),
	)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toAnswerKeyResponse(record))
}

func (h *Handler) saveManualAnswerKey(w http.ResponseWriter, r *http.Request) {
	id, err := uuidParam(r, "id")
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	var req ConfirmAnswerKeyRequest
	if err := decodeJSON(w, r, &req); err != nil {
		h.writeError(w, r, err)
		return
	}
	record, err := h.answerKeys.SaveManual(
		r.Context(),
		auth.TeacherID(r.Context()),
		id,
		toDomainAnswerKey(AnswerKeyDTO(req)),
	)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toAnswerKeyResponse(record))
}
