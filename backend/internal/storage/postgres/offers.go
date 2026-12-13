package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/storage/postgres/catalogsql"
)

const (
	historyFieldKind     = "kind"
	historyFieldValue    = "value"
	historyFieldCurrency = "currency"
	recentJustNowWindow  = 2 * time.Hour
	recentJustNowLimit   = 4
	recentEarlierLimit   = 6
	recentQueryLimit     = 20
	searchMerchantLimit  = 20
	suggestMerchantLim   = 4
)

var (
	_ catalog.OfferRepository      = (*CatalogStore)(nil)
	_ catalog.OfferWriteRepository = (*CatalogStore)(nil)
)

var (
	zeroDecimalCurrencies  = []string{"BIF", "CLP", "DJF", "GNF", "ISK", "JPY", "KMF", "KRW", "PYG", "RWF", "UGX", "VND", "VUV", "XAF", "XOF", "XPF"}
	threeDecimalCurrencies = []string{"BHD", "IQD", "JOD", "KWD", "LYD", "OMR", "TND"}
)

func (s *CatalogStore) ListMerchantsFiltered(ctx context.Context, filter catalog.MerchantFilter) ([]catalog.Merchant, error) {
	rows, err := s.queries.ListMerchantsFiltered(ctx, catalogsql.ListMerchantsFilteredParams{
		Category:   filter.Category,
		Featured:   filter.Featured,
		Search:     filter.Query,
		PageOffset: int64(filter.Page.Offset),
		PageSize:   int64(filter.Page.Limit),
	})
	if err != nil {
		return nil, fmt.Errorf("list filtered merchants: %w", err)
	}

	merchants := make([]catalog.Merchant, 0, len(rows))
	for _, row := range rows {
		merchants = append(merchants, mapMerchant(catalogsql.PublicMerchant(row)))
	}
	return merchants, nil
}

func (s *CatalogStore) GetMerchantProfile(ctx context.Context, id uuid.UUID) (catalog.MerchantProfile, error) {
	row, err := s.queries.GetMerchantProfile(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return catalog.MerchantProfile{}, catalog.ErrNotFound
	}
	if err != nil {
		return catalog.MerchantProfile{}, fmt.Errorf("get merchant profile: %w", err)
	}

	var faq []catalog.MerchantFAQItem
	if len(row.Faq) > 0 {
		_ = json.Unmarshal(row.Faq, &faq)
	}
	if faq == nil {
		faq = []catalog.MerchantFAQItem{}
	}
	howToApply := nonNilStrings(row.HowToApply)

	lastWorking := row.LastWorkingCheckedAt
	if lastWorking == nil {
		lastWorking = row.LastWorkingEndedAt
	}

	return catalog.MerchantProfile{
		MerchantSummary: catalog.MerchantSummary{
			ID:                  row.ID,
			Slug:                row.ID.String(),
			Name:                row.Name,
			SiteURL:             safeHTTPURL(row.SiteURL),
			LogoURL:             safeMediaURL(row.LogoURL),
			Category:            catalog.CategoryTitle(row.CategorySlug),
			CategorySlug:        row.CategorySlug,
			OfferCount:          row.OfferCount,
			Featured:            row.Featured,
			VerificationEnabled: row.VerificationEnabled,
		},
		Description:       row.Description,
		UpdatedAt:         utcTime(row.UpdatedAt),
		HowToApply:        howToApply,
		FAQ:               faq,
		LastWorkingCodeAt: utcTime(lastWorking),
	}, nil
}

func (s *CatalogStore) ListOffers(ctx context.Context, filter catalog.OfferFilter) ([]catalog.Offer, int64, error) {
	listParams, countParams := buildOfferQueryParams(filter)

	total, err := s.queries.CountOffers(ctx, countParams)
	if err != nil {
		return nil, 0, fmt.Errorf("count offers: %w", err)
	}
	if total == 0 {
		return []catalog.Offer{}, 0, nil
	}

	rows, err := s.queries.ListOffers(ctx, listParams)
	if err != nil {
		return nil, 0, fmt.Errorf("list offers: %w", err)
	}
	offers, err := s.hydrateOffers(ctx, rows)
	if err != nil {
		return nil, 0, err
	}
	return offers, total, nil
}

