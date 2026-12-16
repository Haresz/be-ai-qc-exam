// Package testapp boots the real application against a disposable database.
package testapp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/ai-qc-exam/backend/internal/ai"
	"github.com/ai-qc-exam/backend/internal/app"
	"github.com/ai-qc-exam/backend/internal/config"
	"github.com/ai-qc-exam/backend/internal/httpapi"
	"github.com/ai-qc-exam/backend/internal/storage"
	"github.com/ai-qc-exam/backend/internal/testkit/testauth"
	"github.com/ai-qc-exam/backend/internal/testkit/testdb"
)

// App is a running test server plus its database.
type App struct {
	Application *app.App
	Server      *httptest.Server
	DB          *testdb.DB
}

type options struct {
	mutateConfig  func(*config.Config)
	aiClient      ai.Client
	storageClient storage.Client
	disableWorker bool
}

// Option customizes the test application.
type Option func(*options)

// WithConfig mutates the test config before the app boots.
func WithConfig(mutate func(*config.Config)) Option {
	return func(o *options) {
		o.mutateConfig = mutate
	}
}

// WithAI injects a fake AI client.
func WithAI(client ai.Client) Option {
	return func(o *options) {
		o.aiClient = client
	}
}

// WithStorage injects a fake Storage client.
func WithStorage(client storage.Client) Option {
	return func(o *options) {
		o.storageClient = client
	}
}

// WithoutWorker disables background processing for synchronous tests.
func WithoutWorker() Option {
	return func(o *options) {
		o.disableWorker = true
	}
}

// Start boots the app on a fresh database and an httptest server.
func Start(t *testing.T, opts ...Option) *App {
	t.Helper()

	db := testdb.New(t)
	cfg := testConfig(db.URL)

	o := options{}
	for _, opt := range opts {
		opt(&o)
	}
	if o.mutateConfig != nil {
		o.mutateConfig(cfg)
	}
	cfg.DatabaseURL = db.URL

	logger := slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelError}))
	appOpts := []app.Option{}
	if o.aiClient != nil {
		appOpts = append(appOpts, app.WithAI(o.aiClient))
	}
	if o.storageClient != nil {
		appOpts = append(appOpts, app.WithStorage(o.storageClient))
	}
	if o.disableWorker {
		appOpts = append(appOpts, app.WithoutWorker())
	}
	application, err := app.New(context.Background(), cfg, logger, appOpts...)
	require.NoError(t, err)

	server := httptest.NewServer(application.Handler)
	t.Cleanup(server.Close)
	t.Cleanup(application.Close)

	return &App{Application: application, Server: server, DB: db}
}

func testConfig(databaseURL string) *config.Config {
	return &config.Config{
		Port:                      0,
		DatabaseURL:               databaseURL,
		SupabaseURL:               "https://test.supabase.co",
		SupabaseJWTSecret:         testauth.Secret,
		SupabaseSecretKey:         "test-secret-key",
		AuthMode:                  config.AuthModeHS256,
		GeminiAPIKey:              "test-gemini-key",
		GeminiModel:               "test-model",
		GeminiThinkingLevel:       config.ThinkingLow,
		AIConcurrency:             2,
		AllowedOrigin:             "http://localhost:5173",
		LogLevel:                  slog.LevelError,
		RateLimitUploadsPerMinute: 1000,
		RateLimitJobsPerMinute:    1000,
	}
}

// Teacher is an authenticated test user.
type Teacher struct {
	ID    uuid.UUID
	Token string
	App   *App
}

// NewTeacher inserts an auth user and returns an authenticated teacher.
func (a *App) NewTeacher(t *testing.T) *Teacher {
	t.Helper()

	id := uuid.New()
	_, err := a.DB.Pool.Exec(t.Context(), "insert into auth.users (id) values ($1)", id)
	require.NoError(t, err)

	return &Teacher{ID: id, Token: testauth.Token(id), App: a}
}

// Do sends an authenticated JSON request.
func (tch *Teacher) Do(t *testing.T, method, path string, body any) *http.Response {
	t.Helper()
	return tch.DoWithToken(t, method, path, body, tch.Token)
}

// DoWithToken sends a request with an explicit bearer token.
func (tch *Teacher) DoWithToken(t *testing.T, method, path string, body any, token string) *http.Response {
	t.Helper()

	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		reader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(t.Context(), method, tch.App.Server.URL+path, reader)
	require.NoError(t, err)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := tch.App.Server.Client().Do(req)
	require.NoError(t, err)
	return resp
}

// CreateExam creates an exam through the API.
func (tch *Teacher) CreateExam(t *testing.T, title string) httpapi.ExamResponse {
	t.Helper()

	resp := tch.Do(t, http.MethodPost, "/v1/exams", httpapi.CreateExamRequest{Title: title}) //nolint:bodyclose // closed by DecodeJSON
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	return DecodeJSON[httpapi.ExamResponse](t, resp)
}

// GetExam fetches an exam through the API.
func (tch *Teacher) GetExam(t *testing.T, id string) httpapi.ExamResponse {
	t.Helper()

	resp := tch.Do(t, http.MethodGet, "/v1/exams/"+id, nil) //nolint:bodyclose // closed by DecodeJSON
	require.Equal(t, http.StatusOK, resp.StatusCode)
	return DecodeJSON[httpapi.ExamResponse](t, resp)
}

// DecodeJSON decodes and closes an HTTP response body.
func DecodeJSON[T any](t *testing.T, resp *http.Response) T {
	t.Helper()
	defer func() {
		require.NoError(t, resp.Body.Close())
	}()

	var value T
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&value))
	return value
}

// ReadBody reads and closes an HTTP response body.
func ReadBody(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer func() {
		require.NoError(t, resp.Body.Close())
	}()

	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return string(raw)
}
