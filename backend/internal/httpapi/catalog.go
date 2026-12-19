package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/ogen-go/ogen/middleware"
	"github.com/ogen-go/ogen/ogenerrors"
	"github.com/ogen-go/ogen/validate"

	"github.com/lDizil/promocode-checker/backend/internal/auth"
	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/httpapi/oas"
	"github.com/lDizil/promocode-checker/backend/internal/verification"
)

var _ oas.Handler = (*handler)(nil)

func (h *handler) ListMerchants(ctx context.Context, params oas.ListMerchantsParams) (oas.ListMerchantsRes, error) {
	page := catalog.Page{Limit: params.Limit.Value, Offset: params.Offset.Value}
	if h.offers != nil {
		result, err := h.offers.ListMerchantProfiles(ctx, catalog.MerchantFilter{
			Page:     page,
			Category: params.Category.Value,
			Featured: optionalValue(params.Featured.Get()),
			Query:    params.Search.Value,
		})
		if err != nil {
			return nil, err
		}
		items := make([]oas.Merchant, len(result.Items))
		for i := range result.Items {
			items[i] = merchantFromProfileDTO(result.Items[i])
		}
		return &oas.MerchantPage{
			Items:   items,
			Limit:   result.Limit,
			Offset:  result.Offset,
			HasMore: result.HasMore,
			Total:   oas.NewOptInt64(result.Total),
		}, nil
	}
	if params.Category.Set || params.Featured.Set || params.Search.Set {
		return nil, errors.New(errOffersNotConfigured)
	}

	result, err := h.catalog.ListMerchants(ctx, page)
	if err != nil {
		return nil, err
	}
	items := make([]oas.Merchant, len(result.Items))
	for i, merchant := range result.Items {
		items[i] = merchantDTO(merchant)
	}
	return &oas.MerchantPage{Items: items, Limit: result.Limit, Offset: result.Offset, HasMore: result.HasMore}, nil
}

func (h *handler) GetMerchant(ctx context.Context, params oas.GetMerchantParams) (oas.GetMerchantRes, error) {
	if h.offers != nil {
		profile, err := h.offers.GetMerchantProfile(ctx, params.ID)
		if err != nil {
			return nil, err
		}
		dto := merchantFromProfileDTO(profile)
		return &dto, nil
	}

	result, err := h.catalog.GetMerchant(ctx, params.ID)
	if err != nil {
		return nil, err
	}

	dto := merchantDTO(result)
	return &dto, nil
}

func (h *handler) ListPromoCodes(ctx context.Context, params oas.ListPromoCodesParams) (oas.ListPromoCodesRes, error) {
	result, err := h.catalog.ListPromoCodes(ctx, catalog.PromoFilter{
		Page:         catalog.Page{Limit: params.Limit.Value, Offset: params.Offset.Value},
		MerchantID:   optionalValue(params.MerchantID.Get()),
		Category:     params.Category.Value,
		CustomerType: string(params.CustomerType.Value),
		MinOrderMax:  optionalValue(params.MinOrderMax.Get()),
		Query:        params.Search.Value,
		Sort:         string(params.Sort.Value),
	})
	if err != nil {
		return nil, err
	}

	items := make([]oas.PromoCode, len(result.Items))
	for i := range result.Items {
		items[i] = promoCodeDTO(result.Items[i])
	}
	return &oas.PromoCodePage{Items: items, Limit: result.Limit, Offset: result.Offset, HasMore: result.HasMore}, nil
}

func (h *handler) GetPromoCode(ctx context.Context, params oas.GetPromoCodeParams) (oas.GetPromoCodeRes, error) {
	result, err := h.catalog.GetPromoCode(ctx, params.ID)
	if err != nil {
		return nil, err
	}

	dto := promoCodeDTO(result)
	return &dto, nil
}

func (h *handler) NewError(ctx context.Context, err error) *oas.DefaultErrorStatusCodeWithHeaders {
	if _, ok := errors.AsType[*ogenerrors.SecurityError](err); ok {
		switch {
		case errors.Is(err, auth.ErrForbidden):
			return errorDTO(http.StatusForbidden, "forbidden")
		case errors.Is(err, auth.ErrUnauthenticated),
			errors.Is(err, ogenerrors.ErrSecurityRequirementIsNotSatisfied):
			res := errorDTO(http.StatusUnauthorized, "unauthorized")
			res.WWWAuthenticate = oas.NewOptString("Bearer")
			return res
		default:
			// Storage/internal error from UserStore inside SecurityHandler:
			// fall through to safe h.logFailure + 500 Internal Server Error.
		}
	}

	if request, ok := errors.AsType[*ogenerrors.DecodeRequestError](err); ok {
		var tooLarge *http.MaxBytesError
		switch {
		case errors.As(request, &tooLarge):
			return errorDTO(http.StatusRequestEntityTooLarge, "request body exceeds 64 KiB")
		case ogenerrors.ErrorCode(request) == http.StatusUnsupportedMediaType:
			return errorDTO(http.StatusUnsupportedMediaType, "request body must use application/json")
		default:
			return errorDTO(http.StatusBadRequest, invalidBodyMessage(request))
		}
	}

	if decode, ok := errors.AsType[*ogenerrors.DecodeParamsError](err); ok {
		return errorDTO(http.StatusBadRequest, invalidParamMessage(decode))
	}
	route := "catalog"
	var operation ogenerrors.Error
	if errors.As(err, &operation) && operation.OperationName() != "" {
		route = operation.OperationName()
	}
	h.logFailure(ctx, route, "catalog transport failed", err)
	return errorDTO(http.StatusInternalServerError, "internal server error")
}

