package verification

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/farmclient"
)

var (
	publicCheckCodePattern = regexp.MustCompile(`^[A-Z0-9_-]{2,64}$`)
	uuidCodePattern        = regexp.MustCompile(`^[0-9A-F]{8}-[0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{12}$`)
	hexTokenPattern        = regexp.MustCompile(`^[0-9A-F]{16,}$`)
)

// IsSuspectedPersonalCode applies ADR-02 keyword markers and random single-use token heuristics.
func IsSuspectedPersonalCode(code string) (suspected bool, reason string) {
	upper := strings.ToUpper(strings.TrimSpace(code))
	if upper == "" {
		return false, ""
	}
	if suspected, reason := catalog.DetectPersonalCode(upper, "", nil); suspected {
		if reason != nil {
			return true, *reason
		}
		return true, "detected personal or one-time indicator"
	}
	if uuidCodePattern.MatchString(upper) {
		return true, "uuid single-use token pattern"
	}

	compact := strings.NewReplacer("-", "", "_", "").Replace(upper)
	if isHexSingleUseToken(compact) {
		return true, "hex single-use token pattern"
	}
	if isUniformSegmentedVoucher(upper) {
		return true, "segmented single-use voucher pattern"
	}
	if isHighEntropySingleUseToken(compact) {
		return true, "high-entropy single-use token pattern"
	}
	return false, ""
}

func isHexSingleUseToken(compact string) bool {
	if len(compact) < 16 || !hexTokenPattern.MatchString(compact) {
		return false
	}
	hasDigit, hasHexLetter := false, false
	for i := range len(compact) {
		b := compact[i]
		if b >= '0' && b <= '9' {
			hasDigit = true
		} else {
			hasHexLetter = true
		}
	}
	return hasDigit && hasHexLetter
}

func isUniformSegmentedVoucher(upper string) bool {
	parts := strings.Split(upper, "-")
	if len(parts) < 4 {
		return false
	}
	segLen := len(parts[0])
	if segLen < 4 || segLen > 6 {
		return false
	}
	hasLetter, hasDigit := false, false
	for _, part := range parts {
		if len(part) != segLen {
			return false
		}
		for i := range len(part) {
			b := part[i]
			switch {
			case b >= 'A' && b <= 'Z':
				hasLetter = true
			case b >= '0' && b <= '9':
				hasDigit = true
			default:
				return false
			}
		}
	}
	return hasLetter && hasDigit
}

func isHighEntropySingleUseToken(compact string) bool {
	if len(compact) < 16 {
		return false
	}
	var letters, digits, transitions int
	prevKind := 0 // 1 = letter, 2 = digit
	for i := range len(compact) {
		b := compact[i]
		kind := 0
		switch {
		case b >= 'A' && b <= 'Z':
			letters++
			kind = 1
		case b >= '0' && b <= '9':
			digits++
			kind = 2
		}
		if prevKind != 0 && kind != 0 && kind != prevKind {
			transitions++
		}
		if kind != 0 {
			prevKind = kind
		}
	}
	if letters < 4 || digits < 4 {
		return false
	}
	if transitions >= 6 {
		return true
	}
	return len(compact) >= 24 && transitions >= 4
}

