package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/ai-qc-exam/backend/internal/domain"
	"github.com/ai-qc-exam/backend/internal/scoring"
)

const (
	defaultSubmissionLimit = 50
	maxSubmissionListLimit = 200
	maxStudentNameLength   = 150
	maxSubmissionClassName = 50
	maxAbsen               = 2147483647
)

// SubmissionRepository is the persistence behavior SubmissionService needs.
type SubmissionRepository interface {
	CreateOrGet(
		ctx context.Context,
		teacherID, examID uuid.UUID,
		in domain.CreateSubmissionInput,
	) (*domain.Submission, bool, error)
	Get(ctx context.Context, teacherID, id uuid.UUID) (*domain.Submission, error)
	List(
		ctx context.Context,
		teacherID, examID uuid.UUID,
		filter domain.ListSubmissionsFilter,
	) ([]domain.Submission, error)
	UpdateStudent(
		ctx context.Context,
		teacherID, id uuid.UUID,
		studentName *string,
		absen *int,
		className *string,
	) (*domain.Submission, error)
	Finalize(ctx context.Context, teacherID, id uuid.UUID, result domain.ScoreResult) (*domain.SubmissionResult, error)
	Retry(ctx context.Context, teacherID, id uuid.UUID) (*domain.Submission, error)
}

// ConfirmedKeyProvider supplies the teacher-confirmed answer key to grading.
type ConfirmedKeyProvider interface {
	ConfirmedKeyForGrading(ctx context.Context, teacherID, examID uuid.UUID) (domain.AnswerKey, error)
}

// ScoringConfigProvider supplies an exam's saved scoring configuration.
type ScoringConfigProvider interface {
	Get(ctx context.Context, teacherID, examID uuid.UUID) (*domain.ScoringConfigRecord, error)
}

// SubmissionService implements sheet upload, creation, review, retry, and finalization.
type SubmissionService struct {
	exams          ExamRepository
	repo           SubmissionRepository
	storage        UploadSigner
	keys           ConfirmedKeyProvider
	scoringConfigs ScoringConfigProvider
}

// NewSubmissionService builds a submission service.
func NewSubmissionService(
	exams ExamRepository,
	repo SubmissionRepository,
	uploads UploadSigner,
	keys ConfirmedKeyProvider,
	scoringConfigs ScoringConfigProvider,
) *SubmissionService {
	return &SubmissionService{
		exams: exams, repo: repo, storage: uploads, keys: keys, scoringConfigs: scoringConfigs,
	}
}

// CreateUploadURL validates image metadata and signs a teacher/exam-scoped path.
func (s *SubmissionService) CreateUploadURL(
	ctx context.Context,
	teacherID, examID uuid.UUID,
	in domain.CreateSubmissionUploadInput,
) (*domain.AnswerKeyUpload, error) {
	exam, err := s.exams.Get(ctx, teacherID, examID)
	if err != nil {
		return nil, fmt.Errorf("get exam %s for submission upload: %w", examID, err)
	}
	if exam.Status == domain.ExamStatusArchived {
		return nil, domain.ErrConflict
	}

	ext, err := validateUpload(domain.CreateAnswerKeyUploadInput(in))
	if err != nil {
		return nil, err
	}
	objectPath := teacherID.String() + "/" + examID.String() + "/" + uuid.NewString() + "." + ext
	signed, err := s.storage.CreateSignedUploadURL(ctx, objectPath)
	if err != nil {
		return nil, fmt.Errorf("sign submission upload for exam %s: %w", examID, err)
	}
	return &domain.AnswerKeyUpload{
		UploadURL: signed.UploadURL, Path: signed.Path, Token: signed.Token,
	}, nil
}

