package worker

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ai-qc-exam/backend/internal/domain"
)

func keyWithItems(items ...domain.AnswerKeyItem) domain.ExtractedKey {
	return domain.ExtractedKey{Sections: []domain.AnswerKeySection{
		{Type: domain.SectionMultipleChoice, Items: items},
	}}
}

func item(number int, value string) domain.AnswerKeyItem {
	return domain.AnswerKeyItem{Number: number, Value: value, Status: domain.AnswerStatusClear}
}

func TestMergeExtractionsMatchingRunsStayClear(t *testing.T) {
	t.Parallel()

	merged := MergeExtractions(keyWithItems(item(1, "A"), item(2, "b")), keyWithItems(item(1, "a"), item(2, "B")))
	require.Len(t, merged.Sections, 1)
	require.Equal(t, domain.AnswerStatusClear, merged.Sections[0].Items[0].Status)
	require.Equal(t, domain.AnswerStatusClear, merged.Sections[0].Items[1].Status)
	require.Equal(t, "A", merged.Sections[0].Items[0].Value)
}

func TestMergeExtractionsDisagreementBecomesAmbiguous(t *testing.T) {
	t.Parallel()

	merged := MergeExtractions(keyWithItems(item(1, "A"), item(2, "b")), keyWithItems(item(1, "C"), item(2, "b")))
	require.Equal(t, domain.AnswerStatusAmbiguous, merged.Sections[0].Items[0].Status)
	require.Equal(t, domain.AnswerStatusClear, merged.Sections[0].Items[1].Status)
}

func TestMergeExtractionsMissingItemBecomesAmbiguous(t *testing.T) {
	t.Parallel()

	merged := MergeExtractions(keyWithItems(item(1, "A"), item(2, "b")), keyWithItems(item(1, "A")))
	require.Len(t, merged.Sections[0].Items, 2)
	require.Equal(t, domain.AnswerStatusAmbiguous, merged.Sections[0].Items[1].Status)
}

func TestMergeExtractionsSecondOnlySectionIsAmbiguous(t *testing.T) {
	t.Parallel()

	second := domain.ExtractedKey{Sections: []domain.AnswerKeySection{
		{Type: domain.SectionEssay, Items: []domain.AnswerKeyItem{
			{Number: 1, Value: "main idea", Status: domain.AnswerStatusClear},
		}},
	}}
	merged := MergeExtractions(keyWithItems(item(1, "A")), second)
	require.Len(t, merged.Sections, 2)
	require.Equal(t, domain.SectionEssay, merged.Sections[1].Type)
	require.Equal(t, domain.AnswerStatusAmbiguous, merged.Sections[1].Items[0].Status)
}

func TestErrorCode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		err  error
		want string
	}{
		{domain.ErrRateLimited, "rate_limited"},
		{domain.ErrPayloadTooLarge, "payload_too_large"},
		{domain.ErrUnreadableImage, "unreadable_image"},
		{domain.ErrAIInvalidResponse, "ai_invalid_response"},
		{domain.ErrAIUnavailable, "ai_unavailable"},
		{errors.New("other"), "ai_unavailable"},
	}
	for _, tc := range tests {
		require.Equal(t, tc.want, ErrorCode(tc.err))
	}
}
