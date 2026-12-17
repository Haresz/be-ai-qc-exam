// Package app wires configuration, persistence, auth, services, and the router.
package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ai-qc-exam/backend/internal/ai"
	"github.com/ai-qc-exam/backend/internal/auth"
	"github.com/ai-qc-exam/backend/internal/config"
	"github.com/ai-qc-exam/backend/internal/httpapi"
	"github.com/ai-qc-exam/backend/internal/repo"
	"github.com/ai-qc-exam/backend/internal/service"
	"github.com/ai-qc-exam/backend/internal/storage"
	"github.com/ai-qc-exam/backend/internal/worker"
)

// App is the assembled application.
type App struct {
	Config  *config.Config
	Logger  *slog.Logger
	Pool    *pgxpool.Pool
	Handler http.Handler

	workerCancel context.CancelFunc
	workerWG     sync.WaitGroup
}

// Options injects external dependencies for tests.
type Options struct {
	AI            ai.Client
	Storage       storage.Client
	DisableWorker bool
}

// Option customizes app construction.
type Option func(*Options)

// WithAI replaces the Gemini client.
func WithAI(client ai.Client) Option {
	return func(o *Options) { o.AI = client }
}

// WithStorage replaces the Supabase Storage client.
func WithStorage(client storage.Client) Option {
	return func(o *Options) { o.Storage = client }
}

// WithoutWorker disables background extraction.
func WithoutWorker() Option {
	return func(o *Options) { o.DisableWorker = true }
}

// New assembles the application from validated config.
func New(ctx context.Context, cfg *config.Config, log *slog.Logger, opts ...Option) (*App, error) {
	options := Options{}
	for _, opt := range opts {
		opt(&options)
	}

	pool, err := repo.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("create database pool: %w", err)
	}

	verifier, err := auth.NewVerifier(ctx, cfg)
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("create auth verifier: %w", err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		log.WarnContext(ctx, "database not reachable at boot", "error", err)
	}

	imageStore := options.Storage
	if imageStore == nil {
		imageStore, err = storage.NewSupabase(storage.SupabaseConfig{
			BaseURL:   cfg.SupabaseURL,
			SecretKey: cfg.SupabaseSecretKey,
		})
		if err != nil {
			pool.Close()
			return nil, fmt.Errorf("create storage client: %w", err)
		}
	}

	aiClient := options.AI
	if aiClient == nil {
		aiClient, err = ai.NewGeminiClient(ctx, ai.GeminiConfig{
			APIKey:        cfg.GeminiAPIKey,
			Model:         cfg.GeminiModel,
			ThinkingLevel: string(cfg.GeminiThinkingLevel),
			AIConcurrency: cfg.AIConcurrency,
			HTTPClient:    &http.Client{Timeout: cfg.AIRequestTimeout},
			Logger:        log,
		})
		if err != nil {
			pool.Close()
			return nil, fmt.Errorf("create ai client: %w", err)
		}
	}

	examRepo := repo.NewExamRepo(pool)
	var objectDeleter service.ObjectDeleter
	if deleter, ok := imageStore.(service.ObjectDeleter); ok {
		objectDeleter = deleter
	} else {
		log.WarnContext(ctx, "storage client does not support object deletion")
	}
	examService := service.NewExamService(examRepo, service.ExamCleanup{
		Deleter: examRepo,
		Objects: objectDeleter,
	})
	scoringRepo := repo.NewScoringRepo(pool)
	scoringService := service.NewScoringService(scoringRepo)
	answerKeyRepo := repo.NewAnswerKeyRepo(pool)
	answerKeyService := service.NewAnswerKeyService(examRepo, answerKeyRepo, imageStore)
	submissionRepo := repo.NewSubmissionRepo(pool)
	submissionService := service.NewSubmissionService(
		examRepo, submissionRepo, imageStore, answerKeyService, scoringService,
	)

	handler := httpapi.NewRouter(httpapi.Deps{
		Config:      cfg,
		Logger:      log,
		DB:          pool,
		Exams:       examService,
		Scoring:     scoringService,
		AnswerKeys:  answerKeyService,
		Submissions: submissionService,
		Verifier:    verifier,
	})

	application := &App{
		Config:  cfg,
		Logger:  log,
		Pool:    pool,
		Handler: handler,
	}

	if !options.DisableWorker {
		workerCtx, workerCancel := context.WithCancel(ctx)
		answerKeyWorker := worker.NewAnswerKeyWorker(worker.AnswerKeyWorkerConfig{
			Store:         answerKeyRepo,
			Images:        imageStore,
			AI:            aiClient,
			Logger:        log,
			Model:         cfg.GeminiModel,
			PromptVersion: ai.PromptVersion,
			JobTimeout:    cfg.AIJobTimeout,
			Lease:         2 * cfg.AIJobTimeout,
		})
		submissionWorker := worker.NewSubmissionWorker(worker.SubmissionWorkerConfig{
			Store:         submissionRepo,
			Images:        imageStore,
			AI:            aiClient,
			Keys:          answerKeyService,
			Scoring:       scoringService,
			Logger:        log,
			Model:         cfg.GeminiModel,
			PromptVersion: ai.PromptVersion,
		})
		application.workerCancel = workerCancel
		application.workerWG.Add(2)
		go func() {
			defer application.workerWG.Done()
			answerKeyWorker.Run(workerCtx)
		}()
		go func() {
			defer application.workerWG.Done()
			submissionWorker.Run(workerCtx)
		}()
		log.InfoContext(ctx, "background workers started",
			"model", cfg.GeminiModel, "prompt_version", ai.PromptVersion)
	}

	return application, nil
}

// Close releases owned resources.
func (a *App) Close() {
	if a.workerCancel != nil {
		a.workerCancel()
	}
	a.workerWG.Wait()
	if a.Pool != nil {
		a.Pool.Close()
	}
}