// Create queues one answer sheet, returning the existing row for a duplicate
// upload_id. The bool reports whether a new row was created.
func (s *SubmissionService) Create(
	ctx context.Context,
	teacherID, examID uuid.UUID,
	in domain.CreateSubmissionInput,
) (*domain.Submission, bool, error) {
	exam, err := s.exams.Get(ctx, teacherID, examID)
	if err != nil {
		return nil, false, fmt.Errorf("get exam %s for submission: %w", examID, err)
	}
	if exam.Status == domain.ExamStatusArchived {
		return nil, false, domain.ErrConflict
	}

	paths, err := validateImagePaths(teacherID, examID, in.ImagePaths)
	if err != nil {
		return nil, false, err
	}
	studentName, absen, className, err := normalizeStudentInfo(in.StudentName, in.Absen, in.ClassName)
	if err != nil {
		return nil, false, err
	}
	if in.UploadID == uuid.Nil {
		return nil, false, &domain.ValidationError{Fields: map[string]string{
			"upload_id": "must be a valid UUID",
		}}
	}

	if _, err := s.keys.ConfirmedKeyForGrading(ctx, teacherID, examID); err != nil {
		return nil, false, fmt.Errorf("check confirmed key for submission %s: %w", examID, err)
	}

	record, created, err := s.repo.CreateOrGet(ctx, teacherID, examID, domain.CreateSubmissionInput{
		UploadID: in.UploadID, ImagePaths: paths, StudentName: studentName,
		Absen: absen, ClassName: className,
	})
	if err != nil {
		return nil, false, fmt.Errorf("create submission for exam %s: %w", examID, err)
	}
	if record.ExamID != examID {
		return nil, false, domain.ErrConflict
	}
	return record, created, nil
}

// Get returns one teacher-owned submission with its result.
func (s *SubmissionService) Get(ctx context.Context, teacherID, id uuid.UUID) (*domain.Submission, error) {
	record, err := s.repo.Get(ctx, teacherID, id)
	if err != nil {
		return nil, fmt.Errorf("get submission %s: %w", id, err)
	}
	return record, nil
}

// List returns submissions for one teacher-owned exam.
func (s *SubmissionService) List(
	ctx context.Context,
	teacherID, examID uuid.UUID,
	filter domain.ListSubmissionsFilter,
) ([]domain.Submission, error) {
	if _, err := s.exams.Get(ctx, teacherID, examID); err != nil {
		return nil, fmt.Errorf("get exam %s for submission list: %w", examID, err)
	}
	filter, err := normalizeSubmissionFilter(filter)
	if err != nil {
		return nil, err
	}
	records, err := s.repo.List(ctx, teacherID, examID, filter)
	if err != nil {
		return nil, fmt.Errorf("list submissions for exam %s: %w", examID, err)
	}
	return records, nil
}

// UpdateStudent merges teacher edits into the submission's student metadata.
func (s *SubmissionService) UpdateStudent(
	ctx context.Context,
	teacherID, id uuid.UUID,
	in domain.UpdateSubmissionInput,
) (*domain.Submission, error) {
	current, err := s.repo.Get(ctx, teacherID, id)
	if err != nil {
		return nil, fmt.Errorf("get submission %s for student update: %w", id, err)
	}
	if current.ExamStatus == domain.ExamStatusArchived {
		return nil, domain.ErrConflict
	}

	studentName := current.StudentName
	absen := current.Absen
	className := current.ClassName
	if in.StudentName != nil {
		studentName = normalizeOptionalText(in.StudentName)
	}
	if in.Absen != nil {
		absen = in.Absen
	}
	if in.ClassName != nil {
		className = normalizeOptionalText(in.ClassName)
	}
	studentName, absen, className, err = normalizeStudentInfo(studentName, absen, className)
	if err != nil {
		return nil, err
	}

	record, err := s.repo.UpdateStudent(ctx, teacherID, id, studentName, absen, className)
	if err != nil {
		return nil, fmt.Errorf("update student info for submission %s: %w", id, err)
	}
	return record, nil
}

// Retry re-queues a failed submission for another extraction and grading run.
func (s *SubmissionService) Retry(ctx context.Context, teacherID, id uuid.UUID) (*domain.Submission, error) {
	current, err := s.repo.Get(ctx, teacherID, id)
	if err != nil {
		return nil, fmt.Errorf("get submission %s for retry: %w", id, err)
	}
	if current.ExamStatus == domain.ExamStatusArchived {
		return nil, domain.ErrConflict
	}
	if current.Status != domain.SubmissionStatusFailed {
		return nil, domain.ErrConflict
	}
	if _, err := s.keys.ConfirmedKeyForGrading(ctx, teacherID, current.ExamID); err != nil {
		return nil, fmt.Errorf("check confirmed key for submission retry %s: %w", id, err)
	}
	record, err := s.repo.Retry(ctx, teacherID, id)
	if err != nil {
		return nil, fmt.Errorf("retry submission %s: %w", id, err)
	}
	return record, nil
}

