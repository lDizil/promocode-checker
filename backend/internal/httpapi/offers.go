package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/go-faster/jx"
	"github.com/google/uuid"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/httpapi/oas"
)

const errOffersNotConfigured = "offers service not configured"

type offerBaseQuery struct {
	limit    int
	offset   int
	types    []oas.OfferType
	kind     oas.OptOfferKind
	category string
	query    string
	sort     oas.OptOfferSort
}

type offerFlagQuery struct {
	customerType oas.OptCustomerType
	minOrderMax  oas.OptInt64
	availInRF    oas.OptBool
	audiences    []oas.OfferAudience
	lifecycles   []oas.OfferLifecycle
	includeEnded oas.OptBool
}

func isPublicQueryOperation(name string) bool {
	switch name {
	case oas.ListMerchantsOperation,
		oas.ListPromoCodesOperation,
		oas.ListOffersOperation,
		oas.ListMerchantOffersOperation,
		oas.CheckOfferDuplicateOperation,
		oas.SearchCatalogOperation,
		oas.SuggestSearchOperation:
		return true
	default:
		return false
	}
}

func (h *handler) requireOffers() (Offers, bool) {
	if h.offers == nil {
		return nil, false
	}
	return h.offers, true
}

func (h *handler) ListOffers(ctx context.Context, params oas.ListOffersParams) (oas.ListOffersRes, error) {
	offers, ok := h.requireOffers()
	if !ok {
		return nil, errors.New(errOffersNotConfigured)
	}

	filter := buildOfferFilter(
		offerBaseQuery{limit: params.Limit.Value, offset: params.Offset.Value, types: params.Type, kind: params.Kind, category: params.Category.Value, query: params.Search.Value, sort: params.Sort},
		offerFlagQuery{customerType: params.CustomerType, minOrderMax: params.MinOrderMax, availInRF: params.AvailableInRf, audiences: params.Audience, lifecycles: params.Lifecycle, includeEnded: params.IncludeEnded},
	)
	filter.MerchantID = optionalValue(params.MerchantID.Get())
	applyOfferBooleanFlags(&filter, params.NoCard.Value, params.NoForeignCard.Value, params.NoKyc.Value, params.NoPhone.Value, params.Forever.Value, params.ReliableOnly.Value)

	result, err := offers.ListOffers(ctx, filter)
	if err != nil {
		return nil, err
	}
	return &oas.OfferPage{
		Items:   offerDTOs(result.Items),
		Total:   result.Total,
		Limit:   result.Limit,
		Offset:  result.Offset,
		HasMore: result.HasMore,
	}, nil
}

func (h *handler) ListMerchantOffers(ctx context.Context, params oas.ListMerchantOffersParams) (oas.ListMerchantOffersRes, error) {
	offers, ok := h.requireOffers()
	if !ok {
		return nil, errors.New(errOffersNotConfigured)
	}

	filter := buildOfferFilter(
		offerBaseQuery{limit: params.Limit.Value, offset: params.Offset.Value, types: params.Type, kind: params.Kind, query: params.Search.Value, sort: params.Sort},
		offerFlagQuery{customerType: params.CustomerType, minOrderMax: params.MinOrderMax, availInRF: params.AvailableInRf, audiences: params.Audience, lifecycles: params.Lifecycle, includeEnded: params.IncludeEnded},
	)
	applyOfferBooleanFlags(&filter, params.NoCard.Value, params.NoForeignCard.Value, params.NoKyc.Value, params.NoPhone.Value, params.Forever.Value, params.ReliableOnly.Value)

	result, err := offers.ListMerchantOffers(ctx, params.ID, filter)
	if err != nil {
		return nil, err
	}
	return &oas.MerchantOffersPage{
		Merchant: merchantProfileDTO(result.Merchant),
		Items:    offerDTOs(result.Items),
		Total:    result.Total,
		Limit:    result.Limit,
		Offset:   result.Offset,
		HasMore:  result.HasMore,
	}, nil
}