func (s *CatalogStore) GetOffer(ctx context.Context, id uuid.UUID) (catalog.Offer, error) {
	row, err := s.queries.GetOffer(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return catalog.Offer{}, catalog.ErrNotFound
	}
	if err != nil {
		return catalog.Offer{}, fmt.Errorf("get offer: %w", err)
	}
	historyRows, err := s.queries.ListOfferHistoryByOfferIDs(ctx, []uuid.UUID{id})
	if err != nil {
		return catalog.Offer{}, fmt.Errorf("get offer history: %w", err)
	}
	return mapOffer(row, historyRows), nil
}

func (s *CatalogStore) GetRecentOffers(ctx context.Context) (catalog.RecentOffersResult, error) {
	stats, err := s.queries.GetRecentOffersStats(ctx)
	if err != nil {
		return catalog.RecentOffersResult{}, fmt.Errorf("get recent offers stats: %w", err)
	}
	rows, err := s.queries.ListRecentOffers(ctx, recentQueryLimit)
	if err != nil {
		return catalog.RecentOffersResult{}, fmt.Errorf("list recent offers: %w", err)
	}
	offers, err := s.hydrateOffers(ctx, rows)
	if err != nil {
		return catalog.RecentOffersResult{}, err
	}

	now := time.Now().UTC()
	justNow := make([]catalog.Offer, 0, recentJustNowLimit)
	earlier := make([]catalog.Offer, 0, recentEarlierLimit)
	for i := range offers {
		checkedAt := offers[i].Verification.LastCheckedAt
		withinTwoHours := checkedAt != nil && now.Sub(*checkedAt) <= recentJustNowWindow
		if withinTwoHours && len(justNow) < recentJustNowLimit {
			justNow = append(justNow, offers[i])
		} else if len(earlier) < recentEarlierLimit {
			earlier = append(earlier, offers[i])
		}
	}

	return catalog.RecentOffersResult{
		VerifiedToday:  stats.VerifiedToday,
		MerchantsCount: stats.MerchantsCount,
		JustNow:        justNow,
		EarlierToday:   earlier,
	}, nil
}

func (s *CatalogStore) SearchCatalog(ctx context.Context, filter catalog.OfferFilter) (merchants []catalog.MerchantSummary, merchantsTotal int64, offers []catalog.Offer, offersTotal int64, err error) {
	merchantsTotal, err = s.queries.CountSearchPublicMerchants(ctx, catalogsql.CountSearchPublicMerchantsParams{
		Search:            filter.Query,
		MatchedCategories: filter.MatchedCategories,
	})
	if err != nil {
		return nil, 0, nil, 0, fmt.Errorf("count search merchants: %w", err)
	}

	merchantRows, err := s.queries.SearchPublicMerchants(ctx, catalogsql.SearchPublicMerchantsParams{
		Search:            filter.Query,
		MatchedCategories: filter.MatchedCategories,
		PageSize:          searchMerchantLimit,
	})
	if err != nil {
		return nil, 0, nil, 0, fmt.Errorf("search merchants: %w", err)
	}
	merchants = make([]catalog.MerchantSummary, 0, len(merchantRows))
	for _, row := range merchantRows {
		merchants = append(merchants, mapMerchantSummary(row))
	}

	offers, offersTotal, err = s.ListOffers(ctx, filter)
	if err != nil {
		return nil, 0, nil, 0, err
	}
	return merchants, merchantsTotal, offers, offersTotal, nil
}

