package httpapi

import (
	"context"
	"errors"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/httpapi/oas"
)

const errAdminCatalogNotConfigured = "admin catalog service not configured"

func (h *handler) requireAdminCatalog() (AdminCatalog, bool) {
	if h.adminCatalog == nil {
		return nil, false
	}
	return h.adminCatalog, true
}

func (h *handler) CreateAdminMerchant(ctx context.Context, request *oas.CreateMerchantRequest) (oas.CreateAdminMerchantRes, error) {
	adminCatalog, ok := h.requireAdminCatalog()
	if !ok {
		return nil, errors.New(errAdminCatalogNotConfigured)
	}

	faq := make([]catalog.MerchantFAQItem, len(request.Faq))
	for i, item := range request.Faq {
		faq[i] = catalog.MerchantFAQItem{Question: item.Question, Answer: item.Answer}
	}
	merchant, err := adminCatalog.CreateAdminMerchant(ctx, catalog.CreateMerchantInput{
		Name:                request.Name,
		SiteURL:             request.SiteURL,
		Slug:                optionalValue(request.Slug.Get()),
		Description:         optionalValue(request.Description.Get()),
		Category:            optionalValue(request.Category.Get()),
		LogoURL:             optionalValue(request.LogoURL.Get()),
		Featured:            request.Featured.Value,
		HowToApply:          request.HowToApply,
		FAQ:                 faq,
		Visible:             optBoolDefault(request.Visible, true),
		VerificationEnabled: optBoolDefault(request.VerificationEnabled, true),
	})
	if err != nil {
		return nil, err
	}
	dto := adminMerchantDTO(merchant)
	return &dto, nil
}

func (h *handler) CreateAdminOffer(ctx context.Context, request *oas.CreateOfferRequest) (oas.CreateAdminOfferRes, error) {
	adminCatalog, ok := h.requireAdminCatalog()
	if !ok {
		return nil, errors.New(errAdminCatalogNotConfigured)
	}

	pubStatus := catalog.PublicationStatusPublished
	if request.PublicationStatus.Set {
		pubStatus = string(request.PublicationStatus.Value)
	}
	var cond catalog.OfferConditionsInput
	if c := optionalOfferConditions(request.Conditions); c != nil {
		cond = *c
	}

	offer, err := adminCatalog.CreateAdminOffer(ctx, catalog.CreateOfferInput{
		MerchantID: request.MerchantID,
		OfferCoreInput: offerCoreFromFields(
			request.OfferType,
			request.Code,
			request.Category,
			request.Benefit,
			request.IsPersonal.Value,
			request.IsOneTime.Value,
		),
		Conditions:        cond,
		ValidFrom:         optionalValue(request.ValidFrom.Get()),
		ValidUntil:        optionalValue(request.ValidUntil.Get()),
		SourceKind:        optionalString(request.SourceKind.Get()),
		SourceURL:         optionalValue(request.SourceURL.Get()),
		PublicationStatus: pubStatus,
		OfferDetails:      offerDetailsFromSource(request),
	})
	if err != nil {
		return nil, err
	}
	dto := offerDTO(offer)
	return &dto, nil
}

func (h *handler) RecordManualOfferCheck(
	ctx context.Context,
	request *oas.ManualCheckRequest,
	params oas.RecordManualOfferCheckParams,
) (oas.RecordManualOfferCheckRes, error) {
	adminCatalog, ok := h.requireAdminCatalog()
	if !ok {
		return nil, errors.New(errAdminCatalogNotConfigured)
	}

	var discount *catalog.OfferBenefitInput
	if d, set := request.Discount.Get(); set {
		mapped := offerBenefitFromDTO(d)
		discount = &mapped
	}
	customerType := string(oas.CustomerTypeUnknown)
	if request.CustomerType.Set {
		customerType = string(request.CustomerType.Value)
	}
	platform := string(oas.PlatformUnknown)
	if request.Platform.Set {
		platform = string(request.Platform.Value)
	}

	res, err := adminCatalog.RecordManualCheck(ctx, params.ID, catalog.ManualCheckInput{
		Status:           string(request.Status),
		CheckedAt:        optionalValue(request.CheckedAt.Get()),
		CustomerType:     customerType,
		Platform:         platform,
		Discount:         discount,
		MinOrderMinor:    optionalValue(request.MinOrderMinor.Get()),
		MinOrderCurrency: optionalString(request.MinOrderCurrency.Get()),
		ConditionsNote:   optionalValue(request.ConditionsNote.Get()),
		ReasonCode:       optionalValue(request.ReasonCode.Get()),
		Note:             optionalValue(request.Note.Get()),
	})
	if err != nil {
		return nil, err
	}
	return manualCheckDTO(res), nil
}

