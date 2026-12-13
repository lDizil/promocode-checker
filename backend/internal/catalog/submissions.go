package catalog

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/big"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	MaxPendingSubmissions    = 2000
	MaxDailyGuestSubmissions = 10

	SubmissionStatusPending   = "pending"
	SubmissionStatusPublished = "published"
	SubmissionStatusRejected  = "rejected"

	CheckStatusApplied      = "applied"
	CheckStatusRejected     = "rejected"
	CheckStatusInconclusive = "inconclusive"

	PublicationStatusPublished = "published"
	PublicationStatusCheckOnly = "check_only"
	PublicationStatusPending   = "pending"

	offerTypePromoCode      = "promo_code"
	maxSubmissionValueLen   = 120
	maxSubmissionNoteLen    = 500
	maxOfferCodeLen         = 64
	maxOfferTitleLen        = 300
	maxOfferTextLen         = 1000
	maxFAQItems             = 20
	maxHowToApplySteps      = 20
	maxHowToGetSteps        = 20
	maxGotchas              = 30
	maxListTagItems         = 50
	maxMinOrderRub          = 1_000_000_000.0
	checkedAtClockSkewGrace = 5 * time.Second
)

var (
	ErrSubmissionQueueFull        = errors.New("moderation queue is full")
	ErrSubmissionAlreadyModerated = errors.New("submission has already been moderated")
	ErrSubmissionQuotaExceeded    = errors.New("submission daily quota exceeded")
	submissionCodePattern         = regexp.MustCompile(`^[A-Z0-9_-]{3,32}$`)
	adminOfferCodePattern         = regexp.MustCompile(`^[A-Z0-9_-]{2,64}$`)
	innPattern                    = regexp.MustCompile(`^\d{10}(\d{2})?$`)
	relativeLogoURLPattern        = regexp.MustCompile(`^/[a-zA-Z0-9/._-]+$`)
	asciiPersonalTokenPattern     = regexp.MustCompile(`(^|[^a-z])(personal|one[-_ ]?time|single[-_ ]?use)([^a-z]|$)`)
	validSubmissionSources        = []string{"telegram", "email", "site", "blogger", "other"}
	validSubmissionStatuses       = []string{SubmissionStatusPending, SubmissionStatusPublished, SubmissionStatusRejected}
	validManualCheckStatuses      = []string{CheckStatusApplied, CheckStatusRejected, CheckStatusInconclusive}
	validAdminOfferPubStatuses    = []string{PublicationStatusPublished, PublicationStatusCheckOnly, PublicationStatusPending}
	validAvailabilityStatuses     = []string{"yes", "partial", "no"}
	validClockStarts              = []string{"registration", "activation"}
	validOfferSourceKinds         = []string{"partner_api", "official_page", "partner_channel", "user_submission", "user_forward"}
	validRequirements             = []string{"card", "foreign_card", "phone", "kyc", "corporate_domain", "student_status"}
	ruPersonalSubstrings          = []string{
		"персональн",
		"одноразов",
		"индивидуальн",
		"личный код",
		"личного аккаунт",
		"только для вас",
		"на 1 активац",
		"на одну активац",
	}
)

type QuotaExceededError struct {
	RetryAfter time.Duration
}

func (e *QuotaExceededError) Error() string {
	return ErrSubmissionQuotaExceeded.Error()
}

func (e *QuotaExceededError) Unwrap() error {
	return ErrSubmissionQuotaExceeded
}

type DuplicateOfferQuery struct {
	MerchantID   *uuid.UUID
	MerchantName string
	Code         string
}

type DuplicateOffer struct {
	ID            uuid.UUID
	MerchantSlug  string
	Code          string
	Score         *int32
	LastCheckedAt *time.Time
}

type DuplicateCheckResult struct {
	Duplicate *DuplicateOffer
}

type NewGuestSessionParams struct {
	TokenHash []byte
	Now       time.Time
	ExpiresAt time.Time
}

type SubmissionInput struct {
	MerchantName   string
	MerchantSlug   *string
	Code           string
	Value          string
	FirstOrderOnly bool
	MinOrder       *float64
	CategoriesNote *string
	AppOnly        bool
	ExpiresAt      *string
	SourceKind     string
	SourceURL      *string
	SelfChecked    string
	NotPersonal    bool
}

