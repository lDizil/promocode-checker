package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/storage/postgres/catalogsql"
)

var _ catalog.SubmissionRepository = (*CatalogStore)(nil)

func (s *CatalogStore) FindDuplicateOffer(ctx context.Context, query catalog.DuplicateOfferQuery) (catalog.DuplicateCheckResult, error) {
	if query.MerchantID != nil {
		row, err := s.queries.FindDuplicateOfferByMerchantID(ctx, catalogsql.FindDuplicateOfferByMerchantIDParams{
			MerchantID: *query.MerchantID,
			Code:       query.Code,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return catalog.DuplicateCheckResult{}, catalog.ErrNotFound
		}
		if err != nil {
			return catalog.DuplicateCheckResult{}, fmt.Errorf("find duplicate offer by merchant ID: %w", err)
		}
		return mapDuplicateOfferResult(row.ID, row.MerchantID, row.Code, row.VerificationScore, row.EffectiveLastCheckedAt), nil
	}

	row, err := s.queries.FindDuplicateOfferByMerchantName(ctx, catalogsql.FindDuplicateOfferByMerchantNameParams{
		MerchantName: query.MerchantName,
		Code:         query.Code,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return catalog.DuplicateCheckResult{}, catalog.ErrNotFound
	}
	if err != nil {
		return catalog.DuplicateCheckResult{}, fmt.Errorf("find duplicate offer by merchant name: %w", err)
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

		offerID, offerErr := insertOfferAndHistory(ctx, q, createCmd, &locked.SubmittedMerchantName, locked.GuestSessionID, &locked.CreatedAt, "Оффер опубликован", "Промокод опубликован после модерации")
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

		subRow, getErr := q.GetAdminSubmission(ctx, id)
		if getErr != nil {
			return fmt.Errorf("reload published submission: %w", getErr)
		}
		offer, loadErr := loadOfferForAdmin(ctx, q, offerID)
		if loadErr != nil {
			return loadErr
		}
		result = catalog.PublishSubmissionResult{
			Submission: mapAdminSubmission(subRow),
			Offer:      offer,
		}
		return nil
	})
	if err != nil {
		return catalog.PublishSubmissionResult{}, err
	}
	return result, nil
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
	return catalog.CreateOfferInput{
		MerchantID:        merchantID,
		OfferType:         input.OfferType,
		Code:              &code,
		Category:          input.Category,
		Benefit:           input.Benefit,
		Conditions:        cond,
		ValidFrom:         input.ValidFrom.Value,
		ValidUntil:        validUntil,
		SourceKind:        &sourceKind,
		SourceURL:         sourceURL,
		IsPersonal:        input.IsPersonal,
		IsOneTime:         input.IsOneTime,
		PublicationStatus: catalog.PublicationStatusPublished,
		OfferDetails:      input.OfferDetails,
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
		rub := "RUB"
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

		row, getErr := q.GetAdminSubmission(ctx, id)
		if getErr != nil {
			return fmt.Errorf("reload rejected submission: %w", getErr)
		}
		updated = mapAdminSubmission(row)
		return nil
	})
	if err != nil {
		return catalog.Submission{}, err
	}
	return updated, nil
}

