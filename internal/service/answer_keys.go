package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/ai-qc-exam/backend/internal/domain"
	"github.com/ai-qc-exam/backend/internal/storage"
)

const (
	maxUploadBytes     = 10 << 20
	maxAnswerKeyImages = 10
)

// AnswerKeyRepository is the persistence behavior AnswerKeyService needs.
type AnswerKeyRepository interface {
	StartExtraction(ctx context.Context, teacherID, examID uuid.UUID, imagePaths []string) (*domain.AnswerKeyRecord, error)
	Retry(ctx context.Context, teacherID, examID uuid.UUID) (*domain.AnswerKeyRecord, error)
	SaveManual(ctx context.Context, teacherID, examID uuid.UUID, key domain.AnswerKey) (*domain.AnswerKeyRecord, error)
	Get(ctx context.Context, teacherID, examID uuid.UUID) (*domain.AnswerKeyRecord, error)
	Confirm(ctx context.Context, teacherID, examID uuid.UUID, key domain.AnswerKey) (*domain.AnswerKeyRecord, error)
}

// UploadSigner issues signed Storage upload URLs.
type UploadSigner interface {
	CreateSignedUploadURL(ctx context.Context, objectPath string) (storage.SignedUpload, error)
}

// AnswerKeyService implements answer-key upload, extraction, review, and confirmation.
type AnswerKeyService struct {
	exams   ExamRepository
	repo    AnswerKeyRepository
	storage UploadSigner
}

// NewAnswerKeyService builds an answer-key service.
func NewAnswerKeyService(exams ExamRepository, repo AnswerKeyRepository, uploads UploadSigner) *AnswerKeyService {
	return &AnswerKeyService{exams: exams, repo: repo, storage: uploads}
}

// CreateUploadURL validates the image metadata and signs a teacher/exam-scoped path.
func (s *AnswerKeyService) CreateUploadURL(
	ctx context.Context,
	teacherID, examID uuid.UUID,
	in domain.CreateAnswerKeyUploadInput,
) (*domain.AnswerKeyUpload, error) {
	exam, err := s.exams.Get(ctx, teacherID, examID)
	if err != nil {
		return nil, fmt.Errorf("get exam %s for answer-key upload: %w", examID, err)
	}
	if exam.Status == domain.ExamStatusArchived {
		return nil, domain.ErrConflict
	}

	ext, err := validateUpload(in)
	if err != nil {
		return nil, err
	}
	objectPath := teacherID.String() + "/" + examID.String() + "/" + uuid.NewString() + "." + ext

	signed, err := s.storage.CreateSignedUploadURL(ctx, objectPath)
	if err != nil {
		return nil, fmt.Errorf("sign answer-key upload for exam %s: %w", examID, err)
	}
	return &domain.AnswerKeyUpload{
		UploadURL: signed.UploadURL,
		Path:      signed.Path,
		Token:     signed.Token,
	}, nil
}

// StartExtraction validates image paths and queues a new extraction job.
func (s *AnswerKeyService) StartExtraction(
	ctx context.Context,
	teacherID, examID uuid.UUID,
	imagePaths []string,
) (*domain.AnswerKeyRecord, error) {
	exam, err := s.exams.Get(ctx, teacherID, examID)
	if err != nil {
		return nil, fmt.Errorf("get exam %s for extraction: %w", examID, err)
	}
	if exam.Status == domain.ExamStatusArchived {
		return nil, domain.ErrConflict
	}

	paths, err := validateImagePaths(teacherID, examID, imagePaths)
	if err != nil {
		return nil, err
	}

	record, err := s.repo.StartExtraction(ctx, teacherID, examID, paths)
	if err != nil {
		return nil, fmt.Errorf("start answer-key extraction for exam %s: %w", examID, err)
	}
	return record, nil
}