type NormalizedSubmissionInput struct {
	MerchantName        string
	MerchantID          *uuid.UUID
	Code                string
	BenefitNote         string
	FirstOrderOnly      bool
	MinOrderMinor       *int64
	CategoriesNote      *string
	AppOnly             bool
	ExpiresAt           *time.Time
	SourceKind          string
	SourceURL           *string
	SelfChecked         bool
	NotPersonal         bool
	IsPersonalSuspected bool
	PersonalFlagReason  *string
}

type CreateSubmissionCommand struct {
	Input           NormalizedSubmissionInput
	GuestSessionID  *uuid.UUID
	NewGuestSession *NewGuestSessionParams
	Now             time.Time
}

type Submission struct {
	ID                  uuid.UUID
	Status              string
	MerchantID          *uuid.UUID
	MerchantSlug        *string
	SubmittedMerchant   string
	MerchantName        *string
	Code                string
	Value               string
	FirstOrderOnly      bool
	MinOrder            *float64
	MinOrderMinor       *int64
	CategoriesNote      *string
	AppOnly             bool
	ExpiresAt           *time.Time
	SourceKind          string
	SourceURL           *string
	SelfChecked         string
	NotPersonal         bool
	IsPersonalSuspected bool
	PersonalFlagReason  *string
	RejectionReason     *string
	PromoCodeID         *uuid.UUID
	ModeratedAt         *time.Time
	CreatedAt           time.Time
}

type AdminSubmissionFilter struct {
	Page              Page
	Status            string
	MerchantID        *uuid.UUID
	PersonalSuspected *bool
	Query             string
}

type AdminSubmissionPageResult struct {
	Items   []Submission
	Total   int64
	Limit   int
	Offset  int
	HasMore bool
}

type ModerationActor struct {
	UserID  *uuid.UUID
	Subject string
}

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

type PublishSubmissionInput struct {
	MerchantID *uuid.UUID
	OfferType  string
	Code       *string
	Category   string
	Benefit    OfferBenefitInput
	Conditions *OfferConditionsInput
	ValidFrom  Change[*time.Time]
	ValidUntil Change[*time.Time]
	SourceURL  Change[*string]
	IsPersonal bool
	IsOneTime  bool
	OfferDetails
}

type PublishSubmissionResult struct {
	Submission Submission
	Offer      Offer
}

