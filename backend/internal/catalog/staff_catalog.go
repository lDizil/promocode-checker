package catalog

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	CheckStatusApplied      = "applied"
	CheckStatusRejected     = "rejected"
	CheckStatusInconclusive = "inconclusive"

	PublicationStatusPublished = "published"
	PublicationStatusCheckOnly = "check_only"
	PublicationStatusPending   = "pending"

	maxFAQItems             = 20
	maxHowToApplySteps      = 20
	checkedAtClockSkewGrace = 5 * time.Second
)

var (
	relativeLogoURLPattern     = regexp.MustCompile(`^/[a-zA-Z0-9/._-]+$`)
	validManualCheckStatuses   = []string{CheckStatusApplied, CheckStatusRejected, CheckStatusInconclusive}
	validAdminOfferPubStatuses = []string{PublicationStatusPublished, PublicationStatusCheckOnly, PublicationStatusPending}
	validOfferSourceKinds      = []string{"partner_api", "official_page", "partner_channel", "user_submission", "user_forward"}
)

type CreateMerchantInput struct {
	Name                string
	SiteURL             string
	Slug                *string
	Description         *string
	Category            *string
	LogoURL             *string
	Featured            bool
	HowToApply          []string
	FAQ                 []MerchantFAQItem
	Visible             bool
	VerificationEnabled bool
}

type CreateOfferInput struct {
	MerchantID uuid.UUID
	OfferCoreInput
	Conditions        OfferConditionsInput
	ValidFrom         *time.Time
	ValidUntil        *time.Time
	SourceKind        *string
	SourceURL         *string
	PublicationStatus string
	OfferDetails
}

type ManualCheckInput struct {
	Status           string
	CheckedAt        *time.Time
	CustomerType     string
	Platform         string
	Discount         *OfferBenefitInput
	MinOrderMinor    *int64
	MinOrderCurrency *string
	ConditionsNote   *string
	ReasonCode       *string
	Note             *string
}

type ManualCheckResult struct {
	ID               uuid.UUID
	OfferID          uuid.UUID
	Method           string
	Status           string
	CheckedAt        time.Time
	Context          CheckContext
	Discount         *OfferBenefitInput
	MinOrderMinor    *int64
	MinOrderCurrency *string
	ConditionsNote   *string
	ReasonCode       *string
	Note             *string
}

type AdminCatalogRepository interface {
	CreateAdminMerchant(ctx context.Context, input CreateMerchantInput) (AdminMerchant, error)
	CreateAdminOffer(ctx context.Context, input CreateOfferInput) (Offer, error)
	RecordManualCheck(ctx context.Context, offerID uuid.UUID, input ManualCheckInput) (ManualCheckResult, error)
}

type AdminCatalogService struct {
	repo AdminCatalogRepository
	now  func() time.Time
}

func NewAdminCatalogService(repo AdminCatalogRepository) *AdminCatalogService {
	return &AdminCatalogService{
		repo: repo,
		now:  time.Now,
	}
}

func (s *AdminCatalogService) CreateAdminMerchant(ctx context.Context, input CreateMerchantInput) (AdminMerchant, error) {
	normalized, err := normalizeCreateMerchantInput(input)
	if err != nil {
		return AdminMerchant{}, err
	}
	return s.repo.CreateAdminMerchant(ctx, normalized)
}

func (s *AdminCatalogService) CreateAdminOffer(ctx context.Context, input CreateOfferInput) (Offer, error) {
	normalized, err := normalizeCreateOfferInput(input)
	if err != nil {
		return Offer{}, err
	}
	offer, err := s.repo.CreateAdminOffer(ctx, normalized)
	if err != nil {
		return Offer{}, err
	}
	return normalizeOffer(offer), nil
}

func (s *AdminCatalogService) RecordManualCheck(ctx context.Context, offerID uuid.UUID, input ManualCheckInput) (ManualCheckResult, error) {
	normalized, err := normalizeManualCheckInput(input, s.now().UTC())
	if err != nil {
		return ManualCheckResult{}, err
	}
	return s.repo.RecordManualCheck(ctx, offerID, normalized)
}

func normalizeCreateMerchantInput(input CreateMerchantInput) (CreateMerchantInput, error) {
	name, err := requireTrimmedText(input.Name, "name", maxMerchantNameLen)
	if err != nil {
		return CreateMerchantInput{}, err
	}
	siteURL, ok := normalizePatchURL(input.SiteURL)
	if !ok {
		return CreateMerchantInput{}, validationError("site_url must be an absolute HTTP(S) URL without credentials and at most 2048 characters")
	}
	out := CreateMerchantInput{
		Name:                name,
		SiteURL:             siteURL,
		Slug:                input.Slug,
		Description:         input.Description,
		Category:            input.Category,
		LogoURL:             input.LogoURL,
		Featured:            input.Featured,
		HowToApply:          input.HowToApply,
		FAQ:                 input.FAQ,
		Visible:             input.Visible,
		VerificationEnabled: input.VerificationEnabled,
	}
	if err := NormalizeMerchantSlug(&out.Slug); err != nil {
		return CreateMerchantInput{}, err
	}
	if err := normalizeOptionalText(&out.Description, "description", maxDescriptionLen); err != nil {
		return CreateMerchantInput{}, err
	}
	if err := normalizeOptionalText(&out.Category, "category", maxCategoryLen); err != nil {
		return CreateMerchantInput{}, err
	}
	if err := normalizeMerchantLogoURL(&out.LogoURL); err != nil {
		return CreateMerchantInput{}, err
	}
	if err := normalizeTextList(&out.HowToApply, "how_to_apply", maxHowToApplySteps, maxSubmissionNoteLen); err != nil {
		return CreateMerchantInput{}, err
	}
	if err := normalizeMerchantFAQ(&out.FAQ); err != nil {
		return CreateMerchantInput{}, err
	}
	return out, nil
}

