package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/ai-qc-exam/backend/internal/domain"
	"github.com/ai-qc-exam/backend/internal/scoring"
)

const (
	defaultRetryBackoff = 200 * time.Millisecond
	maxRetryBackoff     = 5 * time.Second
)

// SubmissionStore is the persistence behavior the submission worker needs.
type SubmissionStore interface {
	Claim(ctx context.Context, lease time.Duration) (*domain.SubmissionJob, error)
	Complete(ctx context.Context, in domain.CompleteSubmissionInput) error
	Fail(ctx context.Context, teacherID, jobID uuid.UUID, errorCode string) error
	Reschedule(ctx context.Context, teacherID, jobID uuid.UUID, delay time.Duration) error
}

// SubmissionExtractor is the AI perception dependency for answer sheets.
type SubmissionExtractor interface {
	ExtractSubmission(ctx context.Context, images [][]byte, cfg domain.ScoringConfig) (domain.ExtractedSheet, error)
	GradeEssays(ctx context.Context, in domain.EssayGradeInput) ([]domain.EssayGrade, error)
}

// ConfirmedKeyProvider supplies the approved answer key for grading.
type ConfirmedKeyProvider interface {
	ConfirmedKeyForGrading(ctx context.Context, teacherID, examID uuid.UUID) (domain.AnswerKey, error)
}

// SubmissionScoringProvider supplies the exam's scoring settings and notes.
type SubmissionScoringProvider interface {
	Get(ctx context.Context, teacherID, examID uuid.UUID) (*domain.ScoringConfigRecord, error)
}

// SubmissionWorkerConfig configures the answer-sheet grading worker.
type SubmissionWorkerConfig struct {
	Store         SubmissionStore
	Images        ImageDownloader
	AI            SubmissionExtractor
	Keys          ConfirmedKeyProvider
	Scoring       SubmissionScoringProvider
	Logger        *slog.Logger
	Model         string
	PromptVersion string
	PollInterval  time.Duration
	Lease         time.Duration
	MaxAttempts   int
	RetryBackoff  time.Duration
}

// SubmissionWorker claims and processes answer-sheet grading jobs.
type SubmissionWorker struct {
	store         SubmissionStore
	images        ImageDownloader
	ai            SubmissionExtractor
	keys          ConfirmedKeyProvider
	scoring       SubmissionScoringProvider
	logger        *slog.Logger
	model         string
	promptVersion string
	pollInterval  time.Duration
	lease         time.Duration
	maxAttempts   int
	retryBackoff  time.Duration
}

// NewSubmissionWorker builds a submission worker.
func NewSubmissionWorker(cfg SubmissionWorkerConfig) *SubmissionWorker {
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
	maxAttempts := cfg.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = defaultMaxAttempts
	}
	backoff := cfg.RetryBackoff
	if backoff <= 0 {
		backoff = defaultRetryBackoff
	}
	return &SubmissionWorker{
		store: cfg.Store, images: cfg.Images, ai: cfg.AI, keys: cfg.Keys, scoring: cfg.Scoring,
		logger: logger, model: cfg.Model, promptVersion: cfg.PromptVersion,
		pollInterval: interval, lease: lease, maxAttempts: maxAttempts, retryBackoff: backoff,
	}
}