func invalidBodyMessage(err error) string {
	const message = "invalid request body"
	var invalid *validate.Error
	if !errors.As(err, &invalid) {
		return message
	}

	var opName string
	if operation, ok := errors.AsType[ogenerrors.Error](err); ok {
		opName = operation.OperationName()
	}

	var fields []string
	for _, field := range invalid.Fields {
		switch field.Name {
		case "name", "site_url", "slug", "description", "valid_from", "valid_until", "target_url", "visible", "enabled",
			"merchant_name", "merchant_slug", "code", "value", "source_kind", "self_checked", "not_personal",
			"min_order", "expires_at", "source_url", "merchant_id", "offer_type", "category", "reason",
			"status", "checked_at", "min_order_minor", "min_order_currency", "publication_status",
			"available_in_rf", "clock_start", "logo_url", "reason_code", "verdict", "comment",
			"region", "force_refresh":
			fields = append(fields, field.Name)
		case "benefit", "discount":
			fields = appendInvalidFields(fields, field, "kind", "value", "currency")
		case "conditions":
			fields = appendInvalidFields(fields, field, "customer_type", "platform", "min_order_minor", "min_order_currency", "include_products", "exclude_products", "requirements", "audience")
		case "ad_marking":
			fields = appendInvalidFields(fields, field, "advertiser", "inn", "erid")
		// Required nested fields may be reported by the decoder without their parent.
		case "kind":
			fields = append(fields, "benefit.kind")
		case "customer_type", "platform":
			if opName == oas.StartAdminOfferFarmCheckOperation ||
				opName == oas.RecordManualOfferCheckOperation ||
				opName == oas.CreatePublicCheckOperation {
				fields = append(fields, field.Name)
			} else {
				fields = append(fields, "conditions."+field.Name)
			}
		}
	}
	if len(fields) == 0 {
		return message
	}
	return message + ": " + strings.Join(fields, ", ")
}

func appendInvalidFields(fields []string, parent validate.FieldError, allowed ...string) []string {
	count := len(fields)
	if invalid, ok := errors.AsType[*validate.Error](parent.Error); ok {
		for _, child := range invalid.Fields {
			if slices.Contains(allowed, child.Name) {
				fields = append(fields, parent.Name+"."+child.Name)
			}
		}
	}
	if len(fields) == count {
		fields = append(fields, parent.Name)
	}
	return fields
}

var paramMessages = map[string]string{
	"limit":                "limit must be a single integer between 1 and 100",
	"offset":               "offset must be a single integer between 0 and 10000",
	"merchant_id":          "merchant_id must be a single UUID",
	"status":               "status must be visible, hidden, or archived",
	"verification_enabled": "verification_enabled must be a single boolean",
	"min_order_max":        "min_order_max must be a single integer",
	"type":                 "type contains an unsupported offer type",
	"kind":                 "kind must be code, sale, cashback, or free",
	"customer_type":        "customer_type must be unknown, all, new, or existing",
	"audience":             "audience contains an unsupported value",
	"lifecycle":            "lifecycle contains an unsupported value",
	"sort":                 "sort must be reliable, value, fresh, or expiring",
}

func invalidParamMessage(decode *ogenerrors.DecodeParamsError) string {
	var param *ogenerrors.DecodeParamError
	if !errors.As(decode, &param) {
		return "invalid request"
	}
	if param.Name == "status" && decode.OperationName() == oas.ListAdminSubmissionsOperation {
		return "status must be pending, published, or rejected"
	}
	if msg, ok := paramMessages[param.Name]; ok {
		return msg
	}
	switch param.Name {
	case "available_in_rf", "no_card", "no_foreign_card", "no_kyc", "no_phone", "forever", "reliable_only", "include_ended", "featured", "personal_suspected", "refresh":
		return param.Name + " must be a single boolean"
	case "id":
		return invalidIDParamMessage(decode.OperationName())
	}
	return "invalid request"
}

