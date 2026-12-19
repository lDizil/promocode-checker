package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lDizil/promocode-checker/backend/internal/farmclient"
	"github.com/lDizil/promocode-checker/backend/internal/storage/postgres/catalogsql"
	"github.com/lDizil/promocode-checker/backend/internal/verification"
)

func (s *CatalogStore) ListPublicMerchantsBySlugs(ctx context.Context, slugs []string) ([]verification.PublicMerchantInfo, error) {
	if len(slugs) == 0 {
		return []verification.PublicMerchantInfo{}, nil
	}
	rows, err := s.queries.ListPublicMerchantsBySlugs(ctx, slugs)
	if err != nil {
		return nil, fmt.Errorf("list public check merchants by slugs: %w", err)
	}
	out := make([]verification.PublicMerchantInfo, len(rows))
	for i := range rows {
		slug := rows[i].Slug
		out[i] = verification.PublicMerchantInfo{
			ID:                  rows[i].ID,
			Name:                rows[i].Name,
			Slug:                &slug,
			SiteURL:             safeHTTPURL(rows[i].SiteURL),
			LogoURL:             safeMediaURL(rows[i].LogoURL),
			VerificationEnabled: rows[i].VerificationEnabled,
		}
	}
	return out, nil
}

func (s *CatalogStore) GetPublicCheckMerchant(ctx context.Context, merchantID uuid.UUID) (verification.PublicMerchantInfo, error) {
	row, err := s.queries.GetPublicCheckMerchantByID(ctx, merchantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return verification.PublicMerchantInfo{}, verification.ErrNotFound
	}
	if err != nil {
		return verification.PublicMerchantInfo{}, fmt.Errorf("get public check merchant: %w", err)
	}
	return verification.PublicMerchantInfo{
		ID:                  row.ID,
		Name:                row.Name,
		Slug:                row.Slug,
		SiteURL:             safeHTTPURL(row.SiteURL),
		LogoURL:             safeMediaURL(row.LogoURL),
		VerificationEnabled: row.VerificationEnabled,
	}, nil
}

type lockedPublicCheckOffer struct {
	target      verification.OfferTarget
	isInCatalog bool
}

func (s *CatalogStore) ReserveOrReusePublicCheck(
	ctx context.Context,
	params verification.ReservePublicCheckParams,
) (verification.ReservePublicCheckResult, error) {
	var out verification.ReservePublicCheckResult
	err := s.withTx(ctx, func(q *catalogsql.Queries) error {
		if lockErr := q.AcquirePublicCheckOfferLock(ctx, catalogsql.AcquirePublicCheckOfferLockParams{
			MerchantID: params.MerchantID.String(),
			Code:       params.Code,
		}); lockErr != nil {
			return fmt.Errorf("acquire public check offer lock: %w", lockErr)
		}

		merchant, mErr := q.GetPublicCheckMerchantByID(ctx, params.MerchantID)
		if errors.Is(mErr, pgx.ErrNoRows) {
			return verification.ErrNotFound
		}
		if mErr != nil {
			return fmt.Errorf("check merchant state for public check: %w", mErr)
		}
		if !merchant.VerificationEnabled {
			return verification.ErrVerificationDisabled
		}

		hasPersonal, pErr := q.HasPersonalOrOneTimeCodeForMerchant(ctx, catalogsql.HasPersonalOrOneTimeCodeForMerchantParams{
			MerchantID: &params.MerchantID,
			Code:       params.Code,
		})
		if pErr != nil {
			return fmt.Errorf("check personal promo code for merchant: %w", pErr)
		}
		if hasPersonal {
			return verification.ErrPersonalCodeForbidden
		}

		existing, foundExisting, findErr := findAndLockExistingPublicCheckOfferTx(ctx, q, params.MerchantID, params.Code)
		if findErr != nil {
			return findErr
		}
		if foundExisting {
			reused, hit, reuseErr := tryReuseExistingPublicCheckTx(ctx, q, existing, params)
			if reuseErr != nil {
				return reuseErr
			}
			if hit {
				createdGuestID, guestErr := ensureLazyPublicCheckGuestTx(ctx, q, params, false)
				if guestErr != nil {
					return guestErr
				}
				reused.CreatedGuestSessionID = createdGuestID
				out = reused
				return nil
			}
		}

		created, createErr := createNewPublicCheckTx(ctx, q, existing, foundExisting, params)
		if createErr != nil {
			return createErr
		}
		out = created
		return nil
	})
	if err != nil {
		return verification.ReservePublicCheckResult{}, err
	}
	return out, nil
}

