package catalog

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

const (
	offerTypePromoCode    = "promo_code"
	maxSubmissionValueLen = 120
	maxSubmissionNoteLen  = 500
	maxOfferTitleLen      = 300
	maxOfferTextLen       = 1000
	maxHowToGetSteps      = 20
	maxGotchas            = 30
	maxListTagItems       = 50
)

var (
	adminOfferCodePattern     = regexp.MustCompile(`^[A-Z0-9_-]{2,64}$`)
	innPattern                = regexp.MustCompile(`^\d{10}(\d{2})?$`)
	validAvailabilityStatuses = []string{"yes", "partial", "no"}
	validClockStarts          = []string{"registration", "activation"}
	validRequirements         = []string{"card", "foreign_card", "phone", "kyc", "corporate_domain", "student_status"}
)

type OfferBenefitInput struct {
	Kind         string
	Value        *string
	Currency     *string
	DurationDays *int32
	Label        *string
}

type OfferConditionsInput struct {
	CustomerType     string
	Platform         string
	MinOrderMinor    *int64
	MinOrderCurrency *string
	IncludeProducts  []string
	ExcludeProducts  []string
	StackableWith    *[]string
	RegionAllow      []string
	RegionDeny       []string
	Requirements     []string
	Audience         []string
}

type OfferDetails struct {
	Title              *string
	DescriptionShort   *string
	MechanicText       *string
	AvailableInRF      *string
	AvailabilityReason *string
	ClockStart         *string
	AfterEnd           *string
	Gotchas            []string
	Eligibility        *OfferEligibility
	HowToGet           []OfferHowToGetStep
	TargetURL          *string
	SourceName         *string
	AdMarking          *AdMarking
}

type OfferCoreInput struct {
	OfferType  string
	Code       *string
	Category   string
	Benefit    OfferBenefitInput
	IsPersonal bool
	IsOneTime  bool
}

type offerCorePolicy struct {
	forbidPersonal bool
	allowNilCode   bool
}

func normalizeOfferCore(core OfferCoreInput, policy offerCorePolicy) (OfferCoreInput, error) {
	if core.OfferType == "" {
		core.OfferType = offerTypePromoCode
	}
	if !slices.Contains(validOfferTypes, core.OfferType) {
		return OfferCoreInput{}, validationError("offer_type contains an unsupported value")
	}
	if policy.forbidPersonal && (core.IsPersonal || core.IsOneTime) {
		return OfferCoreInput{}, validationError("personal and one-time codes cannot be published")
	}
	if err := normalizeOptionalOfferCode(&core.Code, policy.allowNilCode); err != nil {
		return OfferCoreInput{}, err
	}
	var err error
	if core.Category, err = requireTrimmedText(core.Category, "category", maxCategoryLen); err != nil {
		return OfferCoreInput{}, err
	}
	if core.Benefit, err = normalizeOfferBenefit(core.Benefit, core.OfferType); err != nil {
		return OfferCoreInput{}, err
	}
	return core, nil
}

func normalizeOptionalOfferCode(code **string, allowEmptyToNil bool) error {
	if *code == nil {
		return nil
	}
	trimmed := strings.ToUpper(strings.TrimSpace(**code))
	if trimmed == "" && allowEmptyToNil {
		*code = nil
		return nil
	}
	if !adminOfferCodePattern.MatchString(trimmed) {
		return validationError("code must be 2 to 64 ASCII letters, digits, hyphens, or underscores")
	}
	*code = &trimmed
	return nil
}

func normalizeOfferBenefit(b OfferBenefitInput, offerType string) (OfferBenefitInput, error) {
	if err := normalizeOptionalText(&b.Label, "benefit.label", maxSubmissionValueLen); err != nil {
		return OfferBenefitInput{}, err
	}
	if b.DurationDays != nil && *b.DurationDays <= 0 {
		return OfferBenefitInput{}, validationError("benefit.duration_days must be positive")
	}

	switch b.Kind {
	case benefitKindPercent, "free_shipping":
		if err := validateBenefit(Benefit{Kind: b.Kind, Value: b.Value, Currency: b.Currency}); err != nil {
			return OfferBenefitInput{}, err
		}
		return b, nil
	case "fixed":
		return normalizeFixedBenefit(b, offerType)
	case "credit":
		if _, err := parsePositiveDecimal(b.Value, "benefit.value"); err != nil {
			return OfferBenefitInput{}, err
		}
		if b.Currency == nil || !currencyPattern.MatchString(*b.Currency) {
			return OfferBenefitInput{}, validationError("credit benefit currency must be three uppercase letters")
		}
		return b, nil
	case "quota":
		return normalizeQuotaBenefit(b)
	default:
		return OfferBenefitInput{}, validationError("benefit.kind must be percent, fixed, free_shipping, credit, or quota")
	}
}