func (s *CatalogStore) SuggestCatalog(ctx context.Context, query string, matchedCategories []string) (catalog.SuggestCatalogData, error) {
	merchantRows, err := s.queries.SearchPublicMerchants(ctx, catalogsql.SearchPublicMerchantsParams{
		Search:            query,
		MatchedCategories: matchedCategories,
		PageSize:          suggestMerchantLim,
	})
	if err != nil {
		return catalog.SuggestCatalogData{}, fmt.Errorf("suggest merchants: %w", err)
	}
	merchants := make([]catalog.MerchantSummary, 0, len(merchantRows))
	for _, row := range merchantRows {
		merchants = append(merchants, mapMerchantSummary(row))
	}

	catRows, err := s.queries.ListCategoryOfferCounts(ctx)
	if err != nil {
		return catalog.SuggestCatalogData{}, fmt.Errorf("suggest category counts: %w", err)
	}
	catCounts := make(map[string]int64, len(catRows))
	for _, row := range catRows {
		catCounts[row.Category] = row.OfferCount
	}

	_, countParams := buildOfferQueryParams(catalog.OfferFilter{
		Query:             query,
		MatchedCategories: matchedCategories,
		IncludeEnded:      false,
	})
	offersTotal, err := s.queries.CountOffers(ctx, countParams)
	if err != nil {
		return catalog.SuggestCatalogData{}, fmt.Errorf("suggest offer count: %w", err)
	}

	var merchantNames []catalog.MerchantNameID
	if len(merchants) == 0 && len(matchedCategories) == 0 && offersTotal == 0 {
		nameRows, nameErr := s.queries.ListPublicMerchantNames(ctx)
		if nameErr != nil {
			return catalog.SuggestCatalogData{}, fmt.Errorf("list merchant names for typo suggestion: %w", nameErr)
		}
		merchantNames = make([]catalog.MerchantNameID, 0, len(nameRows))
		for _, r := range nameRows {
			merchantNames = append(merchantNames, catalog.MerchantNameID{ID: r.ID, Name: r.Name})
		}
	}

	return catalog.SuggestCatalogData{
		Merchants:      merchants,
		CategoryCounts: catCounts,
		OffersTotal:    offersTotal,
		MerchantNames:  merchantNames,
	}, nil
}

func (s *CatalogStore) UpdateOffer(ctx context.Context, id uuid.UUID, patch catalog.OfferPatch) error {
	return s.withTx(ctx, func(q *catalogsql.Queries) error {
		prev, err := q.LockOfferForUpdate(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return catalog.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("lock offer: %w", err)
		}
		if prev.MerchantID != nil {
			if lockErr := lockActiveMerchant(ctx, q, *prev.MerchantID, "update offer"); lockErr != nil {
				return lockErr
			}
		}

		params, err := buildUpdateOfferParams(id, patch)
		if err != nil {
			return err
		}
		updated, err := q.UpdateOffer(ctx, params)
		if err != nil {
			if mapped := mapPostgresError(err); mapped != nil {
				return mapped
			}
			return fmt.Errorf("update offer: %w", err)
		}
		return recordOfferPatchHistory(ctx, q, prev, patch, updated)
	})
}

func (s *CatalogStore) HideOffer(ctx context.Context, id uuid.UUID) error {
	return s.HidePromoCode(ctx, id)
}

func (s *CatalogStore) hydrateOffers(ctx context.Context, rows []catalogsql.PublicOffer) ([]catalog.Offer, error) {
	if len(rows) == 0 {
		return []catalog.Offer{}, nil
	}
	ids := make([]uuid.UUID, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID
	}
	historyRows, err := s.queries.ListOfferHistoryByOfferIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("list offer history: %w", err)
	}
	byOffer := make(map[uuid.UUID][]catalogsql.OfferHistory, len(ids))
	for i := range historyRows {
		h := historyRows[i]
		byOffer[h.OfferID] = append(byOffer[h.OfferID], h)
	}

	offers := make([]catalog.Offer, len(rows))
	for i := range rows {
		offers[i] = mapOffer(rows[i], byOffer[rows[i].ID])
	}
	return offers, nil
}

