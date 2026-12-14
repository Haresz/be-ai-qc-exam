// Package app wires configuration, persistence, auth, services, and the router.
package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ai-qc-exam/backend/internal/auth"
	"github.com/ai-qc-exam/backend/internal/config"
	"github.com/ai-qc-exam/backend/internal/httpapi"
	"github.com/ai-qc-exam/backend/internal/repo"
	"github.com/ai-qc-exam/backend/internal/service"
)

// App is the assembled application.
type App struct {
	Config  *config.Config
	Logger  *slog.Logger
	Pool    *pgxpool.Pool
	Handler http.Handler
}

// New assembles the application from validated config.
func New(ctx context.Context, cfg *config.Config, log *slog.Logger) (*App, error) {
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

	examRepo := repo.NewExamRepo(pool)
	examService := service.NewExamService(examRepo)
	scoringRepo := repo.NewScoringRepo(pool)
	scoringService := service.NewScoringService(scoringRepo)

	handler := httpapi.NewRouter(httpapi.Deps{
		Config:   cfg,
		Logger:   log,
		DB:       pool,
		Exams:    examService,
		Scoring:  scoringService,
		Verifier: verifier,
	})

	return &App{
		Config:  cfg,
		Logger:  log,
		Pool:    pool,
		Handler: handler,
	}, nil
}

// Close releases owned resources.
func (a *App) Close() {
	if a.Pool != nil {
		a.Pool.Close()
	}
}