func (s *CatalogStore) GetPublicCheck(ctx context.Context, checkID uuid.UUID) (verification.PublicCheckRecord, error) {
	row, err := s.queries.GetPublicCheckByID(ctx, checkID)
	if errors.Is(err, pgx.ErrNoRows) {
		return verification.PublicCheckRecord{}, verification.ErrNotFound
	}
	if err != nil {
		return verification.PublicCheckRecord{}, fmt.Errorf("get public check: %w", err)
	}
	return verification.PublicCheckRecord{
		CheckRecord: verification.CheckRecord{
			ID:                    row.ID,
			PromoCodeID:           row.PromoCodeID,
			Method:                row.Method,
			Status:                row.Status,
			Result:                row.Result,
			MerchantSlug:          row.MerchantSlug,
			RequestedPlatform:     row.RequestedPlatform,
			RequestedCustomerType: row.RequestedCustomerType,
			Region:                row.Region,
			CreatedAt:             row.CreatedAt.UTC(),
			StartedAt:             utcTime(row.StartedAt),
			FinishedAt:            utcTime(row.FinishedAt),
		},
		MerchantID:   row.MerchantID,
		MerchantName: row.MerchantName,
		Code:         row.Code,
		IsInCatalog:  row.IsInCatalog,
	}, nil
}

func (s *CatalogStore) CountActiveChecksGlobal(ctx context.Context) (int64, error) {
	total, err := s.queries.CountActiveChecksGlobal(ctx)
	if err != nil {
		return 0, fmt.Errorf("count active checks global: %w", err)
	}
	return total, nil
}

func (s *CatalogStore) ListOffersDueForRecheck(
	ctx context.Context,
	params verification.ListOffersDueForRecheckParams,
) ([]verification.RecheckOfferCandidate, error) {
	if (len(params.WebSlugs) == 0 && len(params.AppSlugs) == 0) || params.Limit <= 0 {
		return []verification.RecheckOfferCandidate{}, nil
	}
	webSlugs := params.WebSlugs
	if webSlugs == nil {
		webSlugs = []string{}
	}
	appSlugs := params.AppSlugs
	if appSlugs == nil {
		appSlugs = []string{}
	}
	rows, err := s.queries.ListOffersDueForRecheck(ctx, catalogsql.ListOffersDueForRecheckParams{
		Now:         params.Now.UTC(),
		WebSlugs:    webSlugs,
		AppSlugs:    appSlugs,
		StaleBefore: params.StaleBefore.UTC(),
		PageSize:    int64(params.Limit),
	})
	if err != nil {
		return nil, fmt.Errorf("list offers due for recheck: %w", err)
	}
	out := make([]verification.RecheckOfferCandidate, len(rows))
	for i := range rows {
		out[i] = verification.RecheckOfferCandidate{
			OfferID:      rows[i].ID,
			MerchantSlug: rows[i].MerchantSlug,
			Platform:     rows[i].Platform,
			CustomerType: rows[i].CustomerType,
		}
	}
	return out, nil
}

