package catalog

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	defaultSuggestLimit = 6
	maxSuggestLimit     = 20
	recentJustNowWindow = 2 * time.Hour
	recentJustNowLimit  = 4
	recentEarlierLimit  = 6
)

var (
	validOfferTypes      = []string{"promo_code", "sale", "cashback", "free_credit", "free_tier", "trial", "student", "startup"}
	validOfferKinds      = []string{"code", "sale", "cashback", "free"}
	validOfferAudiences  = []string{"individual", "student", "business"}
	validOfferLifecycles = []string{"active", "changed", "expired", "ended"}
	validOfferSorts      = []string{"reliable", "value", "fresh", "expiring"}
	validCustomerTypes   = []string{conditionValueUnknown, "all", "new", "existing"}
)

type SuggestCatalogData struct {
	Merchants      []MerchantSummary
	CategoryCounts map[string]int64
	OffersTotal    int64
	MerchantNames  []MerchantNameID
}

type OfferRepository interface {
	ListMerchantProfiles(ctx context.Context, filter MerchantFilter) ([]MerchantProfile, int64, error)
	GetMerchantProfile(ctx context.Context, id uuid.UUID) (MerchantProfile, error)
	ListOffers(ctx context.Context, filter OfferFilter) ([]Offer, int64, error)
	GetOffer(ctx context.Context, id uuid.UUID) (Offer, error)
	GetRecentOffersData(ctx context.Context) (RecentOffersData, error)
	SearchCatalog(ctx context.Context, filter OfferFilter) (SearchCatalogData, error)
	SuggestCatalog(ctx context.Context, query string, matchedCategories []string) (SuggestCatalogData, error)
}

type OfferService struct {
	repo OfferRepository
}

func NewOfferService(repo OfferRepository) *OfferService {
	return &OfferService{repo: repo}
}

func (s *OfferService) ListMerchantProfiles(ctx context.Context, filter MerchantFilter) (MerchantProfilePageResult, error) {
	page, err := normalizePage(filter.Page)
	if err != nil {
		return MerchantProfilePageResult{}, err
	}
	filter.Category = strings.TrimSpace(filter.Category)
	filter.Query = strings.TrimSpace(filter.Query)
	if !validTextFilter(filter.Category, maxCategoryLen) {
		return MerchantProfilePageResult{}, validationError(fmt.Sprintf("category must be valid UTF-8 with no NUL bytes and at most %d characters", maxCategoryLen))
	}
	if !validTextFilter(filter.Query, maxQueryLen) {
		return MerchantProfilePageResult{}, validationError(fmt.Sprintf("search must be valid UTF-8 with no NUL bytes and at most %d characters", maxQueryLen))
	}

	filter.Page = page
	items, total, err := s.repo.ListMerchantProfiles(ctx, filter)
	if err != nil {
		return MerchantProfilePageResult{}, err
	}
	if items == nil {
		items = []MerchantProfile{}
	}
	return MerchantProfilePageResult{
		Items:   items,
		Total:   total,
		Limit:   page.Limit,
		Offset:  page.Offset,
		HasMore: int64(page.Offset)+int64(len(items)) < total,
	}, nil
}

func (s *OfferService) GetMerchantProfile(ctx context.Context, id uuid.UUID) (MerchantProfile, error) {
	return s.repo.GetMerchantProfile(ctx, id)
}

func (s *OfferService) ListOffers(ctx context.Context, filter OfferFilter) (OfferPageResult, error) {
	normalized, page, err := normalizeOfferFilter(filter, "search")
	if err != nil {
		return OfferPageResult{}, err
	}
	normalized.Page = page

	items, total, err := s.repo.ListOffers(ctx, normalized)
	if err != nil {
		return OfferPageResult{}, err
	}
	return OfferPageResult{
		Items:   normalizeOffers(items),
		Total:   total,
		Limit:   page.Limit,
		Offset:  page.Offset,
		HasMore: int64(page.Offset)+int64(len(items)) < total,
	}, nil
}

func (s *OfferService) ListMerchantOffers(ctx context.Context, merchantID uuid.UUID, filter OfferFilter) (MerchantOffersResult, error) {
	profile, err := s.repo.GetMerchantProfile(ctx, merchantID)
	if err != nil {
		return MerchantOffersResult{}, err
	}

	filter.MerchantID = &merchantID
	filter.Category = ""
	pageResult, err := s.ListOffers(ctx, filter)
	if err != nil {
		return MerchantOffersResult{}, err
	}
	return MerchantOffersResult{
		Merchant: profile,
		Items:    pageResult.Items,
		Total:    pageResult.Total,
		Limit:    pageResult.Limit,
		Offset:   pageResult.Offset,
		HasMore:  pageResult.HasMore,
	}, nil
}

