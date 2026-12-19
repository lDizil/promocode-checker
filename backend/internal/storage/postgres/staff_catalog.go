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

const offerLifecycleActive = "active"

var _ catalog.AdminCatalogRepository = (*CatalogStore)(nil)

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
		slug, slugErr := resolveMerchantSlugForInsertTx(ctx, q, input)
		if slugErr != nil {
			return slugErr
		}
		id, insertErr := q.InsertMerchant(ctx, catalogsql.InsertMerchantParams{
			Slug:        slug,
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
		if _, linkErr := q.LinkPendingSubmissionsToMerchant(ctx, catalogsql.LinkPendingSubmissionsToMerchantParams{
			MerchantID:   id,
			MerchantName: input.Name,
		}); linkErr != nil {
			return fmt.Errorf("link pending submissions to merchant: %w", linkErr)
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

func resolveMerchantSlugForInsertTx(ctx context.Context, q *catalogsql.Queries, input catalog.CreateMerchantInput) (*string, error) {
	if input.Slug != nil {
		return input.Slug, nil
	}
	base := catalog.DeriveMerchantSlug(input.Name, input.SiteURL)
	if base == "" {
		return nil, nil //nolint:nilnil // merchants whose name/URL cannot produce a slug may leave slug NULL
	}
	exists, err := q.MerchantSlugExists(ctx, base)
	if err != nil {
		return nil, fmt.Errorf("check merchant slug availability: %w", err)
	}
	if !exists {
		return &base, nil
	}
	for range 5 {
		candidate := fmt.Sprintf("%s-%s", base, uuid.NewString()[:8])
		exists, err = q.MerchantSlugExists(ctx, candidate)
		if err != nil {
			return nil, fmt.Errorf("check suffixed merchant slug availability: %w", err)
		}
		if !exists {
			return &candidate, nil
		}
	}
	return nil, nil //nolint:nilnil // fall back to NULL slug if suffix attempts collide
}

type offerSourceIdentity struct {
	SourceAdapter *string
	SourceKey     *string
	ExternalID    *string
	ChangeHash    *string
	RawExcerpt    *string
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
		offerID, insertErr := insertOfferAndHistory(ctx, q, input, nil, nil, sourceSeenAt, offerSourceIdentity{}, "Оффер создан", desc)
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
	sourceIdentity offerSourceIdentity,
	historyTitle, historyDesc string,
) (uuid.UUID, error) {
	params, err := buildInsertOfferParams(input, submittedMerchantName, submittedByGuestID, sourceSeenAt, sourceIdentity)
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
		ChangeHash:  sourceIdentity.ChangeHash,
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
	sourceIdentity offerSourceIdentity,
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
		SourceAdapter:             sourceIdentity.SourceAdapter,
		SourceKey:                 sourceIdentity.SourceKey,
		ExternalID:                sourceIdentity.ExternalID,
		RawExcerpt:                sourceIdentity.RawExcerpt,
		ChangeHash:                sourceIdentity.ChangeHash,
		AdAdvertiser:              advertiser,
		AdInn:                     inn,
		AdErid:                    erid,
		IsPersonal:                input.IsPersonal,
		IsOneTime:                 input.IsOneTime,
		Lifecycle:                 offerLifecycleActive,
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

		if (input.Status == catalog.CheckStatusApplied || input.Status == catalog.CheckStatusRejected) &&
			!checkedAt.Before(locked.TermsUpdatedAt.UTC()) {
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
	historyRows, err := q.ListOfferHistoryByOfferIDs(ctx, []uuid.UUID{offerID})
	if err != nil {
		return catalog.Offer{}, fmt.Errorf("load offer history: %w", err)
	}

	pubRow, err := q.GetOffer(ctx, offerID)
	if err == nil {
		return mapOffer(pubRow, historyRows), nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return catalog.Offer{}, fmt.Errorf("load published offer: %w", err)
	}

	hiddenRow, err := q.GetHiddenOfferForAdmin(ctx, offerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return catalog.Offer{}, catalog.ErrNotFound
	}
	if err != nil {
		return catalog.Offer{}, fmt.Errorf("load hidden admin offer: %w", err)
	}
	return mapHiddenOfferForAdmin(hiddenRow, historyRows), nil
}

func mapHiddenOfferForAdmin(row catalogsql.GetHiddenOfferForAdminRow, historyRows []catalogsql.OfferHistory) catalog.Offer {
	return buildOfferFromCore(
		offerCoreRow{
			ID:                  row.ID,
			MerchantID:          row.MerchantID,
			MerchantName:        row.MerchantName,
			MerchantSiteURL:     row.MerchantSiteURL,
			MerchantLogoURL:     row.MerchantLogoURL,
			OfferType:           row.OfferType,
			Title:               row.Title,
			DescriptionShort:    row.DescriptionShort,
			MechanicText:        row.MechanicText,
			Code:                row.Code,
			Category:            row.Category,
			BenefitKind:         row.BenefitKind,
			BenefitValue:        optionalNonEmpty(row.BenefitValue),
			Currency:            row.Currency,
			BenefitDurationDays: row.BenefitDurationDays,
			BenefitLabel:        row.BenefitLabel,
			CustomerType:        row.CustomerType,
			Platform:            row.Platform,
			MinOrderMinor:       row.MinOrderMinor,
			MinOrderCurrency:    row.MinOrderCurrency,
			IncludeProducts:     row.IncludeProducts,
			ExcludeProducts:     row.ExcludeProducts,
			StackableWith:       row.StackableWith,
			RegionAllow:         row.RegionAllow,
			RegionDeny:          row.RegionDeny,
			Requirements:        row.Requirements,
			Audience:            row.Audience,
			AvailableInRf:       row.AvailableInRf,
			AvailabilityReason:  row.AvailabilityReason,
			ValidFrom:           row.ValidFrom,
			ValidUntil:          row.ValidUntil,
			EndedAt:             row.EndedAt,
			ClockStart:          row.ClockStart,
			AfterEnd:            row.AfterEnd,
			Gotchas:             row.Gotchas,
			Eligibility:         row.Eligibility,
			HowToGet:            row.HowToGet,
			SourceKind:          row.SourceKind,
			SourceName:          row.SourceName,
			SourceURL:           row.SourceURL,
			SourceSeenAt:        row.SourceSeenAt,
			TargetURL:           row.TargetURL,
			AdAdvertiser:        row.AdAdvertiser,
			AdInn:               row.AdInn,
			AdErid:              row.AdErid,
			VerificationEnabled: row.VerificationEnabled,
			EffectiveLifecycle:  row.EffectiveLifecycle,
			ChangedNote:         row.ChangedNote,
		},
		catalog.OfferVerification{},
		[]catalog.FailReasonStat{},
		historyRows,
	)
}
