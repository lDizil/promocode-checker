package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/storage/postgres/catalogsql"
)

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
	applyURL := selectApplyURL(row.TargetURL, row.MerchantSiteURL)
	audience := row.Audience
	if len(audience) == 0 {
		audience = []string{"individual"}
	}
	var availability *catalog.OfferAvailability
	if row.AvailableInRf != nil {
		availability = &catalog.OfferAvailability{Status: *row.AvailableInRf, Reason: row.AvailabilityReason}
	}
	var adMarking *catalog.AdMarking
	if row.AdAdvertiser != nil && row.AdInn != nil && row.AdErid != nil {
		adMarking = &catalog.AdMarking{Advertiser: *row.AdAdvertiser, INN: *row.AdInn, ERID: *row.AdErid}
	}

	return catalog.Offer{
		ID:         row.ID,
		Type:       row.OfferType,
		MerchantID: row.MerchantID,
		Merchant: catalog.OfferMerchant{
			ID:      row.MerchantID,
			Slug:    row.MerchantID.String(),
			Name:    row.MerchantName,
			SiteURL: safeHTTPURL(row.MerchantSiteURL),
			LogoURL: safeMediaURL(row.MerchantLogoURL),
		},
		Title:               resolveHiddenOfferTitle(row),
		DescriptionShort:    row.DescriptionShort,
		MechanicText:        row.MechanicText,
		Code:                row.Code,
		Category:            catalog.CategoryTitle(row.Category),
		CategorySlug:        row.Category,
		Value:               hiddenOfferValue(row),
		Conditions:          hiddenOfferConditions(row),
		Availability:        availability,
		StartsAt:            utcTime(row.ValidFrom),
		ExpiresAt:           utcTime(row.ValidUntil),
		EndedAt:             utcTime(row.EndedAt),
		ClockStart:          row.ClockStart,
		AfterEnd:            row.AfterEnd,
		Gotchas:             nonNilStrings(row.Gotchas),
		Eligibility:         parseEligibility(row.Eligibility),
		HowToGet:            parseHowToGet(row.HowToGet),
		FailReasons:         []catalog.FailReasonStat{},
		Audience:            audience,
		Source:              hiddenOfferSource(row),
		ApplyURL:            applyURL,
		TargetURL:           applyURL,
		AdMarking:           adMarking,
		VerificationEnabled: row.MerchantActive,
		Lifecycle:           row.Lifecycle,
		ChangedNote:         row.ChangedNote,
		History:             mapOfferHistory(historyRows),
	}
}

func resolveHiddenOfferTitle(row catalogsql.GetHiddenOfferForAdminRow) string {
	if row.Title != nil && strings.TrimSpace(*row.Title) != "" {
		return *row.Title
	}
	if row.Code != nil && *row.Code != "" {
		return fmt.Sprintf("Промокод %s для %s", *row.Code, row.MerchantName)
	}
	return "Предложение " + row.MerchantName
}

func hiddenOfferValue(row catalogsql.GetHiddenOfferForAdminRow) catalog.OfferValue {
	benefitValue := optionalNonEmpty(row.BenefitValue)
	var amount float64
	if benefitValue != nil {
		if parsed, err := strconv.ParseFloat(*benefitValue, 64); err == nil {
			amount = parsed
		}
	}
	return catalog.OfferValue{
		Kind:         row.BenefitKind,
		Amount:       amount,
		Value:        benefitValue,
		Currency:     row.Currency,
		DurationDays: row.BenefitDurationDays,
		Label:        row.BenefitLabel,
	}
}

func hiddenOfferConditions(row catalogsql.GetHiddenOfferForAdminRow) catalog.OfferConditions {
	return buildOfferConditions(offerConditionsInput{
		CustomerType:     row.CustomerType,
		Platform:         row.Platform,
		MinOrderMinor:    row.MinOrderMinor,
		MinOrderCurrency: row.MinOrderCurrency,
		IncludeProducts:  row.IncludeProducts,
		ExcludeProducts:  row.ExcludeProducts,
		StackableWith:    row.StackableWith,
		RegionAllow:      row.RegionAllow,
		RegionDeny:       row.RegionDeny,
		Requirements:     row.Requirements,
	})
}

func hiddenOfferSource(row catalogsql.GetHiddenOfferForAdminRow) *catalog.OfferSource {
	if row.SourceKind == nil {
		return nil
	}
	sourceName := row.SourceName
	if sourceName == nil && row.SourceURL != nil {
		sourceName = hostOf(*row.SourceURL)
	}
	return &catalog.OfferSource{Kind: *row.SourceKind, Name: sourceName, URL: row.SourceURL, SeenAt: utcTime(row.SourceSeenAt)}
}
