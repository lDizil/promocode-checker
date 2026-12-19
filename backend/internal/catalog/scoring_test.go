package catalog

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestComputeOfferScoreBaselinesByMethodAndSource(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	fresh := now.Add(-1 * time.Hour)
	within24h := now.Add(-23 * time.Hour)

	cartFresh := ComputeOfferScore(ScoreInput{Now: now, Method: VerificationMethodCartTest, CheckStatus: VerificationCheckStatusApplied, LastCheckedAt: &fresh})
	apiFresh := ComputeOfferScore(ScoreInput{Now: now, Method: VerificationMethodAPI, CheckStatus: VerificationCheckStatusApplied, LastCheckedAt: &fresh})
	api24h := ComputeOfferScore(ScoreInput{Now: now, Method: VerificationMethodAPI, LastCheckedAt: &within24h})
	manualApplied := ComputeOfferScore(ScoreInput{Now: now, Method: VerificationMethodManual, CheckStatus: VerificationCheckStatusApplied, LastCheckedAt: &fresh})
	manualNeutral := ComputeOfferScore(ScoreInput{Now: now, Method: VerificationMethodManual, LastCheckedAt: &fresh})
	crowdOnly := ComputeOfferScore(ScoreInput{Now: now, Method: VerificationMethodCrowd, LastCheckedAt: &fresh})
	userSubmitted := ComputeOfferScore(ScoreInput{Now: now, SourceKind: SourceKindUserSubmission})
	rejected := ComputeOfferScore(ScoreInput{Now: now, Method: VerificationMethodManual, CheckStatus: VerificationCheckStatusRejected, LastCheckedAt: &fresh})

	assert.GreaterOrEqual(t, cartFresh, int32(70))
	assert.GreaterOrEqual(t, apiFresh, int32(70))
	assert.GreaterOrEqual(t, api24h, int32(70))
	assert.GreaterOrEqual(t, manualApplied, int32(70))
	assert.GreaterOrEqual(t, manualNeutral, int32(40))
	assert.Less(t, manualNeutral, int32(70))
	assert.Less(t, crowdOnly, int32(40))
	assert.Less(t, userSubmitted, int32(40))
	assert.Less(t, rejected, int32(40))
	assert.Greater(t, cartFresh, apiFresh)
	assert.Greater(t, apiFresh, manualApplied)
}

func TestComputeOfferScoreFreshnessExponentialDecay(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	at0 := now
	at1d := now.Add(-24 * time.Hour)
	at7d := now.Add(-7 * 24 * time.Hour)
	at14d := now.Add(-14 * 24 * time.Hour)
	at30d := now.Add(-30 * 24 * time.Hour)
	future := now.Add(2 * time.Hour)

	s0 := ComputeOfferScore(ScoreInput{Now: now, Method: VerificationMethodAPI, LastCheckedAt: &at0})
	s1d := ComputeOfferScore(ScoreInput{Now: now, Method: VerificationMethodAPI, LastCheckedAt: &at1d})
	s7d := ComputeOfferScore(ScoreInput{Now: now, Method: VerificationMethodAPI, LastCheckedAt: &at7d})
	s14d := ComputeOfferScore(ScoreInput{Now: now, Method: VerificationMethodAPI, LastCheckedAt: &at14d})
	s30d := ComputeOfferScore(ScoreInput{Now: now, Method: VerificationMethodAPI, LastCheckedAt: &at30d})
	sFuture := ComputeOfferScore(ScoreInput{Now: now, Method: VerificationMethodAPI, LastCheckedAt: &future})
	sMissingDate := ComputeOfferScore(ScoreInput{Now: now, Method: VerificationMethodAPI, LastCheckedAt: nil})

	assert.Equal(t, s0, sFuture)
	assert.Greater(t, s0, s1d)
	assert.Greater(t, s1d, s7d)
	assert.Greater(t, s7d, s14d)
	assert.Greater(t, s14d, s30d)
	assert.Equal(t, int32(57), s7d)
	assert.Equal(t, s7d, sMissingDate)
	assert.Less(t, s30d, int32(40))
}

