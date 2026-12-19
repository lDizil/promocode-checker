package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/storage/postgres/catalogsql"
	"github.com/lDizil/promocode-checker/backend/internal/verification"
)

var _ verification.Repository = (*CatalogStore)(nil)

func (s *CatalogStore) GetOfferVerificationTarget(ctx context.Context, offerID uuid.UUID) (verification.OfferTarget, error) {
	row, err := s.queries.GetOfferVerificationTarget(ctx, offerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return verification.OfferTarget{}, verification.ErrNotFound
	}
	if err != nil {
		return verification.OfferTarget{}, fmt.Errorf("get offer verification target: %w", err)
	}
	return mapOfferVerificationTarget(row), nil
}

func (s *CatalogStore) ReserveOrReuseOfferCheck(ctx context.Context, params verification.ReserveCheckParams) (verification.ReserveCheckResult, error) {
	var out verification.ReserveCheckResult
	err := s.withTx(ctx, func(q *catalogsql.Queries) error {
		locked, lockErr := q.LockOfferVerificationTarget(ctx, params.OfferID)
		if errors.Is(lockErr, pgx.ErrNoRows) {
			return verification.ErrNotFound
		}
		if lockErr != nil {
			return fmt.Errorf("lock offer for verification: %w", lockErr)
		}
		if locked.IsPersonal || locked.IsOneTime {
			return verification.ErrPersonalCodeForbidden
		}
		if locked.MerchantArchivedAt != nil {
			return verification.ErrMerchantArchived
		}
		if !locked.VerificationEnabled {
			return verification.ErrVerificationDisabled
		}

		if !params.ForceRefresh {
			cached, cacheErr := q.FindCachedDecisiveCheck(ctx, catalogsql.FindCachedDecisiveCheckParams{
				PromoCodeID:           params.OfferID,
				RequestedPlatform:     params.Platform,
				RequestedCustomerType: params.CustomerType,
				TermsUpdatedAt:        locked.TermsUpdatedAt.UTC(),
				MinFinishedAt:         params.Now.UTC().Add(-params.CacheTTL),
				Now:                   params.Now.UTC(),
			})
			if cacheErr == nil {
				out = verification.ReserveCheckResult{Record: mapPromoCheckRow(cached), Cached: true}
				return nil
			}
			if !errors.Is(cacheErr, pgx.ErrNoRows) {
				return fmt.Errorf("find cached decisive check: %w", cacheErr)
			}
		}

		active, activeErr := q.FindActiveCheckForCoalesce(ctx, catalogsql.FindActiveCheckForCoalesceParams{
			PromoCodeID:           params.OfferID,
			RequestedPlatform:     params.Platform,
			RequestedCustomerType: params.CustomerType,
		})
		if activeErr == nil {
			out = verification.ReserveCheckResult{Record: mapPromoCheckRow(active), Coalesced: true}
			return nil
		}
		if !errors.Is(activeErr, pgx.ErrNoRows) {
			return fmt.Errorf("find active check for coalesce: %w", activeErr)
		}

		inserted, insErr := q.InsertQueuedFarmCheck(ctx, catalogsql.InsertQueuedFarmCheckParams{
			ID:                    params.NewCheckID,
			PromoCodeID:           params.OfferID,
			IdempotencyKey:        params.IdempotencyKey,
			MerchantSlug:          params.MerchantSlug,
			RequestedPlatform:     params.Platform,
			RequestedCustomerType: params.CustomerType,
			Region:                params.Region,
			Priority:              params.Priority,
			Now:                   params.Now.UTC(),
		})
		if insErr != nil {
			if mapped := mapVerificationPostgresError(insErr); mapped != nil {
				return mapped
			}
			return fmt.Errorf("insert queued farm check: %w", insErr)
		}
		out = verification.ReserveCheckResult{Record: mapPromoCheckRow(inserted)}
		return nil
	})
	if err != nil {
		return verification.ReserveCheckResult{}, err
	}
	return out, nil
}