func normalizeFixedBenefit(b OfferBenefitInput, offerType string) (OfferBenefitInput, error) {
	if b.Label == nil || offerType == offerTypePromoCode {
		if err := validateBenefit(Benefit{Kind: b.Kind, Value: b.Value, Currency: b.Currency}); err != nil {
			return OfferBenefitInput{}, err
		}
		return b, nil
	}
	if b.Value == nil {
		return b, nil
	}
	val, err := parseNonNegativeDecimal(*b.Value, "benefit.value")
	if err != nil {
		return OfferBenefitInput{}, err
	}
	if val.Sign() > 0 && (b.Currency == nil || !currencyPattern.MatchString(*b.Currency)) {
		return OfferBenefitInput{}, validationError("fixed benefit currency must be three uppercase letters when value > 0")
	}
	return b, nil
}

func normalizeQuotaBenefit(b OfferBenefitInput) (OfferBenefitInput, error) {
	if b.Value == nil && b.Label == nil {
		return OfferBenefitInput{}, validationError("quota benefit requires value or label")
	}
	if b.Value != nil {
		if _, err := parseNonNegativeDecimal(*b.Value, "benefit.value"); err != nil {
			return OfferBenefitInput{}, err
		}
	}
	if b.Currency != nil && !currencyPattern.MatchString(*b.Currency) {
		return OfferBenefitInput{}, validationError("benefit.currency must be three uppercase letters")
	}
	return b, nil
}

func normalizeOfferConditions(c OfferConditionsInput) (OfferConditionsInput, error) {
	if c.CustomerType == "" {
		c.CustomerType = conditionValueUnknown
	}
	if c.Platform == "" {
		c.Platform = conditionValueUnknown
	}
	if err := validateConditions(Conditions{
		CustomerType:     c.CustomerType,
		Platform:         c.Platform,
		MinOrderMinor:    c.MinOrderMinor,
		MinOrderCurrency: c.MinOrderCurrency,
		IncludeProducts:  c.IncludeProducts,
		ExcludeProducts:  c.ExcludeProducts,
	}); err != nil {
		return OfferConditionsInput{}, err
	}
	if c.StackableWith != nil {
		list := *c.StackableWith
		if err := normalizeTextList(&list, "conditions.stackable_with", maxListTagItems, maxProductNameLen); err != nil {
			return OfferConditionsInput{}, err
		}
		c.StackableWith = &list
	}
	if err := normalizeTextList(&c.RegionAllow, "conditions.region_allow", maxListTagItems, 32); err != nil {
		return OfferConditionsInput{}, err
	}
	if err := normalizeTextList(&c.RegionDeny, "conditions.region_deny", maxListTagItems, 32); err != nil {
		return OfferConditionsInput{}, err
	}
	if len(c.Requirements) == 0 {
		c.Requirements = nil
	} else if err := validateEnumSlice(c.Requirements, validRequirements, "conditions.requirements"); err != nil {
		return OfferConditionsInput{}, err
	}
	if len(c.Audience) == 0 {
		// Preserve SQL NULL so public_offers treats omitted audience as default ["individual"].
		c.Audience = nil
	} else if err := validateEnumSlice(c.Audience, validOfferAudiences, "conditions.audience"); err != nil {
		return OfferConditionsInput{}, err
	}
	return c, nil
}

func normalizeOfferDetails(d *OfferDetails) error {
	if err := normalizeOfferDetailTexts(d); err != nil {
		return err
	}
	if err := normalizeTextList(&d.Gotchas, "gotchas", maxGotchas, maxSubmissionNoteLen); err != nil {
		return err
	}
	if err := normalizeEligibility(&d.Eligibility); err != nil {
		return err
	}
	if err := normalizeHowToGetSteps(&d.HowToGet); err != nil {
		return err
	}
	if d.TargetURL != nil {
		if err := normalizeRequiredPatchURL(d.TargetURL, "target_url"); err != nil {
			return err
		}
	}
	if d.AdMarking != nil {
		if err := normalizeAdMarking(d.AdMarking); err != nil {
			return err
		}
	}
	return nil
}