func (o *Orchestrator) ListPublicCheckMerchants(ctx context.Context) (PublicCheckMerchantsView, error) {
	if !o.Enabled() {
		return PublicCheckMerchantsView{Enabled: false, Items: []PublicCheckMerchantView{}}, nil
	}

	resp, err := o.farm.Capabilities(ctx)
	if err != nil {
		if !errors.Is(err, farmclient.ErrFarmDisabled) {
			o.logger.WarnContext(ctx, "checker farm capabilities unavailable for public checks", "error_type", fmt.Sprintf("%T", err))
		}
		return PublicCheckMerchantsView{Enabled: false, Items: []PublicCheckMerchantView{}}, nil
	}

	capBySlug := make(map[string]farmclient.MerchantCapability, len(resp.Merchants))
	slugs := make([]string, 0, len(resp.Merchants))
	for i := range resp.Merchants {
		slug := strings.TrimSpace(resp.Merchants[i].MerchantSlug)
		if slug == "" {
			continue
		}
		if _, exists := capBySlug[slug]; !exists {
			slugs = append(slugs, slug)
		}
		capBySlug[slug] = resp.Merchants[i]
	}
	if len(slugs) == 0 {
		return PublicCheckMerchantsView{Enabled: true, Items: []PublicCheckMerchantView{}}, nil
	}

	merchants, err := o.repo.ListPublicMerchantsBySlugs(ctx, slugs)
	if err != nil {
		return PublicCheckMerchantsView{}, err
	}

	items := make([]PublicCheckMerchantView, 0, len(merchants))
	for i := range merchants {
		m := merchants[i]
		if m.Slug == nil {
			continue
		}
		slug := strings.TrimSpace(*m.Slug)
		capItem, ok := capBySlug[slug]
		if !ok {
			continue
		}
		items = append(items, PublicCheckMerchantView{
			ID:                  m.ID,
			Name:                m.Name,
			Slug:                slug,
			SiteURL:             m.SiteURL,
			LogoURL:             m.LogoURL,
			VerificationEnabled: m.VerificationEnabled,
			Available:           m.VerificationEnabled && capItem.Available,
			Platforms:           filterAllowedPlatforms(capItem.Platforms),
			CustomerTypes:       filterAllowedCustomerTypes(capItem.CustomerTypes),
			Regions:             copyNonNilStrings(capItem.Regions),
		})
	}
	return PublicCheckMerchantsView{Enabled: true, Items: items}, nil
}

func (o *Orchestrator) StartPublicCheck(ctx context.Context, input StartPublicCheckInput) (PublicCheckView, error) {
	normalized, err := normalizePublicCheckInput(input)
	if err != nil {
		return PublicCheckView{}, err
	}
	if suspected, _ := IsSuspectedPersonalCode(normalized.Code); suspected {
		return PublicCheckView{}, ErrPersonalCodeForbidden
	}

	merchant, err := o.repo.GetPublicCheckMerchant(ctx, normalized.MerchantID)
	if err != nil {
		return PublicCheckView{}, err
	}
	if !merchant.VerificationEnabled {
		return PublicCheckView{}, ErrVerificationDisabled
	}
	if !o.Enabled() {
		return PublicCheckView{}, ErrFarmDisabled
	}
	if merchant.Slug == nil || strings.TrimSpace(*merchant.Slug) == "" {
		return PublicCheckView{}, ErrMerchantNotConfigured
	}
	merchantSlug := strings.TrimSpace(*merchant.Slug)

	merchantCap, err := o.resolveAvailableMerchantCapability(ctx, merchantSlug)
	if err != nil {
		return PublicCheckView{}, err
	}

	platform, err := resolvePublicPlatform(normalized.Platform, merchantCap.Platforms)
	if err != nil {
		return PublicCheckView{}, err
	}

	checkCtx := checkContext{
		Platform:     platform,
		CustomerType: normalized.CustomerType,
		Region:       normalized.Region,
	}
	now := o.now().UTC()
	newCheckID := uuid.New()
	idemKey := "check-" + newCheckID.String()

	reserved, err := o.repo.ReserveOrReusePublicCheck(ctx, ReservePublicCheckParams{
		MerchantID:        merchant.ID,
		MerchantName:      merchant.Name,
		MerchantSlug:      merchantSlug,
		Code:              normalized.Code,
		Platform:          checkCtx.Platform,
		CustomerType:      checkCtx.CustomerType,
		Region:            checkCtx.Region,
		CacheTTL:          o.cacheTTL,
		Now:               now,
		NewCheckID:        newCheckID,
		IdempotencyKey:    idemKey,
		MaxGuestActive:    MaxGuestActiveChecks,
		MaxGlobalActive:   MaxGlobalActiveChecks,
		GuestSessionID:    normalized.GuestSessionID,
		NewGuestSession:   normalized.NewGuestSession,
		AuthorizeNewCheck: normalized.AuthorizeNewCheck,
	})
	if err != nil {
		return PublicCheckView{}, err
	}
	if reserved.Cached || reserved.Coalesced {
		return publicCheckViewFromReserve(reserved, reserved.Record), nil
	}

	return o.submitAndAttachPublicCheck(ctx, reserved, merchantSlug, idemKey, checkCtx)
}

