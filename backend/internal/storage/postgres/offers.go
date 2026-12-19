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
	recentQueryLimit    = 20
	searchMerchantLimit = 20
	suggestMerchantLim  = 4
)

var _ catalog.OfferRepository = (*CatalogStore)(nil)

var (
	zeroDecimalCurrencies  = []string{"BIF", "CLP", "DJF", "GNF", "ISK", "JPY", "KMF", "KRW", "PYG", "RWF", "UGX", "VND", "VUV", "XAF", "XOF", "XPF"}
	threeDecimalCurrencies = []string{"BHD", "IQD", "JOD", "KWD", "LYD", "OMR", "TND"}
)

func (s *CatalogStore) ListMerchantProfiles(ctx context.Context, filter catalog.MerchantFilter) ([]catalog.MerchantProfile, int64, error) {
	var (
		profiles []catalog.MerchantProfile
		total    int64
	)
	err := s.withTx(ctx, func(q *catalogsql.Queries) error {
		var txErr error
		total, txErr = q.CountMerchantProfiles(ctx, catalogsql.CountMerchantProfilesParams{
			Category: filter.Category,
			Featured: filter.Featured,
			Search:   filter.Query,
		})
		if txErr != nil {
			return fmt.Errorf("count merchant profiles: %w", txErr)
		}
		if total == 0 {
			profiles = []catalog.MerchantProfile{}
			return nil
		}

		rows, txErr := q.ListMerchantProfiles(ctx, catalogsql.ListMerchantProfilesParams{
			Category:   filter.Category,
			Featured:   filter.Featured,
			Search:     filter.Query,
			PageOffset: int64(filter.Page.Offset),
			PageSize:   int64(filter.Page.Limit),
		})
		if txErr != nil {
			return fmt.Errorf("list merchant profiles: %w", txErr)
		}
		profiles = make([]catalog.MerchantProfile, len(rows))
		for i := range rows {
			profiles[i] = mapMerchantProfile(rows[i])
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return profiles, total, nil
}

func (s *CatalogStore) GetMerchantProfile(ctx context.Context, id uuid.UUID) (catalog.MerchantProfile, error) {
	row, err := s.queries.GetMerchantProfile(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return catalog.MerchantProfile{}, catalog.ErrNotFound
	}
	if err != nil {
		return catalog.MerchantProfile{}, fmt.Errorf("get merchant profile: %w", err)
	}
	return mapMerchantProfile(row), nil
}

func (s *CatalogStore) ListOffers(ctx context.Context, filter catalog.OfferFilter) ([]catalog.Offer, int64, error) {
	var (
		offers []catalog.Offer
		total  int64
	)
	err := s.withTx(ctx, func(q *catalogsql.Queries) error {
		var txErr error
		offers, total, txErr = listOffersWithQueries(ctx, q, filter)
		return txErr
	})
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

func (s *CatalogStore) GetRecentOffersData(ctx context.Context) (catalog.RecentOffersData, error) {
	var data catalog.RecentOffersData
	err := s.withTx(ctx, func(q *catalogsql.Queries) error {
		stats, txErr := q.GetRecentOffersStats(ctx)
		if txErr != nil {
			return fmt.Errorf("get recent offers stats: %w", txErr)
		}
		rows, txErr := q.ListRecentOffers(ctx, recentQueryLimit)
		if txErr != nil {
			return fmt.Errorf("list recent offers: %w", txErr)
		}
		offers, txErr := hydrateOffersWithQueries(ctx, q, rows)
		if txErr != nil {
			return txErr
		}
		data = catalog.RecentOffersData{
			VerifiedToday:  stats.VerifiedToday,
			MerchantsCount: stats.MerchantsCount,
			Candidates:     offers,
		}
		return nil
	})
	if err != nil {
		return catalog.RecentOffersData{}, err
	}
	return data, nil
}

func (s *CatalogStore) SearchCatalog(ctx context.Context, filter catalog.OfferFilter) (catalog.SearchCatalogData, error) {
	var result catalog.SearchCatalogData
	err := s.withTx(ctx, func(q *catalogsql.Queries) error {
		merchantRows, txErr := q.SearchPublicMerchants(ctx, catalogsql.SearchPublicMerchantsParams{
			Category:          filter.Category,
			Search:            filter.Query,
			MatchedCategories: filter.MatchedCategories,
			PageSize:          searchMerchantLimit,
		})
		if txErr != nil {
			return fmt.Errorf("search merchants: %w", txErr)
		}
		merchants := make([]catalog.MerchantSummary, 0, len(merchantRows))
		var merchantsTotal int64
		for i := range merchantRows {
			if i == 0 {
				merchantsTotal = merchantRows[i].TotalCount
			}
			merchants = append(merchants, mapMerchantSummary(merchantRows[i]))
		}

		offers, offersTotal, txErr := listOffersWithQueries(ctx, q, filter)
		if txErr != nil {
			return txErr
		}
		result = catalog.SearchCatalogData{
			Merchants:      merchants,
			MerchantsTotal: merchantsTotal,
			Offers:         offers,
			OffersTotal:    offersTotal,
		}
		return nil
	})
	if err != nil {
		return catalog.SearchCatalogData{}, err
	}
	return result, nil
}

func (s *CatalogStore) SuggestCatalog(ctx context.Context, query string, matchedCategories []string) (catalog.SuggestCatalogData, error) {
	var data catalog.SuggestCatalogData
	err := s.withTx(ctx, func(q *catalogsql.Queries) error {
		merchantRows, txErr := q.SearchPublicMerchants(ctx, catalogsql.SearchPublicMerchantsParams{
			Search:            query,
			MatchedCategories: matchedCategories,
			PageSize:          suggestMerchantLim,
		})
		if txErr != nil {
			return fmt.Errorf("suggest merchants: %w", txErr)
		}
		merchants := make([]catalog.MerchantSummary, 0, len(merchantRows))
		for i := range merchantRows {
			merchants = append(merchants, mapMerchantSummary(merchantRows[i]))
		}

		catRows, txErr := q.ListCategoryOfferCounts(ctx)
		if txErr != nil {
			return fmt.Errorf("suggest category counts: %w", txErr)
		}
		catCounts := make(map[string]int64, len(catRows))
		for _, row := range catRows {
			catCounts[row.Category] = row.OfferCount
		}

		_, countParams := buildOfferQueryParams(catalog.OfferFilter{
			Query:             query,
			MatchedCategories: matchedCategories,
			IncludeEnded:      true,
		})
		offersTotal, txErr := q.CountOffers(ctx, countParams)
		if txErr != nil {
			return fmt.Errorf("suggest offer count: %w", txErr)
		}

		var merchantNames []catalog.MerchantNameID
		if len(merchants) == 0 && len(matchedCategories) == 0 && offersTotal == 0 {
			nameRows, nameErr := q.ListPublicMerchantNames(ctx)
			if nameErr != nil {
				return fmt.Errorf("list merchant names for typo suggestion: %w", nameErr)
			}
			merchantNames = make([]catalog.MerchantNameID, 0, len(nameRows))
			for _, r := range nameRows {
				merchantNames = append(merchantNames, catalog.MerchantNameID{ID: r.ID, Name: r.Name})
			}
		}

		data = catalog.SuggestCatalogData{
			Merchants:      merchants,
			CategoryCounts: catCounts,
			OffersTotal:    offersTotal,
			MerchantNames:  merchantNames,
		}
		return nil
	})
	if err != nil {
		return catalog.SuggestCatalogData{}, err
	}
	return data, nil
}

func listOffersWithQueries(ctx context.Context, q *catalogsql.Queries, filter catalog.OfferFilter) ([]catalog.Offer, int64, error) {
	listParams, countParams := buildOfferQueryParams(filter)

	total, err := q.CountOffers(ctx, countParams)
	if err != nil {
		return nil, 0, fmt.Errorf("count offers: %w", err)
	}
	if total == 0 {
		return []catalog.Offer{}, 0, nil
	}

	rows, err := q.ListOffers(ctx, listParams)
	if err != nil {
		return nil, 0, fmt.Errorf("list offers: %w", err)
	}
	offers, err := hydrateOffersWithQueries(ctx, q, rows)
	if err != nil {
		return nil, 0, err
	}
	return offers, total, nil
}

func hydrateOffersWithQueries(ctx context.Context, q *catalogsql.Queries, rows []catalogsql.PublicOffer) ([]catalog.Offer, error) {
	if len(rows) == 0 {
		return []catalog.Offer{}, nil
	}
	ids := make([]uuid.UUID, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID
	}
	historyRows, err := q.ListOfferHistoryByOfferIDs(ctx, ids)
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

func mapMerchantProfile(row catalogsql.PublicMerchantProfile) catalog.MerchantProfile {
	var faq []catalog.MerchantFAQItem
	if len(row.Faq) > 0 {
		_ = json.Unmarshal(row.Faq, &faq)
	}
	if faq == nil {
		faq = []catalog.MerchantFAQItem{}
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
		HowToApply:        nonNilStrings(row.HowToApply),
		FAQ:               faq,
		LastWorkingCodeAt: utcTime(row.LastWorkingCodeAt),
	}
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

type offerCoreRow struct {
	ID                  uuid.UUID
	MerchantID          uuid.UUID
	MerchantName        string
	MerchantSiteURL     string
	MerchantLogoURL     *string
	OfferType           string
	Title               *string
	DescriptionShort    *string
	MechanicText        *string
	Code                *string
	Category            string
	BenefitKind         string
	BenefitValue        *string
	Currency            *string
	BenefitDurationDays *int32
	BenefitLabel        *string
	CustomerType        string
	Platform            string
	MinOrderMinor       *int64
	MinOrderCurrency    *string
	IncludeProducts     []string
	ExcludeProducts     []string
	StackableWith       []string
	RegionAllow         []string
	RegionDeny          []string
	Requirements        []string
	Audience            []string
	AvailableInRf       *string
	AvailabilityReason  *string
	ValidFrom           *time.Time
	ValidUntil          *time.Time
	EndedAt             *time.Time
	ClockStart          *string
	AfterEnd            *string
	Gotchas             []string
	Eligibility         []byte
	HowToGet            []byte
	SourceKind          *string
	SourceName          *string
	SourceURL           *string
	SourceSeenAt        *time.Time
	TargetURL           *string
	AdAdvertiser        *string
	AdInn               *string
	AdErid              *string
	VerificationEnabled bool
	EffectiveLifecycle  string
	ChangedNote         *string
}

func offerCoreFromPublic(row catalogsql.PublicOffer) offerCoreRow {
	return offerCoreRow{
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
		BenefitValue:        row.BenefitValue,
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
	}
}

func mapOffer(row catalogsql.PublicOffer, historyRows []catalogsql.OfferHistory) catalog.Offer {
	return buildOfferFromCore(
		offerCoreFromPublic(row),
		mapOfferVerification(row),
		parseFailReasons(row.FailReasons),
		historyRows,
	)
}

func buildOfferFromCore(
	row offerCoreRow,
	verification catalog.OfferVerification,
	failReasons []catalog.FailReasonStat,
	historyRows []catalogsql.OfferHistory,
) catalog.Offer {
	applyURL := selectApplyURL(row.TargetURL, row.MerchantSiteURL)
	title := resolveOfferTitle(row)
	audience := row.Audience
	if len(audience) == 0 {
		audience = []string{"individual"}
	}
	if failReasons == nil {
		failReasons = []catalog.FailReasonStat{}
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
		Title:               title,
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
		Eligibility:         parseEligibility(row.Eligibility),
		HowToGet:            parseHowToGet(row.HowToGet),
		FailReasons:         failReasons,
		Audience:            audience,
		Source:              mapOfferSource(row),
		ApplyURL:            applyURL,
		TargetURL:           applyURL,
		AdMarking:           mapAdMarking(row),
		Verification:        verification,
		VerificationEnabled: row.VerificationEnabled,
		Lifecycle:           row.EffectiveLifecycle,
		ChangedNote:         row.ChangedNote,
		History:             mapOfferHistory(historyRows),
	}
}

func resolveOfferTitle(row offerCoreRow) string {
	if row.Title != nil && strings.TrimSpace(*row.Title) != "" {
		return *row.Title
	}
	if row.BenefitLabel != nil && strings.TrimSpace(*row.BenefitLabel) != "" {
		return *row.BenefitLabel
	}
	switch row.BenefitKind {
	case "percent":
		if row.BenefitValue != nil {
			return fmt.Sprintf("Скидка %s%% в %s", *row.BenefitValue, row.MerchantName)
		}
	case "fixed", "credit":
		if row.BenefitValue != nil && row.Currency != nil {
			return fmt.Sprintf("%s %s в %s", *row.BenefitValue, *row.Currency, row.MerchantName)
		}
	case "free_shipping":
		return "Бесплатная доставка в " + row.MerchantName
	}
	if row.Code != nil && *row.Code != "" {
		return fmt.Sprintf("Промокод %s для %s", *row.Code, row.MerchantName)
	}
	return "Предложение " + row.MerchantName
}

func mapOfferValue(row offerCoreRow) catalog.OfferValue {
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

func mapOfferConditions(row offerCoreRow) catalog.OfferConditions {
	var minOrder *float64
	if row.MinOrderMinor != nil {
		currency := currencyRUB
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

func mapOfferAvailability(row offerCoreRow) *catalog.OfferAvailability {
	if row.AvailableInRf == nil {
		return nil
	}
	return &catalog.OfferAvailability{
		Status: *row.AvailableInRf,
		Reason: row.AvailabilityReason,
	}
}

func mapOfferSource(row offerCoreRow) *catalog.OfferSource {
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

func mapAdMarking(row offerCoreRow) *catalog.AdMarking {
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

	return catalog.OfferVerification{
		LastCheckedAt: utcTime(row.EffectiveLastCheckedAt),
		Method:        row.EffectiveVerificationMethod,
		Score:         row.VerificationScore,
		Success7d:     row.Success7d,
		Fail7d:        row.Fail7d,
		CheckStatus:   row.CheckStatus,
		CheckContext:  checkCtx,
	}
}

func parseEligibility(raw []byte) *catalog.OfferEligibility {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var dto struct {
		Region           string  `json:"region"`
		AccountType      string  `json:"account_type"`
		AccountRule      string  `json:"account_rule"`
		Duration         string  `json:"duration"`
		RequirementsNote *string `json:"requirements_note"`
	}
	if err := json.Unmarshal(raw, &dto); err != nil {
		return nil
	}
	return &catalog.OfferEligibility{
		Region:           dto.Region,
		AccountType:      dto.AccountType,
		AccountRule:      dto.AccountRule,
		Duration:         dto.Duration,
		RequirementsNote: dto.RequirementsNote,
	}
}

func parseHowToGet(raw []byte) []catalog.OfferHowToGetStep {
	if len(raw) == 0 {
		return []catalog.OfferHowToGetStep{}
	}
	var items []struct {
		Title       string  `json:"title"`
		Description *string `json:"description"`
	}
	if err := json.Unmarshal(raw, &items); err != nil || len(items) == 0 {
		return []catalog.OfferHowToGetStep{}
	}
	steps := make([]catalog.OfferHowToGetStep, len(items))
	for i, item := range items {
		steps[i] = catalog.OfferHowToGetStep{
			Title:       item.Title,
			Description: item.Description,
		}
	}
	return steps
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

func selectApplyURL(targetURL *string, siteURL string) string {
	if targetURL != nil {
		if cleaned := safeHTTPURL(*targetURL); cleaned != "" {
			return cleaned
		}
	}
	return safeHTTPURL(siteURL)
}

func safeMediaURL(raw *string) *string {
	if raw == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return nil
	}
	if strings.HasPrefix(trimmed, "/") && !strings.HasPrefix(trimmed, "//") {
		return &trimmed
	}
	if cleaned := safeHTTPURL(trimmed); cleaned != "" {
		return &cleaned
	}
	return nil
}

func hostOf(raw string) *string {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return nil
	}
	host := u.Hostname()
	return &host
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return append([]string{}, in...)
}

func nilIfEmptySlice(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	return in
}