func (h *handler) GetOffer(ctx context.Context, params oas.GetOfferParams) (oas.GetOfferRes, error) {
	offers, ok := h.requireOffers()
	if !ok {
		return nil, errors.New(errOffersNotConfigured)
	}

	result, err := offers.GetOffer(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	dto := offerDTO(result)
	return &dto, nil
}

func (h *handler) GetRecentOffers(ctx context.Context) (oas.GetRecentOffersRes, error) {
	offers, ok := h.requireOffers()
	if !ok {
		return nil, errors.New(errOffersNotConfigured)
	}

	result, err := offers.GetRecentOffers(ctx)
	if err != nil {
		return nil, err
	}
	return &oas.RecentOffersResponse{
		Stats: oas.RecentOffersStats{
			VerifiedToday:  result.VerifiedToday,
			MerchantsCount: result.MerchantsCount,
		},
		JustNow:      offerDTOs(result.JustNow),
		EarlierToday: offerDTOs(result.EarlierToday),
	}, nil
}

func (h *handler) SearchCatalog(ctx context.Context, params oas.SearchCatalogParams) (oas.SearchCatalogRes, error) {
	offers, ok := h.requireOffers()
	if !ok {
		return nil, errors.New(errOffersNotConfigured)
	}

	filter := buildOfferFilter(
		offerBaseQuery{limit: params.Limit.Value, offset: params.Offset.Value, types: params.Type, kind: params.Kind, category: params.Category.Value, query: params.Q.Value, sort: params.Sort},
		offerFlagQuery{customerType: params.CustomerType, minOrderMax: params.MinOrderMax, availInRF: params.AvailableInRf, audiences: params.Audience, lifecycles: params.Lifecycle, includeEnded: params.IncludeEnded},
	)
	applyOfferBooleanFlags(&filter, params.NoCard.Value, params.NoForeignCard.Value, params.NoKyc.Value, params.NoPhone.Value, params.Forever.Value, params.ReliableOnly.Value)

	result, err := offers.SearchCatalog(ctx, filter)
	if err != nil {
		return nil, err
	}
	return &oas.SearchResponse{
		Query:          result.Query,
		Merchants:      merchantSummaryDTOs(result.Merchants),
		Offers:         offerDTOs(result.Offers),
		MerchantsTotal: result.MerchantsTotal,
		OffersTotal:    result.OffersTotal,
		Limit:          result.Limit,
		Offset:         result.Offset,
		HasMore:        result.HasMore,
	}, nil
}

func (h *handler) SuggestSearch(ctx context.Context, params oas.SuggestSearchParams) (oas.SuggestSearchRes, error) {
	offers, ok := h.requireOffers()
	if !ok {
		return nil, errors.New(errOffersNotConfigured)
	}

	limit := 0
	if params.Limit.Set {
		limit = params.Limit.Value
	}
	result, err := offers.SuggestSearch(ctx, params.Q.Value, limit)
	if err != nil {
		return nil, err
	}
	return &oas.SearchSuggestResponse{
		Items:      suggestItemDTOs(result.Items),
		DidYouMean: nilDidYouMean(result.DidYouMean),
	}, nil
}

func buildOfferFilter(base offerBaseQuery, flags offerFlagQuery) catalog.OfferFilter {
	includeEnded := true
	if flags.includeEnded.Set {
		includeEnded = flags.includeEnded.Value
	}
	return catalog.OfferFilter{
		Page:          catalog.Page{Limit: base.limit, Offset: base.offset},
		OfferTypes:    stringSlice(base.types),
		Kind:          string(base.kind.Value),
		Category:      base.category,
		CustomerType:  string(flags.customerType.Value),
		MinOrderMax:   optionalValue(flags.minOrderMax.Get()),
		AvailableInRF: optionalValue(flags.availInRF.Get()),
		Audiences:     stringSlice(flags.audiences),
		Lifecycles:    stringSlice(flags.lifecycles),
		IncludeEnded:  includeEnded,
		Query:         base.query,
		Sort:          string(base.sort.Value),
	}
}

func applyOfferBooleanFlags(filter *catalog.OfferFilter, noCard, noForeignCard, noKYC, noPhone, forever, reliableOnly bool) {
	filter.NoCard = noCard
	filter.NoForeignCard = noForeignCard
	filter.NoKYC = noKYC
	filter.NoPhone = noPhone
	filter.Forever = forever
	filter.ReliableOnly = reliableOnly
}

func merchantFromProfileDTO(m catalog.MerchantProfile) oas.Merchant {
	faq := make([]oas.MerchantFAQItem, len(m.FAQ))
	for i, item := range m.FAQ {
		faq[i] = oas.MerchantFAQItem{Question: item.Question, Answer: item.Answer}
	}
	return oas.Merchant{
		ID:                  m.ID,
		Name:                m.Name,
		SiteURL:             m.SiteURL,
		Description:         optDTO(m.Description, oas.NewOptString),
		Slug:                oas.NewOptString(m.Slug),
		LogoURL:             optNilString(m.LogoURL),
		Category:            oas.NewOptString(m.Category),
		CategorySlug:        oas.NewOptString(m.CategorySlug),
		OfferCount:          oas.NewOptInt64(m.OfferCount),
		Featured:            oas.NewOptBool(m.Featured),
		UpdatedAt:           optNilDateTime(m.UpdatedAt),
		HowToApply:          nonNilSlice(m.HowToApply),
		Faq:                 faq,
		LastWorkingCodeAt:   optNilDateTime(m.LastWorkingCodeAt),
		VerificationEnabled: m.VerificationEnabled,
		VerificationMessage: verificationMessageOpt(m.VerificationEnabled),
	}
}

func offerDTOs(items []catalog.Offer) []oas.Offer {
	out := make([]oas.Offer, len(items))
	for i := range items {
		out[i] = offerDTO(items[i])
	}
	return out
}

func offerDTO(o catalog.Offer) oas.Offer {
	return oas.Offer{
		ID:         o.ID,
		Type:       oas.OfferType(o.Type),
		MerchantID: o.MerchantID,
		Merchant: oas.OfferMerchant{
			ID:      o.Merchant.ID,
			Slug:    o.Merchant.Slug,
			Name:    o.Merchant.Name,
			SiteURL: o.Merchant.SiteURL,
			LogoURL: nilString(o.Merchant.LogoURL),
		},
		Title:               o.Title,
		DescriptionShort:    nilString(o.DescriptionShort),
		MechanicText:        nilString(o.MechanicText),
		Code:                nilString(o.Code),
		Category:            o.Category,
		CategorySlug:        o.CategorySlug,
		Value:               offerValueDTO(o.Value),
		Conditions:          offerConditionsDTO(o.Conditions),
		Availability:        nilOfferAvailability(o.Availability),
		StartsAt:            nilDateTime(o.StartsAt),
		ExpiresAt:           nilDateTime(o.ExpiresAt),
		EndedAt:             nilDateTime(o.EndedAt),
		ClockStart:          nilClockStart(o.ClockStart),
		AfterEnd:            nilString(o.AfterEnd),
		Gotchas:             nonNilSlice(o.Gotchas),
		Eligibility:         nilOfferEligibility(o.Eligibility),
		HowToGet:            howToGetDTOs(o.HowToGet),
		FailReasons:         failReasonsDTOs(o.FailReasons),
		Audience:            enumSlice[oas.OfferAudience](o.Audience),
		Source:              nilOfferSource(o.Source),
		ApplyURL:            o.ApplyURL,
		TargetURL:           o.TargetURL,
		AdMarking:           nilAdMarking(o.AdMarking),
		Verification:        offerVerificationDTO(o.Verification),
		VerificationEnabled: o.VerificationEnabled,
		VerificationMessage: verificationMessageOpt(o.VerificationEnabled),
		Lifecycle:           oas.OfferLifecycle(o.Lifecycle),
		ChangedNote:         nilString(o.ChangedNote),
		History:             offerHistoryDTOs(o.History),
	}
}

func offerValueDTO(v catalog.OfferValue) oas.OfferValue {
	return oas.OfferValue{
		Kind:         oas.OfferValueKind(v.Kind),
		Amount:       v.Amount,
		Value:        nilString(v.Value),
		Currency:     nilString(v.Currency),
		DurationDays: nilInt32(v.DurationDays),
		Label:        nilString(v.Label),
	}
}

func offerConditionsDTO(c catalog.OfferConditions) oas.OfferConditions {
	return oas.OfferConditions{
		CustomerType:      oas.CustomerType(c.CustomerType),
		Platform:          oas.Platform(c.Platform),
		MinOrder:          nilFloat64(c.MinOrder),
		MinOrderMinor:     nilInt64(c.MinOrderMinor),
		MinOrderCurrency:  nilString(c.MinOrderCurrency),
		CategoriesInclude: nonNilSlice(c.CategoriesInclude),
		CategoriesExclude: nonNilSlice(c.CategoriesExclude),
		// Preserve nil as JSON null ("unknown stackability") vs empty slice ("not stackable").
		StackableWith: c.StackableWith,
		RegionAllow:   nonNilSlice(c.RegionAllow),
		RegionDeny:    nonNilSlice(c.RegionDeny),
		Requirements:  enumSlice[oas.OfferRequirement](c.Requirements),
	}
}

func offerVerificationDTO(v catalog.OfferVerification) oas.OfferVerification {
	return oas.OfferVerification{
		LastCheckedAt: nilDateTime(v.LastCheckedAt),
		Method:        nilVerificationMethod(v.Method),
		Score:         nilInt32(v.Score),
		Success7d:     int(v.Success7d),
		Fail7d:        int(v.Fail7d),
		CheckStatus:   nilCheckStatus(v.CheckStatus),
		CheckContext:  nilOfferCheckContext(v.CheckContext),
	}
}

func failReasonsDTOs(items []catalog.FailReasonStat) []oas.FailReasonStat {
	out := make([]oas.FailReasonStat, len(items))
	for i, r := range items {
		out[i] = oas.FailReasonStat{Reason: r.Reason, Count: r.Count}
	}
	return out
}

func howToGetDTOs(items []catalog.OfferHowToGetStep) []oas.OfferHowToGetStep {
	out := make([]oas.OfferHowToGetStep, len(items))
	for i, step := range items {
		out[i] = oas.OfferHowToGetStep{
			Title:       step.Title,
			Description: nilString(step.Description),
		}
	}
	return out
}

func offerHistoryDTOs(items []catalog.OfferHistoryItem) []oas.OfferHistoryItem {
	out := make([]oas.OfferHistoryItem, len(items))
	for i := range items {
		item := &items[i]
		dto := oas.OfferHistoryItem{
			ID:          item.ID,
			Date:        item.Date,
			EventType:   oas.OfferHistoryEventType(item.EventType),
			Title:       item.Title,
			Description: nilString(item.Description),
			State:       oas.OfferHistoryState(item.State),
		}
		if oldValues, ok := rawMapValues[oas.OfferHistoryItemOldValues](item.OldValues); ok {
			dto.OldValues = oas.NewOptOfferHistoryItemOldValues(oldValues)
		}
		if newValues, ok := rawMapValues[oas.OfferHistoryItemNewValues](item.NewValues); ok {
			dto.NewValues = oas.NewOptOfferHistoryItemNewValues(newValues)
		}
		out[i] = dto
	}
	return out
}

func merchantSummaryDTOs(items []catalog.MerchantSummary) []oas.MerchantSummary {
	out := make([]oas.MerchantSummary, len(items))
	for i, m := range items {
		out[i] = oas.MerchantSummary{
			ID:                  m.ID,
			Slug:                m.Slug,
			Name:                m.Name,
			SiteURL:             m.SiteURL,
			LogoURL:             nilString(m.LogoURL),
			Category:            m.Category,
			CategorySlug:        m.CategorySlug,
			OfferCount:          m.OfferCount,
			Featured:            m.Featured,
			VerificationEnabled: m.VerificationEnabled,
			VerificationMessage: verificationMessageOpt(m.VerificationEnabled),
		}
	}
	return out
}

func merchantProfileDTO(m catalog.MerchantProfile) oas.MerchantProfile {
	faq := make([]oas.MerchantFAQItem, len(m.FAQ))
	for i, item := range m.FAQ {
		faq[i] = oas.MerchantFAQItem{Question: item.Question, Answer: item.Answer}
	}
	return oas.MerchantProfile{
		ID:                  m.ID,
		Slug:                m.Slug,
		Name:                m.Name,
		SiteURL:             m.SiteURL,
		LogoURL:             nilString(m.LogoURL),
		Description:         nilString(m.Description),
		Category:            m.Category,
		CategorySlug:        m.CategorySlug,
		OfferCount:          m.OfferCount,
		Featured:            m.Featured,
		UpdatedAt:           nilDateTime(m.UpdatedAt),
		HowToApply:          nonNilSlice(m.HowToApply),
		Faq:                 faq,
		LastWorkingCodeAt:   nilDateTime(m.LastWorkingCodeAt),
		VerificationEnabled: m.VerificationEnabled,
		VerificationMessage: verificationMessageOpt(m.VerificationEnabled),
	}
}

func suggestItemDTOs(items []catalog.SearchSuggestItem) []oas.SearchSuggestItem {
	out := make([]oas.SearchSuggestItem, len(items))
	for i, item := range items {
		out[i] = oas.SearchSuggestItem{
			Kind:         oas.SearchSuggestKind(item.Kind),
			ID:           item.ID,
			Title:        item.Title,
			Subtitle:     nilString(item.Subtitle),
			MerchantID:   optNilUUID(item.MerchantID),
			Slug:         nilString(item.Slug),
			LogoURL:      nilString(item.LogoURL),
			CategorySlug: nilString(item.CategorySlug),
			OfferCount:   nilInt64(item.OfferCount),
		}
	}
	return out
}

func verificationMessageOpt(enabled bool) oas.OptString {
	if enabled {
		return oas.OptString{}
	}
	return oas.NewOptString(catalog.VerificationUnavailableMessage)
}

func stringSlice[T ~string](in []T) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, len(in))
	for i, v := range in {
		out[i] = string(v)
	}
	return out
}

