// Package worker runs DB-backed extraction jobs inside the API process.
package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ai-qc-exam/backend/internal/domain"
)

const (
	defaultPollInterval = 500 * time.Millisecond
	defaultLease        = 10 * time.Minute
	defaultJobTimeout   = 5 * time.Minute
	defaultMaxAttempts  = 4
)

// AnswerKeyStore is the persistence behavior the answer-key worker needs.
type AnswerKeyStore interface {
	Claim(ctx context.Context, lease time.Duration) (*domain.AnswerKeyJob, error)
	Complete(ctx context.Context, in domain.CompleteAnswerKeyInput) (*domain.AnswerKeyRecord, error)
	Fail(ctx context.Context, teacherID, jobID uuid.UUID, attempts int, errorCode string) error
}

// ImageDownloader fetches private Storage objects.
type ImageDownloader interface {
	Download(ctx context.Context, objectPath string) ([]byte, error)
}

// KeyExtractor is the AI perception dependency used by the worker.
type KeyExtractor interface {
	ExtractAnswerKey(ctx context.Context, images [][]byte, hints string) (domain.ExtractedKey, error)
}

// AnswerKeyWorkerConfig configures the answer-key extraction worker.
type AnswerKeyWorkerConfig struct {
	Store         AnswerKeyStore
	Images        ImageDownloader
	AI            KeyExtractor
	Logger        *slog.Logger
	Model         string
	PromptVersion string
	PollInterval  time.Duration
	Lease         time.Duration
	JobTimeout    time.Duration
	MaxAttempts   int
}

// AnswerKeyWorker claims and processes answer-key extraction jobs.
type AnswerKeyWorker struct {
	store         AnswerKeyStore
	images        ImageDownloader
	ai            KeyExtractor
	logger        *slog.Logger
	model         string
	promptVersion string
	pollInterval  time.Duration
	lease         time.Duration
	jobTimeout    time.Duration
	maxAttempts   int
}

// NewAnswerKeyWorker builds an answer-key worker.
func NewAnswerKeyWorker(cfg AnswerKeyWorkerConfig) *AnswerKeyWorker {
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	interval := cfg.PollInterval
	if interval <= 0 {
		interval = defaultPollInterval
	}
	lease := cfg.Lease
	if lease <= 0 {
		lease = defaultLease
	}
	jobTimeout := cfg.JobTimeout
	if jobTimeout <= 0 {
		jobTimeout = defaultJobTimeout
	}
	maxAttempts := cfg.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = defaultMaxAttempts
	}
	return &AnswerKeyWorker{
		store:         cfg.Store,
		images:        cfg.Images,
		ai:            cfg.AI,
		logger:        logger,
		model:         cfg.Model,
		promptVersion: cfg.PromptVersion,
		pollInterval:  interval,
		lease:         lease,
		jobTimeout:    jobTimeout,
		maxAttempts:   maxAttempts,
	}
}

// Run claims jobs until ctx is cancelled.
func (w *AnswerKeyWorker) Run(ctx context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}

		worked := w.runOnce(ctx)
		if worked {
			timer.Reset(0)
			continue
		}
		timer.Reset(w.pollInterval)
	}
}

func (w *AnswerKeyWorker) runOnce(ctx context.Context) bool {
	job, err := w.store.Claim(ctx, w.lease)
	if errors.Is(err, domain.ErrNotFound) {
		return false
	}
	if err != nil {
		w.logger.ErrorContext(ctx, "claim answer-key job failed", "error", err)
		return false
	}
	w.process(ctx, job)
	return true
}

func (w *AnswerKeyWorker) process(ctx context.Context, job *domain.AnswerKeyJob) {
	if job.Attempts > w.maxAttempts {
		w.fail(ctx, job, "ai_unavailable")
		return
	}
	jobCtx, cancel := context.WithTimeout(ctx, w.jobTimeout)
	defer cancel()

	images := make([][]byte, 0, len(job.ImagePaths))
	for _, path := range job.ImagePaths {
		image, err := w.images.Download(jobCtx, path)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			w.logger.WarnContext(ctx, "answer-key image download failed",
				"exam_id", job.ExamID, "teacher_id", job.TeacherID, "error", err)
			w.fail(ctx, job, "unreadable_image")
			return
		}
		images = append(images, image)
	}

	started := time.Now()
	first, err := w.ai.ExtractAnswerKey(jobCtx, images, "")
	var second domain.ExtractedKey
	if err == nil {
		second, err = w.ai.ExtractAnswerKey(jobCtx, images, "")
	}
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		w.logger.WarnContext(ctx, "answer-key extraction failed",
			"exam_id", job.ExamID, "teacher_id", job.TeacherID,
			"attempt", job.Attempts, "error", err)
		w.fail(ctx, job, ErrorCode(err))
		return
	}

	merged := MergeExtractions(first, second)
	_, err = w.store.Complete(jobCtx, domain.CompleteAnswerKeyInput{
		JobID:         job.ID,
		TeacherID:     job.TeacherID,
		Attempts:      job.Attempts,
		Extracted:     merged,
		Model:         w.model,
		PromptVersion: w.promptVersion,
	})
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		w.logger.ErrorContext(ctx, "persist answer-key extraction failed; job will be reclaimed",
			"exam_id", job.ExamID, "teacher_id", job.TeacherID,
			"attempt", job.Attempts, "error", err)
		return
	}
	w.logger.InfoContext(ctx, "answer-key extraction completed",
		"exam_id", job.ExamID, "teacher_id", job.TeacherID,
		"attempt", job.Attempts, "model", w.model,
		"prompt_version", w.promptVersion,
		"latency_ms", time.Since(started).Milliseconds())
}

