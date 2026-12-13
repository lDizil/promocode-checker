package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/storage/postgres/catalogsql"
)

var _ catalog.FeedbackRepository = (*CatalogStore)(nil)

func (s *CatalogStore) CheckOfferForFeedback(ctx context.Context, offerID uuid.UUID) error {
	lifecycle, err := s.queries.CheckOfferForFeedback(ctx, offerID)
	return mapOfferFeedbackEligibility(lifecycle, err, "check offer for feedback")
}

func (s *CatalogStore) UpsertOfferFeedback(ctx context.Context, params catalog.SubmitFeedbackParams) (catalog.FeedbackResult, error) {
	var result catalog.FeedbackResult

	err := s.withTx(ctx, func(q *catalogsql.Queries) error {
		locked, txErr := q.LockOfferRowForFeedback(ctx, params.OfferID)
		if errors.Is(txErr, pgx.ErrNoRows) {
			return catalog.ErrNotFound
		}
		if txErr != nil {
			return fmt.Errorf("lock offer for feedback: %w", txErr)
		}

		lifecycle, txErr := q.CheckOfferForFeedback(ctx, params.OfferID)
		if eligErr := mapOfferFeedbackEligibility(lifecycle, txErr, "check offer for feedback in tx"); eligErr != nil {
			return eligErr
		}

		guestSessionID, txErr := resolveOrCreateFeedbackGuestTx(ctx, q, params)
		if txErr != nil {
			return txErr
		}

		asOf := locked.AsOf.UTC()
		upserted, txErr := q.UpsertPromoFeedback(ctx, catalogsql.UpsertPromoFeedbackParams{
			PromoCodeID:    params.OfferID,
			GuestSessionID: guestSessionID,
			Verdict:        string(params.Input.Verdict),
			Reason:         failReasonStringPtr(params.Input.Reason),
			Comment:        params.Input.Comment,
			Now:            asOf,
		})
		if txErr != nil {
			if mapped := mapPostgresError(txErr); mapped != nil {
				return mapped
			}
			return fmt.Errorf("upsert promo feedback: %w", txErr)
		}

		result, txErr = recalculateOfferFeedbackTx(ctx, q, locked, upserted, guestSessionID)
		return txErr
	})
	if err != nil {
		return catalog.FeedbackResult{}, err
	}
	return result, nil
}

func recalculateOfferFeedbackTx(
	ctx context.Context,
	q *catalogsql.Queries,
	locked catalogsql.LockOfferRowForFeedbackRow,
	upserted catalogsql.UpsertPromoFeedbackRow,
	guestSessionID uuid.UUID,
) (catalog.FeedbackResult, error) {
	asOf := locked.AsOf.UTC()
	latestCheck, err := findLatestDecisiveCheckTx(ctx, q, locked.ID, locked.TermsUpdatedAt.UTC(), asOf)
	if err != nil {
		return catalog.FeedbackResult{}, err
	}

	feedbackRows, err := q.ListRecentOfferFeedback(ctx, catalogsql.ListRecentOfferFeedbackParams{
		PromoCodeID: locked.ID,
		Since:       asOf.Add(-catalog.ScoreWindow),
	})
	if err != nil {
		return catalog.FeedbackResult{}, fmt.Errorf("list recent offer feedback: %w", err)
	}

	summary, failReasonsJSON, err := summarizeRecentFeedback(feedbackRows)
	if err != nil {
		return catalog.FeedbackResult{}, err
	}

	meta := resolveOfferVerificationMeta(locked, latestCheck, asOf)
	var sourceKind catalog.OfferSourceKind
	if locked.SourceKind != nil {
		sourceKind = catalog.OfferSourceKind(*locked.SourceKind)
	}

	score := catalog.ComputeOfferScore(catalog.ScoreInput{
		Now:           asOf,
		Method:        meta.Method,
		CheckStatus:   meta.CheckStatus,
		LastCheckedAt: meta.LastCheckedAt,
		SourceKind:    sourceKind,
		Votes:         summary.votes,
	})

	updateParams := catalogsql.UpdateOfferFeedbackMetricsParams{
		ID:                locked.ID,
		VerificationScore: score,
		Success7d:         summary.success7d,
		Fail7d:            summary.fail7d,
		FailReasons:       failReasonsJSON,
	}
	if meta.UpdateCrowdMeta {
		crowdMethod := string(catalog.VerificationMethodCrowd)
		updateParams.VerificationMethod = &crowdMethod
		updateParams.LastCheckedAt = &asOf
	}
	if err := q.UpdateOfferFeedbackMetrics(ctx, updateParams); err != nil {
		return catalog.FeedbackResult{}, fmt.Errorf("update offer feedback metrics: %w", err)
	}

	return catalog.FeedbackResult{
		OfferID:        upserted.PromoCodeID,
		GuestSessionID: guestSessionID,
		Verdict:        catalog.FeedbackVerdict(upserted.Verdict),
		Reason:         failReasonPtr(upserted.Reason),
		Score:          score,
	}, nil
}