func manualCheckDTO(res catalog.ManualCheckResult) *oas.ManualCheckResponse {
	var discount oas.NilOfferBenefitInput
	if res.Discount == nil {
		discount = oas.NilOfferBenefitInput{Null: true}
	} else {
		discount = oas.NewNilOfferBenefitInput(oas.OfferBenefitInput{
			Kind:         oas.OfferBenefitKindInput(res.Discount.Kind),
			Value:        optDTO(res.Discount.Value, oas.NewOptNilString),
			Currency:     optStringAs(res.Discount.Currency, oas.NewOptNilCurrency),
			DurationDays: optDTO(res.Discount.DurationDays, oas.NewOptNilInt32),
			Label:        optDTO(res.Discount.Label, oas.NewOptNilString),
		})
	}
	var minOrderCur oas.NilCurrency
	if res.MinOrderCurrency == nil {
		minOrderCur = oas.NilCurrency{Null: true}
	} else {
		minOrderCur = oas.NewNilCurrency(oas.Currency(*res.MinOrderCurrency))
	}
	return &oas.ManualCheckResponse{
		ID:        res.ID,
		OfferID:   res.OfferID,
		Method:    oas.ManualCheckResponseMethodManual,
		Status:    oas.CheckStatus(res.Status),
		CheckedAt: res.CheckedAt,
		Context: oas.CheckContext{
			CustomerType: optStringAs(res.Context.CustomerType, oas.NewOptCustomerType),
			Platform:     optStringAs(res.Context.Platform, oas.NewOptPlatform),
		},
		Discount:         discount,
		MinOrderMinor:    nilInt64(res.MinOrderMinor),
		MinOrderCurrency: minOrderCur,
		ConditionsNote:   nilString(res.ConditionsNote),
		ReasonCode:       nilString(res.ReasonCode),
		Note:             nilString(res.Note),
	}
}

func offerCoreFromFields(
	offerType oas.OptOfferType,
	code oas.OptNilString,
	category string,
	benefit oas.OfferBenefitInput,
	isPersonal bool,
	isOneTime bool,
) catalog.OfferCoreInput {
	return catalog.OfferCoreInput{
		OfferType:  offerTypeOrDefault(offerType),
		Code:       optionalValue(code.Get()),
		Category:   category,
		Benefit:    offerBenefitFromDTO(benefit),
		IsPersonal: isPersonal,
		IsOneTime:  isOneTime,
	}
}

func offerTypeOrDefault(opt oas.OptOfferType) string {
	if opt.Set {
		return string(opt.Value)
	}
	return "promo_code"
}

func offerBenefitFromDTO(b oas.OfferBenefitInput) catalog.OfferBenefitInput {
	return catalog.OfferBenefitInput{
		Kind:         string(b.Kind),
		Value:        optionalValue(b.Value.Get()),
		Currency:     optionalString(b.Currency.Get()),
		DurationDays: optionalValue(b.DurationDays.Get()),
		Label:        optionalValue(b.Label.Get()),
	}
}

