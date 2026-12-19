package catalog

import (
	"math"
	"time"
)

const (
	// ScoreWindow is the lookback horizon for crowdsourced feedback counts and weights.
	ScoreWindow = 7 * 24 * time.Hour

	// ScoreFreshnessHalfLife controls exponential freshness decay of verification checks and votes.
	ScoreFreshnessHalfLife = 7 * 24 * time.Hour

	// ScoreStaleFloor is the neutral-low baseline toward which stale positive checks decay.
	ScoreStaleFloor = 30.0

	// ScoreQuestionableMinFails and ScoreQuestionableMaxScore implement ARD §7.2 (3+ fails and >=60% failure share -> <40).
	ScoreQuestionableMinFails = 3
	ScoreQuestionableMaxScore = int32(39)
)

type VerificationMethod string

const (
	VerificationMethodCartTest VerificationMethod = "cart_test"
	VerificationMethodAPI      VerificationMethod = "api"
	VerificationMethodManual   VerificationMethod = "manual"
	VerificationMethodCrowd    VerificationMethod = "crowd"
)

type VerificationCheckStatus string

const (
	VerificationCheckStatusApplied      VerificationCheckStatus = "applied"
	VerificationCheckStatusRejected     VerificationCheckStatus = "rejected"
	VerificationCheckStatusInconclusive VerificationCheckStatus = "inconclusive"
)

type OfferSourceKind string

const (
	SourceKindPartnerAPI     OfferSourceKind = "partner_api"
	SourceKindOfficialPage   OfferSourceKind = "official_page"
	SourceKindPartnerChannel OfferSourceKind = "partner_channel"
	SourceKindUserSubmission OfferSourceKind = "user_submission"
	SourceKindUserForward    OfferSourceKind = "user_forward"
)

type ScoreVote struct {
	Worked    bool
	UpdatedAt time.Time
	// Weight scales the vote by author reputation when accounts exist (defaults to 1.0 when <= 0).
	Weight float64
}

type ScoreInput struct {
	Now           time.Time
	Method        VerificationMethod
	CheckStatus   VerificationCheckStatus
	LastCheckedAt *time.Time // Timestamp of the decisive check or last crowd check
	SourceKind    OfferSourceKind
	PreviousScore *int32 // Preserved when evaluating a technical inconclusive outcome
	Votes         []ScoreVote
}

type VerificationMetaInput struct {
	StoredMethod      *VerificationMethod
	StoredCheckedAt   *time.Time
	LatestCheckMethod VerificationMethod
	LatestCheckStatus VerificationCheckStatus
	LatestCheckAt     *time.Time
	AsOf              time.Time
}

type ResolvedVerificationMeta struct {
	Method          VerificationMethod
	CheckStatus     VerificationCheckStatus
	LastCheckedAt   *time.Time
	UpdateCrowdMeta bool
}

// ResolveVerificationMeta selects the authoritative verification signal for scoring
// so manual/API checks take precedence and crowd votes only backfill crowd metadata.
func ResolveVerificationMeta(in VerificationMetaInput) ResolvedVerificationMeta {
	if in.LatestCheckAt != nil &&
		(in.StoredCheckedAt == nil ||
			(in.StoredMethod != nil && *in.StoredMethod == VerificationMethodCrowd) ||
			!in.LatestCheckAt.Before(*in.StoredCheckedAt)) {
		return ResolvedVerificationMeta{
			Method:        in.LatestCheckMethod,
			CheckStatus:   in.LatestCheckStatus,
			LastCheckedAt: in.LatestCheckAt,
		}
	}
	if in.StoredMethod != nil && *in.StoredMethod != VerificationMethodCrowd {
		return ResolvedVerificationMeta{
			Method:        *in.StoredMethod,
			LastCheckedAt: in.StoredCheckedAt,
		}
	}
	asOf := in.AsOf.UTC()
	return ResolvedVerificationMeta{
		Method:          VerificationMethodCrowd,
		LastCheckedAt:   &asOf,
		UpdateCrowdMeta: true,
	}
}

// ComputeOfferScore computes an offer's reliability score in [0, 100] per docs/ARD.md §7.2.
func ComputeOfferScore(input ScoreInput) int32 {
	now := input.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}

	effectiveStatus := input.CheckStatus
	if effectiveStatus == VerificationCheckStatusInconclusive {
		if input.PreviousScore != nil {
			return clampScore(*input.PreviousScore)
		}
		// Technical inconclusive checks never act as rejections or penalize score.
		effectiveStatus = ""
	}

	baseScore, priorWeight, decayable := resolveScoreBaseline(input.Method, effectiveStatus, input.SourceKind)
	effectiveBase := baseScore
	if decayable {
		factor := 0.5
		if input.LastCheckedAt != nil {
			factor = freshnessDecay(now, *input.LastCheckedAt)
		}
		effectiveBase = ScoreStaleFloor + (baseScore-ScoreStaleFloor)*factor
	}

	cutoff := now.Add(-ScoreWindow)
	var (
		successCount    int
		failCount       int
		weightedSuccess float64
		weightedFail    float64
	)
	for _, vote := range input.Votes {
		if vote.UpdatedAt.Before(cutoff) {
			continue
		}
		weight := vote.Weight
		if weight <= 0 {
			weight = 1.0
		}
		w := weight * freshnessDecay(now, vote.UpdatedAt)
		if vote.Worked {
			successCount++
			weightedSuccess += w
		} else {
			failCount++
			weightedFail += w
		}
	}

	totalWeight := priorWeight + weightedSuccess + weightedFail
	raw := (effectiveBase*priorWeight + 100.0*weightedSuccess) / totalWeight
	score := clampScore(int32(math.Round(raw)))

	totalVotes := successCount + failCount
	if failCount >= ScoreQuestionableMinFails && failCount*5 >= totalVotes*3 {
		successRatio := float64(successCount) / float64(totalVotes)
		capScore := min(ScoreQuestionableMaxScore, clampScore(int32(math.Round(successRatio*95.0))))
		if score > capScore {
			score = capScore
		}
	}

	return score
}

func resolveScoreBaseline(method VerificationMethod, checkStatus VerificationCheckStatus, sourceKind OfferSourceKind) (base, weight float64, decayable bool) {
	if checkStatus == VerificationCheckStatusRejected {
		return 18.0, 6.0, false
	}

	switch method {
	case VerificationMethodCartTest:
		return 88.0, 6.0, true
	case VerificationMethodAPI:
		return 84.0, 6.0, true
	case VerificationMethodManual:
		if checkStatus == VerificationCheckStatusApplied {
			return 78.0, 6.0, true
		}
		return 62.0, 5.0, true
	case VerificationMethodCrowd, "":
		if checkStatus == VerificationCheckStatusApplied {
			return 78.0, 6.0, true
		}
		if sourceKind == SourceKindUserSubmission || sourceKind == SourceKindUserForward {
			return 30.0, 4.0, false
		}
		return 35.0, 4.0, false
	default:
		return 35.0, 4.0, false
	}
}

func freshnessDecay(now, ts time.Time) float64 {
	age := max(now.Sub(ts), 0)
	return math.Exp(-math.Ln2 * age.Hours() / ScoreFreshnessHalfLife.Hours())
}

func clampScore(score int32) int32 {
	if score < 0 {
		return 0
	}
	if score > 100 {
		return 100
	}
	return score
}
