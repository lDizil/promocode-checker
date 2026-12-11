package httpapi

import (
	"context"

	"github.com/lDizil/promocode-checker/backend/internal/auth"
	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/httpapi/oas"
)

const maxCatalogPatchBytes = 64 << 10

type securityHandler struct {
	auth *auth.Authenticator
}

var _ oas.SecurityHandler = securityHandler{}

func newSecurityHandler(authenticator *auth.Authenticator) securityHandler {
	return securityHandler{auth: authenticator}
}

func (s securityHandler) HandleAdminBearer(ctx context.Context, _ oas.OperationName, bearer oas.AdminBearer) (context.Context, error) {
	return s.authenticate(ctx, bearer.Token, auth.RoleAdmin)
}

func (s securityHandler) HandleStaffBearer(ctx context.Context, _ oas.OperationName, bearer oas.StaffBearer) (context.Context, error) {
	return s.authenticate(ctx, bearer.Token, auth.RoleEditor, auth.RoleAdmin)
}

func (s securityHandler) authenticate(ctx context.Context, token string, allowedRoles ...auth.Role) (context.Context, error) {
	principal, err := s.auth.Authenticate(ctx, token, allowedRoles...)
	if err != nil {
		return nil, err
	}
	return auth.WithPrincipal(ctx, principal), nil
}

func (h *handler) UpdateMerchant(ctx context.Context, request *oas.MerchantPatch, params oas.UpdateMerchantParams) (oas.UpdateMerchantRes, error) {
	patch := catalog.MerchantPatch{
		Name:        optionalValue(request.Name.Get()),
		SiteURL:     optionalValue(request.SiteURL.Get()),
		Description: nullableChange(request.Description),
	}
	if err := h.writer.UpdateMerchant(ctx, params.ID, patch); err != nil {
		return nil, err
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
			Kind:     string(benefit.Kind),
			Value:    optionalValue(benefit.Value.Get()),
			Currency: optionalString(benefit.Currency.Get()),
		}
	}
	if conditions, ok := request.Conditions.Get(); ok {
		patch.Conditions = &catalog.Conditions{
			CustomerType:     string(conditions.CustomerType),
			Platform:         string(conditions.Platform),
			MinOrderMinor:    optionalValue(conditions.MinOrderMinor.Get()),
			MinOrderCurrency: optionalString(conditions.MinOrderCurrency.Get()),
			IncludeProducts:  conditions.IncludeProducts,
			ExcludeProducts:  conditions.ExcludeProducts,
		}
	}
	if err := h.writer.UpdatePromoCode(ctx, params.ID, patch); err != nil {
		return nil, err
	}
	return &oas.UpdatePromoCodeNoContent{}, nil
}

func (h *handler) HideMerchant(ctx context.Context, params oas.HideMerchantParams) (oas.HideMerchantRes, error) {
	if err := h.writer.HideMerchant(ctx, params.ID); err != nil {
		return nil, err
	}
	return &oas.HideMerchantNoContent{}, nil
}

func (h *handler) HidePromoCode(ctx context.Context, params oas.HidePromoCodeParams) (oas.HidePromoCodeRes, error) {
	if err := h.writer.HidePromoCode(ctx, params.ID); err != nil {
		return nil, err
	}
	return &oas.HidePromoCodeNoContent{}, nil
}

func optionalValue[T any](value T, set bool) *T {
	if !set {
		return nil
	}
	return &value
}

func optionalString[T ~string](value T, set bool) *string {
	return optionalValue(string(value), set)
}

func nullableChange[T any](value interface {
	Get() (T, bool)
	IsEmpty() bool
},
) catalog.Change[*T] {
	return catalog.Change[*T]{Set: !value.IsEmpty(), Value: optionalValue(value.Get())}
}
