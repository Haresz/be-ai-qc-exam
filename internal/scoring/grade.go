package scoring

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/ai-qc-exam/backend/internal/domain"
)

type questionKey struct {
	section domain.SectionType
	number  int
}

// Grade computes a full scoring breakdown for one submission.
func Grade(in domain.ScoringInput) (*domain.ScoreResult, error) {
	if err := ValidateConfig(in.Config); err != nil {
		return nil, err
	}

	keySections, err := indexAnswerKey(in.Key)
	if err != nil {
		return nil, err
	}
	answerSections, err := indexAnswers(in.Answers)
	if err != nil {
		return nil, err
	}
	essayScores := map[questionKey]domain.EssayScore{}
	for _, score := range in.EssayScores {
		id := questionKey{section: score.Section, number: score.Number}
		if _, ok := essayScores[id]; ok {
			return nil, fmt.Errorf("duplicate essay score for %s/%d", score.Section, score.Number)
		}
		if score.ScoreQuarters < 0 || score.ScoreQuarters > 4 {
			return nil, fmt.Errorf("essay score_quarters must be between 0 and 4")
		}
		essayScores[id] = score
	}
	overrides := map[questionKey]domain.QuestionOverride{}
	for _, override := range in.Overrides {
		id := questionKey{section: override.Section, number: override.Number}
		if _, ok := overrides[id]; ok {
			return nil, fmt.Errorf("duplicate override for %s/%d", override.Section, override.Number)
		}
		if override.AwardedCentipoints < 0 {
			return nil, fmt.Errorf("override awarded_centipoints must be zero or greater")
		}
		overrides[id] = override
	}

	result := &domain.ScoreResult{
		Sections:       make([]domain.ScoreSection, 0, len(in.Config.Sections)),
		WrongQuestions: make([]domain.WrongQuestion, 0),
	}

	for _, section := range in.Config.Sections {
		keyItems, ok := keySections[section.Type]
		if !ok {
			return nil, fmt.Errorf("answer key missing section %s", section.Type)
		}
		answers := answerSections[section.Type]

		sectionResult := domain.ScoreSection{
			Type:  section.Type,
			Items: make([]domain.ScoreItem, 0, section.QuestionCount),
		}

		for number := 1; number <= section.QuestionCount; number++ {
			id := questionKey{section: section.Type, number: number}
			keyItem := keyItems[number]
			answerItem := answers[number]

			maxCentipoints, err := itemMaxCentipoints(section, number)
			if err != nil {
				return nil, err
			}

			awarded, status, reason := scoreItem(section, keyItem, answerItem, essayScores[id], maxCentipoints)

			if override, ok := overrides[id]; ok {
				if override.AwardedCentipoints > maxCentipoints {
					return nil, fmt.Errorf("override for %s/%d exceeds max_centipoints", section.Type, number)
				}
				awarded = override.AwardedCentipoints
				status = statusForAward(awarded, maxCentipoints)
			}

			sectionResult.SubtotalCentipoints += awarded
			sectionResult.MaxCentipoints += maxCentipoints
			sectionResult.Items = append(sectionResult.Items, domain.ScoreItem{
				Number:             number,
				Expected:           keyItem.Value,
				Given:              answerItem.Value,
				AwardedCentipoints: awarded,
				MaxCentipoints:     maxCentipoints,
				Status:             status,
				Reason:             reason,
				Overridden:         hasOverride(overrides, id),
			})

			if awarded < maxCentipoints {
				result.WrongQuestions = append(result.WrongQuestions, domain.WrongQuestion{
					Section: section.Type,
					Number:  number,
				})
			}
		}

		if sectionResult.SubtotalCentipoints < 0 {
			sectionResult.SubtotalCentipoints = 0
		}
		result.Sections = append(result.Sections, sectionResult)
		result.TotalCentipoints += sectionResult.SubtotalCentipoints
		result.MaxCentipoints += sectionResult.MaxCentipoints
	}

	return result, nil
}

// EssayCentipoints converts essay score quarters to centipoints using half-up
// rounding and integer arithmetic.
func EssayCentipoints(maxCentipoints, scoreQuarters int) int {
	if maxCentipoints <= 0 || scoreQuarters <= 0 {
		return 0
	}
	if scoreQuarters >= 4 {
		return maxCentipoints
	}
	return int((int64(maxCentipoints)*int64(scoreQuarters) + 2) / 4)
}