// Retry re-queues a failed AI extraction with its original images.
func (s *AnswerKeyService) Retry(
	ctx context.Context,
	teacherID, examID uuid.UUID,
) (*domain.AnswerKeyRecord, error) {
	current, err := s.repo.Get(ctx, teacherID, examID)
	if err != nil {
		return nil, fmt.Errorf("get answer key for retry %s: %w", examID, err)
	}
	if current.ExamStatus == domain.ExamStatusArchived ||
		current.ExtractionStatus != domain.ExtractionStatusFailed ||
		current.InputMethod != domain.AnswerKeyInputAI ||
		len(current.ImagePaths) == 0 {
		return nil, domain.ErrConflict
	}
	record, err := s.repo.Retry(ctx, teacherID, examID)
	if err != nil {
		return nil, fmt.Errorf("retry answer-key extraction for exam %s: %w", examID, err)
	}
	return record, nil
}

// SaveManual confirms a teacher-entered key without requiring a successful AI extraction.
func (s *AnswerKeyService) SaveManual(
	ctx context.Context,
	teacherID, examID uuid.UUID,
	key domain.AnswerKey,
) (*domain.AnswerKeyRecord, error) {
	key, err := validateAnswerKey(key)
	if err != nil {
		return nil, err
	}
	exam, err := s.exams.Get(ctx, teacherID, examID)
	if err != nil {
		return nil, fmt.Errorf("get exam %s for manual answer key: %w", examID, err)
	}
	if exam.Status == domain.ExamStatusArchived {
		return nil, domain.ErrConflict
	}
	current, err := s.repo.Get(ctx, teacherID, examID)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return nil, fmt.Errorf("get answer key for manual entry %s: %w", examID, err)
	}
	if current != nil && current.ExtractionStatus == domain.ExtractionStatusProcessing {
		return nil, domain.ErrConflict
	}
	record, err := s.repo.SaveManual(ctx, teacherID, examID, key)
	if err != nil {
		return nil, fmt.Errorf("save manual answer key for exam %s: %w", examID, err)
	}
	return record, nil
}

// Get returns the current answer-key state for one teacher-owned exam.
func (s *AnswerKeyService) Get(ctx context.Context, teacherID, examID uuid.UUID) (*domain.AnswerKeyRecord, error) {
	record, err := s.repo.Get(ctx, teacherID, examID)
	if err != nil {
		return nil, fmt.Errorf("get answer key for exam %s: %w", examID, err)
	}
	return record, nil
}

// Confirm validates and stores the teacher-approved key.
func (s *AnswerKeyService) Confirm(
	ctx context.Context,
	teacherID, examID uuid.UUID,
	key domain.AnswerKey,
) (*domain.AnswerKeyRecord, error) {
	key, err := validateAnswerKey(key)
	if err != nil {
		return nil, err
	}

	current, err := s.repo.Get(ctx, teacherID, examID)
	if err != nil {
		return nil, fmt.Errorf("get answer key for confirmation %s: %w", examID, err)
	}
	if current.ExamStatus == domain.ExamStatusArchived {
		return nil, domain.ErrConflict
	}
	if current.ExtractionStatus != domain.ExtractionStatusDone || current.Extracted == nil {
		return nil, domain.ErrConflict
	}

	record, err := s.repo.Confirm(ctx, teacherID, examID, key)
	if err != nil {
		return nil, fmt.Errorf("confirm answer key for exam %s: %w", examID, err)
	}
	return record, nil
}

// ConfirmedKeyForGrading returns the confirmed key or ErrKeyNotConfirmed.
// Grading must use this method so it can never read the raw extraction.
func (s *AnswerKeyService) ConfirmedKeyForGrading(
	ctx context.Context,
	teacherID, examID uuid.UUID,
) (domain.AnswerKey, error) {
	if _, err := s.exams.Get(ctx, teacherID, examID); err != nil {
		return domain.AnswerKey{}, fmt.Errorf("get exam %s for grading: %w", examID, err)
	}
	record, err := s.repo.Get(ctx, teacherID, examID)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.AnswerKey{}, domain.ErrKeyNotConfirmed
	}
	if err != nil {
		return domain.AnswerKey{}, fmt.Errorf("get answer key for grading %s: %w", examID, err)
	}
	if record.ExamStatus != domain.ExamStatusKeyConfirmed || record.Confirmed == nil {
		return domain.AnswerKey{}, domain.ErrKeyNotConfirmed
	}
	return *record.Confirmed, nil
}