func (s *CatalogStore) CreateAdminMerchant(ctx context.Context, input catalog.CreateMerchantInput) (catalog.AdminMerchant, error) {
	var faqJSON []byte
	if len(input.FAQ) > 0 {
		type faqRow struct {
			Question string `json:"question"`
			Answer   string `json:"answer"`
		}
		rows := make([]faqRow, len(input.FAQ))
		for i, item := range input.FAQ {
			rows[i] = faqRow{Question: item.Question, Answer: item.Answer}
		}
		var err error
		faqJSON, err = json.Marshal(rows)
		if err != nil {
			return catalog.AdminMerchant{}, fmt.Errorf("marshal merchant faq: %w", err)
		}
	}

	var created catalog.AdminMerchant
	err := s.withTx(ctx, func(q *catalogsql.Queries) error {
		id, insertErr := q.InsertMerchant(ctx, catalogsql.InsertMerchantParams{
			Name:        input.Name,
			SiteURL:     input.SiteURL,
			Description: input.Description,
			Category:    input.Category,
			LogoURL:     input.LogoURL,
			Featured:    input.Featured,
			HowToApply:  input.HowToApply,
			Faq:         faqJSON,
		})
		if insertErr != nil {
			if mapped := mapPostgresError(insertErr); mapped != nil {
				return mapped
			}
			return fmt.Errorf("insert merchant: %w", insertErr)
		}
		if !input.Visible {
			if flagErr := q.UpsertMerchantVisibilityFlag(ctx, catalogsql.UpsertMerchantVisibilityFlagParams{
				ID:      &id,
				Visible: false,
			}); flagErr != nil {
				return fmt.Errorf("set new merchant visibility flag: %w", flagErr)
			}
		}
		if !input.VerificationEnabled {
			if flagErr := q.UpsertMerchantVerificationFlag(ctx, catalogsql.UpsertMerchantVerificationFlagParams{
				ID:      &id,
				Enabled: false,
			}); flagErr != nil {
				return fmt.Errorf("set new merchant verification flag: %w", flagErr)
			}
		}
		row, getErr := q.GetAdminMerchant(ctx, id)
		if getErr != nil {
			return fmt.Errorf("load created admin merchant: %w", getErr)
		}
		created = mapAdminMerchant(row)
		return nil
	})
	if err != nil {
		return catalog.AdminMerchant{}, err
	}
	return created, nil
}

func (s *CatalogStore) CreateAdminOffer(ctx context.Context, input catalog.CreateOfferInput) (catalog.Offer, error) {
	var created catalog.Offer
	err := s.withTx(ctx, func(q *catalogsql.Queries) error {
		if mErr := lockActiveMerchant(ctx, q, input.MerchantID, "create offer"); mErr != nil {
			return mErr
		}
		desc := "Оффер добавлен в каталог"
		if input.PublicationStatus != catalog.PublicationStatusPublished {
			desc = "Оффер добавлен на проверку"
		}
		var sourceSeenAt *time.Time
		if input.SourceKind != nil || input.SourceURL != nil {
			now := time.Now().UTC()
			sourceSeenAt = &now
		}
		offerID, insertErr := insertOfferAndHistory(ctx, q, input, nil, nil, sourceSeenAt, "Оффер создан", desc)
		if insertErr != nil {
			return insertErr
		}
		var loadErr error
		created, loadErr = loadOfferForAdmin(ctx, q, offerID)
		return loadErr
	})
	if err != nil {
		return catalog.Offer{}, err
	}
	return created, nil
}

func insertOfferAndHistory(
	ctx context.Context,
	q *catalogsql.Queries,
	input catalog.CreateOfferInput,
	submittedMerchantName *string,
	submittedByGuestID *uuid.UUID,
	sourceSeenAt *time.Time,
	historyTitle, historyDesc string,
) (uuid.UUID, error) {
	params, err := buildInsertOfferParams(input, submittedMerchantName, submittedByGuestID, sourceSeenAt)
	if err != nil {
		return uuid.Nil, err
	}
	offerID, err := q.InsertOffer(ctx, params)
	if err != nil {
		if mapped := mapPostgresError(err); mapped != nil {
			return uuid.Nil, mapped
		}
		return uuid.Nil, fmt.Errorf("insert offer: %w", err)
	}

	newValuesJSON, err := json.Marshal(buildCreatedOfferHistoryValues(input))
	if err != nil {
		return uuid.Nil, fmt.Errorf("marshal created offer history: %w", err)
	}
	if err := q.InsertOfferHistory(ctx, catalogsql.InsertOfferHistoryParams{
		OfferID:     offerID,
		EventType:   "created",
		Title:       historyTitle,
		Description: &historyDesc,
		NewValues:   newValuesJSON,
	}); err != nil {
		return uuid.Nil, fmt.Errorf("insert created offer history: %w", err)
	}
	return offerID, nil
}