func enumSlice[T ~string](in []string) []T {
	out := make([]T, len(in))
	for i, v := range in {
		out[i] = T(v)
	}
	return out
}

func nonNilSlice[T any](in []T) []T {
	if in == nil {
		return []T{}
	}
	return in
}

func rawMapValues[M ~map[string]jx.Raw](raw json.RawMessage) (M, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, false
	}
	var decoded map[string]json.RawMessage
	if err := json.Unmarshal(raw, &decoded); err != nil || len(decoded) == 0 {
		return nil, false
	}
	out := make(M, len(decoded))
	for k, v := range decoded {
		out[k] = jx.Raw(v)
	}
	return out, true
}

func optNilUUID(v *uuid.UUID) oas.OptNilUUID {
	if v == nil {
		return oas.OptNilUUID{Set: true, Null: true}
	}
	return oas.NewOptNilUUID(*v)
}

func optNilString(v *string) oas.OptNilString {
	if v == nil {
		return oas.OptNilString{Set: true, Null: true}
	}
	return oas.NewOptNilString(*v)
}

func optNilDateTime(v *time.Time) oas.OptNilDateTime {
	if v == nil {
		return oas.OptNilDateTime{Set: true, Null: true}
	}
	return oas.NewOptNilDateTime(v.UTC())
}