func optionalOfferConditions(opt oas.OptNilOfferConditionsInput) *catalog.OfferConditionsInput {
	c, ok := opt.Get()
	if !ok {
		return nil
	}
	var stackableWith *[]string
	if list, set := c.StackableWith.Get(); set {
		copied := make([]string, len(list))
		copy(copied, list)
		stackableWith = &copied
	}
	var requirements []string
	if len(c.Requirements) > 0 {
		requirements = make([]string, len(c.Requirements))
		for i, req := range c.Requirements {
			requirements[i] = string(req)
		}
	}
	var audience []string
	if len(c.Audience) > 0 {
		audience = make([]string, len(c.Audience))
		for i, aud := range c.Audience {
			audience[i] = string(aud)
		}
	}
	return &catalog.OfferConditionsInput{
		CustomerType:     string(c.CustomerType.Value),
		Platform:         string(c.Platform.Value),
		MinOrderMinor:    optionalValue(c.MinOrderMinor.Get()),
		MinOrderCurrency: optionalString(c.MinOrderCurrency.Get()),
		IncludeProducts:  c.IncludeProducts,
		ExcludeProducts:  c.ExcludeProducts,
		StackableWith:    stackableWith,
		RegionAllow:      c.RegionAllow,
		RegionDeny:       c.RegionDeny,
		Requirements:     requirements,
		Audience:         audience,
	}
}

type offerDetailsSource interface {
	GetTitle() oas.OptNilString
	GetDescriptionShort() oas.OptNilString
	GetMechanicText() oas.OptNilString
	GetAvailableInRf() oas.OptNilOfferAvailabilityStatus
	GetAvailabilityReason() oas.OptNilString
	GetClockStart() oas.OptNilClockStart
	GetAfterEnd() oas.OptNilString
	GetGotchas() []string
	GetEligibility() oas.OptNilOfferEligibilityInput
	GetHowToGet() []oas.OfferHowToGetStepInput
	GetTargetURL() oas.OptNilString
	GetSourceName() oas.OptNilString
	GetAdMarking() oas.OptNilAdMarking
}

func offerDetailsFromSource(src offerDetailsSource) catalog.OfferDetails {
	var eligibility *catalog.OfferEligibility
	if el, ok := src.GetEligibility().Get(); ok {
		eligibility = &catalog.OfferEligibility{
			Region:           el.Region,
			AccountType:      el.AccountType,
			AccountRule:      el.AccountRule,
			Duration:         el.Duration,
			RequirementsNote: optionalValue(el.RequirementsNote.Get()),
		}
	}
	rawSteps := src.GetHowToGet()
	var howToGet []catalog.OfferHowToGetStep
	if rawSteps != nil {
		howToGet = make([]catalog.OfferHowToGetStep, len(rawSteps))
		for i, step := range rawSteps {
			howToGet[i] = catalog.OfferHowToGetStep{
				Title:       step.Title,
				Description: optionalValue(step.Description.Get()),
			}
		}
	}
	var adMarking *catalog.AdMarking
	if am, ok := src.GetAdMarking().Get(); ok {
		adMarking = &catalog.AdMarking{
			Advertiser: am.Advertiser,
			INN:        am.Inn,
			ERID:       am.Erid,
		}
	}
	return catalog.OfferDetails{
		Title:              optionalValue(src.GetTitle().Get()),
		DescriptionShort:   optionalValue(src.GetDescriptionShort().Get()),
		MechanicText:       optionalValue(src.GetMechanicText().Get()),
		AvailableInRF:      optionalString(src.GetAvailableInRf().Get()),
		AvailabilityReason: optionalValue(src.GetAvailabilityReason().Get()),
		ClockStart:         optionalString(src.GetClockStart().Get()),
		AfterEnd:           optionalValue(src.GetAfterEnd().Get()),
		Gotchas:            src.GetGotchas(),
		Eligibility:        eligibility,
		HowToGet:           howToGet,
		TargetURL:          optionalValue(src.GetTargetURL().Get()),
		SourceName:         optionalValue(src.GetSourceName().Get()),
		AdMarking:          adMarking,
	}
}

func optBoolDefault(v oas.OptBool, def bool) bool {
	if v.Set {
		return v.Value
	}
	return def
}
