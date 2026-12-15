package ai

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/ai-qc-exam/backend/internal/domain"
)

const maxReasonRunes = 320

func decodeJSON(raw []byte, out any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(out); err != nil {
		return fmt.Errorf("decode JSON: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return fmt.Errorf("decode JSON: unexpected trailing value")
		}
		return fmt.Errorf("decode JSON: %w", err)
	}
	return nil
}

func normalizeKey(key domain.ExtractedKey) (domain.ExtractedKey, error) {
	if len(key.Sections) == 0 {
		return domain.ExtractedKey{}, fmt.Errorf("%w: answer key has no sections", domain.ErrAIInvalidResponse)
	}

	seenSections := make(map[domain.SectionType]struct{}, len(key.Sections))
	normalized := domain.ExtractedKey{Sections: make([]domain.AnswerKeySection, 0, len(key.Sections))}
	for _, section := range key.Sections {
		if !section.Type.Valid() {
			return domain.ExtractedKey{}, fmt.Errorf("%w: unknown section %q", domain.ErrAIInvalidResponse, section.Type)
		}
		if _, ok := seenSections[section.Type]; ok {
			return domain.ExtractedKey{}, fmt.Errorf("%w: duplicate section %q", domain.ErrAIInvalidResponse, section.Type)
		}
		seenSections[section.Type] = struct{}{}
		if len(section.Items) == 0 {
			return domain.ExtractedKey{}, fmt.Errorf("%w: section %q has no answers", domain.ErrAIInvalidResponse, section.Type)
		}

		seenNumbers := make(map[int]struct{}, len(section.Items))
		items := make([]domain.AnswerKeyItem, 0, len(section.Items))
		for _, item := range section.Items {
			if item.Number < 1 {
				return domain.ExtractedKey{}, fmt.Errorf("%w: invalid question number %d", domain.ErrAIInvalidResponse, item.Number)
			}
			if _, ok := seenNumbers[item.Number]; ok {
				return domain.ExtractedKey{}, fmt.Errorf("%w: duplicate question %d in %q", domain.ErrAIInvalidResponse, item.Number, section.Type)
			}
			seenNumbers[item.Number] = struct{}{}
			item.Status = normalizeAnswerStatus(item.Status, item.Value)
			items = append(items, item)
		}
		normalized.Sections = append(normalized.Sections, domain.AnswerKeySection{Type: section.Type, Items: items})
	}
	return normalized, nil
}