func nilString(v *string) oas.NilString {
	if v == nil {
		return oas.NilString{Null: true}
	}
	return oas.NewNilString(*v)
}

func nilDateTime(v *time.Time) oas.NilDateTime {
	if v == nil {
		return oas.NilDateTime{Null: true}
	}
	return oas.NewNilDateTime(v.UTC())
}

func nilFloat64(v *float64) oas.NilFloat64 {
	if v == nil {
		return oas.NilFloat64{Null: true}
	}
	return oas.NewNilFloat64(*v)
}

func nilInt64(v *int64) oas.NilInt64 {
	if v == nil {
		return oas.NilInt64{Null: true}
	}
	return oas.NewNilInt64(*v)
}

func nilInt32(v *int32) oas.NilInt {
	if v == nil {
		return oas.NilInt{Null: true}
	}
	return oas.NewNilInt(int(*v))
}

func nilClockStart(v *string) oas.NilClockStart {
	if v == nil {
		return oas.NilClockStart{Null: true}
	}
	return oas.NewNilClockStart(oas.ClockStart(*v))
}

func nilVerificationMethod(v *string) oas.NilVerificationMethod {
	if v == nil {
		return oas.NilVerificationMethod{Null: true}
	}
	return oas.NewNilVerificationMethod(oas.VerificationMethod(*v))
}

