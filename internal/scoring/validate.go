// Package scoring contains pure scoring rules with no I/O dependencies.
package scoring

import (
	"fmt"
	"strconv"

	"github.com/ai-qc-exam/backend/internal/domain"
)

// ValidateConfig validates a scoring config and checks that its maximum equals
// the configured target total.
func ValidateConfig(cfg domain.ScoringConfig) error {
	fields := map[string]string{}

	if cfg.TargetTotal < 0 {
		fields["target_total"] = "must be zero or greater"
	}
	if len(cfg.Sections) == 0 {
		fields["sections"] = "must contain at least one section"
	}

	seenTypes := map[domain.SectionType]bool{}
	for i, section := range cfg.Sections {
		prefix := fmt.Sprintf("sections[%d]", i)

		if !section.Type.Valid() {
			fields[prefix+".type"] = "must be one of multiple_choice, short_answer, essay"
		} else if seenTypes[section.Type] {
			fields[prefix+".type"] = "must not repeat a section type"
		}
		seenTypes[section.Type] = true

		if section.QuestionCount <= 0 {
			fields[prefix+".question_count"] = "must be greater than zero"
		}
		if section.PointsEach < 0 {
			fields[prefix+".points_each"] = "must be zero or greater"
		}
		if section.PenaltyEach < 0 {
			fields[prefix+".penalty_each"] = "must be zero or greater"
		}
		if section.Strictness != "" && !section.Strictness.Valid() {
			fields[prefix+".strictness"] = "must be one of strict, medium, lenient"
		}

		for rawNumber, points := range section.PerQuestionPoints {
			number, err := strconv.Atoi(rawNumber)
			if err != nil || number < 1 || number > section.QuestionCount {
				fields[prefix+".per_question_points."+rawNumber] = "must be a question number within question_count"
			}
			if points < 0 {
				fields[prefix+".per_question_points."+rawNumber] = "must be zero or greater"
			}
		}
	}

	if len(fields) > 0 {
		return &domain.ValidationError{Fields: fields}
	}

	maxCentipoints, err := MaxCentipoints(cfg)
	if err != nil {
		return err
	}
	targetCentipoints := cfg.TargetTotal * 100
	if maxCentipoints != targetCentipoints {
		return &domain.ScoringTotalMismatchError{
			TargetTotal: cfg.TargetTotal,
			ActualTotal: maxCentipoints / 100,
		}
	}
	return nil
}

// ValidateConfigAgainstKey checks that configured question counts match the
// confirmed answer key.
func ValidateConfigAgainstKey(cfg domain.ScoringConfig, key domain.AnswerKey) error {
	counts := map[domain.SectionType]int{}
	for _, section := range key.Sections {
		counts[section.Type] += len(section.Items)
	}

	fields := map[string]string{}
	configuredTypes := map[domain.SectionType]bool{}
	for i, section := range cfg.Sections {
		configuredTypes[section.Type] = true
		if counts[section.Type] != section.QuestionCount {
			fields[fmt.Sprintf("sections[%d].question_count", i)] =
				fmt.Sprintf("must be %d to match the confirmed answer key", counts[section.Type])
		}
	}
	for sectionType, count := range counts {
		if count > 0 && !configuredTypes[sectionType] {
			fields[fmt.Sprintf("sections.%s", sectionType)] = "confirmed answer key has this section"
		}
	}

	if len(fields) > 0 {
		return &domain.ValidationError{Fields: fields}
	}
	return nil
}

// MaxCentipoints returns the maximum score for a configured exam.
func MaxCentipoints(cfg domain.ScoringConfig) (int, error) {
	total := 0
	for _, section := range cfg.Sections {
		maxCentipoints, err := SectionMaxCentipoints(section)
		if err != nil {
			return 0, err
		}
		total += maxCentipoints
	}
	return total, nil
}

// SectionMaxCentipoints returns the maximum score for one configured section.
func SectionMaxCentipoints(section domain.ScoringSection) (int, error) {
	wholePoints := section.PointsEach * section.QuestionCount
	for rawNumber, points := range section.PerQuestionPoints {
		number, err := strconv.Atoi(rawNumber)
		if err != nil || number < 1 || number > section.QuestionCount {
			return 0, fmt.Errorf("invalid per-question point number %q", rawNumber)
		}
		if points < 0 {
			return 0, fmt.Errorf("invalid per-question points for %q", rawNumber)
		}
		wholePoints += points - section.PointsEach
	}
	if wholePoints < 0 {
		return 0, fmt.Errorf("section maximum must be zero or greater")
	}
	return wholePoints * 100, nil
}