func buildInsertOfferParams(
	input catalog.CreateOfferInput,
	submittedMerchantName *string,
	submittedByGuestID *uuid.UUID,
	sourceSeenAt *time.Time,
) (catalogsql.InsertOfferParams, error) {
	var benefitValue pgtype.Numeric
	if input.Benefit.Value != nil {
		if err := benefitValue.Scan(*input.Benefit.Value); err != nil {
			return catalogsql.InsertOfferParams{}, fmt.Errorf("%w: invalid numeric benefit value", catalog.ErrInvalidInput)
		}
	}

	eligibilityJSON, howToGetJSON, err := marshalOfferJSONFields(input.Eligibility, input.HowToGet)
	if err != nil {
		return catalogsql.InsertOfferParams{}, err
	}

	var stackable []string
	if input.Conditions.StackableWith != nil {
		stackable = *input.Conditions.StackableWith
	}

	var advertiser, inn, erid *string
	if input.AdMarking != nil {
		advertiser = &input.AdMarking.Advertiser
		inn = &input.AdMarking.INN
		erid = &input.AdMarking.ERID
	}

	benefitKind := input.Benefit.Kind
	category := input.Category
	return catalogsql.InsertOfferParams{
		MerchantID:                &input.MerchantID,
		SubmittedMerchantName:     submittedMerchantName,
		OfferType:                 input.OfferType,
		Title:                     input.Title,
		DescriptionShort:          input.DescriptionShort,
		MechanicText:              input.MechanicText,
		Code:                      input.Code,
		Category:                  &category,
		BenefitKind:               &benefitKind,
		BenefitValue:              benefitValue,
		Currency:                  input.Benefit.Currency,
		BenefitDurationDays:       input.Benefit.DurationDays,
		BenefitLabel:              input.Benefit.Label,
		ValidFrom:                 input.ValidFrom,
		ValidUntil:                input.ValidUntil,
		CustomerType:              input.Conditions.CustomerType,
		Platform:                  input.Conditions.Platform,
		MinOrderMinor:             input.Conditions.MinOrderMinor,
		MinOrderCurrency:          input.Conditions.MinOrderCurrency,
		IncludeProducts:           input.Conditions.IncludeProducts,
		ExcludeProducts:           input.Conditions.ExcludeProducts,
		StackableWith:             stackable,
		RegionAllow:               input.Conditions.RegionAllow,
		RegionDeny:                input.Conditions.RegionDeny,
		Requirements:              input.Conditions.Requirements,
		Audience:                  input.Conditions.Audience,
		AvailableInRf:             input.AvailableInRF,
		AvailabilityReason:        input.AvailabilityReason,
		ClockStart:                input.ClockStart,
		AfterEnd:                  input.AfterEnd,
		Gotchas:                   input.Gotchas,
		Eligibility:               eligibilityJSON,
		HowToGet:                  howToGetJSON,
		TargetURL:                 input.TargetURL,
		SourceKind:                input.SourceKind,
		SourceName:                input.SourceName,
		SourceURL:                 input.SourceURL,
		SourceSeenAt:              sourceSeenAt,
		AdAdvertiser:              advertiser,
		AdInn:                     inn,
		AdErid:                    erid,
		IsPersonal:                input.IsPersonal,
		IsOneTime:                 input.IsOneTime,
		Lifecycle:                 "active",
		PublicationStatus:         input.PublicationStatus,
		SubmittedByGuestSessionID: submittedByGuestID,
	}, nil
}

func marshalOfferJSONFields(eligibility *catalog.OfferEligibility, howToGet []catalog.OfferHowToGetStep) (eligibilityJSON, howToGetJSON []byte, err error) {
	if eligibility != nil {
		eligibilityJSON, err = json.Marshal(struct {
			Region           string  `json:"region"`
			AccountType      string  `json:"account_type"`
			AccountRule      string  `json:"account_rule"`
			Duration         string  `json:"duration"`
			RequirementsNote *string `json:"requirements_note"`
		}{
			Region:           eligibility.Region,
			AccountType:      eligibility.AccountType,
			AccountRule:      eligibility.AccountRule,
			Duration:         eligibility.Duration,
			RequirementsNote: eligibility.RequirementsNote,
		})
		if err != nil {
			return nil, nil, fmt.Errorf("marshal eligibility: %w", err)
		}
	}
	if len(howToGet) > 0 {
		type stepRow struct {
			Title       string  `json:"title"`
			Description *string `json:"description"`
		}
		rows := make([]stepRow, len(howToGet))
		for i, step := range howToGet {
			rows[i] = stepRow{Title: step.Title, Description: step.Description}
		}
		howToGetJSON, err = json.Marshal(rows)
		if err != nil {
			return nil, nil, fmt.Errorf("marshal how_to_get: %w", err)
		}
	}
	return eligibilityJSON, howToGetJSON, nil
}