func buildOfferQueryParams(filter catalog.OfferFilter) (catalogsql.ListOffersParams, catalogsql.CountOffersParams) {
	sortKey := filter.Sort
	if sortKey == "" {
		sortKey = "reliable"
	}
	list := catalogsql.ListOffersParams{
		MerchantID:        filter.MerchantID,
		OfferTypes:        nilIfEmptySlice(filter.OfferTypes),
		Kind:              filter.Kind,
		Category:          filter.Category,
		CustomerType:      filter.CustomerType,
		MinOrderMax:       filter.MinOrderMax,
		AvailableInRf:     filter.AvailableInRF,
		NoCard:            filter.NoCard,
		NoForeignCard:     filter.NoForeignCard,
		NoKyc:             filter.NoKYC,
		NoPhone:           filter.NoPhone,
		Forever:           filter.Forever,
		ReliableOnly:      filter.ReliableOnly,
		Audiences:         nilIfEmptySlice(filter.Audiences),
		Lifecycles:        nilIfEmptySlice(filter.Lifecycles),
		IncludeEnded:      filter.IncludeEnded,
		Search:            filter.Query,
		MatchedCategories: nilIfEmptySlice(filter.MatchedCategories),
		Sort:              sortKey,
		PageOffset:        int64(filter.Page.Offset),
		PageSize:          int64(filter.Page.Limit),
	}
	count := catalogsql.CountOffersParams{
		MerchantID:        list.MerchantID,
		OfferTypes:        list.OfferTypes,
		Kind:              list.Kind,
		Category:          list.Category,
		CustomerType:      list.CustomerType,
		MinOrderMax:       list.MinOrderMax,
		AvailableInRf:     list.AvailableInRf,
		NoCard:            list.NoCard,
		NoForeignCard:     list.NoForeignCard,
		NoKyc:             list.NoKyc,
		NoPhone:           list.NoPhone,
		Forever:           list.Forever,
		ReliableOnly:      list.ReliableOnly,
		Audiences:         list.Audiences,
		Lifecycles:        list.Lifecycles,
		IncludeEnded:      list.IncludeEnded,
		Search:            list.Search,
		MatchedCategories: list.MatchedCategories,
	}
	return list, count
}

func buildUpdateOfferParams(id uuid.UUID, patch catalog.OfferPatch) (catalogsql.UpdateOfferParams, error) {
	params := catalogsql.UpdateOfferParams{
		ID:                  id,
		SetTitle:            patch.Title.Set,
		Title:               patch.Title.Value,
		SetDescriptionShort: patch.DescriptionShort.Set,
		DescriptionShort:    patch.DescriptionShort.Value,
		SetMechanicText:     patch.MechanicText.Set,
		MechanicText:        patch.MechanicText.Value,
		SetStartsAt:         patch.StartsAt.Set,
		ValidFrom:           patch.StartsAt.Value,
		SetExpiresAt:        patch.ExpiresAt.Set,
		ValidUntil:          patch.ExpiresAt.Value,
		SetEndedAt:          patch.EndedAt.Set,
		EndedAt:             patch.EndedAt.Value,
		SetClockStart:       patch.ClockStart.Set,
		ClockStart:          patch.ClockStart.Value,
		SetAfterEnd:         patch.AfterEnd.Set,
		AfterEnd:            patch.AfterEnd.Value,
		SetGotchas:          patch.Gotchas.Set,
		Gotchas:             patch.Gotchas.Value,
		SetAudience:         patch.Audience.Set,
		Audience:            patch.Audience.Value,
		SetTargetURL:        patch.TargetURL.Set,
		TargetURL:           patch.TargetURL.Value,
		SetChangedNote:      patch.ChangedNote.Set,
		ChangedNote:         patch.ChangedNote.Value,
		SetChangeHash:       patch.ChangeHash.Set,
		ChangeHash:          patch.ChangeHash.Value,
	}
	if err := applyOfferValuePatch(&params, patch.Value); err != nil {
		return catalogsql.UpdateOfferParams{}, err
	}
	applyOfferConditionsPatch(&params, patch.Conditions)
	applyOfferMetaPatch(&params, patch)
	return params, nil
}