func (s *OfferService) GetOffer(ctx context.Context, id uuid.UUID) (Offer, error) {
	offer, err := s.repo.GetOffer(ctx, id)
	if err != nil {
		return Offer{}, err
	}
	return normalizeOffer(offer), nil
}

func (s *OfferService) GetRecentOffers(ctx context.Context) (RecentOffersResult, error) {
	data, err := s.repo.GetRecentOffersData(ctx)
	if err != nil {
		return RecentOffersResult{}, err
	}

	now := time.Now().UTC()
	justNow := make([]Offer, 0, recentJustNowLimit)
	earlier := make([]Offer, 0, recentEarlierLimit)
	for i := range data.Candidates {
		offer := normalizeOffer(data.Candidates[i])
		checkedAt := offer.Verification.LastCheckedAt
		withinWindow := checkedAt != nil && now.Sub(*checkedAt) <= recentJustNowWindow
		if withinWindow && len(justNow) < recentJustNowLimit {
			justNow = append(justNow, offer)
		} else if len(earlier) < recentEarlierLimit {
			earlier = append(earlier, offer)
		}
	}

	return RecentOffersResult{
		VerifiedToday:  data.VerifiedToday,
		MerchantsCount: data.MerchantsCount,
		JustNow:        justNow,
		EarlierToday:   earlier,
	}, nil
}

func (s *OfferService) SearchCatalog(ctx context.Context, filter OfferFilter) (SearchResult, error) {
	normalized, page, err := normalizeOfferFilter(filter, "q")
	if err != nil {
		return SearchResult{}, err
	}
	normalized.Page = page

	data, err := s.repo.SearchCatalog(ctx, normalized)
	if err != nil {
		return SearchResult{}, err
	}
	merchants := data.Merchants
	if merchants == nil {
		merchants = []MerchantSummary{}
	}
	offers := normalizeOffers(data.Offers)
	return SearchResult{
		Query:          normalized.Query,
		Merchants:      merchants,
		Offers:         offers,
		MerchantsTotal: data.MerchantsTotal,
		OffersTotal:    data.OffersTotal,
		Limit:          page.Limit,
		Offset:         page.Offset,
		HasMore:        int64(page.Offset)+int64(len(offers)) < data.OffersTotal,
	}, nil
}

func (s *OfferService) SuggestSearch(ctx context.Context, rawQuery string, limit int) (SearchSuggestResult, error) {
	if limit == 0 {
		limit = defaultSuggestLimit
	}
	if limit < 1 || limit > maxSuggestLimit {
		return SearchSuggestResult{}, validationError(fmt.Sprintf("limit must be between 1 and %d", maxSuggestLimit))
	}

	query := strings.TrimSpace(rawQuery)
	if !validTextFilter(query, maxQueryLen) {
		return SearchSuggestResult{}, validationError(fmt.Sprintf("q must be valid UTF-8 with no NUL bytes and at most %d characters", maxQueryLen))
	}
	if query == "" {
		return SearchSuggestResult{Items: []SearchSuggestItem{}}, nil
	}

	matchedCats := MatchCategories(query)
	matchedSlugs := make([]string, len(matchedCats))
	for i, c := range matchedCats {
		matchedSlugs[i] = c.Slug
	}

	data, err := s.repo.SuggestCatalog(ctx, query, matchedSlugs)
	if err != nil {
		return SearchSuggestResult{}, err
	}

	if len(data.Merchants) == 0 && len(matchedCats) == 0 && data.OffersTotal == 0 {
		return SearchSuggestResult{
			Items:      []SearchSuggestItem{},
			DidYouMean: FindTypoSuggestion(query, data.MerchantNames),
		}, nil
	}

	items := buildSuggestItems(query, data, matchedCats, limit)
	return SearchSuggestResult{Items: items}, nil
}

func normalizeOffers(items []Offer) []Offer {
	if len(items) == 0 {
		return []Offer{}
	}
	out := make([]Offer, len(items))
	for i := range items {
		out[i] = normalizeOffer(items[i])
	}
	return out
}

func normalizeOffer(o Offer) Offer {
	if o.Value.Kind == "free_shipping" {
		label := "Бесплатная доставка"
		if o.Value.Label != nil && strings.TrimSpace(*o.Value.Label) != "" {
			label = *o.Value.Label
		}
		o.Value = OfferValue{
			Kind:         "fixed",
			Amount:       0,
			DurationDays: o.Value.DurationDays,
			Label:        &label,
		}
	}
	return o
}

