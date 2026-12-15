package ai

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"golang.org/x/sync/semaphore"
	"google.golang.org/genai"
	ia "google.golang.org/genai/interactions/models/interactions"
	"google.golang.org/genai/interactions/models/operations"
	sdkretry "google.golang.org/genai/interactions/retry"

	"github.com/ai-qc-exam/backend/internal/domain"
)

// GeminiConfig configures the Gemini implementation of Client.
type GeminiConfig struct {
	APIKey        string
	Model         string
	ThinkingLevel string
	BaseURL       string
	AIConcurrency int
	HTTPClient    *http.Client
	Logger        *slog.Logger
	Retry         RetryPolicy
}

// GeminiClient calls the Gemini Interactions API and validates its output.
type GeminiClient struct {
	client    *genai.Client
	model     string
	thinking  ia.ThinkingLevel
	logger    *slog.Logger
	retry     RetryPolicy
	semaphore *semaphore.Weighted
	schemas   map[string]promptSchema
}

var _ Client = (*GeminiClient)(nil)

// NewGeminiClient builds a Gemini client. It fails fast if credentials, model,
// thinking level, or embedded schemas are invalid.
func NewGeminiClient(ctx context.Context, cfg GeminiConfig) (*GeminiClient, error) {
	if strings.TrimSpace(cfg.APIKey) == "" {
		return nil, fmt.Errorf("%w: gemini api key is required", domain.ErrInvalidInput)
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return nil, fmt.Errorf("%w: gemini model is required", domain.ErrInvalidInput)
	}
	thinking, err := parseThinkingLevel(cfg.ThinkingLevel)
	if err != nil {
		return nil, err
	}
	schemas, err := loadSchemas()
	if err != nil {
		return nil, err
	}

	client, err := genai.NewClient(ctx, &genai.ClientConfig{
		APIKey:     cfg.APIKey,
		Backend:    genai.BackendGeminiAPI,
		HTTPClient: cfg.HTTPClient,
		HTTPOptions: genai.HTTPOptions{
			BaseURL: cfg.BaseURL,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("create gemini client: %w", err)
	}

	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	gemini := &GeminiClient{
		client:   client,
		model:    cfg.Model,
		thinking: thinking,
		logger:   logger,
		retry:    cfg.Retry,
		schemas:  schemas,
	}
	if cfg.AIConcurrency > 0 {
		gemini.semaphore = semaphore.NewWeighted(int64(cfg.AIConcurrency))
	}
	return gemini, nil
}

// ExtractAnswerKey reads a teacher's answer key from one or more images.
func (c *GeminiClient) ExtractAnswerKey(ctx context.Context, images [][]byte, hints string) (domain.ExtractedKey, error) {
	prepared, err := prepareImages(images)
	if err != nil {
		return domain.ExtractedKey{}, err
	}
	hintsJSON, err := quoteJSON(hints)
	if err != nil {
		return domain.ExtractedKey{}, err
	}
	schema := c.schemas["extract_key"]
	prompt, err := renderPrompt("extract_key", schema, promptData{Hints: hintsJSON})
	if err != nil {
		return domain.ExtractedKey{}, err
	}

	var key domain.ExtractedKey
	err = c.callAndDecode(ctx, prompt, prepared, schema.schema, func(raw []byte) error {
		var candidate domain.ExtractedKey
		if err := decodeJSON(raw, &candidate); err != nil {
			return err
		}
		normalized, err := normalizeKey(candidate)
		if err != nil {
			return err
		}
		key = normalized
		return nil
	})
	if err != nil {
		return domain.ExtractedKey{}, err
	}
	return key, nil
}

// ExtractSubmission reads one student's identity and answers from images.
func (c *GeminiClient) ExtractSubmission(ctx context.Context, images [][]byte, cfg domain.ScoringConfig) (domain.ExtractedSheet, error) {
	prepared, err := prepareImages(images)
	if err != nil {
		return domain.ExtractedSheet{}, err
	}
	configJSON, err := quoteJSON(cfg)
	if err != nil {
		return domain.ExtractedSheet{}, err
	}
	schema := c.schemas["extract_submission"]
	prompt, err := renderPrompt("extract_submission", schema, promptData{Config: configJSON})
	if err != nil {
		return domain.ExtractedSheet{}, err
	}

	var sheet domain.ExtractedSheet
	err = c.callAndDecode(ctx, prompt, prepared, schema.schema, func(raw []byte) error {
		var candidate domain.ExtractedSheet
		if err := decodeJSON(raw, &candidate); err != nil {
			return err
		}
		normalized, err := normalizeSheet(candidate, cfg)
		if err != nil {
			return err
		}
		sheet = normalized
		return nil
	})
	if err != nil {
		return domain.ExtractedSheet{}, err
	}
	return sheet, nil
}

// GradeEssays grades every question in one essay section in a single call.
func (c *GeminiClient) GradeEssays(ctx context.Context, in domain.EssayGradeInput) ([]domain.EssayGrade, error) {
	if err := validateEssayInput(in); err != nil {
		return nil, err
	}
	notesJSON, err := quoteJSON(in.Notes)
	if err != nil {
		return nil, err
	}
	questionsJSON, err := quoteJSON(in.Questions)
	if err != nil {
		return nil, err
	}
	schema := c.schemas["grade_essay"]
	prompt, err := renderPrompt("grade_essay", schema, promptData{
		Strictness: strictnessInstruction(in.Strictness),
		Notes:      notesJSON,
		Questions:  questionsJSON,
	})
	if err != nil {
		return nil, err
	}

	var grades []domain.EssayGrade
	err = c.callAndDecode(ctx, prompt, nil, schema.schema, func(raw []byte) error {
		var payload struct {
			Grades []domain.EssayGrade `json:"grades"`
		}
		if err := decodeJSON(raw, &payload); err != nil {
			return err
		}
		normalized, err := normalizeEssayGrades(payload.Grades, in)
		if err != nil {
			return err
		}
		grades = normalized
		return nil
	})
	if err != nil {
		return nil, err
	}
	return grades, nil
}

func (c *GeminiClient) callAndDecode(ctx context.Context, prompt string, images []preparedImage, schema map[string]any, decode func([]byte) error) error {
	raw, err := c.call(ctx, prompt, images, schema)
	if err != nil && !errors.Is(err, domain.ErrAIInvalidResponse) {
		return err
	}
	if err == nil && decode([]byte(raw)) == nil {
		return nil
	}

	raw, err = c.call(ctx, prompt, images, schema)
	if err != nil {
		return err
	}
	if err := decode([]byte(raw)); err != nil {
		return invalidResponse(err)
	}
	return nil
}

func (c *GeminiClient) call(ctx context.Context, prompt string, images []preparedImage, schema map[string]any) (string, error) {
	return doWithRetry(ctx, c.retry, func(ctx context.Context) (string, error) {
		return c.requestOnce(ctx, prompt, images, schema)
	})
}

func (c *GeminiClient) requestOnce(ctx context.Context, prompt string, images []preparedImage, schema map[string]any) (string, error) {
	if len(prompt)+encodedImageBytes(images) > maxInlineRequest {
		return "", &callError{err: domain.ErrPayloadTooLarge}
	}
	if c.semaphore != nil {
		if err := c.semaphore.Acquire(ctx, 1); err != nil {
			return "", err
		}
		defer c.semaphore.Release(1)
	}

	parts := make([]ia.Content, 0, len(images)+1)
	parts = append(parts, ia.NewContent(ia.TextContent{Text: prompt}))
	for _, image := range images {
		parts = append(parts, ia.NewContent(ia.ImageContent{
			Data:     genai.Ptr(image.base64),
			MimeType: ia.ImageContentMimeType(image.mimeType).ToPointer(),
		}))
	}
	modelInput := ia.NewInteractionsInput(parts)
	format := ia.NewCreateModelInteractionResponseFormat(ia.NewResponseFormat(ia.TextResponseFormat{
		MimeType: ia.TextResponseFormatMimeTypeApplicationJSON.ToPointer(),
		Schema:   schema,
	}))
	body := operations.NewCreateInteractionRequestBody(ia.CreateModelInteraction{
		Model:          ia.Model(c.model),
		Input:          &modelInput,
		ResponseFormat: &format,
		GenerationConfig: &ia.GenerationConfig{
			Temperature:   genai.Ptr[float32](0.1), //nolint:staticcheck // still accepted for deterministic extraction
			ThinkingLevel: &c.thinking,
		},
		Store: genai.Ptr(false),
	})

	start := time.Now()
	response, err := c.client.Interactions.Create(ctx, operations.CreateInteractionRequest{Body: body}, operations.WithRetries(sdkretry.Config{Strategy: "none"}))
	if err != nil {
		return "", wrapSDKError(err)
	}
	if response == nil || response.Interaction == nil {
		return "", invalidResponse(errors.New("empty interaction response"))
	}
	interaction := response.Interaction
	c.logInteraction(ctx, interaction, time.Since(start))

	switch interaction.Status {
	case "", ia.InteractionStatusCompleted:
	case ia.InteractionStatusFailed, ia.InteractionStatusCancelled, ia.InteractionStatusIncomplete, ia.InteractionStatusBudgetExceeded:
		return "", &callError{err: domain.ErrAIUnavailable, cause: fmt.Errorf("interaction status %q", interaction.Status)}
	default:
		return "", invalidResponse(fmt.Errorf("unexpected interaction status %q", interaction.Status))
	}
	if interaction.OutputText == nil || strings.TrimSpace(*interaction.OutputText) == "" {
		return "", invalidResponse(errors.New("interaction has no output text"))
	}
	return *interaction.OutputText, nil
}

func (c *GeminiClient) logInteraction(ctx context.Context, interaction *ia.Interaction, latency time.Duration) {
	args := []any{
		"model", c.model,
		"prompt_version", PromptVersion,
		"latency_ms", latency.Milliseconds(),
		"status", interaction.Status,
	}
	if interaction.ID != nil {
		args = append(args, "interaction_id", *interaction.ID)
	}
	if interaction.Usage != nil {
		args = append(args,
			"input_tokens", intValue(interaction.Usage.TotalInputTokens),
			"output_tokens", intValue(interaction.Usage.TotalOutputTokens),
			"total_tokens", intValue(interaction.Usage.TotalTokens),
		)
	}
	c.logger.InfoContext(ctx, "gemini interaction completed", args...)
}

func intValue(value *int) int {
	if value == nil {
		return 0
	}
	return *value
}

func parseThinkingLevel(raw string) (ia.ThinkingLevel, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "low":
		return ia.ThinkingLevelLow, nil
	case "minimal":
		return ia.ThinkingLevelMinimal, nil
	case "medium":
		return ia.ThinkingLevelMedium, nil
	case "high":
		return ia.ThinkingLevelHigh, nil
	case "xhigh":
		return ia.ThinkingLevelXhigh, nil
	default:
		return "", fmt.Errorf("%w: unknown gemini thinking level %q", domain.ErrInvalidInput, raw)
	}
}
