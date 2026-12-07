package httpapi

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"net/http"

	"github.com/ogen-go/ogen/ogenerrors"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/httpapi/oas"
)

const maxCatalogPatchBytes = 64 << 10

type adminBearer struct {
	enabled bool
	digest  [sha256.Size]byte
}

var _ oas.SecurityHandler = adminBearer{}

func newAdminBearer(token string) adminBearer {
	return adminBearer{enabled: token != "", digest: sha256.Sum256([]byte(token))}
}

func (a adminBearer) HandleAdminBearer(ctx context.Context, _ oas.OperationName, bearer oas.AdminBearer) (context.Context, error) {
	digest := sha256.Sum256([]byte(bearer.Token))
	if !a.enabled || subtle.ConstantTimeCompare(a.digest[:], digest[:]) != 1 {
		return nil, ogenerrors.ErrSecurityRequirementIsNotSatisfied
	}
	return ctx, nil
}

type adminResponseWriter struct {
	http.ResponseWriter
}

var _ http.ResponseWriter = adminResponseWriter{}

func (w adminResponseWriter) WriteHeader(status int) {
	if status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w adminResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (h *handler) UpdateMerchant(ctx context.Context, request *oas.MerchantPatch, params oas.UpdateMerchantParams) (oas.UpdateMerchantRes, error) {
	patch := catalog.MerchantPatch{
		Name:        optionalValue(request.Name.Get()),
		SiteURL:     optionalValue(request.SiteURL.Get()),
		Description: nullableChange(request.Description),
	}
	if err := h.writer.UpdateMerchant(ctx, params.ID, patch); err != nil {
		return nil, h.catalogError(ctx, "PATCH /api/v1/merchants/{id}", err)
	}
	return &oas.UpdateMerchantNoContent{}, nil
}

func (h *handler) UpdatePromoCode(ctx context.Context, request *oas.PromoCodePatch, params oas.UpdatePromoCodeParams) (oas.UpdatePromoCodeRes, error) {
	patch := catalog.PromoCodePatch{
		ValidFrom:  nullableChange(request.ValidFrom),
		ValidUntil: nullableChange(request.ValidUntil),
		TargetURL:  nullableChange(request.TargetURL),
	}
	if benefit, ok := request.Benefit.Get(); ok {
		patch.Benefit = &catalog.Benefit{
			Kind:     benefit.Kind,
			Value:    optionalValue(benefit.Value.Get()),
			Currency: optionalValue(benefit.Currency.Get()),
		}
	}
	if conditions, ok := request.Conditions.Get(); ok {
		patch.Conditions = &catalog.Conditions{
			CustomerType:     conditions.CustomerType,
			Platform:         conditions.Platform,
			MinOrderMinor:    optionalValue(conditions.MinOrderMinor.Get()),
			MinOrderCurrency: optionalValue(conditions.MinOrderCurrency.Get()),
			IncludeProducts:  conditions.IncludeProducts,
			ExcludeProducts:  conditions.ExcludeProducts,
		}
	}
	if err := h.writer.UpdatePromoCode(ctx, params.ID, patch); err != nil {
		return nil, h.catalogError(ctx, "PATCH /api/v1/promocodes/{id}", err)
	}
	return &oas.UpdatePromoCodeNoContent{}, nil
}

func (h *handler) HideMerchant(ctx context.Context, params oas.HideMerchantParams) (oas.HideMerchantRes, error) {
	if err := h.writer.HideMerchant(ctx, params.ID); err != nil {
		return nil, h.catalogError(ctx, "DELETE /api/v1/merchants/{id}", err)
	}
	return &oas.HideMerchantNoContent{}, nil
}

func (h *handler) HidePromoCode(ctx context.Context, params oas.HidePromoCodeParams) (oas.HidePromoCodeRes, error) {
	if err := h.writer.HidePromoCode(ctx, params.ID); err != nil {
		return nil, h.catalogError(ctx, "DELETE /api/v1/promocodes/{id}", err)
	}
	return &oas.HidePromoCodeNoContent{}, nil
}

func optionalValue[T any](value T, set bool) *T {
	if !set {
		return nil
	}
	return &value
}

func nullableChange[T any](value interface {
	Get() (T, bool)
	IsEmpty() bool
}) catalog.Change[*T] {
	return catalog.Change[*T]{Set: !value.IsEmpty(), Value: optionalValue(value.Get())}
}