func (o *Orchestrator) submitAndAttachPublicCheck(
	ctx context.Context,
	reserved ReservePublicCheckResult,
	merchantSlug string,
	idemKey string,
	checkCtx checkContext,
) (PublicCheckView, error) {
	submitReq := buildSubmitRequest(reserved.Target, merchantSlug, idemKey, checkCtx, farmclient.PriorityUserRequest, o.checkTimeout)
	submitResp, submitErr := o.farm.SubmitCheck(ctx, submitReq)
	if submitErr != nil {
		inconclusiveReason := farmclient.InconclusiveReasonInternalError
		if errors.Is(submitErr, farmclient.ErrAdapterUnavailable) {
			inconclusiveReason = farmclient.InconclusiveReasonShopUnavailable
		}
		o.drainUnattachedCheck(ctx, reserved.Record.ID, checkCtx, "farm_submit_failed", inconclusiveReason)
		return PublicCheckView{}, mapFarmClientError(submitErr)
	}

	attachCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), detachedCleanupWindow)
	defer cancel()
	attached, err := o.repo.AttachFarmJobID(attachCtx, reserved.Record.ID, submitResp.JobID, o.now().UTC())
	if err != nil {
		o.cancelOrphanFarmJob(ctx, reserved.Record.ID, submitResp.JobID)
		o.drainUnattachedCheck(ctx, reserved.Record.ID, checkCtx, "farm_attach_failed", farmclient.InconclusiveReasonInternalError)
		return PublicCheckView{}, fmt.Errorf("attach farm job id: %w", err)
	}
	return publicCheckViewFromReserve(reserved, attached), nil
}

func (o *Orchestrator) GetPublicCheck(ctx context.Context, checkID uuid.UUID) (PublicCheckView, error) {
	if checkID == uuid.Nil {
		return PublicCheckView{}, validationError("check_id must be a valid UUID")
	}
	rec, err := o.repo.GetPublicCheck(ctx, checkID)
	if err != nil {
		return PublicCheckView{}, err
	}
	return publicCheckViewFromRecord(rec), nil
}

func (o *Orchestrator) resolveAvailableMerchantCapability(ctx context.Context, merchantSlug string) (farmclient.MerchantCapability, error) {
	resp, err := o.farm.Capabilities(ctx)
	if err != nil {
		return farmclient.MerchantCapability{}, mapFarmClientError(err)
	}
	for i := range resp.Merchants {
		if strings.TrimSpace(resp.Merchants[i].MerchantSlug) == merchantSlug {
			if !resp.Merchants[i].Available {
				return farmclient.MerchantCapability{}, ErrAdapterUnavailable
			}
			return resp.Merchants[i], nil
		}
	}
	return farmclient.MerchantCapability{}, ErrMerchantNotConfigured
}

func normalizePublicCheckInput(input StartPublicCheckInput) (StartPublicCheckInput, error) {
	if input.MerchantID == uuid.Nil {
		return StartPublicCheckInput{}, validationError("merchant_id must be a valid UUID")
	}
	code := strings.ToUpper(strings.TrimSpace(input.Code))
	if !publicCheckCodePattern.MatchString(code) {
		return StartPublicCheckInput{}, validationError("code must be 2 to 64 ASCII letters, digits, hyphens, or underscores")
	}
	platform := strings.TrimSpace(input.Platform)
	if platform != "" && !slices.Contains(allowedPlatforms, platform) {
		return StartPublicCheckInput{}, validationError("platform must be web, mobile_web, or app")
	}
	customerType := strings.TrimSpace(input.CustomerType)
	if customerType == "" {
		customerType = farmclient.CustomerTypeAll
	}
	if !slices.Contains(allowedCustomerTypes, customerType) {
		return StartPublicCheckInput{}, validationError("customer_type must be all, new, or existing")
	}
	region := strings.TrimSpace(input.Region)
	if region == "" {
		region = DefaultRegion
	}
	if !validShortToken(region, maxRegionLen) {
		return StartPublicCheckInput{}, validationError("region must be a valid non-whitespace code up to 32 characters")
	}

	input.Code = code
	input.Platform = platform
	input.CustomerType = customerType
	input.Region = region
	return input, nil
}