// Run claims jobs until ctx is cancelled.
func (w *SubmissionWorker) Run(ctx context.Context) {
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

func (w *SubmissionWorker) runOnce(ctx context.Context) bool {
	job, err := w.store.Claim(ctx, w.lease)
	if errors.Is(err, domain.ErrNotFound) {
		return false
	}
	if err != nil {
		w.logger.ErrorContext(ctx, "claim submission job failed", "error", err)
		return false
	}
	w.process(ctx, job)
	return true
}

func (w *SubmissionWorker) process(ctx context.Context, job *domain.SubmissionJob) {
	if job.Attempts > w.maxAttempts {
		w.fail(ctx, job, "ai_unavailable")
		return
	}

	key, err := w.keys.ConfirmedKeyForGrading(ctx, job.TeacherID, job.ExamID)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, domain.ErrKeyNotConfirmed) {
			w.fail(ctx, job, "key_not_confirmed")
			return
		}
		w.handleFailure(ctx, job, err)
		return
	}
	cfgRecord, err := w.scoring.Get(ctx, job.TeacherID, job.ExamID)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, domain.ErrNotFound) {
			w.fail(ctx, job, "conflict")
			return
		}
		w.handleFailure(ctx, job, err)
		return
	}

	images := make([][]byte, 0, len(job.ImagePaths))
	for _, path := range job.ImagePaths {
		image, err := w.images.Download(ctx, path)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			w.logger.WarnContext(ctx, "submission image download failed",
				"submission_id", job.ID, "exam_id", job.ExamID, "teacher_id", job.TeacherID, "error", err)
			w.fail(ctx, job, "unreadable_image")
			return
		}
		images = append(images, image)
	}

	started := time.Now()
	sheet, err := w.ai.ExtractSubmission(ctx, images, cfgRecord.Config)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		w.handleFailure(ctx, job, err)
		return
	}
	sheet, err = normalizeExtractedSheet(sheet, cfgRecord.Config)
	if err != nil {
		w.logger.WarnContext(ctx, "submission extraction was invalid",
			"submission_id", job.ID, "exam_id", job.ExamID, "teacher_id", job.TeacherID, "error", err)
		w.fail(ctx, job, "ai_invalid_response")
		return
	}

	essayScores, missingEssays, err := w.gradeEssays(ctx, job, key, cfgRecord, sheet)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		w.handleFailure(ctx, job, err)
		return
	}
	answers := scoringAnswers(sheet.Sections, missingEssays)
	result, err := scoring.Grade(domain.ScoringInput{
		Config:      cfgRecord.Config,
		Key:         key,
		Answers:     answers,
		EssayScores: essayScores,
	})
	if err != nil {
		w.logger.ErrorContext(ctx, "submission scoring failed",
			"submission_id", job.ID, "exam_id", job.ExamID, "teacher_id", job.TeacherID, "error", err)
		w.fail(ctx, job, "conflict")
		return
	}

	status := domain.SubmissionStatusGraded
	if sheetNeedsReview(sheet) || len(missingEssays) > 0 {
		status = domain.SubmissionStatusReviewNeeded
	}
	studentName, absen, className := extractedStudentInfo(sheet.Student)
	if err := w.store.Complete(ctx, domain.CompleteSubmissionInput{
		SubmissionID:       job.ID,
		TeacherID:          job.TeacherID,
		Status:             status,
		Extracted:          sheet,
		AIResult:           *result,
		AITotalCentipoints: result.TotalCentipoints,
		MaxCentipoints:     result.MaxCentipoints,
		StudentName:        studentName,
		Absen:              absen,
		ClassName:          className,
		Model:              w.model,
		PromptVersion:      w.promptVersion,
	}); err != nil {
		if ctx.Err() != nil {
			return
		}
		w.logger.ErrorContext(ctx, "complete submission grading failed",
			"submission_id", job.ID, "exam_id", job.ExamID, "teacher_id", job.TeacherID, "error", err)
		return
	}

	w.logger.InfoContext(ctx, "submission grading completed",
		"submission_id", job.ID, "exam_id", job.ExamID, "teacher_id", job.TeacherID,
		"status", status, "attempt", job.Attempts, "model", w.model,
		"prompt_version", w.promptVersion, "latency_ms", time.Since(started).Milliseconds())
}

type questionKey struct {
	section domain.SectionType
	number  int
}

