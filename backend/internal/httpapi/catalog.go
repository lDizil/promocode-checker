package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/ogen-go/ogen/ogenerrors"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/httpapi/oas"
)

var errInvalidLimit = errors.New("limit must be a positive integer")

var _ oas.Handler = (*handler)(nil)

func catalogRoutes(server *oas.Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.EscapedPath(), "/") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		switch r.Method {
		case http.MethodHead:
			head := *r
			head.Method = http.MethodGet
			r = &head
		case http.MethodPatch:
			r.Body = http.MaxBytesReader(w, r.Body, maxCatalogPatchBytes)
			w = adminResponseWriter{w}
		case http.MethodDelete:
			w = adminResponseWriter{w}
		}

		if r.Method == http.MethodGet && r.URL.RawQuery != "" {
			switch r.URL.Path {
			case "/api/v1/merchants", "/api/v1/promocodes":
				request, err := normalizeListQuery(r)
				if err != nil {
					_ = writeJSON(w, http.StatusBadRequest, oas.Error{Error: "invalid query string"})
					return
				}
				r = request
			}
		}

		server.ServeHTTP(w, r)
	}
}

func normalizeListQuery(r *http.Request) (*http.Request, error) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, err
	}

	var repeated bool
	for key, values := range query {
		if len(values) > 1 {
			query[key] = values[:1]
			repeated = true
		}
	}
	if !repeated {
		return r, nil
	}

	request, requestURL := *r, *r.URL
	requestURL.RawQuery = query.Encode()
	request.URL = &requestURL
	return &request, nil
}

func catalogMethodNotAllowed(w http.ResponseWriter, _ *http.Request, allowed string) {
	w.Header().Set("Allow", allowed+", HEAD")
	http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
}

func (h *handler) ListMerchants(ctx context.Context, params oas.ListMerchantsParams) (oas.ListMerchantsRes, error) {
	page, err := catalogPage(params.Limit, params.Offset)
	if err != nil {
		return nil, h.catalogError(ctx, "GET /api/v1/merchants", err)
	}
	result, err := h.catalog.ListMerchants(ctx, page)
	if err != nil {
		return nil, h.catalogError(ctx, "GET /api/v1/merchants", err)
	}

	items := make([]oas.Merchant, len(result.Items))
	for i, merchant := range result.Items {
		items[i] = merchantDTO(merchant)
	}
	return &oas.MerchantPage{Items: items, Limit: result.Limit, Offset: result.Offset, HasMore: result.HasMore}, nil
}

func (h *handler) GetMerchant(ctx context.Context, params oas.GetMerchantParams) (oas.GetMerchantRes, error) {
	result, err := h.catalog.GetMerchant(ctx, params.ID)
	if err != nil {
		return nil, h.catalogError(ctx, "GET /api/v1/merchants/{id}", err)
	}

	dto := merchantDTO(result)
	return &dto, nil
}

func (h *handler) ListPromoCodes(ctx context.Context, params oas.ListPromoCodesParams) (oas.ListPromoCodesRes, error) {
	page, err := catalogPage(params.Limit, params.Offset)
	if err != nil {
		return nil, h.catalogError(ctx, "GET /api/v1/promocodes", err)
	}
	result, err := h.catalog.ListPromoCodes(ctx, catalog.PromoFilter{
		Page:       page,
		MerchantID: params.MerchantID.Value,
		Category:   params.Category.Value,
		Query:      params.Search.Value,
	})
	if err != nil {
		return nil, h.catalogError(ctx, "GET /api/v1/promocodes", err)
	}

	items := make([]oas.PromoCode, len(result.Items))
	for i, code := range result.Items {
		items[i] = promoCodeDTO(code)
	}
	return &oas.PromoCodePage{Items: items, Limit: result.Limit, Offset: result.Offset, HasMore: result.HasMore}, nil
}

func (h *handler) GetPromoCode(ctx context.Context, params oas.GetPromoCodeParams) (oas.GetPromoCodeRes, error) {
	result, err := h.catalog.GetPromoCode(ctx, params.ID)
	if err != nil {
		return nil, h.catalogError(ctx, "GET /api/v1/promocodes/{id}", err)
	}

	dto := promoCodeDTO(result)
	return &dto, nil
}