func findAndLockExistingPublicCheckOfferTx(
	ctx context.Context,
	q *catalogsql.Queries,
	merchantID uuid.UUID,
	code string,
) (lockedPublicCheckOffer, bool, error) {
	found, err := q.FindExistingCheckOfferForMerchantCode(ctx, catalogsql.FindExistingCheckOfferForMerchantCodeParams{
		MerchantID: &merchantID,
		Code:       code,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return lockedPublicCheckOffer{}, false, nil
	}
	if err != nil {
		return lockedPublicCheckOffer{}, false, fmt.Errorf("find existing check offer: %w", err)
	}

	locked, err := q.LockOfferVerificationTarget(ctx, found.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return lockedPublicCheckOffer{}, false, nil
	}
	if err != nil {
		return lockedPublicCheckOffer{}, false, fmt.Errorf("lock existing offer for public check: %w", err)
	}
	target := mapOfferVerificationTarget(catalogsql.GetOfferVerificationTargetRow(locked))
	if target.IsPersonal || target.IsOneTime {
		return lockedPublicCheckOffer{}, false, verification.ErrPersonalCodeForbidden
	}
	if target.MerchantArchivedAt != nil {
		return lockedPublicCheckOffer{}, false, verification.ErrNotFound
	}
	if !target.VerificationEnabled {
		return lockedPublicCheckOffer{}, false, verification.ErrVerificationDisabled
	}
	return lockedPublicCheckOffer{
		target:      target,
		isInCatalog: found.IsInCatalog,
	}, true, nil
}

func tryReuseExistingPublicCheckTx(
	ctx context.Context,
	q *catalogsql.Queries,
	existing lockedPublicCheckOffer,
	params verification.ReservePublicCheckParams,
) (verification.ReservePublicCheckResult, bool, error) {
	displayCode := params.Code
	if existing.target.Code != nil && strings.TrimSpace(*existing.target.Code) != "" {
		displayCode = strings.TrimSpace(*existing.target.Code)
	}

	cached, cacheErr := q.FindCachedDecisiveCheck(ctx, catalogsql.FindCachedDecisiveCheckParams{
		PromoCodeID:           existing.target.OfferID,
		RequestedPlatform:     params.Platform,
		RequestedCustomerType: params.CustomerType,
		TermsUpdatedAt:        existing.target.TermsUpdatedAt.UTC(),
		MinFinishedAt:         params.Now.UTC().Add(-params.CacheTTL),
		Now:                   params.Now.UTC(),
	})
	if cacheErr == nil {
		return verification.ReservePublicCheckResult{
			Record:       mapPromoCheckRow(cached),
			Target:       existing.target,
			MerchantID:   params.MerchantID,
			MerchantName: params.MerchantName,
			Code:         displayCode,
			IsInCatalog:  existing.isInCatalog,
			Cached:       true,
		}, true, nil
	}
	if !errors.Is(cacheErr, pgx.ErrNoRows) {
		return verification.ReservePublicCheckResult{}, false, fmt.Errorf("find cached decisive check for public check: %w", cacheErr)
	}

	active, activeErr := q.FindActiveCheckForCoalesce(ctx, catalogsql.FindActiveCheckForCoalesceParams{
		PromoCodeID:           existing.target.OfferID,
		RequestedPlatform:     params.Platform,
		RequestedCustomerType: params.CustomerType,
	})
	if activeErr == nil {
		return verification.ReservePublicCheckResult{
			Record:       mapPromoCheckRow(active),
			Target:       existing.target,
			MerchantID:   params.MerchantID,
			MerchantName: params.MerchantName,
			Code:         displayCode,
			IsInCatalog:  existing.isInCatalog,
			Coalesced:    true,
		}, true, nil
	}
	if !errors.Is(activeErr, pgx.ErrNoRows) {
		return verification.ReservePublicCheckResult{}, false, fmt.Errorf("find active check for public coalesce: %w", activeErr)
	}

	return verification.ReservePublicCheckResult{}, false, nil
}

func createNewPublicCheckTx(
	ctx context.Context,
	q *catalogsql.Queries,
	existing lockedPublicCheckOffer,
	foundExisting bool,
	params verification.ReservePublicCheckParams,
) (verification.ReservePublicCheckResult, error) {
	if err := checkActiveCheckLimitsTx(ctx, q, params); err != nil {
		return verification.ReservePublicCheckResult{}, err
	}

	createdGuestID, guestErr := ensureLazyPublicCheckGuestTx(ctx, q, params, true)
	if guestErr != nil {
		return verification.ReservePublicCheckResult{}, guestErr
	}
	guestSessionID := params.GuestSessionID
	if createdGuestID != nil {
		guestSessionID = createdGuestID
	}

	target, displayCode, isInCatalog, offerErr := resolveOrCreateCheckOfferTx(ctx, q, existing, foundExisting, params, guestSessionID)
	if offerErr != nil {
		return verification.ReservePublicCheckResult{}, offerErr
	}

	inserted, insErr := q.InsertQueuedFarmCheck(ctx, catalogsql.InsertQueuedFarmCheckParams{
		ID:                    params.NewCheckID,
		PromoCodeID:           target.OfferID,
		GuestSessionID:        guestSessionID,
		IdempotencyKey:        params.IdempotencyKey,
		MerchantSlug:          params.MerchantSlug,
		RequestedPlatform:     params.Platform,
		RequestedCustomerType: params.CustomerType,
		Region:                params.Region,
		Priority:              farmclient.PriorityUserRequest,
		Now:                   params.Now.UTC(),
	})
	if insErr != nil {
		if mapped := mapVerificationPostgresError(insErr); mapped != nil {
			return verification.ReservePublicCheckResult{}, mapped
		}
		return verification.ReservePublicCheckResult{}, fmt.Errorf("insert queued public farm check: %w", insErr)
	}

	return verification.ReservePublicCheckResult{
		Record:                mapPromoCheckRow(inserted),
		Target:                target,
		MerchantID:            params.MerchantID,
		MerchantName:          params.MerchantName,
		Code:                  displayCode,
		IsInCatalog:           isInCatalog,
		CreatedGuestSessionID: createdGuestID,
	}, nil
}

func checkActiveCheckLimitsTx(
	ctx context.Context,
	q *catalogsql.Queries,
	params verification.ReservePublicCheckParams,
) error {
	if err := checkGuestCheckLimitsTx(ctx, q, params); err != nil {
		return err
	}

	if params.MaxGlobalActive > 0 {
		if err := q.AcquireGlobalActiveChecksLock(ctx); err != nil {
			return fmt.Errorf("acquire global active checks lock: %w", err)
		}
		globalActive, err := q.CountActiveChecksGlobal(ctx)
		if err != nil {
			return fmt.Errorf("count global active checks: %w", err)
		}
		if globalActive >= params.MaxGlobalActive {
			return &verification.ActiveCheckLimitError{
				Scope:      verification.ActiveCheckLimitScopeGlobal,
				Limit:      params.MaxGlobalActive,
				RetryAfter: verification.DefaultActiveCheckRetryAfter,
			}
		}
	}
	return nil
}

func checkGuestCheckLimitsTx(
	ctx context.Context,
	q *catalogsql.Queries,
	params verification.ReservePublicCheckParams,
) error {
	if params.GuestSessionID == nil || (params.MaxGuestActive <= 0 && params.MaxGuestDaily <= 0) {
		return nil
	}
	if err := q.AcquirePublicCheckGuestLock(ctx, params.GuestSessionID.String()); err != nil {
		return fmt.Errorf("acquire public check guest lock: %w", err)
	}
	if params.MaxGuestActive > 0 {
		guestActive, err := q.CountActiveChecksByGuest(ctx, params.GuestSessionID)
		if err != nil {
			return fmt.Errorf("count active checks for guest: %w", err)
		}
		if guestActive >= params.MaxGuestActive {
			return &verification.ActiveCheckLimitError{
				Scope:      verification.ActiveCheckLimitScopeGuest,
				Limit:      params.MaxGuestActive,
				RetryAfter: verification.DefaultActiveCheckRetryAfter,
			}
		}
	}
	if params.MaxGuestDaily > 0 {
		cutoff := params.Now.UTC().Add(-24 * time.Hour)
		usage, err := q.GetGuestCheckDailyUsage(ctx, catalogsql.GetGuestCheckDailyUsageParams{
			GuestSessionID: params.GuestSessionID,
			Cutoff:         cutoff,
		})
		if err != nil {
			return fmt.Errorf("check guest daily check usage: %w", err)
		}
		if usage.Total >= params.MaxGuestDaily {
			retryAfter := max(time.Second, usage.OldestCreatedAt.UTC().Add(24*time.Hour).Sub(params.Now.UTC()))
			return &verification.ActiveCheckLimitError{
				Scope:      verification.ActiveCheckLimitScopeDaily,
				Limit:      params.MaxGuestDaily,
				RetryAfter: retryAfter,
			}
		}
	}
	return nil
}

func resolveOrCreateCheckOfferTx(
	ctx context.Context,
	q *catalogsql.Queries,
	existing lockedPublicCheckOffer,
	foundExisting bool,
	params verification.ReservePublicCheckParams,
	guestSessionID *uuid.UUID,
) (target verification.OfferTarget, displayCode string, isInCatalog bool, err error) {
	if foundExisting {
		displayCode = params.Code
		if existing.target.Code != nil && strings.TrimSpace(*existing.target.Code) != "" {
			displayCode = strings.TrimSpace(*existing.target.Code)
		}
		return existing.target, displayCode, existing.isInCatalog, nil
	}

	offerPlatform := mapFarmPlatformToOfferPlatform(params.Platform)
	insertedOffer, insOfferErr := q.InsertCheckOnlyOffer(ctx, catalogsql.InsertCheckOnlyOfferParams{
		MerchantID:                &params.MerchantID,
		Code:                      params.Code,
		CustomerType:              params.CustomerType,
		Platform:                  offerPlatform,
		SubmittedByGuestSessionID: guestSessionID,
	})
	if insOfferErr != nil {
		if mapped := mapPostgresError(insOfferErr); mapped != nil {
			return verification.OfferTarget{}, "", false, mapped
		}
		return verification.OfferTarget{}, "", false, fmt.Errorf("insert check_only offer: %w", insOfferErr)
	}
	merchantID := params.MerchantID
	slug := params.MerchantSlug
	code := params.Code
	return verification.OfferTarget{
		OfferID:             insertedOffer.ID,
		MerchantID:          &merchantID,
		MerchantSlug:        &slug,
		OfferType:           "promo_code",
		Code:                &code,
		CustomerType:        params.CustomerType,
		Platform:            offerPlatform,
		TermsUpdatedAt:      insertedOffer.TermsUpdatedAt.UTC(),
		VerificationEnabled: true,
	}, params.Code, false, nil
}

func ensureLazyPublicCheckGuestTx(
	ctx context.Context,
	q *catalogsql.Queries,
	params verification.ReservePublicCheckParams,
	needsFarmSubmit bool,
) (*uuid.UUID, error) {
	needsNewGuest := params.NewGuestSession != nil
	if params.AuthorizeNewCheck != nil && (needsFarmSubmit || needsNewGuest) {
		if authErr := params.AuthorizeNewCheck(ctx, needsFarmSubmit, needsNewGuest); authErr != nil {
			return nil, authErr
		}
	}
	if !needsNewGuest {
		return nil, nil //nolint:nilnil // existing guest session requires no new insert
	}
	sess, err := q.CreateGuestSession(ctx, catalogsql.CreateGuestSessionParams{
		TokenHash: params.NewGuestSession.TokenHash,
		Now:       params.NewGuestSession.Now.UTC(),
		ExpiresAt: params.NewGuestSession.ExpiresAt.UTC(),
	})
	if err != nil {
		return nil, fmt.Errorf("create guest session for public check: %w", err)
	}
	id := sess.ID
	return &id, nil
}

func mapFarmPlatformToOfferPlatform(farmPlatform string) string {
	switch farmPlatform {
	case farmclient.PlatformApp:
		return farmclient.PlatformApp
	default:
		return farmclient.PlatformWeb
	}
}