func applyOfferValuePatch(params *catalogsql.UpdateOfferParams, v *catalog.OfferValuePatch) error {
	if v == nil {
		return nil
	}
	params.SetValue = true
	params.BenefitKind = v.Kind
	params.Currency = v.Currency.Value
	params.BenefitDurationDays = v.DurationDays.Value
	params.BenefitLabel = v.Label.Value
	if v.Value.Value != nil {
		if err := params.BenefitValue.Scan(*v.Value.Value); err != nil {
			return fmt.Errorf("%w: invalid numeric benefit value", catalog.ErrInvalidInput)
		}
	}
	return nil
}

func applyOfferConditionsPatch(params *catalogsql.UpdateOfferParams, c *catalog.OfferConditionsPatch) {
	if c == nil {
		return
	}
	params.SetConditions = true
	params.CustomerType = c.CustomerType
	params.Platform = c.Platform
	params.MinOrderMinor = c.MinOrderMinor.Value
	params.MinOrderCurrency = c.MinOrderCurrency.Value
	params.IncludeProducts = c.IncludeProducts
	params.ExcludeProducts = c.ExcludeProducts
	if c.StackableWith.Set {
		params.StackableWith = c.StackableWith.Value
	}
	params.RegionAllow = c.RegionAllow
	params.RegionDeny = c.RegionDeny
	params.Requirements = c.Requirements
}

func applyOfferMetaPatch(params *catalogsql.UpdateOfferParams, patch catalog.OfferPatch) {
	if patch.Availability.Set {
		params.SetAvailability = true
		if patch.Availability.Value != nil {
			params.AvailableInRf = &patch.Availability.Value.Status
			params.AvailabilityReason = patch.Availability.Value.Reason.Value
		}
	}
	if patch.Source.Set {
		params.SetSource = true
		if patch.Source.Value != nil {
			params.SourceKind = &patch.Source.Value.Kind
			params.SourceName = patch.Source.Value.Name.Value
			params.SourceURL = patch.Source.Value.URL.Value
			params.SourceSeenAt = patch.Source.Value.SeenAt.Value
		}
	}
	if patch.AdMarking.Set {
		params.SetAdMarking = true
		if patch.AdMarking.Value != nil {
			params.AdAdvertiser = &patch.AdMarking.Value.Advertiser
			params.AdInn = &patch.AdMarking.Value.INN
			params.AdErid = &patch.AdMarking.Value.ERID
		}
	}
	if patch.Lifecycle != nil {
		params.SetLifecycle = true
		params.Lifecycle = *patch.Lifecycle
	}
}

