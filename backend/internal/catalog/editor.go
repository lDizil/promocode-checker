package catalog

import (
	"context"
	"fmt"
	"math/big"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	benefitKindPercent    = "percent"
	conditionValueUnknown = "unknown"
)

const (
	maxMerchantNameLen = 200
	maxDescriptionLen  = 4000
	maxURLLen          = 2048
	maxBenefitValueLen = 64
	maxProducts        = 100
	maxProductNameLen  = 200
)

var (
	ErrInvalidValidityPeriod error = validationError("valid_until must not be before valid_from")
	decimalPattern                 = regexp.MustCompile(`^\d+(\.\d+)?$`)
	currencyPattern                = regexp.MustCompile(`^[A-Z]{3}$`)
)

type Change[T any] struct {
	Set   bool
	Value T
}

type MerchantPatch struct {
	Name        *string
	SiteURL     *string
	Description Change[*string]
}

type PromoCodePatch struct {
	Benefit    *Benefit
	Conditions *Conditions
	ValidFrom  Change[*time.Time]
	ValidUntil Change[*time.Time]
	TargetURL  Change[*string]
}

type WriteRepository interface {
	UpdateMerchant(context.Context, uuid.UUID, MerchantPatch) error
	UpdatePromoCode(context.Context, uuid.UUID, PromoCodePatch) error
	HideMerchant(context.Context, uuid.UUID) error
	HidePromoCode(context.Context, uuid.UUID) error
}

type Editor struct {
	repo WriteRepository
}

var _ WriteRepository = (*Editor)(nil)

func NewEditor(repo WriteRepository) *Editor {
	return &Editor{repo: repo}
}

func (e *Editor) UpdateMerchant(ctx context.Context, id uuid.UUID, patch MerchantPatch) error {
	if patch.Name == nil && patch.SiteURL == nil && !patch.Description.Set {
		return validationError("merchant patch must contain at least one field")
	}

	if patch.Name != nil {
		name := strings.TrimSpace(*patch.Name)
		if name == "" || !validPatchText(*patch.Name, maxMerchantNameLen) {
			return validationError("name must be non-empty UTF-8 text without NUL bytes and at most 200 characters")
		}
		patch.Name = &name
	}
	if patch.SiteURL != nil {
		site, ok := normalizePatchURL(*patch.SiteURL)
		if !ok {
			return validationError("site_url must be an absolute HTTP(S) URL without credentials and at most 2048 characters")
		}
		patch.SiteURL = &site
	}
	if patch.Description.Set && patch.Description.Value != nil && !validPatchText(*patch.Description.Value, maxDescriptionLen) {
		return validationError("description must be valid UTF-8 without NUL bytes and at most 4000 characters")
	}

	return e.repo.UpdateMerchant(ctx, id, patch)
}

func (e *Editor) UpdatePromoCode(ctx context.Context, id uuid.UUID, patch PromoCodePatch) error {
	if isEmptyPromoCodePatch(patch) {
		return validationError("promo code patch must contain at least one field")
	}
	if err := validatePromoCodeValidity(patch.ValidFrom, patch.ValidUntil); err != nil {
		return err
	}
	if err := normalizePromoCodeTargetURL(&patch.TargetURL); err != nil {
		return err
	}
	if patch.Benefit != nil {
		if err := validateBenefit(*patch.Benefit); err != nil {
			return err
		}
	}
	if patch.Conditions != nil {
		if err := validateConditions(*patch.Conditions); err != nil {
			return err
		}
	}

	return e.repo.UpdatePromoCode(ctx, id, patch)
}

func isEmptyPromoCodePatch(patch PromoCodePatch) bool {
	return patch.Benefit == nil &&
		patch.Conditions == nil &&
		!patch.ValidFrom.Set &&
		!patch.ValidUntil.Set &&
		!patch.TargetURL.Set
}

func validatePromoCodeValidity(validFrom, validUntil Change[*time.Time]) error {
	from, until := validFrom.Value, validUntil.Value
	if validFrom.Set && !validPatchDate(from) || validUntil.Set && !validPatchDate(until) {
		return validationError("validity dates must be between years 1 and 9999")
	}
	if validFrom.Set && validUntil.Set && from != nil && until != nil && until.Before(*from) {
		return ErrInvalidValidityPeriod
	}
	return nil
}