func (w *SubmissionWorker) gradeEssays(
	ctx context.Context,
	job *domain.SubmissionJob,
	key domain.AnswerKey,
	cfgRecord *domain.ScoringConfigRecord,
	sheet domain.ExtractedSheet,
) ([]domain.EssayScore, map[questionKey]bool, error) {
	answers := answerItemsBySection(sheet.Sections)
	keyItems := keyItemsBySection(key)
	missing := make(map[questionKey]bool)
	scores := make([]domain.EssayScore, 0)

	for _, section := range cfgRecord.Config.Sections {
		if section.Type != domain.SectionEssay {
			continue
		}
		questions := make([]domain.EssayQuestionInput, 0, section.QuestionCount)
		for number := 1; number <= section.QuestionCount; number++ {
			answer := answers[section.Type][number]
			if answer.Status == domain.AnswerStatusBlank || answer.Status == domain.AnswerStatusUnreadable ||
				strings.TrimSpace(answer.Value) == "" {
				continue
			}
			maxCentipoints, err := scoring.QuestionMaxCentipoints(section, number)
			if err != nil {
				return nil, nil, fmt.Errorf("essay max points for %s/%d: %w", section.Type, number, err)
			}
			questions = append(questions, domain.EssayQuestionInput{
				Number:         number,
				ExpectedAnswer: keyItems[section.Type][number].Value,
				StudentAnswer:  answer.Value,
				MaxPoints:      maxCentipoints / 100,
			})
		}
		if len(questions) == 0 {
			continue
		}

		grades, err := w.ai.GradeEssays(ctx, domain.EssayGradeInput{
			Section:    domain.SectionEssay,
			Strictness: section.Strictness,
			Notes:      derefString(cfgRecord.Notes),
			Questions:  questions,
		})
		if err != nil {
			if errors.Is(err, domain.ErrAIInvalidResponse) {
				w.logger.WarnContext(ctx, "essay grading returned an invalid response; flagging essay items",
					"submission_id", job.ID, "exam_id", job.ExamID, "teacher_id", job.TeacherID)
				for _, question := range questions {
					missing[questionKey{section: domain.SectionEssay, number: question.Number}] = true
				}
				continue
			}
			return nil, nil, err
		}

		byNumber := make(map[int]domain.EssayGrade, len(grades))
		for _, grade := range grades {
			if grade.Number < 1 || grade.Number > section.QuestionCount {
				continue
			}
			if _, ok := byNumber[grade.Number]; ok {
				continue
			}
			if grade.ScoreQuarters < 0 || grade.ScoreQuarters > 4 {
				continue
			}
			byNumber[grade.Number] = grade
		}
		for _, question := range questions {
			grade, ok := byNumber[question.Number]
			if !ok {
				missing[questionKey{section: domain.SectionEssay, number: question.Number}] = true
				continue
			}
			scores = append(scores, domain.EssayScore{
				Section:       domain.SectionEssay,
				Number:        question.Number,
				ScoreQuarters: grade.ScoreQuarters,
				Reason:        strings.TrimSpace(grade.Reason),
			})
		}
	}
	return scores, missing, nil
}

func (w *SubmissionWorker) handleFailure(ctx context.Context, job *domain.SubmissionJob, err error) {
	code := ErrorCode(err)
	if ctx.Err() != nil {
		return
	}
	if (code == "ai_unavailable" || code == "rate_limited") && job.Attempts < w.maxAttempts {
		delay := w.backoff(job.Attempts)
		if rescheduleErr := w.store.Reschedule(ctx, job.TeacherID, job.ID, delay); rescheduleErr != nil {
			w.logger.ErrorContext(ctx, "reschedule submission job failed",
				"submission_id", job.ID, "exam_id", job.ExamID, "teacher_id", job.TeacherID,
				"error", rescheduleErr)
		}
		w.logger.WarnContext(ctx, "submission grading failed; retrying",
			"submission_id", job.ID, "exam_id", job.ExamID, "teacher_id", job.TeacherID,
			"attempt", job.Attempts, "code", code, "retry_in_ms", delay.Milliseconds(), "error", err)
		return
	}
	if code == "rate_limited" {
		code = "ai_unavailable"
	}
	w.logger.WarnContext(ctx, "submission grading failed",
		"submission_id", job.ID, "exam_id", job.ExamID, "teacher_id", job.TeacherID,
		"attempt", job.Attempts, "code", code, "error", err)
	w.fail(ctx, job, code)
}