func (s *CatalogStore) AttachFarmJobID(ctx context.Context, checkID uuid.UUID, farmJobID string, now time.Time) (verification.CheckRecord, error) {
	row, err := s.queries.AttachFarmJobID(ctx, catalogsql.AttachFarmJobIDParams{
		ID:        checkID,
		FarmJobID: farmJobID,
		Now:       now.UTC(),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return verification.CheckRecord{}, verification.ErrNotFound
	}
	if err != nil {
		if mapped := mapVerificationPostgresError(err); mapped != nil {
			return verification.CheckRecord{}, mapped
		}
		return verification.CheckRecord{}, fmt.Errorf("attach farm job id: %w", err)
	}
	return mapPromoCheckRow(row), nil
}

func (s *CatalogStore) MarkCheckSubmitFailed(ctx context.Context, checkID uuid.UUID, resultJSON json.RawMessage, now time.Time) (verification.CheckRecord, error) {
	row, err := s.queries.DrainQueuedCheckInconclusive(ctx, catalogsql.DrainQueuedCheckInconclusiveParams{
		ID:     checkID,
		Result: resultJSON,
		Now:    now.UTC(),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return s.GetCheck(ctx, checkID)
	}
	if err != nil {
		return verification.CheckRecord{}, fmt.Errorf("drain failed submit check: %w", err)
	}
	return mapPromoCheckRow(row), nil
}

func (s *CatalogStore) GetCheck(ctx context.Context, checkID uuid.UUID) (verification.CheckRecord, error) {
	row, err := s.queries.GetPromoCheckByID(ctx, checkID)
	if errors.Is(err, pgx.ErrNoRows) {
		return verification.CheckRecord{}, verification.ErrNotFound
	}
	if err != nil {
		return verification.CheckRecord{}, fmt.Errorf("get promo check: %w", err)
	}
	return mapPromoCheckRow(row), nil
}

func (s *CatalogStore) TouchCheckUpdatedAt(ctx context.Context, checkID uuid.UUID, now time.Time) error {
	if err := s.queries.TouchPromoCheckUpdatedAt(ctx, catalogsql.TouchPromoCheckUpdatedAtParams{
		ID:  checkID,
		Now: now.UTC(),
	}); err != nil {
		return fmt.Errorf("touch promo check updated_at: %w", err)
	}
	return nil
}

func (s *CatalogStore) MarkCheckRunning(ctx context.Context, checkID uuid.UUID, startedAt, now time.Time) (verification.CheckRecord, error) {
	var out verification.CheckRecord
	err := s.withTx(ctx, func(q *catalogsql.Queries) error {
		locked, lockErr := q.LockPromoCheckForUpdate(ctx, checkID)
		if errors.Is(lockErr, pgx.ErrNoRows) {
			return verification.ErrNotFound
		}
		if lockErr != nil {
			return fmt.Errorf("lock promo check for running transition: %w", lockErr)
		}
		if locked.Status != verification.StatusQueued {
			if locked.Status == verification.StatusRunning {
				if touchErr := q.TouchPromoCheckUpdatedAt(ctx, catalogsql.TouchPromoCheckUpdatedAtParams{ID: checkID, Now: now.UTC()}); touchErr != nil {
					return fmt.Errorf("touch running promo check updated_at: %w", touchErr)
				}
				locked.UpdatedAt = now.UTC()
			}
			out = mapPromoCheckRow(locked)
			return nil
		}

		updated, updErr := q.MarkPromoCheckRunning(ctx, catalogsql.MarkPromoCheckRunningParams{
			ID:        checkID,
			StartedAt: startedAt.UTC(),
			Now:       now.UTC(),
		})
		if updErr != nil {
			if mapped := mapVerificationPostgresError(updErr); mapped != nil {
				return mapped
			}
			return fmt.Errorf("mark promo check running: %w", updErr)
		}
		out = mapPromoCheckRow(updated)
		return nil
	})
	if err != nil {
		return verification.CheckRecord{}, err
	}
	return out, nil
}

func (s *CatalogStore) CancelQueuedCheck(ctx context.Context, checkID uuid.UUID, resultJSON json.RawMessage, now time.Time) (verification.CheckRecord, error) {
	var out verification.CheckRecord
	err := s.withTx(ctx, func(q *catalogsql.Queries) error {
		locked, lockErr := q.LockPromoCheckForUpdate(ctx, checkID)
		if errors.Is(lockErr, pgx.ErrNoRows) {
			return verification.ErrNotFound
		}
		if lockErr != nil {
			return fmt.Errorf("lock promo check for cancel: %w", lockErr)
		}
		if locked.Status != verification.StatusQueued {
			return verification.ErrCheckNotCancellable
		}

		updated, updErr := q.DrainQueuedCheckInconclusive(ctx, catalogsql.DrainQueuedCheckInconclusiveParams{
			ID:     checkID,
			Result: resultJSON,
			Now:    now.UTC(),
		})
		if updErr != nil {
			return fmt.Errorf("cancel queued promo check: %w", updErr)
		}
		out = mapPromoCheckRow(updated)
		return nil
	})
	if err != nil {
		return verification.CheckRecord{}, err
	}
	return out, nil
}

func (s *CatalogStore) FinalizeCheck(ctx context.Context, params verification.FinalizeCheckParams) (verification.CheckRecord, error) {
	var out verification.CheckRecord
	err := s.withTx(ctx, func(q *catalogsql.Queries) error {
		// Lock promo_codes BEFORE promo_checks to match the global lock hierarchy and prevent deadlocks.
		lockedOffer, offerErr := q.LockOfferRowForFeedback(ctx, params.OfferID)
		if errors.Is(offerErr, pgx.ErrNoRows) {
			return verification.ErrNotFound
		}
		if offerErr != nil {
			return fmt.Errorf("lock offer for finalize check: %w", offerErr)
		}

		lockedCheck, checkErr := q.LockPromoCheckForUpdate(ctx, params.CheckID)
		if errors.Is(checkErr, pgx.ErrNoRows) {
			return verification.ErrNotFound
		}
		if checkErr != nil {
			return fmt.Errorf("lock promo check for finalize: %w", checkErr)
		}
		if lockedCheck.Status == verification.StatusApplied ||
			lockedCheck.Status == verification.StatusRejected ||
			lockedCheck.Status == verification.StatusInconclusive {
			// Idempotent no-op: this attempt was already finalized and accounted for.
			out = mapPromoCheckRow(lockedCheck)
			return nil
		}

		asOf := lockedOffer.AsOf.UTC()
		startedAt, finishedAt := clampFinalizeTimestamps(params.StartedAt, params.FinishedAt.UTC(), asOf)
		updated, updErr := q.UpdatePromoCheckTerminal(ctx, catalogsql.UpdatePromoCheckTerminalParams{
			ID:         params.CheckID,
			Status:     params.Status,
			Result:     params.ResultJSON,
			StartedAt:  startedAt,
			FinishedAt: finishedAt,
			ExpiresAt:  params.ExpiresAt,
			Now:        asOf,
		})
		if updErr != nil {
			if mapped := mapVerificationPostgresError(updErr); mapped != nil {
				return mapped
			}
			return fmt.Errorf("update promo check terminal: %w", updErr)
		}

		if params.IsDecisive && updated.StartedAt != nil && !updated.StartedAt.UTC().Before(lockedOffer.TermsUpdatedAt.UTC()) {
			if scoreErr := applyDecisiveCartTestToOfferTx(ctx, q, lockedOffer, finishedAt, params); scoreErr != nil {
				return scoreErr
			}
		}

		out = mapPromoCheckRow(updated)
		return nil
	})
	if err != nil {
		return verification.CheckRecord{}, err
	}
	return out, nil
}

func (s *CatalogStore) ListActiveFarmChecks(ctx context.Context, limit int) ([]verification.CheckRecord, error) {
	rows, err := s.queries.ListActiveFarmChecks(ctx, int64(limit))
	if err != nil {
		return nil, fmt.Errorf("list active farm checks: %w", err)
	}
	out := make([]verification.CheckRecord, len(rows))
	for i := range rows {
		out[i] = mapPromoCheckRow(rows[i])
	}
	return out, nil
}

func (s *CatalogStore) DrainAbandonedUnattachedChecks(ctx context.Context, abandonedBefore, now time.Time) (int64, error) {
	drained, err := s.queries.DrainAbandonedUnattachedChecks(ctx, catalogsql.DrainAbandonedUnattachedChecksParams{
		AbandonedBefore: abandonedBefore.UTC(),
		Now:             now.UTC(),
	})
	if err != nil {
		return 0, fmt.Errorf("drain abandoned unattached checks: %w", err)
	}
	return drained, nil
}

func applyDecisiveCartTestToOfferTx(
	ctx context.Context,
	q *catalogsql.Queries,
	lockedOffer catalogsql.LockOfferRowForFeedbackRow,
	finishedAt time.Time,
	params verification.FinalizeCheckParams,
) error {
	asOf := lockedOffer.AsOf.UTC()
	latestCheck, err := findLatestDecisiveCheckTx(ctx, q, lockedOffer.ID, lockedOffer.TermsUpdatedAt.UTC(), asOf)
	if err != nil {
		return err
	}
	feedbackRows, err := q.ListRecentOfferFeedback(ctx, catalogsql.ListRecentOfferFeedbackParams{
		PromoCodeID: lockedOffer.ID,
		Since:       asOf.Add(-catalog.ScoreWindow),
	})
	if err != nil {
		return fmt.Errorf("list recent offer feedback for verification score: %w", err)
	}
	summary, failReasonsJSON, err := summarizeRecentFeedback(feedbackRows)
	if err != nil {
		return err
	}

	meta := resolveOfferVerificationMeta(lockedOffer, latestCheck, asOf)
	var sourceKind catalog.OfferSourceKind
	if lockedOffer.SourceKind != nil {
		sourceKind = catalog.OfferSourceKind(*lockedOffer.SourceKind)
	}

	score := catalog.ComputeOfferScore(catalog.ScoreInput{
		Now:           asOf,
		Method:        meta.Method,
		CheckStatus:   meta.CheckStatus,
		LastCheckedAt: meta.LastCheckedAt,
		SourceKind:    sourceKind,
		Votes:         summary.votes,
	})

	if err := q.UpdateOfferAfterDecisiveCartTest(ctx, catalogsql.UpdateOfferAfterDecisiveCartTestParams{
		ID:                lockedOffer.ID,
		VerificationScore: score,
		Success7d:         summary.success7d,
		Fail7d:            summary.fail7d,
		FailReasons:       failReasonsJSON,
		CheckedAt:         finishedAt,
	}); err != nil {
		return fmt.Errorf("update offer after decisive cart test: %w", err)
	}

	if err := q.InsertOfferHistory(ctx, catalogsql.InsertOfferHistoryParams{
		OfferID:     lockedOffer.ID,
		EventType:   "verified",
		OccurredAt:  &finishedAt,
		Title:       params.HistoryTitle,
		Description: params.HistoryDesc,
		NewValues:   params.HistoryJSON,
	}); err != nil {
		return fmt.Errorf("insert cart test offer history: %w", err)
	}
	return nil
}

func clampFinalizeTimestamps(startedAt *time.Time, finishedAt, asOf time.Time) (clampedStart *time.Time, clampedFinish time.Time) {
	clampedFinish = finishedAt
	if clampedFinish.After(asOf) {
		clampedFinish = asOf
	}
	if startedAt != nil {
		s := startedAt.UTC()
		if s.After(clampedFinish) {
			s = clampedFinish
		}
		clampedStart = &s
	}
	return clampedStart, clampedFinish
}

func mapOfferVerificationTarget(row catalogsql.GetOfferVerificationTargetRow) verification.OfferTarget {
	return verification.OfferTarget{
		OfferID:             row.ID,
		MerchantID:          row.MerchantID,
		MerchantSlug:        row.MerchantSlug,
		OfferType:           row.OfferType,
		Code:                row.Code,
		Category:            row.Category,
		CustomerType:        row.CustomerType,
		Platform:            row.Platform,
		MinOrderMinor:       row.MinOrderMinor,
		MinOrderCurrency:    row.MinOrderCurrency,
		IncludeProducts:     row.IncludeProducts,
		IsPersonal:          row.IsPersonal,
		IsOneTime:           row.IsOneTime,
		TermsUpdatedAt:      row.TermsUpdatedAt.UTC(),
		MerchantArchivedAt:  utcTime(row.MerchantArchivedAt),
		VerificationEnabled: row.VerificationEnabled,
	}
}

func mapPromoCheckRow(row catalogsql.PromoCheck) verification.CheckRecord {
	return verification.CheckRecord{
		ID:                    row.ID,
		PromoCodeID:           row.PromoCodeID,
		Method:                row.Method,
		Status:                row.Status,
		Result:                row.Result,
		FarmJobID:             row.FarmJobID,
		IdempotencyKey:        row.IdempotencyKey,
		MerchantSlug:          row.MerchantSlug,
		RequestedPlatform:     row.RequestedPlatform,
		RequestedCustomerType: row.RequestedCustomerType,
		Region:                row.Region,
		Priority:              row.Priority,
		CreatedAt:             row.CreatedAt.UTC(),
		StartedAt:             utcTime(row.StartedAt),
		FinishedAt:            utcTime(row.FinishedAt),
		ExpiresAt:             utcTime(row.ExpiresAt),
		UpdatedAt:             row.UpdatedAt.UTC(),
	}
}

func mapVerificationPostgresError(err error) error {
	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	if !ok {
		return nil
	}
	switch pgErr.Code {
	case "23514":
		switch pgErr.ConstraintName {
		case "promo_checks_merchant_archived":
			return verification.ErrMerchantArchived
		case "promo_checks_verification_disabled":
			return verification.ErrVerificationDisabled
		}
		return fmt.Errorf("%w: %w", verification.ErrInvalidInput, err)
	case "23505":
		if pgErr.ConstraintName == "promo_checks_farm_job_id_uidx" || pgErr.ConstraintName == "promo_checks_idempotency_key_uidx" {
			return fmt.Errorf("%w: %w", verification.ErrConflict, err)
		}
	}
	return nil
}