type CreateMerchantInput struct {
	Name                string
	SiteURL             string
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
	MerchantID        uuid.UUID
	OfferType         string
	Code              *string
	Category          string
	Benefit           OfferBenefitInput
	Conditions        OfferConditionsInput
	ValidFrom         *time.Time
	ValidUntil        *time.Time
	SourceKind        *string
	SourceURL         *string
	IsPersonal        bool
	IsOneTime         bool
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

type SubmissionRepository interface {
	FindDuplicateOffer(ctx context.Context, query DuplicateOfferQuery) (DuplicateCheckResult, error)
	CreateSubmission(ctx context.Context, cmd CreateSubmissionCommand) (Submission, error)
	ListAdminSubmissions(ctx context.Context, filter AdminSubmissionFilter) ([]Submission, int64, error)
	GetAdminSubmission(ctx context.Context, id uuid.UUID) (Submission, error)
	PublishSubmission(ctx context.Context, id uuid.UUID, input PublishSubmissionInput, actor ModerationActor) (PublishSubmissionResult, error)
	RejectSubmission(ctx context.Context, id uuid.UUID, reason string, actor ModerationActor) (Submission, error)
	CreateAdminMerchant(ctx context.Context, input CreateMerchantInput) (AdminMerchant, error)
	CreateAdminOffer(ctx context.Context, input CreateOfferInput) (Offer, error)
	RecordManualCheck(ctx context.Context, offerID uuid.UUID, input ManualCheckInput) (ManualCheckResult, error)
}

type SubmissionService struct {
	repo SubmissionRepository
	now  func() time.Time
}

func NewSubmissionService(repo SubmissionRepository) *SubmissionService {
	return &SubmissionService{
		repo: repo,
		now:  time.Now,
	}
}

func (s *SubmissionService) CheckDuplicate(ctx context.Context, merchant, code string) (DuplicateCheckResult, error) {
	trimmedMerchant := strings.TrimSpace(merchant)
	trimmedCode := strings.TrimSpace(code)
	if !validPatchText(trimmedMerchant, maxMerchantNameLen) {
		return DuplicateCheckResult{}, validationError("merchant must be valid UTF-8 without NUL bytes and at most 200 characters")
	}
	if !validPatchText(trimmedCode, maxOfferCodeLen) {
		return DuplicateCheckResult{}, validationError("code must be valid UTF-8 without NUL bytes and at most 64 characters")
	}
	if trimmedMerchant == "" || trimmedCode == "" {
		return DuplicateCheckResult{}, nil
	}

	query := DuplicateOfferQuery{
		Code: strings.ToUpper(trimmedCode),
	}
	if id, err := uuid.Parse(trimmedMerchant); err == nil {
		query.MerchantID = &id
	} else {
		query.MerchantName = trimmedMerchant
	}

	res, err := s.repo.FindDuplicateOffer(ctx, query)
	if errors.Is(err, ErrNotFound) {
		return DuplicateCheckResult{}, nil
	}
	if err != nil {
		return DuplicateCheckResult{}, err
	}
	return res, nil
}

func ValidateSubmissionInput(raw SubmissionInput) (NormalizedSubmissionInput, error) {
	merchantName, err := requireTrimmedText(raw.MerchantName, "merchant_name", maxMerchantNameLen)
	if err != nil {
		return NormalizedSubmissionInput{}, err
	}
	var parsedMerchantID *uuid.UUID
	if slugErr := parseOptionalMerchantSlug(&parsedMerchantID, raw.MerchantSlug); slugErr != nil {
		return NormalizedSubmissionInput{}, slugErr
	}
	code := strings.ToUpper(strings.TrimSpace(raw.Code))
	if !submissionCodePattern.MatchString(code) {
		return NormalizedSubmissionInput{}, validationError("code must be 3 to 32 ASCII letters, digits, hyphens, or underscores")
	}
	benefitNote, err := requireTrimmedText(raw.Value, "value", maxSubmissionValueLen)
	if err != nil {
		return NormalizedSubmissionInput{}, err
	}

	out := NormalizedSubmissionInput{
		MerchantName:   merchantName,
		MerchantID:     parsedMerchantID,
		Code:           code,
		BenefitNote:    benefitNote,
		FirstOrderOnly: raw.FirstOrderOnly,
		CategoriesNote: raw.CategoriesNote,
		AppOnly:        raw.AppOnly,
		SourceKind:     raw.SourceKind,
		SourceURL:      raw.SourceURL,
		NotPersonal:    true,
	}
	if err := normalizeSubmissionOptionalFields(&out, raw); err != nil {
		return NormalizedSubmissionInput{}, err
	}
	out.IsPersonalSuspected, out.PersonalFlagReason = DetectPersonalCode(code, benefitNote, out.CategoriesNote)
	return out, nil
}

func normalizeSubmissionOptionalFields(out *NormalizedSubmissionInput, raw SubmissionInput) error {
	if err := normalizeMinOrderMajor(&out.MinOrderMinor, raw.MinOrder); err != nil {
		return err
	}
	if err := normalizeOptionalText(&out.CategoriesNote, "categories_note", maxSubmissionNoteLen); err != nil {
		return err
	}
	if err := parseSubmissionExpiry(&out.ExpiresAt, raw.ExpiresAt); err != nil {
		return err
	}
	if !slices.Contains(validSubmissionSources, raw.SourceKind) {
		return validationError("source_kind must be telegram, email, site, blogger, or other")
	}
	if err := normalizeSubmissionSourceURL(&out.SourceURL); err != nil {
		return err
	}
	selfChecked, err := parseSelfChecked(raw.SelfChecked)
	if err != nil {
		return err
	}
	if !raw.NotPersonal {
		return validationError("personal and one-time codes cannot be submitted")
	}
	out.SelfChecked = selfChecked
	return nil
}

func DetectPersonalCode(code, value string, categoriesNote *string) (suspected bool, reason *string) {
	candidates := []string{code, value}
	if categoriesNote != nil {
		candidates = append(candidates, *categoriesNote)
	}
	for _, raw := range candidates {
		norm := NormalizeSearchText(raw)
		if norm == "" {
			continue
		}
		for _, marker := range ruPersonalSubstrings {
			if strings.Contains(norm, marker) {
				msg := "detected personal or one-time indicator: " + marker
				return true, &msg
			}
		}
		if match := asciiPersonalTokenPattern.FindStringSubmatch(norm); len(match) >= 3 {
			msg := "detected personal or one-time indicator: " + match[2]
			return true, &msg
		}
	}
	return false, nil
}

func (s *SubmissionService) CreateSubmission(ctx context.Context, cmd CreateSubmissionCommand) (Submission, error) {
	if cmd.Now.IsZero() {
		cmd.Now = s.now().UTC()
	}
	return s.repo.CreateSubmission(ctx, cmd)
}

func (s *SubmissionService) ListAdminSubmissions(ctx context.Context, filter AdminSubmissionFilter) (AdminSubmissionPageResult, error) {
	page, err := normalizePage(filter.Page)
	if err != nil {
		return AdminSubmissionPageResult{}, err
	}
	if filter.Status != "" && !slices.Contains(validSubmissionStatuses, filter.Status) {
		return AdminSubmissionPageResult{}, validationError("status must be pending, published, or rejected")
	}
	filter.Query = strings.TrimSpace(filter.Query)
	if !validTextFilter(filter.Query, maxQueryLen) {
		return AdminSubmissionPageResult{}, validationError(fmt.Sprintf("search must be valid UTF-8 with no NUL bytes and at most %d characters", maxQueryLen))
	}
	filter.Page = page

	items, total, err := s.repo.ListAdminSubmissions(ctx, filter)
	if err != nil {
		return AdminSubmissionPageResult{}, err
	}
	if items == nil {
		items = []Submission{}
	}
	return AdminSubmissionPageResult{
		Items:   items,
		Total:   total,
		Limit:   page.Limit,
		Offset:  page.Offset,
		HasMore: int64(page.Offset)+int64(len(items)) < total,
	}, nil
}

func (s *SubmissionService) GetAdminSubmission(ctx context.Context, id uuid.UUID) (Submission, error) {
	return s.repo.GetAdminSubmission(ctx, id)
}

func (s *SubmissionService) PublishSubmission(
	ctx context.Context,
	id uuid.UUID,
	input PublishSubmissionInput,
	actor ModerationActor,
) (PublishSubmissionResult, error) {
	normalized, err := normalizePublishInput(input)
	if err != nil {
		return PublishSubmissionResult{}, err
	}
	res, err := s.repo.PublishSubmission(ctx, id, normalized, actor)
	if err != nil {
		return PublishSubmissionResult{}, err
	}
	res.Offer = normalizeOffer(res.Offer)
	return res, nil
}

func (s *SubmissionService) RejectSubmission(
	ctx context.Context,
	id uuid.UUID,
	reason string,
	actor ModerationActor,
) (Submission, error) {
	trimmed, err := requireTrimmedText(reason, "reason", maxSubmissionNoteLen)
	if err != nil {
		return Submission{}, err
	}
	return s.repo.RejectSubmission(ctx, id, trimmed, actor)
}

func (s *SubmissionService) CreateAdminMerchant(ctx context.Context, input CreateMerchantInput) (AdminMerchant, error) {
	normalized, err := normalizeCreateMerchantInput(input)
	if err != nil {
		return AdminMerchant{}, err
	}
	return s.repo.CreateAdminMerchant(ctx, normalized)
}

func (s *SubmissionService) CreateAdminOffer(ctx context.Context, input CreateOfferInput) (Offer, error) {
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

func (s *SubmissionService) RecordManualCheck(ctx context.Context, offerID uuid.UUID, input ManualCheckInput) (ManualCheckResult, error) {
	normalized, err := normalizeManualCheckInput(input, s.now().UTC())
	if err != nil {
		return ManualCheckResult{}, err
	}
	return s.repo.RecordManualCheck(ctx, offerID, normalized)
}

func normalizePublishInput(input PublishSubmissionInput) (PublishSubmissionInput, error) {
	var err error
	input.OfferType, input.Category, input.Benefit, err = normalizeOfferCore(&input.Code, input.OfferType, input.Category, input.Benefit, input.IsPersonal, input.IsOneTime, true, true)
	if err != nil {
		return PublishSubmissionInput{}, err
	}
	if input.Conditions != nil {
		cond, condErr := normalizeOfferConditions(*input.Conditions)
		if condErr != nil {
			return PublishSubmissionInput{}, condErr
		}
		input.Conditions = &cond
	}
	if err := validatePromoCodeValidity(input.ValidFrom, input.ValidUntil); err != nil {
		return PublishSubmissionInput{}, err
	}
	if err := normalizeOfferDetails(&input.OfferDetails); err != nil {
		return PublishSubmissionInput{}, err
	}
	if input.SourceURL.Set && input.SourceURL.Value != nil {
		if err := normalizeRequiredPatchURL(input.SourceURL.Value, "source_url"); err != nil {
			return PublishSubmissionInput{}, err
		}
	}
	return input, nil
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
		Description:         input.Description,
		Category:            input.Category,
		LogoURL:             input.LogoURL,
		Featured:            input.Featured,
		HowToApply:          input.HowToApply,
		FAQ:                 input.FAQ,
		Visible:             input.Visible,
		VerificationEnabled: input.VerificationEnabled,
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

	var err error
	requireCode := input.Code != nil || input.OfferType == "" || input.OfferType == offerTypePromoCode
	forbidPersonal := input.PublicationStatus == PublicationStatusPublished
	input.OfferType, input.Category, input.Benefit, err = normalizeOfferCore(
		&input.Code,
		input.OfferType,
		input.Category,
		input.Benefit,
		input.IsPersonal,
		input.IsOneTime,
		forbidPersonal,
		!requireCode,
	)
	if err != nil {
		return CreateOfferInput{}, err
	}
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

func normalizeOfferCore(
	code **string,
	offerType, category string,
	benefit OfferBenefitInput,
	isPersonal, isOneTime, forbidPersonal, allowNilCode bool,
) (outType, outCategory string, outBenefit OfferBenefitInput, err error) {
	outType = offerType
	if outType == "" {
		outType = offerTypePromoCode
	}
	if !slices.Contains(validOfferTypes, outType) {
		return "", "", OfferBenefitInput{}, validationError("offer_type contains an unsupported value")
	}
	if forbidPersonal && (isPersonal || isOneTime) {
		return "", "", OfferBenefitInput{}, validationError("personal and one-time codes cannot be published")
	}
	if codeErr := normalizeOptionalOfferCode(code, allowNilCode); codeErr != nil {
		return "", "", OfferBenefitInput{}, codeErr
	}
	outCategory, err = requireTrimmedText(category, "category", maxCategoryLen)
	if err != nil {
		return "", "", OfferBenefitInput{}, err
	}
	outBenefit, err = normalizeOfferBenefit(benefit, outType)
	if err != nil {
		return "", "", OfferBenefitInput{}, err
	}
	return outType, outCategory, outBenefit, nil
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
	if err := validateCheckContext(input.CustomerType, input.Platform); err != nil {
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

func validateCheckContext(customerType, platform string) error {
	switch customerType {
	case conditionValueUnknown, "all", "new", "existing":
	default:
		return validationError("customer_type must be unknown, all, new, or existing")
	}
	switch platform {
	case conditionValueUnknown, "both", "web", "app":
	default:
		return validationError("platform must be unknown, both, web, or app")
	}
	return nil
}

func validateMinOrderPair(minor *int64, currency *string) error {
	if (minor == nil) != (currency == nil) {
		return validationError("min_order_minor and min_order_currency must be set together")
	}
	if minor != nil {
		if *minor < 0 {
			return validationError("min_order_minor must be nonnegative")
		}
		if !currencyPattern.MatchString(*currency) {
			return validationError("min_order_currency must be three uppercase letters")
		}
	}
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
	case benefitKindPercent:
		return normalizePercentBenefit(b)
	case "free_shipping":
		if b.Value != nil || b.Currency != nil {
			return OfferBenefitInput{}, validationError("free_shipping benefit must not include value or currency")
		}
		return b, nil
	case "fixed":
		return normalizeFixedBenefit(b, offerType)
	case "credit":
		if err := validatePositiveDecimalCurrency(b.Value, b.Currency, "credit"); err != nil {
			return OfferBenefitInput{}, err
		}
		return b, nil
	case "quota":
		return normalizeQuotaBenefit(b)
	default:
		return OfferBenefitInput{}, validationError("benefit.kind must be percent, fixed, free_shipping, credit, or quota")
	}
}

func normalizePercentBenefit(b OfferBenefitInput) (OfferBenefitInput, error) {
	val, err := parsePositiveDecimal(b.Value, "benefit.value")
	if err != nil {
		return OfferBenefitInput{}, err
	}
	if val.Cmp(big.NewRat(100, 1)) > 0 {
		return OfferBenefitInput{}, validationError("percent benefit value must not exceed 100")
	}
	if b.Currency != nil {
		return OfferBenefitInput{}, validationError("percent benefit must not include currency")
	}
	return b, nil
}

func normalizeFixedBenefit(b OfferBenefitInput, offerType string) (OfferBenefitInput, error) {
	if b.Label == nil || offerType == offerTypePromoCode {
		if err := validatePositiveDecimalCurrency(b.Value, b.Currency, "fixed"); err != nil {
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

func validatePositiveDecimalCurrency(rawValue, currency *string, kind string) error {
	if _, err := parsePositiveDecimal(rawValue, "benefit.value"); err != nil {
		return err
	}
	if currency == nil || !currencyPattern.MatchString(*currency) {
		return validationError(kind + " benefit currency must be three uppercase letters")
	}
	return nil
}

func parsePositiveDecimal(raw *string, field string) (*big.Rat, error) {
	if raw == nil {
		return nil, validationError(field + " must be a positive decimal")
	}
	val, err := parseNonNegativeDecimal(*raw, field)
	if err != nil {
		return nil, err
	}
	if val.Sign() <= 0 {
		return nil, validationError(field + " must be a positive decimal")
	}
	return val, nil
}

func parseNonNegativeDecimal(raw, field string) (*big.Rat, error) {
	if len(raw) > maxBenefitValueLen || !decimalPattern.MatchString(raw) {
		return nil, validationError(field + " must be a decimal of at most 64 characters")
	}
	val, ok := new(big.Rat).SetString(raw)
	if !ok || val.Sign() < 0 {
		return nil, validationError(field + " must be a non-negative decimal")
	}
	return val, nil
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
	if err := validateEnumSlice(c.Requirements, validRequirements, "conditions.requirements"); err != nil {
		return OfferConditionsInput{}, err
	}
	if err := validateEnumSlice(c.Audience, validOfferAudiences, "conditions.audience"); err != nil {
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

func parseOptionalMerchantSlug(dst **uuid.UUID, raw *string) error {
	if raw == nil {
		*dst = nil
		return nil
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return validationError("merchant_slug must not be empty when set")
	}
	id, err := uuid.Parse(trimmed)
	if err != nil {
		return validationError("merchant_slug must be a valid merchant UUID")
	}
	*dst = &id
	return nil
}

func normalizeMinOrderMajor(dst **int64, raw *float64) error {
	if raw == nil {
		*dst = nil
		return nil
	}
	v := *raw
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > maxMinOrderRub {
		return validationError("min_order must be a finite number between 0 and 1000000000")
	}
	minor := int64(math.Round(v * 100))
	*dst = &minor
	return nil
}

func parseSubmissionExpiry(dst **time.Time, raw *string) error {
	if raw == nil {
		*dst = nil
		return nil
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		*dst = nil
		return nil
	}
	if d, err := time.Parse(time.DateOnly, trimmed); err == nil {
		endOfDay := time.Date(d.Year(), d.Month(), d.Day(), 23, 59, 59, 0, time.UTC)
		if !validPatchDate(&endOfDay) {
			return validationError("expires_at must be between years 1 and 9999")
		}
		*dst = &endOfDay
		return nil
	}
	if ts, err := time.Parse(time.RFC3339Nano, trimmed); err == nil {
		utc := ts.UTC()
		if !validPatchDate(&utc) {
			return validationError("expires_at must be between years 1 and 9999")
		}
		*dst = &utc
		return nil
	}
	return validationError("expires_at must be YYYY-MM-DD or RFC3339 date-time")
}

func normalizeSubmissionSourceURL(dst **string) error {
	if *dst == nil {
		return nil
	}
	trimmed := strings.TrimSpace(**dst)
	if trimmed == "" {
		*dst = nil
		return nil
	}
	if !utf8.ValidString(trimmed) || strings.IndexByte(trimmed, 0) >= 0 || strings.Contains(trimmed, "\\") {
		return validationError("source_url must be a valid HTTP(S) URL")
	}
	candidate := trimmed
	if !strings.Contains(candidate, "://") {
		if hasSchemePrefix(candidate) {
			return validationError("source_url must use http or https")
		}
		candidate = "https://" + candidate
		u, err := url.Parse(candidate)
		if err != nil || !strings.Contains(u.Hostname(), ".") {
			return validationError("source_url must be a valid HTTP(S) URL")
		}
	}
	normalized, ok := normalizePatchURL(candidate)
	if !ok {
		return validationError("source_url must be an absolute HTTP(S) URL without credentials and at most 2048 characters")
	}
	*dst = &normalized
	return nil
}

func hasSchemePrefix(raw string) bool {
	colon := strings.IndexByte(raw, ':')
	if colon < 0 {
		return false
	}
	slash := strings.IndexByte(raw, '/')
	return slash < 0 || colon < slash
}

func parseSelfChecked(raw string) (bool, error) {
	switch raw {
	case "yes":
		return true, nil
	case "no":
		return false, nil
	default:
		return false, validationError("self_checked must be yes or no")
	}
}