func (w *SubmissionWorker) fail(ctx context.Context, job *domain.SubmissionJob, code string) {
	if err := w.store.Fail(ctx, job.TeacherID, job.ID, code); err != nil {
		w.logger.ErrorContext(ctx, "mark submission job failed",
			"submission_id", job.ID, "exam_id", job.ExamID, "teacher_id", job.TeacherID, "error", err)
	}
}

func (w *SubmissionWorker) backoff(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	delay := w.retryBackoff
	for i := 1; i < attempt; i++ {
		delay *= 2
		if delay >= maxRetryBackoff {
			return maxRetryBackoff
		}
	}
	if delay > maxRetryBackoff {
		return maxRetryBackoff
	}
	return delay
}

func normalizeExtractedSheet(sheet domain.ExtractedSheet, cfg domain.ScoringConfig) (domain.ExtractedSheet, error) {
	if len(cfg.Sections) == 0 {
		return domain.ExtractedSheet{}, fmt.Errorf("%w: scoring config has no sections", domain.ErrInvalidInput)
	}
	counts := make(map[domain.SectionType]int, len(cfg.Sections))
	for _, section := range cfg.Sections {
		if !section.Type.Valid() || section.QuestionCount < 1 {
			return domain.ExtractedSheet{}, fmt.Errorf("%w: invalid scoring section", domain.ErrInvalidInput)
		}
		if _, ok := counts[section.Type]; ok {
			return domain.ExtractedSheet{}, fmt.Errorf("%w: duplicate scoring section", domain.ErrInvalidInput)
		}
		counts[section.Type] = section.QuestionCount
	}

	if len(sheet.Sections) == 0 {
		return domain.ExtractedSheet{}, fmt.Errorf("%w: submission has no sections", domain.ErrAIInvalidResponse)
	}
	provided := make(map[domain.SectionType]map[int]domain.AnswerItem, len(sheet.Sections))
	for _, section := range sheet.Sections {
		count, ok := counts[section.Type]
		if !ok {
			return domain.ExtractedSheet{}, fmt.Errorf("%w: unexpected section %q", domain.ErrAIInvalidResponse, section.Type)
		}
		if _, ok := provided[section.Type]; ok {
			return domain.ExtractedSheet{}, fmt.Errorf("%w: duplicate section %q", domain.ErrAIInvalidResponse, section.Type)
		}
		items := make(map[int]domain.AnswerItem, len(section.Items))
		for _, item := range section.Items {
			if item.Number < 1 || item.Number > count {
				return domain.ExtractedSheet{}, fmt.Errorf("%w: question %d outside section %q", domain.ErrAIInvalidResponse, item.Number, section.Type)
			}
			if _, ok := items[item.Number]; ok {
				return domain.ExtractedSheet{}, fmt.Errorf("%w: duplicate question %d in %q", domain.ErrAIInvalidResponse, item.Number, section.Type)
			}
			item.Status = normalizeAnswerStatus(item.Status, item.Value)
			items[item.Number] = item
		}
		provided[section.Type] = items
	}

	normalized := sheet
	normalized.Sections = make([]domain.AnswerSection, 0, len(cfg.Sections))
	for _, section := range cfg.Sections {
		items := make([]domain.AnswerItem, 0, section.QuestionCount)
		for number := 1; number <= section.QuestionCount; number++ {
			item, ok := provided[section.Type][number]
			if !ok {
				item = domain.AnswerItem{Number: number, Status: domain.AnswerStatusUnreadable}
			}
			items = append(items, item)
		}
		normalized.Sections = append(normalized.Sections, domain.AnswerSection{Type: section.Type, Items: items})
	}
	normalized.Student.Name.Status = normalizeAnswerStatus(normalized.Student.Name.Status, normalized.Student.Name.Value)
	normalized.Student.Absen.Status = normalizeAnswerStatus(normalized.Student.Absen.Status, normalized.Student.Absen.Value)
	normalized.Student.ClassName.Status = normalizeAnswerStatus(normalized.Student.ClassName.Status, normalized.Student.ClassName.Value)
	return normalized, nil
}