type historyBenefitPayload struct {
	Kind         string  `json:"kind"`
	Value        *string `json:"value"`
	Currency     *string `json:"currency"`
	DurationDays *int32  `json:"duration_days"`
	Label        *string `json:"label"`
}

type historyConditionsPayload struct {
	CustomerType     string  `json:"customer_type"`
	Platform         string  `json:"platform"`
	MinOrderMinor    *int64  `json:"min_order_minor"`
	MinOrderCurrency *string `json:"min_order_currency"`
}

func buildCreatedOfferHistoryValues(input catalog.CreateOfferInput) map[string]any {
	vals := map[string]any{
		"offer_type":         input.OfferType,
		"category":           input.Category,
		"publication_status": input.PublicationStatus,
		"benefit": historyBenefitPayload{
			Kind:         input.Benefit.Kind,
			Value:        input.Benefit.Value,
			Currency:     input.Benefit.Currency,
			DurationDays: input.Benefit.DurationDays,
			Label:        input.Benefit.Label,
		},
		"conditions": historyConditionsPayload{
			CustomerType:     input.Conditions.CustomerType,
			Platform:         input.Conditions.Platform,
			MinOrderMinor:    input.Conditions.MinOrderMinor,
			MinOrderCurrency: input.Conditions.MinOrderCurrency,
		},
	}
	if input.Code != nil {
		vals["code"] = *input.Code
	}
	return vals
}

func (s *CatalogStore) RecordManualCheck(ctx context.Context, offerID uuid.UUID, input catalog.ManualCheckInput) (catalog.ManualCheckResult, error) {
	resultJSON, historyJSON, err := marshalManualCheckPayloads(input)
	if err != nil {
		return catalog.ManualCheckResult{}, err
	}

	var result catalog.ManualCheckResult
	err = s.withTx(ctx, func(q *catalogsql.Queries) error {
		locked, lockErr := q.LockAnyOfferForUpdate(ctx, offerID)
		if errors.Is(lockErr, pgx.ErrNoRows) {
			return catalog.ErrNotFound
		}
		if lockErr != nil {
			return fmt.Errorf("lock offer for manual check: %w", lockErr)
		}

		inserted, insertErr := q.InsertManualPromoCheck(ctx, catalogsql.InsertManualPromoCheckParams{
			PromoCodeID:    offerID,
			Status:         input.Status,
			Result:         resultJSON,
			CheckedAt:      input.CheckedAt,
			TermsUpdatedAt: locked.TermsUpdatedAt,
		})
		if insertErr != nil {
			if mapped := mapPostgresError(insertErr); mapped != nil {
				return mapped
			}
			return fmt.Errorf("insert manual promo check: %w", insertErr)
		}
		if inserted.FinishedAt == nil {
			return errors.New("manual promo check missing finished_at")
		}
		checkedAt := inserted.FinishedAt.UTC()

		if input.Status == catalog.CheckStatusApplied || input.Status == catalog.CheckStatusRejected {
			if updateErr := q.UpdateOfferLastChecked(ctx, catalogsql.UpdateOfferLastCheckedParams{
				ID:        offerID,
				CheckedAt: checkedAt,
			}); updateErr != nil {
				return fmt.Errorf("update offer last_checked_at: %w", updateErr)
			}
		}

		if histErr := q.InsertOfferHistory(ctx, catalogsql.InsertOfferHistoryParams{
			OfferID:     offerID,
			EventType:   "verified",
			OccurredAt:  &checkedAt,
			Title:       manualCheckHistoryTitle(input.Status),
			Description: manualCheckHistoryDescription(input),
			NewValues:   historyJSON,
		}); histErr != nil {
			return fmt.Errorf("insert manual check history: %w", histErr)
		}

		customerType := input.CustomerType
		platform := input.Platform
		result = catalog.ManualCheckResult{
			ID:        inserted.ID,
			OfferID:   offerID,
			Method:    inserted.Method,
			Status:    inserted.Status,
			CheckedAt: checkedAt,
			Context: catalog.CheckContext{
				CustomerType: &customerType,
				Platform:     &platform,
			},
			Discount:         input.Discount,
			MinOrderMinor:    input.MinOrderMinor,
			MinOrderCurrency: input.MinOrderCurrency,
			ConditionsNote:   input.ConditionsNote,
			ReasonCode:       input.ReasonCode,
			Note:             input.Note,
		}
		return nil
	})
	if err != nil {
		return catalog.ManualCheckResult{}, err
	}
	return result, nil
}

