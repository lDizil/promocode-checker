package catalog

import (
	"context"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	defaultSuggestLimit = 6
	maxSuggestLimit     = 20
	maxOfferTitleLen    = 300
	maxShortDescLen     = 1000
	maxShortNoteLen     = 500
	maxLabelLen         = 200
	maxChangeHashLen    = 128
	maxRegionLen        = 32
)

var (
	innPattern            = regexp.MustCompile(`^\d{10}(\d{2})?$`)
	validOfferTypes       = []string{"promo_code", "sale", "cashback", "free_credit", "free_tier", "trial", "student", "startup"}
	validOfferKinds       = []string{"code", "sale", "cashback", "free"}
	validOfferAudiences   = []string{"individual", "student", "business"}
	validOfferLifecycles  = []string{"active", "changed", "expired", "ended"}
	validOfferReqs        = []string{"card", "foreign_card", "phone", "kyc", "corporate_domain", "student_status"}
	validOfferSorts       = []string{"reliable", "value", "fresh", "expiring"}
	validCustomerTypes    = []string{customerTypeUnknown, "all", "new", "existing"}
	validPlatforms        = []string{customerTypeUnknown, "both", "web", "app"}
	validAvailabilityStat = []string{"yes", "partial", "no"}
	validClockStarts      = []string{"registration", "activation"}
	validSourceKinds      = []string{"partner_api", "official_page", "partner_channel", "user_submission", "user_forward"}
)

type SuggestCatalogData struct {
	Merchants      []MerchantSummary
	CategoryCounts map[string]int64
	OffersTotal    int64
	MerchantNames  []MerchantNameID
}

type OfferRepository interface {
	ListMerchantsFiltered(ctx context.Context, filter MerchantFilter) ([]Merchant, error)
	GetMerchantProfile(ctx context.Context, id uuid.UUID) (MerchantProfile, error)
	ListOffers(ctx context.Context, filter OfferFilter) ([]Offer, int64, error)
	GetOffer(ctx context.Context, id uuid.UUID) (Offer, error)
	GetRecentOffers(ctx context.Context) (RecentOffersResult, error)
	SearchCatalog(ctx context.Context, filter OfferFilter) ([]MerchantSummary, int64, []Offer, int64, error)
	SuggestCatalog(ctx context.Context, query string, matchedCategories []string) (SuggestCatalogData, error)
}

type OfferWriteRepository interface {
	UpdateOffer(ctx context.Context, id uuid.UUID, patch OfferPatch) error
	HideOffer(ctx context.Context, id uuid.UUID) error
}

type OfferService struct {
	repo OfferRepository
}

func NewOfferService(repo OfferRepository) *OfferService {
	return &OfferService{repo: repo}
}

