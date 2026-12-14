package catalog

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestValidateFeedbackInput(t *testing.T) {
	t.Parallel()

	expired := FailReasonExpired
	other := FailReasonOther
	blank := "   "
	comment := "  Применился только к части товаров  "
	tooLong := strings.Repeat("я", 201)
	exact200 := strings.Repeat("я", 200)

	t.Run("accepts worked without reason and trims blank comment", func(t *testing.T) {
		t.Parallel()
		got, err := ValidateFeedbackInput(FeedbackInput{Verdict: FeedbackVerdictWorked})
		require.NoError(t, err)
		assert.Equal(t, FeedbackVerdictWorked, got.Verdict)
		assert.Nil(t, got.Reason)
		assert.Nil(t, got.Comment)

		gotBlank, err := ValidateFeedbackInput(FeedbackInput{Verdict: FeedbackVerdictWorked, Comment: &blank})
		require.NoError(t, err)
		assert.Nil(t, gotBlank.Comment)
	})

	t.Run("accepts all 11 fail reasons and optional comment for other", func(t *testing.T) {
		t.Parallel()
		for _, reason := range validFailReasons {
			r := reason
			got, err := ValidateFeedbackInput(FeedbackInput{Verdict: FeedbackVerdictFailed, Reason: &r})
			require.NoError(t, err)
			require.NotNil(t, got.Reason)
			assert.Equal(t, reason, *got.Reason)
			assert.Nil(t, got.Comment)
		}

		gotOther, err := ValidateFeedbackInput(FeedbackInput{Verdict: FeedbackVerdictFailed, Reason: &other, Comment: &comment})
		require.NoError(t, err)
		require.NotNil(t, gotOther.Comment)
		assert.Equal(t, "Применился только к части товаров", *gotOther.Comment)

		got200, err := ValidateFeedbackInput(FeedbackInput{Verdict: FeedbackVerdictFailed, Reason: &other, Comment: &exact200})
		require.NoError(t, err)
		require.NotNil(t, got200.Comment)
		assert.Len(t, []rune(*got200.Comment), 200)
	})

	t.Run("rejects invalid combinations and malformed comments", func(t *testing.T) {
		t.Parallel()
		badReason := FailReason("unknown_reason")
		badUTF8 := string([]byte{0xff, 0xfe})
		nulByte := "abc\x00def"
		nonEmpty := "some note"

		cases := []struct {
			name  string
			input FeedbackInput
		}{
			{name: "invalid verdict", input: FeedbackInput{Verdict: "maybe"}},
			{name: "worked with reason", input: FeedbackInput{Verdict: FeedbackVerdictWorked, Reason: &expired}},
			{name: "worked with comment", input: FeedbackInput{Verdict: FeedbackVerdictWorked, Comment: &nonEmpty}},
			{name: "failed without reason", input: FeedbackInput{Verdict: FeedbackVerdictFailed}},
			{name: "failed unsupported reason", input: FeedbackInput{Verdict: FeedbackVerdictFailed, Reason: &badReason}},
			{name: "comment on non-other reason", input: FeedbackInput{Verdict: FeedbackVerdictFailed, Reason: &expired, Comment: &nonEmpty}},
			{name: "comment exceeds 200 runes", input: FeedbackInput{Verdict: FeedbackVerdictFailed, Reason: &other, Comment: &tooLong}},
			{name: "comment invalid utf8", input: FeedbackInput{Verdict: FeedbackVerdictFailed, Reason: &other, Comment: &badUTF8}},
			{name: "comment with NUL byte", input: FeedbackInput{Verdict: FeedbackVerdictFailed, Reason: &other, Comment: &nulByte}},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				_, err := ValidateFeedbackInput(tc.input)
				require.ErrorIs(t, err, ErrInvalidInput)
			})
		}
	})
}

func TestFeedbackServiceSubmitAndCheck(t *testing.T) {
	t.Parallel()

	offerID := uuid.New()
	guestID := uuid.New()
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)

	repo := NewMockFeedbackRepository(t)
	svc := NewFeedbackService(repo)

	repo.EXPECT().CheckOfferForFeedback(t.Context(), offerID).Return(nil).Once()
	require.NoError(t, svc.CheckOfferForFeedback(t.Context(), offerID))

	repo.EXPECT().UpsertOfferFeedback(t.Context(), mock.MatchedBy(func(p SubmitFeedbackParams) bool {
		return p.OfferID == offerID &&
			p.GuestSessionID != nil && *p.GuestSessionID == guestID &&
			p.Input.Verdict == FeedbackVerdictWorked
	})).Return(FeedbackResult{OfferID: offerID, Verdict: FeedbackVerdictWorked, Score: 86}, nil).Once()

	res, err := svc.SubmitFeedback(t.Context(), SubmitFeedbackParams{
		OfferID:        offerID,
		GuestSessionID: &guestID,
		Input:          FeedbackInput{Verdict: FeedbackVerdictWorked},
	})
	require.NoError(t, err)
	assert.Equal(t, int32(86), res.Score)

	// Missing guest session parameters or passing both must fail before calling repository.
	_, err = svc.SubmitFeedback(t.Context(), SubmitFeedbackParams{
		OfferID: offerID,
		Input:   FeedbackInput{Verdict: FeedbackVerdictWorked},
	})
	require.Error(t, err)

	_, err = svc.SubmitFeedback(t.Context(), SubmitFeedbackParams{
		OfferID:        offerID,
		GuestSessionID: &guestID,
		NewGuest:       &NewGuestSessionParams{TokenHash: make([]byte, 32), Now: now, ExpiresAt: now.Add(time.Hour)},
		Input:          FeedbackInput{Verdict: FeedbackVerdictWorked},
	})
	require.Error(t, err)

	_, err = svc.SubmitFeedback(t.Context(), SubmitFeedbackParams{
		OfferID:  offerID,
		NewGuest: &NewGuestSessionParams{TokenHash: []byte{1, 2}, Now: now, ExpiresAt: now.Add(time.Hour)},
		Input:    FeedbackInput{Verdict: FeedbackVerdictWorked},
	})
	require.Error(t, err)
}