func mapOfferFeedbackEligibility(lifecycle string, err error, op string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return catalog.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	if lifecycle == lifecycleEnded || lifecycle == lifecycleExpired {
		return catalog.ErrOfferEnded
	}
	return nil
}

func resolveOrCreateFeedbackGuestTx(
	ctx context.Context,
	q *catalogsql.Queries,
	params catalog.SubmitFeedbackParams,
) (uuid.UUID, error) {
	if params.NewGuest != nil {
		row, err := q.CreateGuestSession(ctx, catalogsql.CreateGuestSessionParams{
			TokenHash: params.NewGuest.TokenHash,
			Now:       params.NewGuest.Now.UTC(),
			ExpiresAt: params.NewGuest.ExpiresAt.UTC(),
		})
		if err != nil {
			return uuid.Nil, fmt.Errorf("create lazy guest session: %w", err)
		}
		return row.ID, nil
	}
	if params.GuestSessionID == nil {
		return uuid.Nil, errors.New("guest session ID is required")
	}
	return *params.GuestSessionID, nil
}

func findLatestDecisiveCheckTx(
	ctx context.Context,
	q *catalogsql.Queries,
	offerID uuid.UUID,
	termsUpdatedAt, asOf time.Time,
) (*catalogsql.GetLatestDecisiveOfferCheckRow, error) {
	row, err := q.GetLatestDecisiveOfferCheck(ctx, catalogsql.GetLatestDecisiveOfferCheckParams{
		PromoCodeID:    offerID,
		TermsUpdatedAt: termsUpdatedAt,
		AsOf:           asOf,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil //nolint:nilnil // absence of a decisive manual check is valid
	}
	if err != nil {
		return nil, fmt.Errorf("get latest decisive offer check: %w", err)
	}
	return &row, nil
}

type recentFeedbackSummary struct {
	success7d int32
	fail7d    int32
	votes     []catalog.ScoreVote
}

func summarizeRecentFeedback(rows []catalogsql.ListRecentOfferFeedbackRow) (recentFeedbackSummary, []byte, error) {
	votes := make([]catalog.ScoreVote, len(rows))
	reasonCounts := make(map[string]int)
	var success7d, fail7d int32

	for i := range rows {
		row := rows[i]
		worked := catalog.FeedbackVerdict(row.Verdict) == catalog.FeedbackVerdictWorked
		votes[i] = catalog.ScoreVote{
			Worked:    worked,
			UpdatedAt: row.UpdatedAt.UTC(),
		}
		if worked {
			success7d++
			continue
		}
		fail7d++
		if row.Reason != nil && *row.Reason != "" {
			reasonCounts[*row.Reason]++
		}
	}

	failReasonsJSON, err := json.Marshal(reasonCounts)
	if err != nil {
		return recentFeedbackSummary{}, nil, fmt.Errorf("marshal fail reasons: %w", err)
	}

	return recentFeedbackSummary{
		success7d: success7d,
		fail7d:    fail7d,
		votes:     votes,
	}, failReasonsJSON, nil
}

func resolveOfferVerificationMeta(
	locked catalogsql.LockOfferRowForFeedbackRow,
	latestCheck *catalogsql.GetLatestDecisiveOfferCheckRow,
	asOf time.Time,
) catalog.ResolvedVerificationMeta {
	in := catalog.VerificationMetaInput{
		StoredCheckedAt: utcTime(locked.LastCheckedAt),
		AsOf:            asOf,
	}
	if locked.VerificationMethod != nil {
		m := catalog.VerificationMethod(*locked.VerificationMethod)
		in.StoredMethod = &m
	}
	if latestCheck != nil {
		in.LatestCheckMethod = catalog.VerificationMethod(latestCheck.Method)
		in.LatestCheckStatus = catalog.VerificationCheckStatus(latestCheck.Status)
		in.LatestCheckAt = utcTime(latestCheck.FinishedAt)
	}
	return catalog.ResolveVerificationMeta(in)
}

func failReasonStringPtr(r *catalog.FailReason) *string {
	if r == nil {
		return nil
	}
	s := string(*r)
	return &s
}

func failReasonPtr(s *string) *catalog.FailReason {
	if s == nil {
		return nil
	}
	r := catalog.FailReason(*s)
	return &r
}