func normalizeSheet(sheet domain.ExtractedSheet, cfg domain.ScoringConfig) (domain.ExtractedSheet, error) {
	if len(cfg.Sections) == 0 {
		return domain.ExtractedSheet{}, fmt.Errorf("%w: scoring config has no sections", domain.ErrInvalidInput)
	}

	questionCounts := make(map[domain.SectionType]int, len(cfg.Sections))
	order := make([]domain.ScoringSection, 0, len(cfg.Sections))
	for _, section := range cfg.Sections {
		if !section.Type.Valid() {
			return domain.ExtractedSheet{}, fmt.Errorf("%w: unknown section %q", domain.ErrInvalidInput, section.Type)
		}
		if section.QuestionCount < 1 {
			return domain.ExtractedSheet{}, fmt.Errorf("%w: section %q has invalid question count", domain.ErrInvalidInput, section.Type)
		}
		if _, ok := questionCounts[section.Type]; ok {
			return domain.ExtractedSheet{}, fmt.Errorf("%w: duplicate section %q", domain.ErrInvalidInput, section.Type)
		}
		questionCounts[section.Type] = section.QuestionCount
		order = append(order, section)
	}
	if len(sheet.Sections) == 0 {
		return domain.ExtractedSheet{}, fmt.Errorf("%w: submission has no sections", domain.ErrAIInvalidResponse)
	}

	provided := make(map[domain.SectionType]map[int]domain.AnswerItem, len(sheet.Sections))
	for _, section := range sheet.Sections {
		count, ok := questionCounts[section.Type]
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
	normalized.Sections = make([]domain.AnswerSection, 0, len(order))
	for _, section := range order {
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

func validateEssayInput(in domain.EssayGradeInput) error {
	if in.Section != domain.SectionEssay {
		return fmt.Errorf("%w: essay input must use the essay section", domain.ErrInvalidInput)
	}
	if in.Strictness != "" && !in.Strictness.Valid() {
		return fmt.Errorf("%w: unknown strictness %q", domain.ErrInvalidInput, in.Strictness)
	}
	if len(in.Questions) == 0 {
		return fmt.Errorf("%w: no essay questions", domain.ErrInvalidInput)
	}
	seen := make(map[int]struct{}, len(in.Questions))
	for _, question := range in.Questions {
		if question.Number < 1 {
			return fmt.Errorf("%w: invalid essay question number %d", domain.ErrInvalidInput, question.Number)
		}
		if question.MaxPoints < 1 {
			return fmt.Errorf("%w: essay question %d has invalid max points", domain.ErrInvalidInput, question.Number)
		}
		if _, ok := seen[question.Number]; ok {
			return fmt.Errorf("%w: duplicate essay question %d", domain.ErrInvalidInput, question.Number)
		}
		seen[question.Number] = struct{}{}
	}
	return nil
}

func normalizeEssayGrades(grades []domain.EssayGrade, in domain.EssayGradeInput) ([]domain.EssayGrade, error) {
	expected := make(map[int]struct{}, len(in.Questions))
	for _, question := range in.Questions {
		expected[question.Number] = struct{}{}
	}

	byNumber := make(map[int]domain.EssayGrade, len(grades))
	for _, grade := range grades {
		if _, ok := expected[grade.Number]; !ok {
			return nil, fmt.Errorf("%w: unexpected essay question %d", domain.ErrAIInvalidResponse, grade.Number)
		}
		if _, ok := byNumber[grade.Number]; ok {
			return nil, fmt.Errorf("%w: duplicate essay grade %d", domain.ErrAIInvalidResponse, grade.Number)
		}
		if grade.ScoreQuarters < 0 || grade.ScoreQuarters > 4 {
			return nil, fmt.Errorf("%w: essay question %d score outside 0..4", domain.ErrAIInvalidResponse, grade.Number)
		}
		reason := strings.TrimSpace(grade.Reason)
		if reason == "" {
			return nil, fmt.Errorf("%w: essay question %d has an empty reason", domain.ErrAIInvalidResponse, grade.Number)
		}
		if utf8.RuneCountInString(reason) > maxReasonRunes {
			return nil, fmt.Errorf("%w: essay question %d reason is too long", domain.ErrAIInvalidResponse, grade.Number)
		}
		if countSentences(reason) > 2 {
			return nil, fmt.Errorf("%w: essay question %d reason has more than two sentences", domain.ErrAIInvalidResponse, grade.Number)
		}
		matched := make([]string, 0, len(grade.MatchedPoints))
		for _, point := range grade.MatchedPoints {
			point = strings.TrimSpace(point)
			if point != "" {
				matched = append(matched, point)
			}
		}
		out := domain.EssayGrade{
			Section:       in.Section,
			Number:        grade.Number,
			ScoreQuarters: grade.ScoreQuarters,
			Reason:        reason,
			MatchedPoints: matched,
		}
		byNumber[grade.Number] = out
	}

	normalized := make([]domain.EssayGrade, 0, len(in.Questions))
	for _, question := range in.Questions {
		grade, ok := byNumber[question.Number]
		if !ok {
			return nil, fmt.Errorf("%w: missing essay grade for question %d", domain.ErrAIInvalidResponse, question.Number)
		}
		normalized = append(normalized, grade)
	}
	return normalized, nil
}

func countSentences(s string) int {
	count := 0
	inSentence := false
	for _, r := range s {
		if r == '.' || r == '!' || r == '?' {
			if inSentence {
				count++
				inSentence = false
			}
			continue
		}
		if r != ' ' && r != '\t' && r != '\n' && r != '\r' {
			inSentence = true
		}
	}
	if inSentence {
		count++
	}
	return count
}