func normalizePromoCodeTargetURL(targetURL *Change[*string]) error {
	if !targetURL.Set || targetURL.Value == nil {
		return nil
	}
	target, ok := normalizePatchURL(*targetURL.Value)
	if !ok {
		return validationError("target_url must be an absolute HTTP(S) URL without credentials and at most 2048 characters")
	}
	targetURL.Value = &target
	return nil
}

func (e *Editor) HideMerchant(ctx context.Context, id uuid.UUID) error {
	return e.repo.HideMerchant(ctx, id)
}

func (e *Editor) HidePromoCode(ctx context.Context, id uuid.UUID) error {
	return e.repo.HidePromoCode(ctx, id)
}

func parseDecimalValue(raw, field, adjective string) (*big.Rat, error) {
	if len(raw) > maxBenefitValueLen || !decimalPattern.MatchString(raw) {
		return nil, validationError(fmt.Sprintf("%s must be a %s decimal of at most 64 characters", field, adjective))
	}
	val, ok := new(big.Rat).SetString(raw)
	if !ok || val.Sign() < 0 {
		return nil, validationError(fmt.Sprintf("%s must be a %s decimal", field, adjective))
	}
	return val, nil
}

func parseNonNegativeDecimal(raw, field string) (*big.Rat, error) {
	return parseDecimalValue(raw, field, "non-negative")
}

func parsePositiveDecimal(raw *string, field string) (*big.Rat, error) {
	if raw == nil {
		return nil, validationError(field + " must be a positive decimal")
	}
	val, err := parseDecimalValue(*raw, field, "positive")
	if err != nil {
		return nil, err
	}
	if val.Sign() <= 0 {
		return nil, validationError(field + " must be a positive decimal")
	}
	return val, nil
}

func validateBenefit(benefit Benefit) error {
	switch benefit.Kind {
	case "free_shipping":
		if benefit.Value != nil || benefit.Currency != nil {
			return validationError("free shipping must not include a value or currency")
		}
		return nil
	case benefitKindPercent, "fixed":
	default:
		return validationError("benefit kind must be percent, fixed, or free_shipping")
	}

	value, err := parsePositiveDecimal(benefit.Value, "benefit value")
	if err != nil {
		return err
	}
	if benefit.Kind == benefitKindPercent {
		if value.Cmp(big.NewRat(100, 1)) > 0 {
			return validationError("percent benefit value must not exceed 100")
		}
		if benefit.Currency != nil {
			return validationError("percent benefit must not include a currency")
		}
		return nil
	}
	if benefit.Currency == nil || !currencyPattern.MatchString(*benefit.Currency) {
		return validationError("fixed benefit currency must be three uppercase letters")
	}
	return nil
}

func validateCustomerAndPlatform(customerType, platform string) error {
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

func validateConditions(conditions Conditions) error {
	if err := validateCustomerAndPlatform(conditions.CustomerType, conditions.Platform); err != nil {
		return err
	}
	if err := validateMinOrderPair(conditions.MinOrderMinor, conditions.MinOrderCurrency); err != nil {
		return err
	}
	for _, products := range [][]string{conditions.IncludeProducts, conditions.ExcludeProducts} {
		if len(products) > maxProducts {
			return validationError("each product list must contain at most 100 names")
		}
		for _, name := range products {
			if strings.TrimSpace(name) == "" || !validPatchText(name, maxProductNameLen) {
				return validationError("product names must be non-empty UTF-8 text without NUL bytes and at most 200 characters")
			}
		}
	}
	return nil
}

func validPatchText(value string, maxLen int) bool {
	return utf8.ValidString(value) && strings.IndexByte(value, 0) < 0 && utf8.RuneCountInString(value) <= maxLen
}

func normalizePatchURL(value string) (string, bool) {
	if !validPatchText(value, maxURLLen) || strings.Contains(value, "\\") {
		return "", false
	}
	normalized := strings.TrimSpace(value)
	u, err := url.Parse(normalized)
	return normalized, err == nil && u.Hostname() != "" && u.User == nil && (u.Scheme == "http" || u.Scheme == "https")
}

func validPatchDate(value *time.Time) bool {
	if value == nil {
		return true
	}
	year := value.UTC().Year()
	return year >= 1 && year <= 9999
}
