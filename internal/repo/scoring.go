package repo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ai-qc-exam/backend/internal/domain"
	sqlcgen "github.com/ai-qc-exam/backend/internal/repo/sqlc"
)

// ScoringRepo is the teacher-scoped persistence for scoring configurations.
type ScoringRepo struct {
	q *sqlcgen.Queries
}

// NewScoringRepo builds a scoring repository over db.
func NewScoringRepo(db sqlcgen.DBTX) *ScoringRepo {
	return &ScoringRepo{q: sqlcgen.New(db)}
}

// GetExamContext returns the exam status and confirmed answer key, if any.
func (r *ScoringRepo) GetExamContext(ctx context.Context, teacherID, examID uuid.UUID) (*domain.ScoringContext, error) {
	row, err := r.q.GetScoringExamContext(ctx, sqlcgen.GetScoringExamContextParams{
		ID:        examID,
		TeacherID: teacherID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("query scoring exam context %s: %w", examID, err)
	}

	result := &domain.ScoringContext{ExamStatus: domain.ExamStatus(row.Status)}
	if len(row.Confirmed) > 0 {
		var key domain.AnswerKey
		if err := json.Unmarshal(row.Confirmed, &key); err != nil {
			return nil, fmt.Errorf("decode confirmed answer key for exam %s: %w", examID, err)
		}
		result.ConfirmedKey = &key
	}
	return result, nil
}

// GetConfig returns the scoring configuration for one teacher-owned exam.
func (r *ScoringRepo) GetConfig(ctx context.Context, teacherID, examID uuid.UUID) (*domain.ScoringConfigRecord, error) {
	row, err := r.q.GetScoringConfig(ctx, sqlcgen.GetScoringConfigParams{
		ExamID:    examID,
		TeacherID: teacherID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("query scoring config for exam %s: %w", examID, err)
	}
	return toDomainScoringConfig(row)
}

// UpsertConfig creates or replaces the scoring configuration for one exam.
func (r *ScoringRepo) UpsertConfig(
	ctx context.Context,
	teacherID, examID uuid.UUID,
	in domain.PutScoringConfigInput,
) (*domain.ScoringConfigRecord, error) {
	raw, err := json.Marshal(in.Config)
	if err != nil {
		return nil, fmt.Errorf("encode scoring config for exam %s: %w", examID, err)
	}
	row, err := r.q.UpsertScoringConfig(ctx, sqlcgen.UpsertScoringConfigParams{
		ExamID:    examID,
		TeacherID: teacherID,
		Config:    json.RawMessage(raw),
		Notes:     in.Notes,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("upsert scoring config for exam %s: %w", examID, err)
	}
	return toDomainScoringConfig(row)
}

func toDomainScoringConfig(row sqlcgen.ScoringConfig) (*domain.ScoringConfigRecord, error) {
	var cfg domain.ScoringConfig
	if err := json.Unmarshal(row.Config, &cfg); err != nil {
		return nil, fmt.Errorf("decode scoring config for exam %s: %w", row.ExamID, err)
	}
	return &domain.ScoringConfigRecord{
		ExamID:    row.ExamID,
		Config:    cfg,
		Notes:     row.Notes,
		UpdatedAt: row.UpdatedAt.Time,
	}, nil
}