func buildSuggestItems(query string, data SuggestCatalogData, matchedCats []CategoryEntry, limit int) []SearchSuggestItem {
	maxEntities := max(limit-1, 0)
	merchantLimit := min(4, maxEntities)

	items := make([]SearchSuggestItem, 0, limit)
	for i := 0; i < len(data.Merchants) && i < merchantLimit; i++ {
		m := data.Merchants[i]
		slug := m.Slug
		catSlug := m.CategorySlug
		count := m.OfferCount
		merchantID := m.ID
		items = append(items, SearchSuggestItem{
			Kind:         "merchant",
			ID:           "merchant:" + slug,
			Title:        m.Name,
			MerchantID:   &merchantID,
			Slug:         &slug,
			LogoURL:      m.LogoURL,
			CategorySlug: &catSlug,
			OfferCount:   &count,
		})
	}

	catLimit := min(2, maxEntities-len(items))
	for i := 0; i < len(matchedCats) && i < catLimit; i++ {
		cat := matchedCats[i]
		subtitle := "Категория"
		slug := cat.Slug
		count := sumCategoryOfferCount(slug, data.CategoryCounts)
		items = append(items, SearchSuggestItem{
			Kind:         "category",
			ID:           cat.ID,
			Title:        cat.Title,
			Subtitle:     &subtitle,
			CategorySlug: &slug,
			OfferCount:   &count,
		})
	}

	offersTotal := data.OffersTotal
	items = append(items, SearchSuggestItem{
		Kind:       "query",
		ID:         "query:" + query,
		Title:      query,
		OfferCount: &offersTotal,
	})
	return items
}

func sumCategoryOfferCount(branch string, counts map[string]int64) int64 {
	var total int64
	for slug, n := range counts {
		if slug == branch || strings.HasPrefix(slug, branch+"/") {
			total += n
		}
	}
	return total
}

func normalizeOfferFilter(filter OfferFilter, queryParam string) (OfferFilter, Page, error) {
	page, err := normalizePage(filter.Page)
	if err != nil {
		return OfferFilter{}, Page{}, err
	}

	filter.Category = strings.TrimSpace(filter.Category)
	filter.Query = strings.TrimSpace(filter.Query)
	if !validTextFilter(filter.Category, maxCategoryLen) {
		return OfferFilter{}, Page{}, validationError(fmt.Sprintf("category must be valid UTF-8 with no NUL bytes and at most %d characters", maxCategoryLen))
	}
	if !validTextFilter(filter.Query, maxQueryLen) {
		return OfferFilter{}, Page{}, validationError(fmt.Sprintf("%s must be valid UTF-8 with no NUL bytes and at most %d characters", queryParam, maxQueryLen))
	}
	if err := validateOfferFilterEnums(filter); err != nil {
		return OfferFilter{}, Page{}, err
	}
	if filter.MinOrderMax != nil && *filter.MinOrderMax < 0 {
		return OfferFilter{}, Page{}, validationError("min_order_max must be nonnegative")
	}

	filter.MatchedCategories = MatchedCategorySlugs(filter.Query)
	return filter, page, nil
}

func validateOfferFilterEnums(filter OfferFilter) error {
	if err := validateEnumSlice(filter.OfferTypes, validOfferTypes, "type"); err != nil {
		return err
	}
	if filter.Kind != "" && !slices.Contains(validOfferKinds, filter.Kind) {
		return validationError("kind must be code, sale, cashback, or free")
	}
	if err := validateOptionalCustomerType(filter.CustomerType); err != nil {
		return err
	}
	if err := validateEnumSlice(filter.Audiences, validOfferAudiences, "audience"); err != nil {
		return err
	}
	if err := validateEnumSlice(filter.Lifecycles, validOfferLifecycles, "lifecycle"); err != nil {
		return err
	}
	return validateOptionalSort(filter.Sort)
}

func validateEnumSlice(values, allowed []string, name string) error {
	for _, v := range values {
		if !slices.Contains(allowed, v) {
			return validationError(name + " contains unsupported value")
		}
	}
	return nil
}

func validateOptionalCustomerType(value string) error {
	if value != "" && !slices.Contains(validCustomerTypes, value) {
		return validationError("customer_type must be unknown, all, new, or existing")
	}
	return nil
}

func validateOptionalSort(value string) error {
	if value != "" && !slices.Contains(validOfferSorts, value) {
		return validationError("sort must be reliable, value, fresh, or expiring")
	}
	return nil
}
