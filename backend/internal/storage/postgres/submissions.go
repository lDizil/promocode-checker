package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/storage/postgres/catalogsql"
)

var _ catalog.SubmissionRepository = (*CatalogStore)(nil)

func (s *CatalogStore) FindDuplicateOffer(ctx context.Context, query catalog.DuplicateOfferQuery) (catalog.DuplicateCheckResult, error) {
	var (
		row catalogsql.FindDuplicateOfferByMerchantIDRow
		err error
	)
	if query.MerchantID != nil {
		row, err = s.queries.FindDuplicateOfferByMerchantID(ctx, catalogsql.FindDuplicateOfferByMerchantIDParams{
			MerchantID: *query.MerchantID,
			Code:       query.Code,
		})
	} else {
		var byName catalogsql.FindDuplicateOfferByMerchantNameRow
		byName, err = s.queries.FindDuplicateOfferByMerchantName(ctx, catalogsql.FindDuplicateOfferByMerchantNameParams{
			MerchantName: query.MerchantName,
			Code:         query.Code,
		})
		row = catalogsql.FindDuplicateOfferByMerchantIDRow(byName)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return catalog.DuplicateCheckResult{}, catalog.ErrNotFound
	}
	if err != nil {
		return catalog.DuplicateCheckResult{}, fmt.Errorf("find duplicate offer: %w", err)
	}
	return mapDuplicateOfferResult(row.ID, row.MerchantID, row.Code, row.VerificationScore, row.EffectiveLastCheckedAt), nil
}

func mapDuplicateOfferResult(
	id, merchantID uuid.UUID,
	code *string,
	score *int32,
	lastCheckedAt *time.Time,
) catalog.DuplicateCheckResult {
	var codeStr string
	if code != nil {
		codeStr = *code
	}
	return catalog.DuplicateCheckResult{
		Duplicate: &catalog.DuplicateOffer{
			ID:            id,
			MerchantSlug:  merchantID.String(),
			Code:          codeStr,
			Score:         score,
			LastCheckedAt: utcTime(lastCheckedAt),
		},
	}
}

func (s *CatalogStore) CreateSubmission(ctx context.Context, cmd catalog.CreateSubmissionCommand) (catalog.Submission, error) {
	var created catalog.Submission
	err := s.withTx(ctx, func(q *catalogsql.Queries) error {
		if cmd.Input.MerchantID != nil {
			if stateErr := ensureSubmissionMerchantPublic(ctx, q, *cmd.Input.MerchantID); stateErr != nil {
				return stateErr
			}
		}

		if lockErr := q.AcquirePendingSubmissionLock(ctx); lockErr != nil {
			return fmt.Errorf("acquire pending submissions lock: %w", lockErr)
		}
		pendingCount, countErr := q.CountPendingSubmissions(ctx)
		if countErr != nil {
			return fmt.Errorf("count pending submissions: %w", countErr)
		}
		if pendingCount >= catalog.MaxPendingSubmissions {
			return catalog.ErrSubmissionQueueFull
		}

		guestSessionID, guestErr := resolveOrCreateSubmissionGuestSession(ctx, q, cmd)
		if guestErr != nil {
			return guestErr
		}

		id, insertErr := q.InsertPromoSubmission(ctx, catalogsql.InsertPromoSubmissionParams{
			GuestSessionID:        &guestSessionID,
			MerchantID:            cmd.Input.MerchantID,
			SubmittedMerchantName: cmd.Input.MerchantName,
			Code:                  cmd.Input.Code,
			BenefitNote:           cmd.Input.BenefitNote,
			FirstOrderOnly:        cmd.Input.FirstOrderOnly,
			MinOrderMinor:         cmd.Input.MinOrderMinor,
			CategoriesNote:        cmd.Input.CategoriesNote,
			AppOnly:               cmd.Input.AppOnly,
			ExpiresAt:             cmd.Input.ExpiresAt,
			SourceKind:            cmd.Input.SourceKind,
			SourceURL:             cmd.Input.SourceURL,
			SelfChecked:           cmd.Input.SelfChecked,
			NotPersonal:           cmd.Input.NotPersonal,
			IsPersonalSuspected:   cmd.Input.IsPersonalSuspected,
			PersonalFlagReason:    cmd.Input.PersonalFlagReason,
		})
		if insertErr != nil {
			if mapped := mapPostgresError(insertErr); mapped != nil {
				return mapped
			}
			return fmt.Errorf("insert promo submission: %w", insertErr)
		}

		row, getErr := q.GetAdminSubmission(ctx, id)
		if getErr != nil {
			return fmt.Errorf("load created submission: %w", getErr)
		}
		created = mapAdminSubmission(row)
		return nil
	})
	if err != nil {
		return catalog.Submission{}, err
	}
	return created, nil
}