// Finalize recomputes scoring from the teacher's edits and stores final_result.
// The AI result is never modified.
func (s *SubmissionService) Finalize(
	ctx context.Context,
	teacherID, id uuid.UUID,
	in domain.FinalizeSubmissionInput,
) (*domain.Submission, error) {
	current, err := s.repo.Get(ctx, teacherID, id)
	if err != nil {
		return nil, fmt.Errorf("get submission %s for finalization: %w", id, err)
	}
	if current.ExamStatus == domain.ExamStatusArchived {
		return nil, domain.ErrConflict
	}
	if current.Status != domain.SubmissionStatusReviewNeeded && current.Status != domain.SubmissionStatusGraded {
		return nil, domain.ErrConflict
	}
	if current.Result == nil || current.Result.AIResult == nil || current.Result.Extracted == nil {
		return nil, domain.ErrConflict
	}

	key, err := s.keys.ConfirmedKeyForGrading(ctx, teacherID, current.ExamID)
	if err != nil {
		return nil, fmt.Errorf("get confirmed key for submission finalization %s: %w", id, err)
	}
	cfgRecord, err := s.scoringConfigs.Get(ctx, teacherID, current.ExamID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, domain.ErrConflict
	}
	if err != nil {
		return nil, fmt.Errorf("get scoring config for submission finalization %s: %w", id, err)
	}

	proposed, err := proposedAwards(in, *current.Result.AIResult)
	if err != nil {
		return nil, err
	}

	overrides := make([]domain.QuestionOverride, 0, len(proposed))
	for item, awarded := range proposed {
		if awarded != item.aiAwarded {
			overrides = append(overrides, domain.QuestionOverride{
				Section: item.section, Number: item.number, AwardedCentipoints: awarded,
			})
		}
	}

	result, err := scoring.Grade(domain.ScoringInput{
		Config:      cfgRecord.Config,
		Key:         key,
		Answers:     current.Result.Extracted.Sections,
		EssayScores: essayScoresFromAIResult(*current.Result.AIResult),
		Overrides:   overrides,
	})
	if err != nil {
		return nil, fmt.Errorf("score final submission %s: %w", id, err)
	}

	if _, err := s.repo.Finalize(ctx, teacherID, id, *result); err != nil {
		return nil, fmt.Errorf("store final result for submission %s: %w", id, err)
	}
	record, err := s.repo.Get(ctx, teacherID, id)
	if err != nil {
		return nil, fmt.Errorf("get finalized submission %s: %w", id, err)
	}
	return record, nil
}

type scoreQuestionKey struct {
	section domain.SectionType
	number  int
}

type proposedScore struct {
	section   domain.SectionType
	number    int
	aiAwarded int
}

func proposedAwards(in domain.FinalizeSubmissionInput, aiResult domain.ScoreResult) (map[proposedScore]int, error) {
	aiItems := make(map[scoreQuestionKey]domain.ScoreItem)
	for _, section := range aiResult.Sections {
		for _, item := range section.Items {
			aiItems[scoreQuestionKey{section: section.Type, number: item.Number}] = item
		}
	}

	fields := map[string]string{}
	proposed := make(map[proposedScore]int)
	add := func(section domain.SectionType, number, awarded int, field string) {
		if !section.Valid() {
			fields[field+".type"] = "must be one of multiple_choice, short_answer, essay"
			return
		}
		key := scoreQuestionKey{section: section, number: number}
		aiItem, ok := aiItems[key]
		if !ok {
			fields[field+".number"] = "must match an item in the AI result"
			return
		}
		if awarded < 0 || awarded > aiItem.MaxCentipoints {
			fields[field+".awarded_centipoints"] = fmt.Sprintf("must be between 0 and %d", aiItem.MaxCentipoints)
			return
		}
		target := proposedScore{section: section, number: number, aiAwarded: aiItem.AwardedCentipoints}
		if existing, ok := proposed[target]; ok && existing != awarded {
			fields[field] = "must not conflict with another value for the same question"
			return
		}
		proposed[target] = awarded
	}

	for i, item := range in.Items {
		add(item.Section, item.Number, item.AwardedCentipoints, fmt.Sprintf("sections[%d]", i))
	}
	for i, override := range in.Overrides {
		add(override.Section, override.Number, override.AwardedCentipoints, fmt.Sprintf("overrides[%d]", i))
	}
	if len(proposed) == 0 && len(fields) == 0 {
		fields["sections"] = "must contain at least one item"
	}
	if len(fields) > 0 {
		return nil, &domain.ValidationError{Fields: fields}
	}
	return proposed, nil
}

