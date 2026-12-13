package ingest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

var trackingQueryParams = map[string]struct{}{
	"erid": {}, "yclid": {}, "gclid": {}, "fbclid": {}, "ref": {}, "partner": {},
	"sub_id": {}, "aff_id": {}, "sid": {}, "from": {}, "r": {},
}

// ValidateHTTPURL ensures a URL uses http/https, has a host, has no userinfo, and stays within maxURLLen.
func ValidateHTTPURL(raw string) (*url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > maxURLLen {
		return nil, errors.New("url must be non-empty and at most 2048 characters")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || strings.Contains(trimmed, "\\") {
		return nil, fmt.Errorf("invalid http url %q", trimmed)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, fmt.Errorf("unsupported url scheme %q", parsed.Scheme)
	}
	return parsed, nil
}

// NormalizeAndValidate enforces every CHECK constraint on promo_codes and quarantine invariants.
func NormalizeAndValidate(offer NormalizedOffer) (NormalizedOffer, error) {
	if err := validateOfferIdentityAndCode(&offer); err != nil {
		return NormalizedOffer{}, err
	}
	normalizeOfferCategory(&offer)
	if err := validateBenefitFields(&offer); err != nil {
		return NormalizedOffer{}, err
	}
	validateMinOrderFields(&offer)
	validateDateFields(&offer)
	normalizeOfferEnumsAndURLs(&offer)

	offer.ChangeHash = ComputeOfferChangeHash(offer)
	return offer, nil
}

func validateOfferIdentityAndCode(offer *NormalizedOffer) error {
	if offer.IsPersonal || offer.IsOneTime {
		return fmt.Errorf("%w: personal or one-time codes are rejected by ADR-02", ErrInvalidOffer)
	}
	if offer.SourceAdapter == "" || strings.TrimSpace(offer.SourceKey) == "" || strings.TrimSpace(offer.ExternalID) == "" {
		return fmt.Errorf("%w: source identity fields are required", ErrInvalidOffer)
	}
	if offer.SourceKind == "" {
		offer.SourceKind = SourceKindOfficialPage
	}
	if offer.OfferType == "" {
		offer.OfferType = "promo_code"
	}
	offer.Code = strings.TrimSpace(offer.Code)
	if offer.OfferType == "promo_code" && offer.Code == "" {
		return fmt.Errorf("%w: code is required for promo_code", ErrInvalidOffer)
	}
	if offer.PublicationStatus != QuarantinePending && offer.PublicationStatus != QuarantineCheckOnly {
		offer.PublicationStatus = QuarantinePending
	}
	if offer.MerchantID == nil {
		if offer.SubmittedMerchantName == nil || strings.TrimSpace(*offer.SubmittedMerchantName) == "" {
			return fmt.Errorf("%w: merchant_id or submitted_merchant_name is required", ErrInvalidOffer)
		}
		offer.PublicationStatus = QuarantinePending
	}
	return nil
}

func normalizeOfferCategory(offer *NormalizedOffer) {
	if offer.Category == nil {
		return
	}
	trimmed := truncateRunes(strings.TrimSpace(*offer.Category), maxCategoryLen)
	if trimmed == "" {
		offer.Category = nil
		return
	}
	offer.Category = &trimmed
}

func normalizeOfferEnumsAndURLs(offer *NormalizedOffer) {
	offer.SourceName = strings.TrimSpace(offer.SourceName)
	offer.Title = trimOptionalStringPtr(offer.Title)
	offer.DescriptionShort = trimOptionalStringPtr(offer.DescriptionShort)
	offer.RawExcerpt = trimOptionalStringPtr(offer.RawExcerpt)
	offer.SubmittedMerchantName = trimOptionalStringPtr(offer.SubmittedMerchantName)
	if !slices.Contains([]string{conditionUnknown, customerAll, customerNew, customerExisting}, offer.CustomerType) {
		offer.CustomerType = conditionUnknown
	}
	if !slices.Contains([]string{conditionUnknown, platformBoth, platformWeb, platformApp}, offer.Platform) {
		offer.Platform = conditionUnknown
	}
	if offer.SourceURL != nil {
		offer.SourceURL = sanitizeOptionalHTTPURL(*offer.SourceURL)
	}
	if offer.TargetURL != nil {
		offer.TargetURL = sanitizeOptionalHTTPURL(*offer.TargetURL)
	}
	if offer.SourceSeenAt.IsZero() || !validYearRange(offer.SourceSeenAt) {
		offer.SourceSeenAt = time.Now().UTC()
	}
}

func validateBenefitFields(offer *NormalizedOffer) error {
	if offer.Benefit.Kind == nil {
		clearBenefit(&offer.Benefit)
		return nil
	}
	switch *offer.Benefit.Kind {
	case benefitPercent:
		if offer.Benefit.Value == nil {
			return fmt.Errorf("%w: percent benefit requires value", ErrInvalidOffer)
		}
		val, ok := parsePositiveFloat(*offer.Benefit.Value)
		if !ok || val > 100 {
			clearBenefit(&offer.Benefit)
			return nil
		}
		offer.Benefit.Currency = nil
	case benefitFixed:
		if offer.Benefit.Value == nil || offer.Benefit.Currency == nil {
			clearBenefit(&offer.Benefit)
			return nil
		}
		if _, ok := parsePositiveFloat(*offer.Benefit.Value); !ok || !isValidCurrency(*offer.Benefit.Currency) {
			clearBenefit(&offer.Benefit)
		}
	case benefitShipping:
		offer.Benefit.Value = nil
		offer.Benefit.Currency = nil
	default:
		clearBenefit(&offer.Benefit)
	}
	return nil
}

func clearBenefit(b *ExtractedBenefit) {
	b.Kind = nil
	b.Value = nil
	b.Currency = nil
}

func parsePositiveFloat(raw string) (float64, bool) {
	val, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(val) || math.IsInf(val, 0) || val <= 0 {
		return 0, false
	}
	return val, true
}

func trimOptionalStringPtr(v *string) *string {
	if v == nil {
		return nil
	}
	return optionalStringPtr(*v)
}

func validateMinOrderFields(offer *NormalizedOffer) {
	if offer.MinOrderMinor == nil || offer.MinOrderCurrency == nil {
		offer.MinOrderMinor = nil
		offer.MinOrderCurrency = nil
		return
	}
	if *offer.MinOrderMinor < 0 || !isValidCurrency(*offer.MinOrderCurrency) {
		offer.MinOrderMinor = nil
		offer.MinOrderCurrency = nil
	}
}

func validateDateFields(offer *NormalizedOffer) {
	if offer.ValidUntil != nil && !validYearRange(*offer.ValidUntil) {
		offer.ValidUntil = nil
	}
}

func validYearRange(ts time.Time) bool {
	y := ts.UTC().Year()
	return y >= 1 && y <= 9999
}

func isValidCurrency(c string) bool {
	if len(c) != 3 {
		return false
	}
	for i := range len(c) {
		if c[i] < 'A' || c[i] > 'Z' {
			return false
		}
	}
	return true
}

func ComputeOfferChangeHash(offer NormalizedOffer) string {
	payload := struct {
		OfferType        string     `json:"offer_type"`
		Code             string     `json:"code"`
		Title            *string    `json:"title,omitempty"`
		BenefitKind      *string    `json:"benefit_kind,omitempty"`
		BenefitValue     *string    `json:"benefit_value,omitempty"`
		Currency         *string    `json:"currency,omitempty"`
		ValidUntil       *time.Time `json:"valid_until,omitempty"`
		CustomerType     string     `json:"customer_type"`
		Platform         string     `json:"platform"`
		MinOrderMinor    *int64     `json:"min_order_minor,omitempty"`
		MinOrderCurrency *string    `json:"min_order_currency,omitempty"`
		TargetURL        *string    `json:"target_url,omitempty"`
		SourceURL        *string    `json:"source_url,omitempty"`
		RawExcerpt       *string    `json:"raw_excerpt,omitempty"`
	}{
		OfferType:        offer.OfferType,
		Code:             offer.Code,
		Title:            offer.Title,
		BenefitKind:      offer.Benefit.Kind,
		BenefitValue:     offer.Benefit.Value,
		Currency:         offer.Benefit.Currency,
		ValidUntil:       offer.ValidUntil,
		CustomerType:     offer.CustomerType,
		Platform:         offer.Platform,
		MinOrderMinor:    offer.MinOrderMinor,
		MinOrderCurrency: offer.MinOrderCurrency,
		TargetURL:        offer.TargetURL,
		SourceURL:        offer.SourceURL,
		RawExcerpt:       offer.RawExcerpt,
	}
	raw, _ := json.Marshal(payload)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func cleanOfficialTargetURL(raw string) *string {
	parsed, err := ValidateHTTPURL(raw)
	if err != nil {
		return nil
	}
	q := parsed.Query()
	for k := range q {
		lk := strings.ToLower(k)
		if strings.HasPrefix(lk, "utm_") || strings.HasPrefix(lk, "adj_") || strings.HasPrefix(lk, "aff_") {
			q.Del(k)
			continue
		}
		if _, isTracking := trackingQueryParams[lk]; isTracking {
			q.Del(k)
		}
	}
	parsed.RawQuery = q.Encode()
	res := parsed.String()
	if len(res) > maxURLLen {
		return nil
	}
	return &res
}

func sanitizeOptionalHTTPURL(raw string) *string {
	parsed, err := ValidateHTTPURL(raw)
	if err != nil {
		return nil
	}
	s := parsed.String()
	return &s
}