func invalidIDParamMessage(op string) string {
	switch op {
	case oas.GetMerchantOperation,
		oas.UpdateMerchantOperation,
		oas.HideMerchantOperation,
		oas.ListMerchantOffersOperation,
		oas.GetAdminMerchantOperation,
		oas.SetAdminMerchantVisibilityOperation,
		oas.SetAdminMerchantVerificationOperation,
		oas.ArchiveAdminMerchantOperation:
		return "merchant ID must be a UUID"
	case oas.GetPromoCodeOperation, oas.UpdatePromoCodeOperation, oas.HidePromoCodeOperation:
		return "promo code ID must be a UUID"
	case oas.GetOfferOperation,
		oas.RecordManualOfferCheckOperation,
		oas.StartAdminOfferFarmCheckOperation,
		oas.SubmitOfferFeedbackOperation:
		return "offer ID must be a UUID"
	case oas.GetAdminCheckOperation, oas.CancelAdminCheckOperation, oas.GetPublicCheckOperation:
		return "check ID must be a UUID"
	case oas.GetAdminSubmissionOperation,
		oas.PublishAdminSubmissionOperation,
		oas.RejectAdminSubmissionOperation:
		return "submission ID must be a UUID"
	}
	return "invalid request"
}

func (h *handler) handleTransportError(ctx context.Context, w http.ResponseWriter, r *http.Request, err error) {
	h.logFailure(ctx, r.Method+" "+r.Pattern, "catalog transport failed", err)
	_ = writeJSON(w, http.StatusInternalServerError, oas.Error{Error: errInternalServerMessage})
}

func (h *handler) catalogOperationErrors(req middleware.Request, next middleware.Next) (middleware.Response, error) {
	if isProtectedQueryOperation(req.OperationName) && req.Raw.URL.RawQuery != "" {
		if _, err := url.ParseQuery(req.Raw.URL.RawQuery); err != nil {
			return middleware.Response{}, errorDTO(http.StatusBadRequest, "invalid query string")
		}
	}

	response, err := next(req)
	if err == nil {
		return response, nil
	}

	if dto, ok := mapCatalogOrVerificationError(err); ok {
		return response, dto
	}
	h.logFailure(req.Context, req.Raw.Method+" "+req.Raw.Pattern, "catalog request failed", err)
	return response, errorDTO(http.StatusInternalServerError, "internal server error")
}

func isProtectedQueryOperation(name string) bool {
	switch name {
	case oas.ListAdminMerchantsOperation,
		oas.ListAdminSubmissionsOperation,
		oas.GetAdminCheckOperation:
		return true
	default:
		return false
	}
}

func mapCatalogOrVerificationError(err error) (*oas.DefaultErrorStatusCodeWithHeaders, bool) {
	if dto, ok := mapCatalogDomainError(err); ok {
		return dto, true
	}
	return mapVerificationDomainError(err)
}

func mapCatalogDomainError(err error) (*oas.DefaultErrorStatusCodeWithHeaders, bool) {
	switch {
	case errors.Is(err, catalog.ErrInvalidInput):
		message := catalog.ValidationMessage(err)
		if message == "" {
			message = "invalid input"
		}
		return errorDTO(http.StatusBadRequest, message), true
	case errors.Is(err, catalog.ErrNotFound):
		return errorDTO(http.StatusNotFound, "not found"), true
	case errors.Is(err, catalog.ErrMerchantArchived):
		return errorDTO(http.StatusConflict, "merchant is archived"), true
	case errors.Is(err, catalog.ErrMerchantSlugTaken):
		return errorDTO(http.StatusConflict, "merchant slug is already in use"), true
	case errors.Is(err, catalog.ErrSubmissionAlreadyModerated):
		return errorDTO(http.StatusConflict, "submission has already been moderated"), true
	case errors.Is(err, catalog.ErrSubmissionQueueFull):
		return errorDTO(http.StatusServiceUnavailable, "submission queue is full"), true
	case errors.Is(err, catalog.ErrOfferEnded):
		return errorDTO(http.StatusConflict, "feedback is not accepted for ended or expired offers"), true
	case errors.Is(err, catalog.ErrVerificationDisabled):
		return errorDTO(http.StatusServiceUnavailable, catalog.VerificationUnavailableMessage), true
	default:
		return nil, false
	}
}