func nilCheckStatus(v *string) oas.NilCheckStatus {
	if v == nil {
		return oas.NilCheckStatus{Null: true}
	}
	return oas.NewNilCheckStatus(oas.CheckStatus(*v))
}

func nilCustomerType(v *string) oas.NilCustomerType {
	if v == nil {
		return oas.NilCustomerType{Null: true}
	}
	return oas.NewNilCustomerType(oas.CustomerType(*v))
}

func nilPlatform(v *string) oas.NilPlatform {
	if v == nil {
		return oas.NilPlatform{Null: true}
	}
	return oas.NewNilPlatform(oas.Platform(*v))
}

func nilOfferCheckContext(v *catalog.CheckContext) oas.NilOfferCheckContext {
	if v == nil {
		return oas.NilOfferCheckContext{Null: true}
	}
	return oas.NewNilOfferCheckContext(oas.OfferCheckContext{
		CustomerType: nilCustomerType(v.CustomerType),
		Platform:     nilPlatform(v.Platform),
	})
}

func nilOfferEligibility(v *catalog.OfferEligibility) oas.NilOfferEligibility {
	if v == nil {
		return oas.NilOfferEligibility{Null: true}
	}
	return oas.NewNilOfferEligibility(oas.OfferEligibility{
		Region:           v.Region,
		AccountType:      v.AccountType,
		AccountRule:      v.AccountRule,
		Duration:         v.Duration,
		RequirementsNote: nilString(v.RequirementsNote),
	})
}