type manualCheckContextPayload struct {
	CustomerType string `json:"customer_type"`
	Platform     string `json:"platform"`
}

type manualCheckConditionsPayload struct {
	MinOrderMinor    *int64  `json:"min_order_minor"`
	MinOrderCurrency *string `json:"min_order_currency"`
	Note             *string `json:"note"`
}

type manualCheckResultPayload struct {
	Context    manualCheckContextPayload     `json:"context"`
	Discount   *historyBenefitPayload        `json:"discount,omitempty"`
	Conditions *manualCheckConditionsPayload `json:"conditions,omitempty"`
	ReasonCode *string                       `json:"reason_code,omitempty"`
	Note       *string                       `json:"note,omitempty"`
}

type manualCheckHistoryPayload struct {
	Method     string                        `json:"method"`
	Status     string                        `json:"status"`
	Context    manualCheckContextPayload     `json:"context"`
	Discount   *historyBenefitPayload        `json:"discount,omitempty"`
	Conditions *manualCheckConditionsPayload `json:"conditions,omitempty"`
}

func marshalManualCheckPayloads(input catalog.ManualCheckInput) (resultJSON, historyJSON []byte, err error) {
	ctxPayload := manualCheckContextPayload{
		CustomerType: input.CustomerType,
		Platform:     input.Platform,
	}
	fullResult := manualCheckResultPayload{
		Context:    ctxPayload,
		ReasonCode: input.ReasonCode,
		Note:       input.Note,
	}
	publicValues := manualCheckHistoryPayload{
		Method:  "manual",
		Status:  input.Status,
		Context: ctxPayload,
	}
	if input.Discount != nil {
		discountPayload := &historyBenefitPayload{
			Kind:         input.Discount.Kind,
			Value:        input.Discount.Value,
			Currency:     input.Discount.Currency,
			DurationDays: input.Discount.DurationDays,
			Label:        input.Discount.Label,
		}
		fullResult.Discount = discountPayload
		publicValues.Discount = discountPayload
	}
	if input.MinOrderMinor != nil || input.ConditionsNote != nil {
		condPayload := &manualCheckConditionsPayload{
			MinOrderMinor:    input.MinOrderMinor,
			MinOrderCurrency: input.MinOrderCurrency,
			Note:             input.ConditionsNote,
		}
		fullResult.Conditions = condPayload
		publicValues.Conditions = condPayload
	}

	resultJSON, err = json.Marshal(fullResult)
	if err != nil {
		return nil, nil, fmt.Errorf("marshal manual check result: %w", err)
	}
	historyJSON, err = json.Marshal(publicValues)
	if err != nil {
		return nil, nil, fmt.Errorf("marshal manual check history: %w", err)
	}
	return resultJSON, historyJSON, nil
}

func manualCheckHistoryTitle(status string) string {
	switch status {
	case catalog.CheckStatusApplied:
		return "Ручная проверка: применился"
	case catalog.CheckStatusRejected:
		return "Ручная проверка: отклонён"
	default:
		return "Ручная проверка: не удалось проверить"
	}
}

func manualCheckHistoryDescription(input catalog.ManualCheckInput) *string {
	if input.Note != nil {
		return input.Note
	}
	return input.ConditionsNote
}

func loadOfferForAdmin(ctx context.Context, q *catalogsql.Queries, offerID uuid.UUID) (catalog.Offer, error) {
	row, err := q.GetOfferForAdmin(ctx, offerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return catalog.Offer{}, catalog.ErrNotFound
	}
	if err != nil {
		return catalog.Offer{}, fmt.Errorf("load offer: %w", err)
	}
	historyRows, err := q.ListOfferHistoryByOfferIDs(ctx, []uuid.UUID{offerID})
	if err != nil {
		return catalog.Offer{}, fmt.Errorf("load offer history: %w", err)
	}
	return mapOffer(adminOfferAsPublicOffer(row), historyRows), nil
}

