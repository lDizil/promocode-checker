package httpapi

import (
	"context"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/httpapi/oas"
)

func (h *handler) ListAdminMerchants(ctx context.Context, params oas.ListAdminMerchantsParams) (oas.ListAdminMerchantsRes, error) {
	filter := catalog.AdminMerchantFilter{
		Page:                catalog.Page{Limit: params.Limit.Value, Offset: params.Offset.Value},
		Status:              catalog.VisibilityStatus(params.Status.Value),
		VerificationEnabled: optionalValue(params.VerificationEnabled.Get()),
		Query:               params.Search.Value,
	}
	result, err := h.adminMerchants.ListMerchants(ctx, filter)
	if err != nil {
		return nil, err
	}

	items := make([]oas.AdminMerchant, len(result.Items))
	for i := range result.Items {
		items[i] = adminMerchantDTO(result.Items[i])
	}
	return &oas.AdminMerchantPage{
		Items:   items,
		Limit:   result.Limit,
		Offset:  result.Offset,
		HasMore: result.HasMore,
	}, nil
}

func (h *handler) GetAdminMerchant(ctx context.Context, params oas.GetAdminMerchantParams) (oas.GetAdminMerchantRes, error) {
	result, err := h.adminMerchants.GetMerchant(ctx, params.ID)
	if err != nil {
		return nil, err
	}

	dto := adminMerchantDTO(result)
	return &dto, nil
}

func (h *handler) SetAdminMerchantVisibility(
	ctx context.Context,
	request *oas.MerchantVisibilityUpdate,
	params oas.SetAdminMerchantVisibilityParams,
) (oas.SetAdminMerchantVisibilityRes, error) {
	result, err := h.adminMerchants.SetMerchantVisibility(ctx, params.ID, request.Visible)
	if err != nil {
		return nil, err
	}

	dto := adminMerchantDTO(result)
	return &dto, nil
}

func (h *handler) SetAdminMerchantVerification(
	ctx context.Context,
	request *oas.MerchantVerificationUpdate,
	params oas.SetAdminMerchantVerificationParams,
) (oas.SetAdminMerchantVerificationRes, error) {
	result, err := h.adminMerchants.SetMerchantVerification(ctx, params.ID, request.Enabled)
	if err != nil {
		return nil, err
	}

	dto := adminMerchantDTO(result)
	return &dto, nil
}

func (h *handler) ArchiveAdminMerchant(ctx context.Context, params oas.ArchiveAdminMerchantParams) (oas.ArchiveAdminMerchantRes, error) {
	result, err := h.adminMerchants.ArchiveMerchant(ctx, params.ID)
	if err != nil {
		return nil, err
	}

	dto := adminMerchantDTO(result)
	return &dto, nil
}

func adminMerchantDTO(result catalog.AdminMerchant) oas.AdminMerchant {
	dto := oas.AdminMerchant{
		ID:                           result.ID,
		Slug:                         optDTO(result.Slug, oas.NewOptString),
		Name:                         result.Name,
		SiteURL:                      result.SiteURL,
		Description:                  optDTO(result.Description, oas.NewOptString),
		VisibilityStatus:             oas.AdminMerchantVisibility(result.VisibilityStatus),
		Visible:                      result.Visible,
		EffectiveVisible:             result.EffectiveVisible,
		VerificationEnabled:          result.VerificationEnabled,
		EffectiveVerificationEnabled: result.EffectiveVerificationEnabled,
		ArchivedAt:                   optDTO(result.ArchivedAt, oas.NewOptDateTime),
		PromoCodeCount:               result.PromoCodeCount,
		PromoCheckCount:              result.PromoCheckCount,
	}
	if !result.EffectiveVerificationEnabled {
		dto.VerificationMessage = oas.NewOptString(catalog.VerificationUnavailableMessage)
	}
	return dto
}