func normalizeAnswerStatus(status domain.AnswerStatus, value string) domain.AnswerStatus {
	if !status.Valid() {
		return domain.AnswerStatusUnreadable
	}
	if status == domain.AnswerStatusClear && strings.TrimSpace(value) == "" {
		return domain.AnswerStatusUnreadable
	}
	return status
}

func sheetNeedsReview(sheet domain.ExtractedSheet) bool {
	for _, field := range []domain.ExtractedField{sheet.Student.Name, sheet.Student.Absen, sheet.Student.ClassName} {
		if field.Status != domain.AnswerStatusClear {
			return true
		}
	}
	for _, section := range sheet.Sections {
		for _, item := range section.Items {
			if item.Status == domain.AnswerStatusAmbiguous || item.Status == domain.AnswerStatusUnreadable {
				return true
			}
		}
	}
	return false
}

func scoringAnswers(sections []domain.AnswerSection, missing map[questionKey]bool) []domain.AnswerSection {
	out := make([]domain.AnswerSection, 0, len(sections))
	for _, section := range sections {
		items := make([]domain.AnswerItem, 0, len(section.Items))
		for _, item := range section.Items {
			if missing[questionKey{section: section.Type, number: item.Number}] {
				item.Status = domain.AnswerStatusUnreadable
			}
			items = append(items, item)
		}
		out = append(out, domain.AnswerSection{Type: section.Type, Items: items})
	}
	return out
}

func answerItemsBySection(sections []domain.AnswerSection) map[domain.SectionType]map[int]domain.AnswerItem {
	out := make(map[domain.SectionType]map[int]domain.AnswerItem, len(sections))
	for _, section := range sections {
		items := make(map[int]domain.AnswerItem, len(section.Items))
		for _, item := range section.Items {
			items[item.Number] = item
		}
		out[section.Type] = items
	}
	return out
}

func keyItemsBySection(key domain.AnswerKey) map[domain.SectionType]map[int]domain.AnswerKeyItem {
	out := make(map[domain.SectionType]map[int]domain.AnswerKeyItem, len(key.Sections))
	for _, section := range key.Sections {
		items := make(map[int]domain.AnswerKeyItem, len(section.Items))
		for _, item := range section.Items {
			items[item.Number] = item
		}
		out[section.Type] = items
	}
	return out
}

func extractedStudentInfo(student domain.ExtractedStudent) (*string, *int, *string) {
	name := strings.TrimSpace(student.Name.Value)
	if name != "" {
		name = truncateRunes(name, 150)
	} else {
		name = ""
	}
	className := truncateRunes(strings.TrimSpace(student.ClassName.Value), 50)
	absen, err := strconv.Atoi(strings.TrimSpace(student.Absen.Value))
	if err != nil || absen < 1 || absen > 2147483647 {
		absen = 0
	}

	var namePtr, classPtr *string
	var absenPtr *int
	if name != "" {
		namePtr = &name
	}
	if className != "" {
		classPtr = &className
	}
	if absen > 0 {
		absenPtr = &absen
	}
	return namePtr, absenPtr, classPtr
}

func truncateRunes(value string, limit int) string {
	if utf8.RuneCountInString(value) <= limit {
		return value
	}
	runes := []rune(value)
	return string(runes[:limit])
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