func normalizeOfferDetailTexts(d *OfferDetails) error {
	if err := normalizeOptionalText(&d.Title, "title", maxOfferTitleLen); err != nil {
		return err
	}
	if err := normalizeOptionalText(&d.DescriptionShort, "description_short", maxOfferTextLen); err != nil {
		return err
	}
	if err := normalizeOptionalText(&d.MechanicText, "mechanic_text", maxOfferTextLen); err != nil {
		return err
	}
	if d.AvailableInRF != nil && !slices.Contains(validAvailabilityStatuses, *d.AvailableInRF) {
		return validationError("available_in_rf must be yes, partial, or no")
	}
	if err := normalizeOptionalText(&d.AvailabilityReason, "availability_reason", maxSubmissionNoteLen); err != nil {
		return err
	}
	if d.AvailabilityReason != nil && d.AvailableInRF == nil {
		return validationError("availability_reason requires available_in_rf")
	}
	if d.ClockStart != nil && !slices.Contains(validClockStarts, *d.ClockStart) {
		return validationError("clock_start must be registration or activation")
	}
	if err := normalizeOptionalText(&d.AfterEnd, "after_end", maxSubmissionNoteLen); err != nil {
		return err
	}
	return normalizeOptionalText(&d.SourceName, "source_name", maxMerchantNameLen)
}

func normalizeEligibility(dst **OfferEligibility) error {
	if *dst == nil {
		return nil
	}
	el := **dst
	var err error
	if el.Region, err = requireTrimmedText(el.Region, "eligibility.region", 100); err != nil {
		return err
	}
	if el.AccountType, err = requireTrimmedText(el.AccountType, "eligibility.account_type", 100); err != nil {
		return err
	}
	if el.AccountRule, err = requireTrimmedText(el.AccountRule, "eligibility.account_rule", 300); err != nil {
		return err
	}
	if el.Duration, err = requireTrimmedText(el.Duration, "eligibility.duration", 100); err != nil {
		return err
	}
	if err := normalizeOptionalText(&el.RequirementsNote, "eligibility.requirements_note", maxSubmissionNoteLen); err != nil {
		return err
	}
	*dst = &el
	return nil
}

func normalizeHowToGetSteps(dst *[]OfferHowToGetStep) error {
	steps := *dst
	if len(steps) > maxHowToGetSteps {
		return validationError("how_to_get must contain at most 20 steps")
	}
	if steps == nil {
		return nil
	}
	out := make([]OfferHowToGetStep, len(steps))
	for i, step := range steps {
		title, err := requireTrimmedText(step.Title, "how_to_get.title", maxOfferTitleLen)
		if err != nil {
			return err
		}
		desc := step.Description
		if err := normalizeOptionalText(&desc, "how_to_get.description", maxOfferTextLen); err != nil {
			return err
		}
		out[i] = OfferHowToGetStep{Title: title, Description: desc}
	}
	*dst = out
	return nil
}

func normalizeAdMarking(dst *AdMarking) error {
	var err error
	if dst.Advertiser, err = requireTrimmedText(dst.Advertiser, "ad_marking.advertiser", maxMerchantNameLen); err != nil {
		return err
	}
	dst.INN = strings.TrimSpace(dst.INN)
	if !innPattern.MatchString(dst.INN) {
		return validationError("ad_marking.inn must be 10 or 12 digits")
	}
	if dst.ERID, err = requireTrimmedText(dst.ERID, "ad_marking.erid", 100); err != nil {
		return err
	}
	return nil
}

func normalizeTextList(dst *[]string, field string, maxItems, maxLen int) error {
	items := *dst
	if len(items) > maxItems {
		return validationError(fmt.Sprintf("%s must contain at most %d items", field, maxItems))
	}
	if items == nil {
		return nil
	}
	out := make([]string, len(items))
	for i, item := range items {
		cleaned, err := requireTrimmedText(item, field, maxLen)
		if err != nil {
			return err
		}
		out[i] = cleaned
	}
	*dst = out
	return nil
}

func normalizeRequiredPatchURL(dst *string, field string) error {
	cleaned, ok := normalizePatchURL(*dst)
	if !ok {
		return validationError(field + " must be an absolute HTTP(S) URL without credentials and at most 2048 characters")
	}
	*dst = cleaned
	return nil
}

func requireTrimmedText(raw, field string, maxLen int) (string, error) {
	if !validPatchText(raw, maxLen) {
		return "", validationError(fmt.Sprintf("%s must be valid UTF-8 without NUL bytes and at most %d characters", field, maxLen))
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", validationError(field + " must not be empty")
	}
	return trimmed, nil
}

func normalizeOptionalText(dst **string, field string, maxLen int) error {
	if *dst == nil {
		return nil
	}
	if !validPatchText(**dst, maxLen) {
		return validationError(fmt.Sprintf("%s must be valid UTF-8 without NUL bytes and at most %d characters", field, maxLen))
	}
	trimmed := strings.TrimSpace(**dst)
	if trimmed == "" {
		*dst = nil
		return nil
	}
	*dst = &trimmed
	return nil
}