func (w *AnswerKeyWorker) fail(ctx context.Context, job *domain.AnswerKeyJob, code string) {
	if err := w.store.Fail(ctx, job.TeacherID, job.ID, job.Attempts, code); err != nil {
		w.logger.ErrorContext(ctx, "mark answer-key job failed",
			"exam_id", job.ExamID, "teacher_id", job.TeacherID, "error", err)
	}
}

// ErrorCode maps an internal error to the stable code stored in the database.
func ErrorCode(err error) string {
	switch {
	case errors.Is(err, domain.ErrRateLimited):
		return "rate_limited"
	case errors.Is(err, domain.ErrPayloadTooLarge):
		return "payload_too_large"
	case errors.Is(err, domain.ErrUnreadableImage):
		return "unreadable_image"
	case errors.Is(err, domain.ErrAIInvalidResponse):
		return "ai_invalid_response"
	default:
		return "ai_unavailable"
	}
}

// MergeExtractions combines two independent AI runs. Questions where the runs
// disagree are forced to ambiguous; the first run is the display baseline.
func MergeExtractions(first, second domain.ExtractedKey) domain.AnswerKey {
	sections := make([]domain.AnswerKeySection, 0, len(first.Sections)+len(second.Sections))
	seenSections := make(map[domain.SectionType]bool)

	addSection := func(section domain.AnswerKeySection, other map[int]domain.AnswerKeyItem, otherFound bool) {
		if seenSections[section.Type] {
			return
		}
		seenSections[section.Type] = true
		items := make([]domain.AnswerKeyItem, 0, len(section.Items)+len(other))
		seenItems := make(map[int]bool)
		for _, item := range section.Items {
			seenItems[item.Number] = true
			if otherItem, ok := other[item.Number]; ok {
				items = append(items, mergeItem(item, otherItem))
			} else if otherFound {
				item.Status = domain.AnswerStatusAmbiguous
				items = append(items, item)
			} else {
				items = append(items, item)
			}
		}
		if otherFound {
			for number, item := range other {
				if seenItems[number] {
					continue
				}
				item.Status = domain.AnswerStatusAmbiguous
				items = append(items, item)
			}
		}
		sort.Slice(items, func(i, j int) bool { return items[i].Number < items[j].Number })
		sections = append(sections, domain.AnswerKeySection{Type: section.Type, Items: items})
	}

	secondSections := make(map[domain.SectionType]map[int]domain.AnswerKeyItem, len(second.Sections))
	for _, section := range second.Sections {
		items := make(map[int]domain.AnswerKeyItem, len(section.Items))
		for _, item := range section.Items {
			items[item.Number] = item
		}
		secondSections[section.Type] = items
	}
	firstSections := make(map[domain.SectionType]bool, len(first.Sections))
	for _, section := range first.Sections {
		firstSections[section.Type] = true
		addSection(section, secondSections[section.Type], sectionIn(second, section.Type))
	}
	for _, section := range second.Sections {
		if firstSections[section.Type] {
			continue
		}
		seenSections[section.Type] = true
		items := make([]domain.AnswerKeyItem, 0, len(section.Items))
		for _, item := range section.Items {
			item.Status = domain.AnswerStatusAmbiguous
			items = append(items, item)
		}
		sort.Slice(items, func(i, j int) bool { return items[i].Number < items[j].Number })
		sections = append(sections, domain.AnswerKeySection{Type: section.Type, Items: items})
	}
	return domain.AnswerKey{Sections: sections}
}

func sectionIn(key domain.ExtractedKey, sectionType domain.SectionType) bool {
	for _, section := range key.Sections {
		if section.Type == sectionType {
			return true
		}
	}
	return false
}

func mergeItem(first, second domain.AnswerKeyItem) domain.AnswerKeyItem {
	merged := first
	merged.Alternates = append([]string(nil), first.Alternates...)
	if strings.TrimSpace(merged.RawText) == "" {
		merged.RawText = second.RawText
	}
	if strings.TrimSpace(merged.Value) == "" {
		merged.Value = second.Value
	}
	if first.Status != second.Status || normalizeValue(first.Value) != normalizeValue(second.Value) {
		merged.Status = domain.AnswerStatusAmbiguous
	}
	return merged
}

func normalizeValue(value string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(value))), " ")
}

// String renders a compact worker description for logs and tests.
func (w *AnswerKeyWorker) String() string {
	return fmt.Sprintf("answer-key worker (model=%s prompt=%s)", w.model, w.promptVersion)
}