func TestComputeOfferScoreCrowdFeedbackAndQuestionableThreshold(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	fresh := now.Add(-30 * time.Minute)

	t.Run("positive crowd lifts user submission into medium and high", func(t *testing.T) {
		t.Parallel()
		oneVote := ComputeOfferScore(ScoreInput{
			Now:        now,
			Method:     VerificationMethodCrowd,
			SourceKind: SourceKindUserSubmission,
			Votes:      []ScoreVote{{Worked: true, UpdatedAt: fresh}},
		})
		sixVotes := ComputeOfferScore(ScoreInput{
			Now:        now,
			Method:     VerificationMethodCrowd,
			SourceKind: SourceKindUserSubmission,
			Votes: []ScoreVote{
				{Worked: true, UpdatedAt: fresh},
				{Worked: true, UpdatedAt: fresh},
				{Worked: true, UpdatedAt: fresh},
				{Worked: true, UpdatedAt: fresh},
				{Worked: true, UpdatedAt: fresh},
				{Worked: true, UpdatedAt: fresh},
			},
		})
		assert.GreaterOrEqual(t, oneVote, int32(40))
		assert.Less(t, oneVote, int32(70))
		assert.GreaterOrEqual(t, sixVotes, int32(70))
	})

	t.Run("ARD 7.2 rule forces score below 40 when fail >= 3 and fail share >= 60 percent", func(t *testing.T) {
		t.Parallel()
		// 2 worked + 3 failed => fail=3, share=60% -> MUST be < 40 even on fresh cart_test.
		atThreshold := ComputeOfferScore(ScoreInput{
			Now:           now,
			Method:        VerificationMethodCartTest,
			CheckStatus:   VerificationCheckStatusApplied,
			LastCheckedAt: &fresh,
			Votes: []ScoreVote{
				{Worked: true, UpdatedAt: fresh},
				{Worked: true, UpdatedAt: fresh},
				{Worked: false, UpdatedAt: fresh},
				{Worked: false, UpdatedAt: fresh},
				{Worked: false, UpdatedAt: fresh},
			},
		})
		assert.Less(t, atThreshold, int32(40))
		assert.GreaterOrEqual(t, atThreshold, int32(0))

		allFailed := ComputeOfferScore(ScoreInput{
			Now:           now,
			Method:        VerificationMethodAPI,
			CheckStatus:   VerificationCheckStatusApplied,
			LastCheckedAt: &fresh,
			Votes: []ScoreVote{
				{Worked: false, UpdatedAt: fresh},
				{Worked: false, UpdatedAt: fresh},
				{Worked: false, UpdatedAt: fresh},
			},
		})
		assert.Less(t, allFailed, atThreshold)
		assert.GreaterOrEqual(t, allFailed, int32(0))
	})

	t.Run("does not trigger questionable cap when fail < 3 or fail share < 60 percent", func(t *testing.T) {
		t.Parallel()
		// 1 worked + 2 failed => 66.7% fail, but fail_7d = 2 < 3.
		twoFails := ComputeOfferScore(ScoreInput{
			Now:           now,
			Method:        VerificationMethodAPI,
			CheckStatus:   VerificationCheckStatusApplied,
			LastCheckedAt: &fresh,
			Votes: []ScoreVote{
				{Worked: true, UpdatedAt: fresh},
				{Worked: false, UpdatedAt: fresh},
				{Worked: false, UpdatedAt: fresh},
			},
		})
		assert.GreaterOrEqual(t, twoFails, int32(40))

		// 3 worked + 3 failed => fail_7d = 3, but share = 50% < 60%.
		halfFails := ComputeOfferScore(ScoreInput{
			Now:           now,
			Method:        VerificationMethodAPI,
			CheckStatus:   VerificationCheckStatusApplied,
			LastCheckedAt: &fresh,
			Votes: []ScoreVote{
				{Worked: true, UpdatedAt: fresh},
				{Worked: true, UpdatedAt: fresh},
				{Worked: true, UpdatedAt: fresh},
				{Worked: false, UpdatedAt: fresh},
				{Worked: false, UpdatedAt: fresh},
				{Worked: false, UpdatedAt: fresh},
			},
		})
		assert.GreaterOrEqual(t, halfFails, int32(40))
	})

	t.Run("votes older than 7 days are excluded and recent votes weigh more than 6 day old votes", func(t *testing.T) {
		t.Parallel()
		expiredVote := now.Add(-8 * 24 * time.Hour)
		sixDaysAgo := now.Add(-6 * 24 * time.Hour)

		withExpiredFails := ComputeOfferScore(ScoreInput{
			Now:           now,
			Method:        VerificationMethodAPI,
			CheckStatus:   VerificationCheckStatusApplied,
			LastCheckedAt: &fresh,
			Votes: []ScoreVote{
				{Worked: false, UpdatedAt: expiredVote},
				{Worked: false, UpdatedAt: expiredVote},
				{Worked: false, UpdatedAt: expiredVote},
			},
		})
		noVotes := ComputeOfferScore(ScoreInput{
			Now:           now,
			Method:        VerificationMethodAPI,
			CheckStatus:   VerificationCheckStatusApplied,
			LastCheckedAt: &fresh,
		})
		assert.Equal(t, noVotes, withExpiredFails)

		oldSuccessRecentFail := ComputeOfferScore(ScoreInput{
			Now:    now,
			Method: VerificationMethodCrowd,
			Votes: []ScoreVote{
				{Worked: true, UpdatedAt: sixDaysAgo},
				{Worked: false, UpdatedAt: fresh},
			},
		})
		recentSuccessOldFail := ComputeOfferScore(ScoreInput{
			Now:    now,
			Method: VerificationMethodCrowd,
			Votes: []ScoreVote{
				{Worked: true, UpdatedAt: fresh},
				{Worked: false, UpdatedAt: sixDaysAgo},
			},
		})
		assert.Greater(t, recentSuccessOldFail, oldSuccessRecentFail)
	})

	t.Run("author reputation weight influences score", func(t *testing.T) {
		t.Parallel()
		lowRep := ComputeOfferScore(ScoreInput{
			Now:    now,
			Method: VerificationMethodCrowd,
			Votes:  []ScoreVote{{Worked: true, UpdatedAt: fresh, Weight: 0.5}},
		})
		highRep := ComputeOfferScore(ScoreInput{
			Now:    now,
			Method: VerificationMethodCrowd,
			Votes:  []ScoreVote{{Worked: true, UpdatedAt: fresh, Weight: 3.0}},
		})
		assert.Greater(t, highRep, lowRep)
	})
}

