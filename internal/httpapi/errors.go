package httpapi

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5/middleware"

	"github.com/ai-qc-exam/backend/internal/domain"
)

var (
	errNotReady         = errors.New("not ready")
	errMethodNotAllowed = errors.New("method not allowed")
)

func writeError(w http.ResponseWriter, r *http.Request, log *slog.Logger, err error) {
	status, code, message, details := mapError(err)
	if status >= http.StatusInternalServerError {
		log.ErrorContext(r.Context(), "request failed",
			"request_id", middleware.GetReqID(r.Context()),
			"code", code,
			"error", err,
		)
	}
	writeJSON(w, status, ErrorResponse{Error: ErrorDetail{
		Code:    code,
		Message: message,
		Details: details,
	}})
}

func mapError(err error) (status int, code, message string, details any) {
	var validation *domain.ValidationError
	var mismatch *domain.ScoringTotalMismatchError
	switch {
	case errors.As(err, &mismatch):
		return http.StatusBadRequest, "scoring_total_mismatch", "scoring total does not match target", map[string]int{
			"target_total": mismatch.TargetTotal,
			"actual_total": mismatch.ActualTotal,
		}
	case errors.As(err, &validation):
		return http.StatusBadRequest, "invalid_input", "request validation failed", validation.Fields
	case errors.Is(err, domain.ErrPayloadTooLarge):
		return http.StatusRequestEntityTooLarge, "payload_too_large", "request body is too large", nil
	case errors.Is(err, domain.ErrInvalidInput):
		return http.StatusBadRequest, "invalid_input", "request validation failed", nil
	case errors.Is(err, domain.ErrUnauthorized):
		return http.StatusUnauthorized, "unauthorized", "missing or invalid credentials", nil
	case errors.Is(err, domain.ErrNotFound):
		return http.StatusNotFound, "not_found", "resource not found", nil
	case errors.Is(err, domain.ErrKeyNotConfirmed):
		return http.StatusConflict, "key_not_confirmed", "answer key must be confirmed before grading", nil
	case errors.Is(err, domain.ErrConflict):
		return http.StatusConflict, "conflict", "resource conflict", nil
	case errors.Is(err, domain.ErrAIUnavailable):
		return http.StatusServiceUnavailable, "ai_unavailable", "AI service is unavailable", nil
	case errors.Is(err, domain.ErrRateLimited):
		return http.StatusTooManyRequests, "rate_limited", "AI rate limit reached", nil
	case errors.Is(err, domain.ErrTooManyRequests):
		return http.StatusTooManyRequests, "rate_limited", "too many requests", nil
	case errors.Is(err, domain.ErrUnreadableImage):
		return http.StatusUnprocessableEntity, "unreadable_image", "image could not be read", nil
	case errors.Is(err, domain.ErrAIInvalidResponse):
		return http.StatusBadGateway, "ai_invalid_response", "AI response was invalid", nil
	case errors.Is(err, errNotReady):
		return http.StatusServiceUnavailable, "not_ready", "service is not ready", nil
	case errors.Is(err, errMethodNotAllowed):
		return http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed", nil
	default:
		return http.StatusInternalServerError, "internal_error", "internal server error", nil
	}
}