func nilOfferAvailability(v *catalog.OfferAvailability) oas.NilOfferAvailability {
	if v == nil {
		return oas.NilOfferAvailability{Null: true}
	}
	return oas.NewNilOfferAvailability(oas.OfferAvailability{
		Status: oas.OfferAvailabilityStatus(v.Status),
		Reason: nilString(v.Reason),
	})
}

func nilOfferSource(v *catalog.OfferSource) oas.NilOfferSource {
	if v == nil {
		return oas.NilOfferSource{Null: true}
	}
	return oas.NewNilOfferSource(oas.OfferSource{
		Kind:   oas.OfferSourceKind(v.Kind),
		Name:   nilString(v.Name),
		URL:    nilString(v.URL),
		SeenAt: nilDateTime(v.SeenAt),
	})
}

func nilAdMarking(v *catalog.AdMarking) oas.NilAdMarking {
	if v == nil {
		return oas.NilAdMarking{Null: true}
	}
	return oas.NewNilAdMarking(oas.AdMarking{
		Advertiser: v.Advertiser,
		Inn:        v.INN,
		Erid:       v.ERID,
	})
}

func nilDidYouMean(v *catalog.DidYouMean) oas.NilDidYouMean {
	if v == nil {
		return oas.NilDidYouMean{Null: true}
	}
	return oas.NewNilDidYouMean(oas.DidYouMean{
		MerchantID: v.MerchantID,
		Name:       v.Name,
		Slug:       v.Slug,
	})
}
