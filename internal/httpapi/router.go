// Package httpapi contains the chi router, middleware, DTOs, and handlers.
package httpapi

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"

	"github.com/ai-qc-exam/backend/internal/auth"
	"github.com/ai-qc-exam/backend/internal/config"
	"github.com/ai-qc-exam/backend/internal/domain"
	"github.com/ai-qc-exam/backend/internal/service"
)

// Deps are the router dependencies wired at boot.
type Deps struct {
	Config      *config.Config
	Logger      *slog.Logger
	DB          Pinger
	Exams       *service.ExamService
	Scoring     *service.ScoringService
	AnswerKeys  *service.AnswerKeyService
	Submissions *service.SubmissionService
	Verifier    auth.Verifier
}

// NewRouter builds the application HTTP handler.
func NewRouter(d Deps) http.Handler {
	handler := &Handler{
		exams: d.Exams, scoring: d.Scoring, answerKeys: d.AnswerKeys,
		submissions: d.Submissions, log: d.Logger,
	}

	router := chi.NewRouter()
	router.Use(middleware.RequestID)
	router.Use(recoverer(d.Logger))
	router.Use(requestLogger(d.Logger))
	router.Use(cors.Handler(cors.Options{
		AllowedOrigins:   []string{d.Config.AllowedOrigin},
		AllowedMethods:   []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions},
		AllowedHeaders:   []string{"Authorization", "Content-Type"},
		ExposedHeaders:   []string{"X-Request-Id"},
		AllowCredentials: d.Config.AllowedOrigin != "*",
		MaxAge:           300,
	}))

	router.Get("/healthz", health)
	router.Get("/readyz", ready(d.DB, d.Logger))

	limiter := newRateLimiter(d.Config.RateLimitUploadsPerMinute, d.Config.RateLimitJobsPerMinute)
	uploadLimit := rateLimit(d.Logger, limiter, rateLimitUpload)
	jobLimit := rateLimit(d.Logger, limiter, rateLimitJob)

	router.Route("/v1", func(r chi.Router) {
		r.Use(authMiddleware(d.Verifier, d.Logger))

		r.Get("/exams", handler.listExams)
		r.Post("/exams", handler.createExam)
		r.Get("/exams/{id}", handler.getExam)
		r.Patch("/exams/{id}", handler.updateExam)
		r.Delete("/exams/{id}", handler.archiveExam)
		r.Delete("/exams/{id}/permanent", handler.deleteExamPermanent)
		r.Get("/exams/{id}/scoring", handler.getScoring)
		r.Put("/exams/{id}/scoring", handler.putScoring)
		r.With(uploadLimit).Post("/exams/{id}/answer-key/upload-url", handler.createAnswerKeyUploadURL)
		r.With(jobLimit).Post("/exams/{id}/answer-key/extract", handler.extractAnswerKey)
		r.With(jobLimit).Post("/exams/{id}/answer-key/retry", handler.retryAnswerKey)
		r.Get("/exams/{id}/answer-key", handler.getAnswerKey)
		r.Put("/exams/{id}/answer-key/confirm", handler.confirmAnswerKey)
		r.Put("/exams/{id}/answer-key/manual", handler.saveManualAnswerKey)
		r.With(uploadLimit).Post("/exams/{id}/submissions/upload-url", handler.createSubmissionUploadURL)
		r.With(jobLimit).Post("/exams/{id}/submissions", handler.createSubmission)
		r.Get("/exams/{id}/submissions", handler.listSubmissions)
		r.Get("/submissions/{id}", handler.getSubmission)
		r.Patch("/submissions/{id}", handler.updateSubmission)
		r.Put("/submissions/{id}/final", handler.finalizeSubmission)
		r.With(jobLimit).Post("/submissions/{id}/retry", handler.retrySubmission)
	})

	router.NotFound(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, r, d.Logger, domain.ErrNotFound)
	})
	router.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, r, d.Logger, errMethodNotAllowed)
	})

	return router
}