func adminOfferAsPublicOffer(row catalogsql.GetOfferForAdminRow) catalogsql.PublicOffer {
	effLastChecked := row.LastCheckedAt
	effVerifMethod := optionalNonEmpty(row.VerificationMethod)
	if row.CheckFinishedAt != nil && (row.LastCheckedAt == nil || !row.CheckFinishedAt.Before(*row.LastCheckedAt)) {
		effLastChecked = row.CheckFinishedAt
		effVerifMethod = optionalNonEmpty(row.CheckMethod)
	}

	return catalogsql.PublicOffer{
		ID:                          row.ID,
		MerchantID:                  row.MerchantID,
		MerchantName:                row.MerchantName,
		MerchantSiteURL:             row.MerchantSiteURL,
		MerchantLogoURL:             row.MerchantLogoURL,
		OfferType:                   row.OfferType,
		Title:                       row.Title,
		DescriptionShort:            row.DescriptionShort,
		MechanicText:                row.MechanicText,
		Code:                        row.Code,
		Category:                    row.Category,
		BenefitKind:                 row.BenefitKind,
		BenefitValue:                optionalNonEmpty(row.BenefitValue),
		Currency:                    row.Currency,
		BenefitDurationDays:         row.BenefitDurationDays,
		BenefitLabel:                row.BenefitLabel,
		CustomerType:                row.CustomerType,
		Platform:                    row.Platform,
		MinOrderMinor:               row.MinOrderMinor,
		MinOrderCurrency:            row.MinOrderCurrency,
		IncludeProducts:             row.IncludeProducts,
		ExcludeProducts:             row.ExcludeProducts,
		StackableWith:               row.StackableWith,
		RegionAllow:                 row.RegionAllow,
		RegionDeny:                  row.RegionDeny,
		Requirements:                row.Requirements,
		Audience:                    row.Audience,
		AvailableInRf:               row.AvailableInRf,
		AvailabilityReason:          row.AvailabilityReason,
		ValidFrom:                   row.ValidFrom,
		ValidUntil:                  row.ValidUntil,
		EndedAt:                     row.EndedAt,
		ClockStart:                  row.ClockStart,
		AfterEnd:                    row.AfterEnd,
		Gotchas:                     row.Gotchas,
		Eligibility:                 row.Eligibility,
		HowToGet:                    row.HowToGet,
		SourceKind:                  row.SourceKind,
		SourceName:                  row.SourceName,
		SourceURL:                   row.SourceURL,
		SourceSeenAt:                row.SourceSeenAt,
		TargetURL:                   row.TargetURL,
		AdAdvertiser:                row.AdAdvertiser,
		AdInn:                       row.AdInn,
		AdErid:                      row.AdErid,
		VerificationScore:           row.VerificationScore,
		Success7d:                   row.Success7d,
		Fail7d:                      row.Fail7d,
		FailReasons:                 row.FailReasons,
		EffectiveLastCheckedAt:      effLastChecked,
		EffectiveVerificationMethod: effVerifMethod,
		CheckStatus:                 optionalNonEmpty(row.CheckStatus),
		CheckCustomerType:           optionalNonEmpty(row.CheckCustomerType),
		CheckPlatform:               optionalNonEmpty(row.CheckPlatform),
		VerificationEnabled:         row.VerificationEnabled,
		EffectiveLifecycle:          row.EffectiveLifecycle,
		ChangedNote:                 row.ChangedNote,
	}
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

	selfChecked := "no"
	if row.SelfChecked {
		selfChecked = "yes"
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
		SelfChecked:         selfChecked,
		NotPersonal:         row.NotPersonal,
		IsPersonalSuspected: row.IsPersonalSuspected,
		PersonalFlagReason:  row.PersonalFlagReason,
		RejectionReason:     row.RejectionReason,
		PromoCodeID:         row.PromoCodeID,
		ModeratedAt:         utcTime(row.ModeratedAt),
		CreatedAt:           row.CreatedAt.UTC(),
	}
}