func ensureSubmissionMerchantPublic(ctx context.Context, q *catalogsql.Queries, merchantID uuid.UUID) error {
	state, err := q.GetMerchantStateForSubmission(ctx, merchantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return catalog.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("check merchant for submission: %w", err)
	}
	if state.ArchivedAt != nil {
		return catalog.ErrMerchantArchived
	}
	if !state.PubliclyVisible {
		return catalog.ErrNotFound
	}
	return nil
}

func resolveOrCreateSubmissionGuestSession(
	ctx context.Context,
	q *catalogsql.Queries,
	cmd catalog.CreateSubmissionCommand,
) (uuid.UUID, error) {
	if cmd.NewGuestSession != nil {
		if cmd.AuthorizeNewGuest != nil {
			if authErr := cmd.AuthorizeNewGuest(ctx); authErr != nil {
				return uuid.Nil, authErr
			}
		}
		sess, err := q.CreateGuestSession(ctx, catalogsql.CreateGuestSessionParams{
			TokenHash: cmd.NewGuestSession.TokenHash,
			Now:       cmd.NewGuestSession.Now.UTC(),
			ExpiresAt: cmd.NewGuestSession.ExpiresAt.UTC(),
		})
		if err != nil {
			return uuid.Nil, fmt.Errorf("create guest session for submission: %w", err)
		}
		return sess.ID, nil
	}
	if cmd.GuestSessionID == nil {
		return uuid.Nil, errors.New("guest session ID or new guest session parameters required")
	}

	cutoff := cmd.Now.UTC().Add(-24 * time.Hour)
	usage, err := q.GetGuestSubmissionDailyUsage(ctx, catalogsql.GetGuestSubmissionDailyUsageParams{
		GuestSessionID: cmd.GuestSessionID,
		Cutoff:         cutoff,
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("check guest daily submission usage: %w", err)
	}
	if usage.Total >= catalog.MaxDailyGuestSubmissions {
		retryAfter := max(time.Second, usage.OldestCreatedAt.UTC().Add(24*time.Hour).Sub(cmd.Now.UTC()))
		return uuid.Nil, &catalog.QuotaExceededError{RetryAfter: retryAfter}
	}
	return *cmd.GuestSessionID, nil
}

func (s *CatalogStore) ListAdminSubmissions(
	ctx context.Context,
	filter catalog.AdminSubmissionFilter,
) ([]catalog.Submission, int64, error) {
	var (
		items []catalog.Submission
		total int64
	)
	err := s.withTx(ctx, func(q *catalogsql.Queries) error {
		var txErr error
		total, txErr = q.CountAdminSubmissions(ctx, catalogsql.CountAdminSubmissionsParams{
			Status:            filter.Status,
			MerchantID:        filter.MerchantID,
			PersonalSuspected: filter.PersonalSuspected,
			Search:            filter.Query,
		})
		if txErr != nil {
			return fmt.Errorf("count admin submissions: %w", txErr)
		}
		if total == 0 {
			items = []catalog.Submission{}
			return nil
		}

		rows, txErr := q.ListAdminSubmissions(ctx, catalogsql.ListAdminSubmissionsParams{
			Status:            filter.Status,
			MerchantID:        filter.MerchantID,
			PersonalSuspected: filter.PersonalSuspected,
			Search:            filter.Query,
			PageOffset:        int64(filter.Page.Offset),
			PageSize:          int64(filter.Page.Limit),
		})
		if txErr != nil {
			return fmt.Errorf("list admin submissions: %w", txErr)
		}
		items = make([]catalog.Submission, len(rows))
		for i := range rows {
			items[i] = mapAdminSubmission(catalogsql.GetAdminSubmissionRow(rows[i]))
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (s *CatalogStore) GetAdminSubmission(ctx context.Context, id uuid.UUID) (catalog.Submission, error) {
	row, err := s.queries.GetAdminSubmission(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return catalog.Submission{}, catalog.ErrNotFound
	}
	if err != nil {
		return catalog.Submission{}, fmt.Errorf("get admin submission: %w", err)
	}
	return mapAdminSubmission(row), nil
}

func (s *CatalogStore) PublishSubmission(
	ctx context.Context,
	id uuid.UUID,
	input catalog.PublishSubmissionInput,
	actor catalog.ModerationActor,
) (catalog.PublishSubmissionResult, error) {
	var result catalog.PublishSubmissionResult
	sub, err := s.moderatePendingSubmission(ctx, id, func(q *catalogsql.Queries, locked catalogsql.LockSubmissionForUpdateRow) error {
		targetMerchantID, resolveErr := resolvePublishMerchantID(input.MerchantID, locked.MerchantID)
		if resolveErr != nil {
			return resolveErr
		}
		if mErr := lockActiveMerchant(ctx, q, targetMerchantID, "publish submission"); mErr != nil {
			return mErr
		}

		createCmd := buildCreateOfferFromSubmission(locked, targetMerchantID, input)
		if createCmd.ValidFrom != nil && createCmd.ValidUntil != nil && createCmd.ValidUntil.Before(*createCmd.ValidFrom) {
			return catalog.ErrInvalidValidityPeriod
		}

		sourceSeenAt := &locked.CreatedAt
		if locked.SourceSeenAt != nil {
			sourceSeenAt = locked.SourceSeenAt
		}
		var sourceIdentity offerSourceIdentity
		historyDesc := "Промокод опубликован после модерации"
		if locked.SourceAdapter != nil {
			sourceIdentity = offerSourceIdentity{
				SourceAdapter: locked.SourceAdapter,
				SourceKey:     locked.SourceKey,
				ExternalID:    locked.ExternalID,
				ChangeHash:    locked.ChangeHash,
				RawExcerpt:    locked.RawExcerpt,
			}
			historyDesc = "Промокод из открытого источника опубликован после модерации"
		}

		offerID, offerErr := insertOfferAndHistory(ctx, q, createCmd, &locked.SubmittedMerchantName, locked.GuestSessionID, sourceSeenAt, sourceIdentity, "Оффер опубликован", historyDesc)
		if offerErr != nil {
			return offerErr
		}

		rows, markErr := q.MarkSubmissionPublished(ctx, catalogsql.MarkSubmissionPublishedParams{
			ID:                 id,
			MerchantID:         &targetMerchantID,
			PromoCodeID:        &offerID,
			ModeratedByUserID:  actor.UserID,
			ModeratedBySubject: optionalNonEmpty(actor.Subject),
		})
		if markErr != nil {
			return fmt.Errorf("mark submission published: %w", markErr)
		}
		if rows == 0 {
			return catalog.ErrSubmissionAlreadyModerated
		}

		offer, loadErr := loadOfferForAdmin(ctx, q, offerID)
		if loadErr != nil {
			return loadErr
		}
		result.Offer = offer
		return nil
	})
	if err != nil {
		return catalog.PublishSubmissionResult{}, err
	}
	result.Submission = sub
	return result, nil
}

func (s *CatalogStore) moderatePendingSubmission(
	ctx context.Context,
	id uuid.UUID,
	fn func(*catalogsql.Queries, catalogsql.LockSubmissionForUpdateRow) error,
) (catalog.Submission, error) {
	var updated catalog.Submission
	err := s.withTx(ctx, func(q *catalogsql.Queries) error {
		locked, lockErr := q.LockSubmissionForUpdate(ctx, id)
		if errors.Is(lockErr, pgx.ErrNoRows) {
			return catalog.ErrNotFound
		}
		if lockErr != nil {
			return fmt.Errorf("lock submission: %w", lockErr)
		}
		if locked.Status != catalog.SubmissionStatusPending {
			return catalog.ErrSubmissionAlreadyModerated
		}
		if err := fn(q, locked); err != nil {
			return err
		}
		row, getErr := q.GetAdminSubmission(ctx, id)
		if getErr != nil {
			return fmt.Errorf("reload moderated submission: %w", getErr)
		}
		updated = mapAdminSubmission(row)
		return nil
	})
	if err != nil {
		return catalog.Submission{}, err
	}
	return updated, nil
}

func resolvePublishMerchantID(overrideID, submissionMerchantID *uuid.UUID) (uuid.UUID, error) {
	if overrideID != nil {
		return *overrideID, nil
	}
	if submissionMerchantID != nil {
		return *submissionMerchantID, nil
	}
	return uuid.Nil, fmt.Errorf("%w: merchant_id is required to publish submission", catalog.ErrInvalidInput)
}

func buildCreateOfferFromSubmission(
	sub catalogsql.LockSubmissionForUpdateRow,
	merchantID uuid.UUID,
	input catalog.PublishSubmissionInput,
) catalog.CreateOfferInput {
	code := sub.Code
	if input.Code != nil {
		code = *input.Code
	}
	validUntil := sub.ExpiresAt
	if input.ValidUntil.Set {
		validUntil = input.ValidUntil.Value
	}
	sourceURL := sub.SourceURL
	if input.SourceURL.Set {
		sourceURL = input.SourceURL.Value
	}

	cond := buildDefaultSubmissionConditions(sub)
	if input.Conditions != nil {
		cond = *input.Conditions
	}

	sourceKind := "user_submission"
	if sub.IngestSourceKind != nil && *sub.IngestSourceKind != "" {
		sourceKind = *sub.IngestSourceKind
	}
	details := input.OfferDetails
	if details.SourceName == nil && sub.IngestSourceName != nil {
		details.SourceName = sub.IngestSourceName
	}
	return catalog.CreateOfferInput{
		MerchantID: merchantID,
		OfferCoreInput: catalog.OfferCoreInput{
			OfferType:  input.OfferType,
			Code:       &code,
			Category:   input.Category,
			Benefit:    input.Benefit,
			IsPersonal: input.IsPersonal,
			IsOneTime:  input.IsOneTime,
		},
		Conditions:        cond,
		ValidFrom:         input.ValidFrom.Value,
		ValidUntil:        validUntil,
		SourceKind:        &sourceKind,
		SourceURL:         sourceURL,
		PublicationStatus: catalog.PublicationStatusPublished,
		OfferDetails:      details,
	}
}

func buildDefaultSubmissionConditions(sub catalogsql.LockSubmissionForUpdateRow) catalog.OfferConditionsInput {
	customerType := "all"
	if sub.FirstOrderOnly {
		customerType = "new"
	}
	platform := "both"
	if sub.AppOnly {
		platform = "app"
	}
	var minOrderCurrency *string
	if sub.MinOrderMinor != nil {
		rub := currencyRUB
		minOrderCurrency = &rub
	}
	return catalog.OfferConditionsInput{
		CustomerType:     customerType,
		Platform:         platform,
		MinOrderMinor:    sub.MinOrderMinor,
		MinOrderCurrency: minOrderCurrency,
	}
}

func (s *CatalogStore) RejectSubmission(
	ctx context.Context,
	id uuid.UUID,
	reason string,
	actor catalog.ModerationActor,
) (catalog.Submission, error) {
	return s.moderatePendingSubmission(ctx, id, func(q *catalogsql.Queries, _ catalogsql.LockSubmissionForUpdateRow) error {
		rows, markErr := q.MarkSubmissionRejected(ctx, catalogsql.MarkSubmissionRejectedParams{
			ID:                 id,
			RejectionReason:    &reason,
			ModeratedByUserID:  actor.UserID,
			ModeratedBySubject: optionalNonEmpty(actor.Subject),
		})
		if markErr != nil {
			if mapped := mapPostgresError(markErr); mapped != nil {
				return mapped
			}
			return fmt.Errorf("mark submission rejected: %w", markErr)
		}
		if rows == 0 {
			return catalog.ErrSubmissionAlreadyModerated
		}
		return nil
	})
}

func mapAdminSubmission(row catalogsql.GetAdminSubmissionRow) catalog.Submission {
	var (
		merchantSlug *string
		merchantName *string
	)
	if row.MerchantID != nil {
		slug := row.MerchantID.String()
		merchantSlug = &slug
		if row.MerchantName != "" {
			name := row.MerchantName
			merchantName = &name
		}
	}

	var minOrder *float64
	if row.MinOrderMinor != nil {
		major := float64(*row.MinOrderMinor) / 100
		minOrder = &major
	}

	return catalog.Submission{
		ID:                  row.ID,
		Status:              row.Status,
		MerchantID:          row.MerchantID,
		MerchantSlug:        merchantSlug,
		SubmittedMerchant:   row.SubmittedMerchantName,
		MerchantName:        merchantName,
		Code:                row.Code,
		Value:               row.BenefitNote,
		FirstOrderOnly:      row.FirstOrderOnly,
		MinOrder:            minOrder,
		MinOrderMinor:       row.MinOrderMinor,
		CategoriesNote:      row.CategoriesNote,
		AppOnly:             row.AppOnly,
		ExpiresAt:           utcTime(row.ExpiresAt),
		SourceKind:          row.SourceKind,
		SourceURL:           row.SourceURL,
		SelfChecked:         row.SelfChecked,
		NotPersonal:         row.NotPersonal,
		IsPersonalSuspected: row.IsPersonalSuspected,
		PersonalFlagReason:  row.PersonalFlagReason,
		RejectionReason:     row.RejectionReason,
		PromoCodeID:         row.PromoCodeID,
		ModeratedAt:         utcTime(row.ModeratedAt),
		CreatedAt:           row.CreatedAt.UTC(),
	}
}