func catalogPage(limit, offset oas.OptInt) (catalog.Page, error) {
	if limit.Set && limit.Value == 0 {
		return catalog.Page{}, errInvalidLimit
	}
	return catalog.Page{Limit: limit.Value, Offset: offset.Value}, nil
}

func (h *handler) NewError(ctx context.Context, err error) *oas.ErrorStatusCode {
	var security *ogenerrors.SecurityError
	if errors.As(err, &security) {
		return errorDTO(http.StatusUnauthorized, "unauthorized")
	}

	var request *ogenerrors.DecodeRequestError
	if errors.As(err, &request) {
		return errorDTO(http.StatusBadRequest, "invalid request body")
	}

	var decode *ogenerrors.DecodeParamsError
	if errors.As(err, &decode) {
		message := "invalid request"
		var param *ogenerrors.DecodeParamError
		if errors.As(decode, &param) {
			switch param.Name {
			case "limit":
				message = errInvalidLimit.Error()
			case "offset":
				message = "offset must be an integer"
			}
		}
		return errorDTO(http.StatusBadRequest, message)
	}
	return h.catalogError(ctx, "", err)
}

func (h *handler) handleTransportError(ctx context.Context, w http.ResponseWriter, r *http.Request, err error) {
	h.logFailure(ctx, r.Method+" "+r.Pattern, "catalog transport failed", err)
	_ = writeJSON(w, http.StatusInternalServerError, oas.Error{Error: "internal server error"})
}

func (h *handler) catalogError(ctx context.Context, route string, err error) *oas.ErrorStatusCode {
	switch {
	case errors.Is(err, errInvalidLimit):
		return errorDTO(http.StatusBadRequest, errInvalidLimit.Error())
	case errors.Is(err, catalog.ErrInvalidInput):
		message := catalog.ValidationMessage(err)
		if message == "" {
			message = "invalid input"
		}
		return errorDTO(http.StatusBadRequest, message)
	case errors.Is(err, catalog.ErrNotFound):
		return errorDTO(http.StatusNotFound, "not found")
	default:
		h.logFailure(ctx, route, "catalog request failed", err)
		return errorDTO(http.StatusInternalServerError, "internal server error")
	}
}

func errorDTO(status int, message string) *oas.ErrorStatusCode {
	return &oas.ErrorStatusCode{StatusCode: status, Response: oas.Error{Error: message}}
}

func merchantDTO(result catalog.Merchant) oas.Merchant {
	return oas.Merchant{
		ID:          result.ID,
		Name:        result.Name,
		SiteURL:     result.SiteURL,
		Description: optString(result.Description),
	}
}

func promoCodeDTO(result catalog.PromoCode) oas.PromoCode {
	dto := oas.PromoCode{
		ID:         result.ID,
		MerchantID: result.MerchantID,
		Code:       result.Code,
		Category:   result.Category,
		Benefit: oas.Benefit{
			Kind:     result.Benefit.Kind,
			Value:    optString(result.Benefit.Value),
			Currency: optString(result.Benefit.Currency),
		},
		Conditions: oas.Conditions{
			CustomerType:     result.Conditions.CustomerType,
			Platform:         result.Conditions.Platform,
			MinOrderCurrency: optString(result.Conditions.MinOrderCurrency),
		},
		ValidFrom:  optTime(result.ValidFrom),
		ValidUntil: optTime(result.ValidUntil),
		ApplyURL:   result.ApplyURL,
		SourceURL:  optString(result.SourceURL),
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
			Method:     check.Method,
			Status:     check.Status,
			FinishedAt: check.FinishedAt,
			Context: oas.CheckContext{
				CustomerType: optString(check.Context.CustomerType),
				Platform:     optString(check.Context.Platform),
			},
		})
	}
	return dto
}

func optString(value *string) oas.OptString {
	if value == nil {
		return oas.OptString{}
	}
	return oas.NewOptString(*value)
}

func optTime(value *time.Time) oas.OptDateTime {
	if value == nil {
		return oas.OptDateTime{}
	}
	return oas.NewOptDateTime(*value)
}