func normalizeCreateOfferInput(input CreateOfferInput) (CreateOfferInput, error) {
	if input.PublicationStatus == "" {
		input.PublicationStatus = PublicationStatusPublished
	}
	if !slices.Contains(validAdminOfferPubStatuses, input.PublicationStatus) {
		return CreateOfferInput{}, validationError("publication_status must be published, check_only, or pending")
	}

	requireCode := input.Code != nil || input.OfferType == "" || input.OfferType == offerTypePromoCode
	core, err := normalizeOfferCore(input.OfferCoreInput, offerCorePolicy{
		forbidPersonal: input.PublicationStatus == PublicationStatusPublished,
		allowNilCode:   !requireCode,
	})
	if err != nil {
		return CreateOfferInput{}, err
	}
	input.OfferCoreInput = core
	if input.OfferType == offerTypePromoCode && input.Code == nil {
		return CreateOfferInput{}, validationError("code is required when offer_type is promo_code")
	}
	if input.Conditions, err = normalizeOfferConditions(input.Conditions); err != nil {
		return CreateOfferInput{}, err
	}
	if err := validatePromoCodeValidity(
		Change[*time.Time]{Set: input.ValidFrom != nil, Value: input.ValidFrom},
		Change[*time.Time]{Set: input.ValidUntil != nil, Value: input.ValidUntil},
	); err != nil {
		return CreateOfferInput{}, err
	}
	if err := normalizeOfferDetails(&input.OfferDetails); err != nil {
		return CreateOfferInput{}, err
	}
	if err := normalizeOfferSourceMeta(&input.SourceKind, &input.SourceURL); err != nil {
		return CreateOfferInput{}, err
	}
	return input, nil
}

func normalizeOfferSourceMeta(sourceKind, sourceURL **string) error {
	if *sourceKind != nil {
		trimmed := strings.TrimSpace(**sourceKind)
		if !slices.Contains(validOfferSourceKinds, trimmed) {
			return validationError("source_kind contains an unsupported value")
		}
		*sourceKind = &trimmed
	}
	if *sourceURL != nil {
		return normalizeRequiredPatchURL(*sourceURL, "source_url")
	}
	return nil
}

func normalizeManualCheckInput(input ManualCheckInput, now time.Time) (ManualCheckInput, error) {
	if !slices.Contains(validManualCheckStatuses, input.Status) {
		return ManualCheckInput{}, validationError("status must be applied, rejected, or inconclusive")
	}
	if err := validateCheckedAt(&input.CheckedAt, now); err != nil {
		return ManualCheckInput{}, err
	}
	if input.CustomerType == "" {
		input.CustomerType = conditionValueUnknown
	}
	if input.Platform == "" {
		input.Platform = conditionValueUnknown
	}
	if err := validateCustomerAndPlatform(input.CustomerType, input.Platform); err != nil {
		return ManualCheckInput{}, err
	}
	if input.Discount != nil {
		benefit, err := normalizeOfferBenefit(*input.Discount, "")
		if err != nil {
			return ManualCheckInput{}, err
		}
		input.Discount = &benefit
	}
	if err := validateMinOrderPair(input.MinOrderMinor, input.MinOrderCurrency); err != nil {
		return ManualCheckInput{}, err
	}
	if err := normalizeOptionalText(&input.ConditionsNote, "conditions_note", maxSubmissionNoteLen); err != nil {
		return ManualCheckInput{}, err
	}
	if err := normalizeOptionalText(&input.ReasonCode, "reason_code", 100); err != nil {
		return ManualCheckInput{}, err
	}
	if err := normalizeOptionalText(&input.Note, "note", maxSubmissionNoteLen); err != nil {
		return ManualCheckInput{}, err
	}
	return input, nil
}

func validateCheckedAt(checkedAt **time.Time, now time.Time) error {
	if *checkedAt == nil {
		return nil
	}
	if !validPatchDate(*checkedAt) {
		return validationError("checked_at must be between years 1 and 9999")
	}
	utc := (*checkedAt).UTC()
	if utc.After(now.Add(checkedAtClockSkewGrace)) {
		return validationError("checked_at must not be in the future")
	}
	*checkedAt = &utc
	return nil
}

func normalizeMerchantLogoURL(dst **string) error {
	if *dst == nil {
		return nil
	}
	trimmed := strings.TrimSpace(**dst)
	if trimmed == "" {
		*dst = nil
		return nil
	}
	if !strings.HasPrefix(trimmed, "//") && relativeLogoURLPattern.MatchString(trimmed) && len(trimmed) <= maxURLLen {
		*dst = &trimmed
		return nil
	}
	if normalized, ok := normalizePatchURL(trimmed); ok {
		*dst = &normalized
		return nil
	}
	return validationError("logo_url must be an absolute HTTP(S) URL or a safe relative /path")
}

func normalizeMerchantFAQ(dst *[]MerchantFAQItem) error {
	items := *dst
	if len(items) > maxFAQItems {
		return validationError("faq must contain at most 20 items")
	}
	if items == nil {
		return nil
	}
	out := make([]MerchantFAQItem, len(items))
	for i, item := range items {
		q, err := requireTrimmedText(item.Question, "faq.question", maxOfferTitleLen)
		if err != nil {
			return err
		}
		a, err := requireTrimmedText(item.Answer, "faq.answer", 2000)
		if err != nil {
			return err
		}
		out[i] = MerchantFAQItem{Question: q, Answer: a}
	}
	*dst = out
	return nil
}