func resolvePublicPlatform(requested string, availablePlatforms []string) (string, error) {
	supported := filterAllowedPlatforms(availablePlatforms)
	if requested == "" {
		if len(supported) > 0 {
			return supported[0], nil
		}
		return farmclient.PlatformWeb, nil
	}
	if len(supported) > 0 && !slices.Contains(supported, requested) {
		return "", ErrMerchantNotConfigured
	}
	return requested, nil
}

func filterAllowedPlatforms(raw []string) []string {
	out := make([]string, 0, len(raw))
	for _, p := range raw {
		trimmed := strings.TrimSpace(p)
		if slices.Contains(allowedPlatforms, trimmed) && !slices.Contains(out, trimmed) {
			out = append(out, trimmed)
		}
	}
	return out
}

func filterAllowedCustomerTypes(raw []string) []string {
	out := make([]string, 0, len(raw))
	for _, ct := range raw {
		trimmed := strings.TrimSpace(ct)
		if slices.Contains(allowedCustomerTypes, trimmed) && !slices.Contains(out, trimmed) {
			out = append(out, trimmed)
		}
	}
	return out
}

func copyNonNilStrings(raw []string) []string {
	out := make([]string, len(raw))
	copy(out, raw)
	return out
}

func publicCheckViewFromReserve(reserved ReservePublicCheckResult, record CheckRecord) PublicCheckView {
	base := recordToOutcomeView(record)
	var offerID *uuid.UUID
	if reserved.IsInCatalog {
		id := record.PromoCodeID
		offerID = &id
	}
	return PublicCheckView{
		ID:                    base.ID,
		MerchantID:            reserved.MerchantID,
		MerchantName:          reserved.MerchantName,
		Code:                  reserved.Code,
		OfferID:               offerID,
		IsInCatalog:           reserved.IsInCatalog,
		Status:                base.Status,
		Cached:                reserved.Cached,
		Coalesced:             reserved.Coalesced,
		Platform:              base.Platform,
		CustomerType:          base.CustomerType,
		Region:                base.Region,
		Discount:              base.Discount,
		RejectReason:          base.RejectReason,
		RawReason:             base.RawReason,
		InconclusiveReason:    base.InconclusiveReason,
		ConditionsNote:        base.ConditionsNote,
		CreatedAt:             base.CreatedAt,
		StartedAt:             base.StartedAt,
		FinishedAt:            base.FinishedAt,
		CreatedGuestSessionID: reserved.CreatedGuestSessionID,
	}
}

func publicCheckViewFromRecord(rec PublicCheckRecord) PublicCheckView {
	base := recordToOutcomeView(rec.CheckRecord)
	var offerID *uuid.UUID
	if rec.IsInCatalog {
		id := rec.PromoCodeID
		offerID = &id
	}
	return PublicCheckView{
		ID:                 base.ID,
		MerchantID:         rec.MerchantID,
		MerchantName:       rec.MerchantName,
		Code:               rec.Code,
		OfferID:            offerID,
		IsInCatalog:        rec.IsInCatalog,
		Status:             base.Status,
		Cached:             false,
		Coalesced:          false,
		Platform:           base.Platform,
		CustomerType:       base.CustomerType,
		Region:             base.Region,
		Discount:           base.Discount,
		RejectReason:       base.RejectReason,
		RawReason:          base.RawReason,
		InconclusiveReason: base.InconclusiveReason,
		ConditionsNote:     base.ConditionsNote,
		CreatedAt:          base.CreatedAt,
		StartedAt:          base.StartedAt,
		FinishedAt:         base.FinishedAt,
	}
}