func essayScoresFromAIResult(result domain.ScoreResult) []domain.EssayScore {
	scores := make([]domain.EssayScore, 0)
	for _, section := range result.Sections {
		if section.Type != domain.SectionEssay {
			continue
		}
		for _, item := range section.Items {
			reason := ""
			if item.Reason != nil {
				reason = *item.Reason
			}
			scores = append(scores, domain.EssayScore{
				Section:       section.Type,
				Number:        item.Number,
				ScoreQuarters: essayQuarters(item.AwardedCentipoints, item.MaxCentipoints),
				Reason:        reason,
			})
		}
	}
	return scores
}

func essayQuarters(awarded, maxCentipoints int) int {
	for quarters := 4; quarters >= 0; quarters-- {
		if scoring.EssayCentipoints(maxCentipoints, quarters) == awarded {
			return quarters
		}
	}
	return 0
}

func normalizeStudentInfo(
	studentName *string,
	absen *int,
	className *string,
) (*string, *int, *string, error) {
	fields := map[string]string{}
	studentName = normalizeOptionalText(studentName)
	className = normalizeOptionalText(className)
	if studentName != nil && len([]rune(*studentName)) > maxStudentNameLength {
		fields["student_name"] = fmt.Sprintf("must be at most %d characters", maxStudentNameLength)
	}
	if className != nil && len([]rune(*className)) > maxSubmissionClassName {
		fields["class_name"] = fmt.Sprintf("must be at most %d characters", maxSubmissionClassName)
	}
	if absen != nil && (*absen < 1 || *absen > maxAbsen) {
		fields["absen"] = "must be greater than zero"
	}
	if len(fields) > 0 {
		return nil, nil, nil, &domain.ValidationError{Fields: fields}
	}
	return studentName, absen, className, nil
}

func normalizeOptionalText(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func normalizeSubmissionFilter(filter domain.ListSubmissionsFilter) (domain.ListSubmissionsFilter, error) {
	fields := map[string]string{}
	if filter.Status != nil && !filter.Status.Valid() {
		fields["status"] = "must be one of processing, review_needed, graded, failed"
	}
	if filter.Limit == 0 {
		filter.Limit = defaultSubmissionLimit
	}
	if filter.Limit < 1 || filter.Limit > maxSubmissionListLimit {
		fields["limit"] = fmt.Sprintf("must be between 1 and %d", maxSubmissionListLimit)
	}
	if filter.Offset < 0 {
		fields["offset"] = "must be zero or greater"
	}
	if len(fields) > 0 {
		return domain.ListSubmissionsFilter{}, &domain.ValidationError{Fields: fields}
	}
	return filter, nil
}

// ParseSubmissionUploadID validates the client-generated idempotency key.
func ParseSubmissionUploadID(raw string) (uuid.UUID, error) {
	id, err := uuid.Parse(strings.TrimSpace(raw))
	if err != nil {
		return uuid.Nil, &domain.ValidationError{Fields: map[string]string{
			"upload_id": "must be a valid UUID",
		}}
	}
	return id, nil
}

// StudentNameMaxLength exposes the database limit for callers and docs.
const StudentNameMaxLength = maxStudentNameLength

// SubmissionClassNameMaxLength exposes the database limit for callers and docs.
const SubmissionClassNameMaxLength = maxSubmissionClassName