func validateUpload(in domain.CreateAnswerKeyUploadInput) (string, error) {
	fields := map[string]string{}
	contentType := strings.ToLower(strings.TrimSpace(in.ContentType))
	var ext string
	switch contentType {
	case "image/jpeg":
		ext = "jpg"
	case "image/png":
		ext = "png"
	case "image/webp":
		ext = "webp"
	case "image/jpg":
		ext = "jpg"
	default:
		fields["content_type"] = "must be one of image/jpeg, image/png, image/webp"
	}
	if in.SizeBytes <= 0 {
		fields["size_bytes"] = "must be greater than zero"
	} else if in.SizeBytes > maxUploadBytes {
		fields["size_bytes"] = fmt.Sprintf("must be at most %d bytes", maxUploadBytes)
	}
	if len([]rune(in.FileName)) > 255 {
		fields["file_name"] = "must be at most 255 characters"
	}
	if len(fields) > 0 {
		return "", &domain.ValidationError{Fields: fields}
	}
	return ext, nil
}

func validateImagePaths(teacherID, examID uuid.UUID, imagePaths []string) ([]string, error) {
	if len(imagePaths) == 0 || len(imagePaths) > maxAnswerKeyImages {
		return nil, &domain.ValidationError{Fields: map[string]string{
			"image_paths": fmt.Sprintf("must contain between 1 and %d paths", maxAnswerKeyImages),
		}}
	}

	prefix := teacherID.String() + "/" + examID.String() + "/"
	seen := make(map[string]struct{}, len(imagePaths))
	out := make([]string, 0, len(imagePaths))
	for _, raw := range imagePaths {
		path := strings.TrimSpace(raw)
		if path == "" || !strings.HasPrefix(path, prefix) || len(path) == len(prefix) ||
			strings.Contains(path, "..") || strings.Contains(path, "\\") || strings.Contains(path, "//") {
			return nil, &domain.ValidationError{Fields: map[string]string{
				"image_paths": "must contain paths created by this exam's upload endpoint",
			}}
		}
		if _, ok := seen[path]; ok {
			continue
		}
		seen[path] = struct{}{}
		out = append(out, path)
	}
	return out, nil
}

func validateAnswerKey(key domain.AnswerKey) (domain.AnswerKey, error) {
	fields := map[string]string{}
	if len(key.Sections) == 0 {
		fields["sections"] = "must contain at least one section"
	}

	seenSections := make(map[domain.SectionType]bool, len(key.Sections))
	for i, section := range key.Sections {
		prefix := fmt.Sprintf("sections[%d]", i)
		if !section.Type.Valid() {
			fields[prefix+".type"] = "must be one of multiple_choice, short_answer, essay"
		} else if seenSections[section.Type] {
			fields[prefix+".type"] = "must not repeat a section type"
		}
		seenSections[section.Type] = true
		if len(section.Items) == 0 {
			fields[prefix+".items"] = "must contain at least one item"
		}

		seenNumbers := make(map[int]bool, len(section.Items))
		for j, item := range section.Items {
			itemPrefix := fmt.Sprintf("%s.items[%d]", prefix, j)
			if item.Number < 1 {
				fields[itemPrefix+".number"] = "must be greater than zero"
			} else if seenNumbers[item.Number] {
				fields[itemPrefix+".number"] = "must be unique within the section"
			}
			seenNumbers[item.Number] = true
			if !item.Status.Valid() {
				fields[itemPrefix+".status"] = "must be one of clear, ambiguous, blank, unreadable"
			}
			if item.Status == domain.AnswerStatusClear && strings.TrimSpace(item.Value) == "" {
				fields[itemPrefix+".value"] = "is required when status is clear"
			}
		}
	}
	if len(fields) > 0 {
		return domain.AnswerKey{}, &domain.ValidationError{Fields: fields}
	}
	return key, nil
}