func TestComputeOfferScoreInconclusiveNeverPenalizes(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	fresh := now.Add(-15 * time.Minute)
	prev := int32(86)

	preserved := ComputeOfferScore(ScoreInput{
		Now:           now,
		Method:        VerificationMethodAPI,
		CheckStatus:   VerificationCheckStatusInconclusive,
		LastCheckedAt: &fresh,
		PreviousScore: &prev,
	})
	assert.Equal(t, int32(86), preserved)

	ignoredWithoutPrev := ComputeOfferScore(ScoreInput{
		Now:           now,
		Method:        VerificationMethodAPI,
		CheckStatus:   VerificationCheckStatusInconclusive,
		LastCheckedAt: &fresh,
	})
	baselineAPI := ComputeOfferScore(ScoreInput{
		Now:           now,
		Method:        VerificationMethodAPI,
		CheckStatus:   VerificationCheckStatusApplied,
		LastCheckedAt: &fresh,
	})
	assert.Equal(t, baselineAPI, ignoredWithoutPrev)
}

func TestResolveVerificationMeta(t *testing.T) {
	t.Parallel()

	asOf := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	storedAt := asOf.Add(-2 * time.Hour)
	newerCheckAt := asOf.Add(-1 * time.Hour)
	olderCheckAt := asOf.Add(-3 * time.Hour)
	manual := VerificationMethodManual
	api := VerificationMethodAPI
	crowd := VerificationMethodCrowd

	fromNewerCheck := ResolveVerificationMeta(VerificationMetaInput{
		StoredMethod:      &crowd,
		StoredCheckedAt:   &storedAt,
		LatestCheckMethod: VerificationMethodManual,
		LatestCheckStatus: VerificationCheckStatusApplied,
		LatestCheckAt:     &newerCheckAt,
		AsOf:              asOf,
	})
	assert.Equal(t, VerificationMethodManual, fromNewerCheck.Method)
	assert.Equal(t, VerificationCheckStatusApplied, fromNewerCheck.CheckStatus)
	assert.Equal(t, &newerCheckAt, fromNewerCheck.LastCheckedAt)
	assert.False(t, fromNewerCheck.UpdateCrowdMeta)

	preserveHigherMethod := ResolveVerificationMeta(VerificationMetaInput{
		StoredMethod:      &api,
		StoredCheckedAt:   &storedAt,
		LatestCheckMethod: manual,
		LatestCheckStatus: VerificationCheckStatusApplied,
		LatestCheckAt:     &olderCheckAt,
		AsOf:              asOf,
	})
	assert.Equal(t, VerificationMethodAPI, preserveHigherMethod.Method)
	assert.Empty(t, preserveHigherMethod.CheckStatus)
	assert.Equal(t, &storedAt, preserveHigherMethod.LastCheckedAt)
	assert.False(t, preserveHigherMethod.UpdateCrowdMeta)

	backfillCrowd := ResolveVerificationMeta(VerificationMetaInput{
		StoredMethod:    &crowd,
		StoredCheckedAt: &storedAt,
		AsOf:            asOf,
	})
	assert.Equal(t, VerificationMethodCrowd, backfillCrowd.Method)
	assert.Equal(t, &asOf, backfillCrowd.LastCheckedAt)
	assert.True(t, backfillCrowd.UpdateCrowdMeta)

	// Decisive cart_test supersedes a newer crowd vote recorded during poll lag.
	decisiveSupersedesCrowd := ResolveVerificationMeta(VerificationMetaInput{
		StoredMethod:      &crowd,
		StoredCheckedAt:   &storedAt,
		LatestCheckMethod: VerificationMethodCartTest,
		LatestCheckStatus: VerificationCheckStatusRejected,
		LatestCheckAt:     &olderCheckAt,
		AsOf:              asOf,
	})
	assert.Equal(t, VerificationMethodCartTest, decisiveSupersedesCrowd.Method)
	assert.Equal(t, VerificationCheckStatusRejected, decisiveSupersedesCrowd.CheckStatus)
	assert.Equal(t, &olderCheckAt, decisiveSupersedesCrowd.LastCheckedAt)
	assert.False(t, decisiveSupersedesCrowd.UpdateCrowdMeta)
}