// Normalize prepares an answer for comparison by case-folding, stripping
// punctuation, and collapsing whitespace.
func Normalize(value string) string {
	var builder strings.Builder
	lastSpace := false
	for _, r := range strings.ToLower(strings.TrimSpace(value)) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			builder.WriteRune(r)
			lastSpace = false
		case unicode.IsSpace(r) || unicode.IsPunct(r):
			if builder.Len() > 0 && !lastSpace {
				builder.WriteByte(' ')
				lastSpace = true
			}
		}
	}
	return strings.TrimSpace(builder.String())
}

func scoreItem(
	section domain.ScoringSection,
	keyItem domain.AnswerKeyItem,
	answerItem domain.AnswerItem,
	essayScore domain.EssayScore,
	maxCentipoints int,
) (int, domain.ScoreStatus, *string) {
	if answerItem.Status == domain.AnswerStatusUnreadable {
		return 0, domain.ScoreStatusUnreadable, nil
	}
	if answerItem.Status == domain.AnswerStatusBlank || strings.TrimSpace(answerItem.Value) == "" {
		return 0, domain.ScoreStatusBlank, nil
	}

	if section.Type == domain.SectionEssay {
		reason := reasonPointer(essayScore.Reason)
		awarded := EssayCentipoints(maxCentipoints, essayScore.ScoreQuarters)
		return awarded, statusForAward(awarded, maxCentipoints), reason
	}

	given := Normalize(answerItem.Value)
	candidates := append([]string{keyItem.Value}, keyItem.Alternates...)
	for _, candidate := range candidates {
		if given != "" && Normalize(candidate) == given {
			return maxCentipoints, domain.ScoreStatusCorrect, nil
		}
	}
	return -(section.PenaltyEach * 100), domain.ScoreStatusWrong, nil
}

func indexAnswerKey(key domain.AnswerKey) (map[domain.SectionType]map[int]domain.AnswerKeyItem, error) {
	sections := map[domain.SectionType]map[int]domain.AnswerKeyItem{}
	for _, section := range key.Sections {
		if _, ok := sections[section.Type]; ok {
			return nil, fmt.Errorf("duplicate answer key section %s", section.Type)
		}
		items := map[int]domain.AnswerKeyItem{}
		for _, item := range section.Items {
			if _, ok := items[item.Number]; ok {
				return nil, fmt.Errorf("duplicate answer key item for %s/%d", section.Type, item.Number)
			}
			items[item.Number] = item
		}
		sections[section.Type] = items
	}
	return sections, nil
}

func indexAnswers(answerSections []domain.AnswerSection) (map[domain.SectionType]map[int]domain.AnswerItem, error) {
	sections := map[domain.SectionType]map[int]domain.AnswerItem{}
	for _, section := range answerSections {
		if _, ok := sections[section.Type]; ok {
			return nil, fmt.Errorf("duplicate answer section %s", section.Type)
		}
		items := map[int]domain.AnswerItem{}
		for _, item := range section.Items {
			if _, ok := items[item.Number]; ok {
				return nil, fmt.Errorf("duplicate answer item for %s/%d", section.Type, item.Number)
			}
			items[item.Number] = item
		}
		sections[section.Type] = items
	}
	return sections, nil
}

func itemMaxCentipoints(section domain.ScoringSection, number int) (int, error) {
	points := section.PointsEach
	if override, ok := section.PerQuestionPoints[strconv.Itoa(number)]; ok {
		points = override
	}
	if points < 0 {
		return 0, fmt.Errorf("invalid points for %s/%d", section.Type, number)
	}
	return points * 100, nil
}

func statusForAward(awarded, maxCentipoints int) domain.ScoreStatus {
	switch {
	case awarded >= maxCentipoints:
		return domain.ScoreStatusCorrect
	case awarded > 0:
		return domain.ScoreStatusPartial
	default:
		return domain.ScoreStatusWrong
	}
}

func reasonPointer(reason string) *string {
	if reason == "" {
		return nil
	}
	return &reason
}

func hasOverride(overrides map[questionKey]domain.QuestionOverride, id questionKey) bool {
	_, ok := overrides[id]
	return ok
}

// QuestionMaxCentipoints returns the maximum centipoints for one configured
// question, including per-question overrides.
func QuestionMaxCentipoints(section domain.ScoringSection, number int) (int, error) {
	return itemMaxCentipoints(section, number)
}