func (s *OfferService) ListMerchantsFiltered(ctx context.Context, filter MerchantFilter) (PageResult[Merchant], error) {
	page, err := normalizePage(filter.Page)
	if err != nil {
		return PageResult[Merchant]{}, err
	}
	filter.Category = strings.TrimSpace(filter.Category)
	filter.Query = strings.TrimSpace(filter.Query)
	if !validTextFilter(filter.Category, maxCategoryLen) {
		return PageResult[Merchant]{}, validationError(fmt.Sprintf("category must be valid UTF-8 with no NUL bytes and at most %d characters", maxCategoryLen))
	}
	if !validTextFilter(filter.Query, maxQueryLen) {
		return PageResult[Merchant]{}, validationError(fmt.Sprintf("search must be valid UTF-8 with no NUL bytes and at most %d characters", maxQueryLen))
	}

	filter.Page = Page{Limit: page.Limit + 1, Offset: page.Offset}
	rows, err := s.repo.ListMerchantsFiltered(ctx, filter)
	if err != nil {
		return PageResult[Merchant]{}, err
	}
	return asPage(rows, page), nil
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
	if items == nil {
		items = []Offer{}
	}
	return OfferPageResult{
		Items:   items,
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
	return s.repo.GetOffer(ctx, id)
}

func (s *OfferService) GetRecentOffers(ctx context.Context) (RecentOffersResult, error) {
	res, err := s.repo.GetRecentOffers(ctx)
	if err != nil {
		return RecentOffersResult{}, err
	}
	if res.JustNow == nil {
		res.JustNow = []Offer{}
	}
	if res.EarlierToday == nil {
		res.EarlierToday = []Offer{}
	}
	return res, nil
}

func (s *OfferService) SearchCatalog(ctx context.Context, filter OfferFilter) (SearchResult, error) {
	normalized, page, err := normalizeOfferFilter(filter, "q")
	if err != nil {
		return SearchResult{}, err
	}
	normalized.Page = page

	merchants, merchantsTotal, offers, offersTotal, err := s.repo.SearchCatalog(ctx, normalized)
	if err != nil {
		return SearchResult{}, err
	}
	if merchants == nil {
		merchants = []MerchantSummary{}
	}
	if offers == nil {
		offers = []Offer{}
	}
	return SearchResult{
		Query:          normalized.Query,
		Merchants:      merchants,
		Offers:         offers,
		MerchantsTotal: merchantsTotal,
		OffersTotal:    offersTotal,
		Limit:          page.Limit,
		Offset:         page.Offset,
		HasMore:        int64(page.Offset)+int64(len(offers)) < offersTotal,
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

type OfferEditor struct {
	repo OfferWriteRepository
}

var _ OfferWriteRepository = (*OfferEditor)(nil)

func NewOfferEditor(repo OfferWriteRepository) *OfferEditor {
	return &OfferEditor{repo: repo}
}

func (e *OfferEditor) UpdateOffer(ctx context.Context, id uuid.UUID, patch OfferPatch) error {
	if isEmptyOfferPatch(patch) {
		return validationError("offer patch must contain at least one field")
	}
	if err := validateOfferPatchScalars(&patch); err != nil {
		return err
	}
	if err := validatePromoCodeValidity(patch.StartsAt, patch.ExpiresAt); err != nil {
		return err
	}
	if patch.EndedAt.Set && !validPatchDate(patch.EndedAt.Value) {
		return validationError("ended_at must be between years 1 and 9999")
	}
	if err := normalizePromoCodeTargetURL(&patch.TargetURL); err != nil {
		return err
	}
	if err := validateOfferPatchStructured(patch); err != nil {
		return err
	}
	return e.repo.UpdateOffer(ctx, id, patch)
}

func (e *OfferEditor) HideOffer(ctx context.Context, id uuid.UUID) error {
	return e.repo.HideOffer(ctx, id)
}

func isEmptyOfferPatch(patch OfferPatch) bool {
	flags := []bool{
		patch.Title.Set,
		patch.DescriptionShort.Set,
		patch.MechanicText.Set,
		patch.Value != nil,
		patch.Conditions != nil,
		patch.Availability.Set,
		patch.StartsAt.Set,
		patch.ExpiresAt.Set,
		patch.EndedAt.Set,
		patch.ClockStart.Set,
		patch.AfterEnd.Set,
		patch.Gotchas.Set,
		patch.Audience.Set,
		patch.TargetURL.Set,
		patch.Source.Set,
		patch.AdMarking.Set,
		patch.Lifecycle != nil,
		patch.ChangedNote.Set,
		patch.ChangeHash.Set,
		patch.HistoryTitle != nil,
		patch.HistoryDescription.Set,
	}
	return !slices.Contains(flags, true)
}

func validateOfferPatchScalars(patch *OfferPatch) error {
	if err := normalizeOptionalNonBlank(&patch.Title, "title", maxOfferTitleLen); err != nil {
		return err
	}
	textChecks := []struct {
		field  Change[*string]
		name   string
		maxLen int
	}{
		{patch.DescriptionShort, "description_short", maxShortDescLen},
		{patch.MechanicText, "mechanic_text", maxShortNoteLen},
		{patch.AfterEnd, "after_end", maxShortNoteLen},
		{patch.ChangedNote, "changed_note", maxShortNoteLen},
		{patch.ChangeHash, "change_hash", maxChangeHashLen},
		{patch.HistoryDescription, "history_description", maxShortDescLen},
	}
	for _, item := range textChecks {
		if err := validateOptionalPatchString(item.field, item.name, item.maxLen); err != nil {
			return err
		}
	}
	return validateOfferPatchEnums(patch)
}

func validateOfferPatchEnums(patch *OfferPatch) error {
	if patch.HistoryTitle != nil {
		trimmed := strings.TrimSpace(*patch.HistoryTitle)
		if trimmed == "" || !validPatchText(trimmed, maxOfferTitleLen) {
			return validationError("history_title must be non-empty UTF-8 text without NUL bytes and at most 300 characters")
		}
		patch.HistoryTitle = &trimmed
	}
	if patch.ClockStart.Set && patch.ClockStart.Value != nil && !slices.Contains(validClockStarts, *patch.ClockStart.Value) {
		return validationError("clock_start must be registration or activation")
	}
	if patch.Lifecycle != nil && !slices.Contains(validOfferLifecycles, *patch.Lifecycle) {
		return validationError("lifecycle must be active, changed, expired, or ended")
	}
	return nil
}

func normalizeOptionalNonBlank(field *Change[*string], name string, maxLen int) error {
	if !field.Set || field.Value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*field.Value)
	if trimmed == "" || !validPatchText(*field.Value, maxLen) {
		return validationError(fmt.Sprintf("%s must be non-empty UTF-8 text without NUL bytes and at most %d characters", name, maxLen))
	}
	field.Value = &trimmed
	return nil
}

func validateOptionalPatchString(field Change[*string], name string, maxLen int) error {
	if !field.Set || field.Value == nil {
		return nil
	}
	if !validPatchText(*field.Value, maxLen) {
		return validationError(fmt.Sprintf("%s must be valid UTF-8 text without NUL bytes and at most %d characters", name, maxLen))
	}
	return nil
}

func validateOfferPatchStructured(patch OfferPatch) error {
	if patch.Value != nil {
		if err := validateOfferValuePatch(*patch.Value); err != nil {
			return err
		}
	}
	if patch.Conditions != nil {
		if err := validateOfferConditionsPatch(*patch.Conditions); err != nil {
			return err
		}
	}
	if patch.Availability.Set && patch.Availability.Value != nil {
		if err := validateOfferAvailabilityPatch(*patch.Availability.Value); err != nil {
			return err
		}
	}
	return validateOfferPatchMetadata(patch)
}

func validateOfferPatchMetadata(patch OfferPatch) error {
	if patch.Gotchas.Set {
		if err := validateStringSlice(patch.Gotchas.Value, 50, maxShortNoteLen, "gotchas"); err != nil {
			return err
		}
	}
	if patch.Audience.Set {
		if len(patch.Audience.Value) > 10 {
			return validationError("audience list must contain at most 10 entries")
		}
		if err := validateEnumSlice(patch.Audience.Value, validOfferAudiences, "audience"); err != nil {
			return err
		}
	}
	if patch.Source.Set && patch.Source.Value != nil {
		if err := validateOfferSourcePatch(patch.Source.Value); err != nil {
			return err
		}
	}
	if patch.AdMarking.Set && patch.AdMarking.Value != nil {
		return validateAdMarking(*patch.AdMarking.Value)
	}
	return nil
}

func validateOfferValuePatch(v OfferValuePatch) error {
	switch v.Kind {
	case "free_shipping":
		if (v.Value.Set && v.Value.Value != nil) || (v.Currency.Set && v.Currency.Value != nil) {
			return validationError("free_shipping value must not include amount or currency")
		}
		return nil
	case benefitKindPercent, "fixed", "credit", "quota":
	default:
		return validationError("value kind must be percent, fixed, free_shipping, credit, or quota")
	}

	if v.DurationDays.Set && v.DurationDays.Value != nil && *v.DurationDays.Value <= 0 {
		return validationError("value duration_days must be positive")
	}
	if v.Label.Set && v.Label.Value != nil {
		if strings.TrimSpace(*v.Label.Value) == "" || !validPatchText(*v.Label.Value, maxLabelLen) {
			return validationError("value label must be non-empty UTF-8 text at most 200 characters")
		}
	}

	return validateOfferValueAmount(v)
}

func validateOfferValueAmount(v OfferValuePatch) error {
	parsed, present, err := parseOfferAmount(v.Value.Value)
	if err != nil {
		return err
	}
	if v.Currency.Value != nil && !currencyPattern.MatchString(*v.Currency.Value) {
		return validationError("value currency must be three uppercase letters")
	}
	return validateOfferValueByKind(v, parsed, present)
}

func parseOfferAmount(rawValue *string) (rat *big.Rat, present bool, err error) {
	if rawValue == nil {
		return nil, false, nil
	}
	raw := *rawValue
	if len(raw) > maxBenefitValueLen || !decimalPattern.MatchString(raw) {
		return nil, false, validationError("value amount must be a decimal of at most 64 characters")
	}
	parsed, ok := new(big.Rat).SetString(raw)
	if !ok {
		return nil, false, validationError("value amount must be a valid decimal")
	}
	return parsed, true, nil
}

func validateOfferValueByKind(v OfferValuePatch, parsed *big.Rat, hasAmount bool) error {
	positive := hasAmount && parsed.Sign() > 0
	switch v.Kind {
	case benefitKindPercent:
		return validatePercentOfferValue(v, parsed, positive)
	case "fixed":
		if v.Label.Value == nil && (!positive || v.Currency.Value == nil) {
			return validationError("fixed value requires positive amount and currency")
		}
	case "credit":
		if !positive || v.Currency.Value == nil {
			return validationError("credit value requires positive amount and currency")
		}
	case "quota":
		if !hasAmount && v.Label.Value == nil {
			return validationError("quota value requires amount or label")
		}
	}
	return nil
}

func validatePercentOfferValue(v OfferValuePatch, parsed *big.Rat, positive bool) error {
	if !positive || parsed.Cmp(big.NewRat(100, 1)) > 0 {
		return validationError("percent value must be between 0 and 100")
	}
	if v.Currency.Value != nil {
		return validationError("percent value must not include a currency")
	}
	return nil
}

func validateOfferConditionsPatch(c OfferConditionsPatch) error {
	if !slices.Contains(validCustomerTypes, c.CustomerType) {
		return validationError("customer_type must be unknown, all, new, or existing")
	}
	if !slices.Contains(validPlatforms, c.Platform) {
		return validationError("platform must be unknown, both, web, or app")
	}
	if (c.MinOrderMinor.Value == nil) != (c.MinOrderCurrency.Value == nil) {
		return validationError("min_order_minor and min_order_currency must be set together")
	}
	if c.MinOrderMinor.Value != nil {
		if *c.MinOrderMinor.Value < 0 {
			return validationError("min_order_minor must be nonnegative")
		}
		if !currencyPattern.MatchString(*c.MinOrderCurrency.Value) {
			return validationError("min_order_currency must be three uppercase letters")
		}
	}
	for _, list := range [][]string{c.IncludeProducts, c.ExcludeProducts} {
		if err := validateStringSlice(list, maxProducts, maxProductNameLen, "product"); err != nil {
			return err
		}
	}
	if err := validateStringSlice(c.StackableWith.Value, 50, 100, "stackable_with"); err != nil {
		return err
	}
	for _, regions := range [][]string{c.RegionAllow, c.RegionDeny} {
		if err := validateStringSlice(regions, 50, maxRegionLen, "region"); err != nil {
			return err
		}
	}
	return validateEnumSlice(c.Requirements, validOfferReqs, "requirements")
}

func validateStringSlice(items []string, maxCount, maxLen int, label string) error {
	if len(items) > maxCount {
		return validationError(fmt.Sprintf("%s list must contain at most %d entries", label, maxCount))
	}
	for _, item := range items {
		if strings.TrimSpace(item) == "" || !validPatchText(item, maxLen) {
			return validationError(fmt.Sprintf("%s entries must be non-empty UTF-8 text at most %d characters", label, maxLen))
		}
	}
	return nil
}

func validateOfferAvailabilityPatch(a OfferAvailabilityPatch) error {
	if !slices.Contains(validAvailabilityStat, a.Status) {
		return validationError("availability status must be yes, partial, or no")
	}
	if a.Reason.Set && a.Reason.Value != nil {
		if strings.TrimSpace(*a.Reason.Value) == "" || !validPatchText(*a.Reason.Value, maxShortNoteLen) {
			return validationError("availability reason must be non-empty UTF-8 text at most 500 characters")
		}
	}
	return nil
}

func validateOfferSourcePatch(s *OfferSourcePatch) error {
	if !slices.Contains(validSourceKinds, s.Kind) {
		return validationError("source kind is invalid")
	}
	if s.Name.Set && s.Name.Value != nil && (strings.TrimSpace(*s.Name.Value) == "" || !validPatchText(*s.Name.Value, maxLabelLen)) {
		return validationError("source name must be non-empty UTF-8 text at most 200 characters")
	}
	if s.URL.Set && s.URL.Value != nil {
		normalized, ok := normalizePatchURL(*s.URL.Value)
		if !ok {
			return validationError("source url must be an absolute HTTP(S) URL without credentials")
		}
		s.URL.Value = &normalized
	}
	if s.SeenAt.Set && !validPatchDate(s.SeenAt.Value) {
		return validationError("source seen_at must be between years 1 and 9999")
	}
	return nil
}

func validateAdMarking(m AdMarking) error {
	if strings.TrimSpace(m.Advertiser) == "" || !validPatchText(m.Advertiser, maxOfferTitleLen) {
		return validationError("ad_marking advertiser must be non-empty UTF-8 text")
	}
	if !innPattern.MatchString(m.INN) {
		return validationError("ad_marking inn must be 10 or 12 digits")
	}
	if strings.TrimSpace(m.ERID) == "" || !validPatchText(m.ERID, 100) || utf8.RuneCountInString(m.ERID) < 1 {
		return validationError("ad_marking erid must be non-empty UTF-8 text")
	}
	return nil
}
