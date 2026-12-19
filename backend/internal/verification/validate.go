package verification

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/lDizil/promocode-checker/backend/internal/farmclient"
)

type checkContext struct {
	Platform     string
	CustomerType string
	Region       string
}

var (
	allowedPlatforms     = []string{farmclient.PlatformWeb, farmclient.PlatformMobileWeb, farmclient.PlatformApp}
	allowedCustomerTypes = []string{farmclient.CustomerTypeAll, farmclient.CustomerTypeNew, farmclient.CustomerTypeExisting}
	allowedPriorities    = []string{farmclient.PriorityUserRequest, farmclient.PriorityScheduled, farmclient.PriorityAdmin}
)

func checkContextFromRecord(rec CheckRecord) checkContext {
	return checkContext{
		Platform:     stringValue(rec.RequestedPlatform, farmclient.PlatformWeb),
		CustomerType: stringValue(rec.RequestedCustomerType, farmclient.CustomerTypeAll),
		Region:       stringValue(rec.Region, DefaultRegion),
	}
}

func normalizeStartInput(input StartOfferCheckInput) (StartOfferCheckInput, error) {
	if input.OfferID == uuid.Nil {
		return StartOfferCheckInput{}, validationError("offer_id must be a valid UUID")
	}
	platform := strings.TrimSpace(input.Platform)
	if platform != "" && !slices.Contains(allowedPlatforms, platform) {
		return StartOfferCheckInput{}, validationError("platform must be web, mobile_web, or app")
	}
	customerType := strings.TrimSpace(input.CustomerType)
	if customerType != "" && !slices.Contains(allowedCustomerTypes, customerType) {
		return StartOfferCheckInput{}, validationError("customer_type must be all, new, or existing")
	}
	region := strings.TrimSpace(input.Region)
	if region == "" {
		region = DefaultRegion
	}
	if !validShortToken(region, maxRegionLen) {
		return StartOfferCheckInput{}, validationError("region must be a valid non-whitespace code up to 32 characters")
	}
	priority := strings.TrimSpace(input.Priority)
	if priority == "" {
		priority = farmclient.PriorityAdmin
	}
	if !slices.Contains(allowedPriorities, priority) {
		return StartOfferCheckInput{}, validationError("priority must be user_request, scheduled, or admin")
	}

	input.Platform = platform
	input.CustomerType = customerType
	input.Region = region
	input.Priority = priority
	return input, nil
}

func validateOfferTarget(target OfferTarget) error {
	if target.OfferType != "promo_code" || target.Code == nil || strings.TrimSpace(*target.Code) == "" {
		return validationError("only promo_code offers with a non-empty code can be verified")
	}
	if target.IsPersonal || target.IsOneTime {
		return ErrPersonalCodeForbidden
	}
	if target.MerchantID == nil {
		return validationError("offer must belong to a merchant before verification")
	}
	if target.MerchantArchivedAt != nil {
		return ErrMerchantArchived
	}
	if !target.VerificationEnabled {
		return ErrVerificationDisabled
	}
	return nil
}

func resolvePlatform(requested, offerPlatform string) string {
	if requested != "" {
		return requested
	}
	if offerPlatform == farmclient.PlatformApp {
		return farmclient.PlatformApp
	}
	return farmclient.PlatformWeb
}

func resolveCustomerType(requested, offerCustomerType string) string {
	if requested != "" {
		return requested
	}
	switch offerCustomerType {
	case farmclient.CustomerTypeNew, farmclient.CustomerTypeExisting:
		return offerCustomerType
	default:
		return farmclient.CustomerTypeAll
	}
}

func mapFarmClientError(err error) error {
	switch {
	case errors.Is(err, farmclient.ErrFarmDisabled):
		return ErrFarmDisabled
	case errors.Is(err, farmclient.ErrInvalidRequest):
		return fmt.Errorf("%w: %w", ErrInvalidInput, err)
	case errors.Is(err, farmclient.ErrNotFound):
		return fmt.Errorf("%w: %w", ErrNotFound, err)
	case errors.Is(err, farmclient.ErrAdapterUnavailable),
		errors.Is(err, farmclient.ErrUnauthorized),
		errors.Is(err, farmclient.ErrIdempotencyConflict),
		errors.Is(err, farmclient.ErrUnavailable):
		return fmt.Errorf("%w: %w", ErrAdapterUnavailable, err)
	default:
		return err
	}
}

func validShortToken(val string, maxLen int) bool {
	if val == "" || !utf8.ValidString(val) || utf8.RuneCountInString(val) > maxLen {
		return false
	}
	return !strings.ContainsFunc(val, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	})
}

func trimOptional(ptr *string, maxRunes int) *string {
	if ptr == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*ptr)
	if trimmed == "" {
		return nil
	}
	runes := []rune(trimmed)
	if len(runes) > maxRunes {
		trimmed = string(runes[:maxRunes])
	}
	return &trimmed
}

func stringValue(ptr *string, fallback string) string {
	if ptr == nil || strings.TrimSpace(*ptr) == "" {
		return fallback
	}
	return strings.TrimSpace(*ptr)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	v := t.UTC()
	return &v
}