func recordOfferPatchHistory(
	ctx context.Context,
	q *catalogsql.Queries,
	prev catalogsql.LockOfferForUpdateRow,
	patch catalog.OfferPatch,
	updated catalogsql.UpdateOfferRow,
) error {
	termsChanged := updated.TermsUpdatedAt.After(prev.TermsUpdatedAt)
	lifecycleChanged := updated.Lifecycle != prev.Lifecycle
	if !termsChanged && !lifecycleChanged && patch.HistoryTitle == nil {
		return nil
	}

	eventType, title := resolveHistoryEvent(prev.Lifecycle, updated.Lifecycle, termsChanged, patch.HistoryTitle)
	oldMap := map[string]any{}
	newMap := map[string]any{}
	if lifecycleChanged {
		oldMap["lifecycle"] = prev.Lifecycle
		newMap["lifecycle"] = updated.Lifecycle
	}
	if patch.Value != nil {
		oldMap[historyFieldValue] = map[string]any{historyFieldKind: prev.BenefitKind, historyFieldValue: optionalNonEmpty(prev.BenefitValue), historyFieldCurrency: prev.Currency}
		newMap[historyFieldValue] = map[string]any{historyFieldKind: patch.Value.Kind, historyFieldValue: patch.Value.Value.Value, historyFieldCurrency: patch.Value.Currency.Value}
	}
	if patch.Conditions != nil {
		oldMap["customer_type"] = prev.CustomerType
		newMap["customer_type"] = patch.Conditions.CustomerType
		oldMap["min_order_minor"] = prev.MinOrderMinor
		newMap["min_order_minor"] = patch.Conditions.MinOrderMinor.Value
	}
	if patch.Availability.Set {
		oldMap["available_in_rf"] = prev.AvailableInRf
		var newStatus *string
		if patch.Availability.Value != nil {
			newStatus = &patch.Availability.Value.Status
		}
		newMap["available_in_rf"] = newStatus
	}

	oldJSON, newJSON, err := marshalHistoryDiff(oldMap, newMap)
	if err != nil {
		return err
	}
	var desc *string
	if patch.HistoryDescription.Set {
		desc = patch.HistoryDescription.Value
	} else if patch.ChangedNote.Set {
		desc = patch.ChangedNote.Value
	}
	return q.InsertOfferHistory(ctx, catalogsql.InsertOfferHistoryParams{
		OfferID:     prev.ID,
		EventType:   eventType,
		Title:       title,
		Description: desc,
		OldValues:   oldJSON,
		NewValues:   newJSON,
		ChangeHash:  patch.ChangeHash.Value,
	})
}

func resolveHistoryEvent(prevLifecycle, newLifecycle string, termsChanged bool, customTitle *string) (eventType, title string) {
	switch {
	case newLifecycle != prevLifecycle && newLifecycle == "ended":
		eventType = "ended"
		title = "Оффер завершён"
	case newLifecycle != prevLifecycle && newLifecycle == "expired":
		eventType = "expired"
		title = "Срок действия истёк"
	case newLifecycle != prevLifecycle && (prevLifecycle == "ended" || prevLifecycle == "expired"):
		eventType = "reactivated"
		title = "Оффер возобновлён"
	case termsChanged:
		eventType = "terms_changed"
		title = "Обновлены условия оффера"
	default:
		eventType = "terms_changed"
		title = "Запись истории"
	}
	if customTitle != nil {
		title = *customTitle
	}
	return eventType, title
}

func mapMerchantSummary(row catalogsql.SearchPublicMerchantsRow) catalog.MerchantSummary {
	return catalog.MerchantSummary{
		ID:                  row.ID,
		Slug:                row.ID.String(),
		Name:                row.Name,
		SiteURL:             safeHTTPURL(row.SiteURL),
		LogoURL:             safeMediaURL(row.LogoURL),
		Category:            catalog.CategoryTitle(row.CategorySlug),
		CategorySlug:        row.CategorySlug,
		OfferCount:          row.OfferCount,
		Featured:            row.Featured,
		VerificationEnabled: row.VerificationEnabled,
	}
}

func mapOffer(row catalogsql.PublicOffer, historyRows []catalogsql.OfferHistory) catalog.Offer {
	applyURL := ""
	if row.TargetURL != nil {
		applyURL = safeHTTPURL(*row.TargetURL)
	}
	if applyURL == "" {
		applyURL = safeHTTPURL(row.MerchantSiteURL)
	}

	offer := catalog.Offer{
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
		Title:               resolveOfferTitle(row),
		DescriptionShort:    row.DescriptionShort,
		MechanicText:        row.MechanicText,
		Code:                row.Code,
		Category:            catalog.CategoryTitle(row.Category),
		CategorySlug:        row.Category,
		Value:               mapOfferValue(row),
		Conditions:          mapOfferConditions(row),
		Availability:        mapOfferAvailability(row),
		StartsAt:            utcTime(row.ValidFrom),
		ExpiresAt:           utcTime(row.ValidUntil),
		EndedAt:             utcTime(row.EndedAt),
		ClockStart:          row.ClockStart,
		AfterEnd:            row.AfterEnd,
		Gotchas:             nonNilStrings(row.Gotchas),
		Audience:            resolveAudience(row.Audience),
		Source:              mapOfferSource(row),
		ApplyURL:            applyURL,
		TargetURL:           applyURL,
		AdMarking:           mapAdMarking(row),
		Verification:        mapOfferVerification(row),
		VerificationEnabled: row.VerificationEnabled,
		Lifecycle:           row.EffectiveLifecycle,
		ChangedNote:         row.ChangedNote,
		History:             mapOfferHistory(historyRows),
	}
	return offer
}