func mapVerificationDomainError(err error) (*oas.DefaultErrorStatusCodeWithHeaders, bool) {
	switch {
	case errors.Is(err, verification.ErrInvalidInput):
		message := verification.ValidationMessage(err)
		if message == "" {
			message = "invalid input"
		}
		return errorDTO(http.StatusBadRequest, message), true
	case errors.Is(err, verification.ErrNotFound):
		return errorDTO(http.StatusNotFound, "not found"), true
	case errors.Is(err, verification.ErrMerchantArchived):
		return errorDTO(http.StatusConflict, "merchant is archived"), true
	case errors.Is(err, verification.ErrMerchantNotConfigured):
		return errorDTO(http.StatusUnprocessableEntity, "merchant is not configured for farm verification"), true
	case errors.Is(err, verification.ErrVerificationDisabled):
		return errorDTO(http.StatusServiceUnavailable, catalog.VerificationUnavailableMessage), true
	case errors.Is(err, verification.ErrPersonalCodeForbidden):
		return errorDTO(http.StatusConflict, "personal or one-time promo codes cannot be verified automatically"), true
	case errors.Is(err, verification.ErrCheckNotCancellable):
		return errorDTO(http.StatusConflict, "check cannot be cancelled in its current state"), true
	case errors.Is(err, verification.ErrConflict):
		return errorDTO(http.StatusConflict, "verification check conflict"), true
	case errors.Is(err, verification.ErrFarmDisabled):
		return errorDTO(http.StatusServiceUnavailable, "checker farm is disabled"), true
	case errors.Is(err, verification.ErrAdapterUnavailable):
		return errorDTO(http.StatusServiceUnavailable, "checker farm adapter is unavailable"), true
	default:
		return nil, false
	}
}

func errorDTO(status int, message string) *oas.DefaultErrorStatusCodeWithHeaders {
	return &oas.DefaultErrorStatusCodeWithHeaders{StatusCode: status, Response: oas.Error{Error: message}}
}

func merchantDTO(result catalog.Merchant) oas.Merchant {
	dto := oas.Merchant{
		ID:                  result.ID,
		Name:                result.Name,
		SiteURL:             result.SiteURL,
		Description:         optDTO(result.Description, oas.NewOptString),
		VerificationEnabled: result.VerificationEnabled,
	}
	if !result.VerificationEnabled {
		dto.VerificationMessage = oas.NewOptString(catalog.VerificationUnavailableMessage)
	}
	return dto
}

func promoCodeDTO(result catalog.PromoCode) oas.PromoCode {
	dto := oas.PromoCode{
		ID:         result.ID,
		MerchantID: result.MerchantID,
		Code:       result.Code,
		Category:   result.Category,
		Benefit: oas.Benefit{
			Kind:     oas.BenefitKind(result.Benefit.Kind),
			Value:    optDTO(result.Benefit.Value, oas.NewOptString),
			Currency: optStringAs(result.Benefit.Currency, oas.NewOptCurrency),
		},
		Conditions: oas.Conditions{
			CustomerType:     oas.CustomerType(result.Conditions.CustomerType),
			Platform:         oas.Platform(result.Conditions.Platform),
			MinOrderCurrency: optStringAs(result.Conditions.MinOrderCurrency, oas.NewOptCurrency),
		},
		ValidFrom:           optDTO(result.ValidFrom, oas.NewOptDateTime),
		ValidUntil:          optDTO(result.ValidUntil, oas.NewOptDateTime),
		ApplyURL:            result.ApplyURL,
		SourceURL:           optDTO(result.SourceURL, oas.NewOptString),
		VerificationEnabled: result.VerificationEnabled,
	}
	if !result.VerificationEnabled {
		dto.VerificationMessage = oas.NewOptString(catalog.VerificationUnavailableMessage)
	}
	if len(result.Conditions.IncludeProducts) != 0 {
		dto.Conditions.IncludeProducts = result.Conditions.IncludeProducts
	}
	if len(result.Conditions.ExcludeProducts) != 0 {
		dto.Conditions.ExcludeProducts = result.Conditions.ExcludeProducts
	}
	if result.Conditions.MinOrderMinor != nil {
		dto.Conditions.MinOrderMinor = oas.NewOptInt64(*result.Conditions.MinOrderMinor)
	}
	if check := result.Verification; check != nil {
		dto.LatestCheck = oas.NewOptLatestCheck(oas.LatestCheck{
			Method:     oas.LatestCheckMethod(check.Method),
			Status:     oas.LatestCheckStatus(check.Status),
			FinishedAt: check.FinishedAt,
			Context: oas.CheckContext{
				CustomerType: optStringAs(check.Context.CustomerType, oas.NewOptCustomerType),
				Platform:     optStringAs(check.Context.Platform, oas.NewOptPlatform),
			},
		})
	}
	return dto
}

func optDTO[T, Opt any](value *T, set func(T) Opt) Opt {
	if value == nil {
		var absent Opt
		return absent
	}
	return set(*value)
}

func optStringAs[T ~string, Opt any](value *string, set func(T) Opt) Opt {
	return optDTO(value, func(value string) Opt { return set(T(value)) })
}
