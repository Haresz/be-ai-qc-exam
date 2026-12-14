package httpapi

import (
	"net/http"

	"github.com/ai-qc-exam/backend/internal/auth"
	"github.com/ai-qc-exam/backend/internal/domain"
)

func (h *Handler) getScoring(w http.ResponseWriter, r *http.Request) {
	id, err := uuidParam(r, "id")
	if err != nil {
		h.writeError(w, r, err)
		return
	}

	record, err := h.scoring.Get(r.Context(), auth.TeacherID(r.Context()), id)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toScoringConfigResponse(record))
}

func (h *Handler) putScoring(w http.ResponseWriter, r *http.Request) {
	id, err := uuidParam(r, "id")
	if err != nil {
		h.writeError(w, r, err)
		return
	}

	var req PutScoringConfigRequest
	if err := decodeJSON(w, r, &req); err != nil {
		h.writeError(w, r, err)
		return
	}

	record, err := h.scoring.Put(r.Context(), auth.TeacherID(r.Context()), id, domain.PutScoringConfigInput{
		Config: toDomainScoringConfig(req.Config),
		Notes:  req.Notes,
	})
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toScoringConfigResponse(record))
}