func resolveOfferTitle(row catalogsql.PublicOffer) string {
	if row.Title != nil && strings.TrimSpace(*row.Title) != "" {
		return *row.Title
	}
	if row.BenefitKind == "free_shipping" {
		return "Бесплатная доставка"
	}
	if row.Code != nil && *row.Code != "" {
		return "Промокод " + *row.Code
	}
	return row.OfferType
}

func mapOfferValue(row catalogsql.PublicOffer) catalog.OfferValue {
	if row.BenefitKind == "free_shipping" {
		label := "Бесплатная доставка"
		if row.BenefitLabel != nil {
			label = *row.BenefitLabel
		}
		return catalog.OfferValue{
			Kind:         "fixed",
			Amount:       0,
			DurationDays: row.BenefitDurationDays,
			Label:        &label,
		}
	}

	var amount float64
	if row.BenefitValue != nil {
		if parsed, err := strconv.ParseFloat(*row.BenefitValue, 64); err == nil {
			amount = parsed
		}
	}
	return catalog.OfferValue{
		Kind:         row.BenefitKind,
		Amount:       amount,
		Value:        row.BenefitValue,
		Currency:     row.Currency,
		DurationDays: row.BenefitDurationDays,
		Label:        row.BenefitLabel,
	}
}

func mapOfferConditions(row catalogsql.PublicOffer) catalog.OfferConditions {
	var minOrder *float64
	if row.MinOrderMinor != nil {
		currency := "RUB"
		if row.MinOrderCurrency != nil {
			currency = *row.MinOrderCurrency
		}
		major := minorToMajor(*row.MinOrderMinor, currency)
		minOrder = &major
	}

	var stackable []string
	if row.StackableWith != nil {
		stackable = append([]string{}, row.StackableWith...)
	}

	return catalog.OfferConditions{
		CustomerType:      row.CustomerType,
		Platform:          row.Platform,
		MinOrder:          minOrder,
		MinOrderMinor:     row.MinOrderMinor,
		MinOrderCurrency:  row.MinOrderCurrency,
		CategoriesInclude: nonNilStrings(row.IncludeProducts),
		CategoriesExclude: nonNilStrings(row.ExcludeProducts),
		StackableWith:     stackable,
		RegionAllow:       nonNilStrings(row.RegionAllow),
		RegionDeny:        nonNilStrings(row.RegionDeny),
		Requirements:      nonNilStrings(row.Requirements),
	}
}

func mapOfferAvailability(row catalogsql.PublicOffer) *catalog.OfferAvailability {
	if row.AvailableInRf == nil {
		return nil
	}
	return &catalog.OfferAvailability{
		Status: *row.AvailableInRf,
		Reason: row.AvailabilityReason,
	}
}

func mapOfferSource(row catalogsql.PublicOffer) *catalog.OfferSource {
	var safeURL *string
	if row.SourceURL != nil {
		if cleaned := safeHTTPURL(*row.SourceURL); cleaned != "" {
			safeURL = &cleaned
		}
	}
	if row.SourceKind != nil {
		return &catalog.OfferSource{
			Kind:   *row.SourceKind,
			Name:   row.SourceName,
			URL:    safeURL,
			SeenAt: utcTime(row.SourceSeenAt),
		}
	}
	if safeURL != nil {
		host := hostOf(*safeURL)
		return &catalog.OfferSource{
			Kind:   "official_page",
			Name:   host,
			URL:    safeURL,
			SeenAt: utcTime(row.SourceSeenAt),
		}
	}
	return nil
}

func mapAdMarking(row catalogsql.PublicOffer) *catalog.AdMarking {
	if row.AdAdvertiser == nil || row.AdInn == nil || row.AdErid == nil {
		return nil
	}
	return &catalog.AdMarking{
		Advertiser: *row.AdAdvertiser,
		INN:        *row.AdInn,
		ERID:       *row.AdErid,
	}
}

func mapOfferVerification(row catalogsql.PublicOffer) catalog.OfferVerification {
	var checkCtx *catalog.CheckContext
	if row.CheckStatus != nil {
		checkCtx = &catalog.CheckContext{
			CustomerType: row.CheckCustomerType,
			Platform:     row.CheckPlatform,
		}
	}

	failReasons := parseFailReasons(row.FailReasons)
	return catalog.OfferVerification{
		LastCheckedAt: utcTime(row.EffectiveLastCheckedAt),
		Method:        row.EffectiveVerificationMethod,
		Score:         row.VerificationScore,
		Success7d:     row.Success7d,
		Fail7d:        row.Fail7d,
		FailReasons:   failReasons,
		CheckStatus:   row.CheckStatus,
		CheckContext:  checkCtx,
	}
}

func parseFailReasons(raw []byte) []catalog.FailReasonStat {
	if len(raw) == 0 {
		return []catalog.FailReasonStat{}
	}
	var counts map[string]int
	if err := json.Unmarshal(raw, &counts); err != nil || len(counts) == 0 {
		return []catalog.FailReasonStat{}
	}
	stats := make([]catalog.FailReasonStat, 0, len(counts))
	for reason, count := range counts {
		stats = append(stats, catalog.FailReasonStat{Reason: reason, Count: count})
	}
	sort.Slice(stats, func(i, j int) bool {
		if stats[i].Count != stats[j].Count {
			return stats[i].Count > stats[j].Count
		}
		return stats[i].Reason < stats[j].Reason
	})
	return stats
}

func mapOfferHistory(rows []catalogsql.OfferHistory) []catalog.OfferHistoryItem {
	if len(rows) == 0 {
		return []catalog.OfferHistoryItem{}
	}
	items := make([]catalog.OfferHistoryItem, len(rows))
	for i := range rows {
		row := &rows[i]
		state := "done"
		if i == len(rows)-1 {
			state = "current"
		}
		items[i] = catalog.OfferHistoryItem{
			ID:          row.ID,
			Date:        row.OccurredAt.UTC(),
			EventType:   row.EventType,
			Title:       row.Title,
			Description: row.Description,
			State:       state,
			OldValues:   row.OldValues,
			NewValues:   row.NewValues,
		}
	}
	return items
}

func minorToMajor(minor int64, currency string) float64 {
	upper := strings.ToUpper(strings.TrimSpace(currency))
	if slices.Contains(zeroDecimalCurrencies, upper) {
		return float64(minor)
	}
	if slices.Contains(threeDecimalCurrencies, upper) {
		return float64(minor) / 1000
	}
	return float64(minor) / 100
}

func optionalNonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func safeMediaURL(raw *string) *string {
	if raw == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return nil
	}
	if strings.HasPrefix(trimmed, "/") && !strings.HasPrefix(trimmed, "//") && !strings.Contains(trimmed, "\\") {
		return &trimmed
	}
	if safe := safeHTTPURL(trimmed); safe != "" {
		return &safe
	}
	return nil
}

func hostOf(rawURL string) *string {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Hostname() == "" {
		return nil
	}
	host := strings.TrimPrefix(parsed.Hostname(), "www.")
	if host == "" {
		return nil
	}
	return &host
}

func resolveAudience(items []string) []string {
	if len(items) == 0 {
		return []string{"individual"}
	}
	return append([]string{}, items...)
}

func nonNilStrings(items []string) []string {
	if len(items) == 0 {
		return []string{}
	}
	return append([]string{}, items...)
}

func nilIfEmptySlice(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	return items
}

func timesEqual(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}
