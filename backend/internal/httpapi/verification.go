package httpapi

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/lDizil/promocode-checker/backend/internal/farmclient"
	"github.com/lDizil/promocode-checker/backend/internal/httpapi/oas"
	"github.com/lDizil/promocode-checker/backend/internal/verification"
)

const errVerificationNotConfigured = "verification orchestrator not configured"

type Verification interface {
	Capabilities(ctx context.Context) (verification.CapabilitiesView, error)
	StartOfferCheck(ctx context.Context, input verification.StartOfferCheckInput) (verification.CheckOutcomeView, error)
	GetCheck(ctx context.Context, checkID uuid.UUID, refresh bool) (verification.CheckOutcomeView, error)
	CancelCheck(ctx context.Context, checkID uuid.UUID) (verification.CheckOutcomeView, error)
	ListPublicCheckMerchants(ctx context.Context) (verification.PublicCheckMerchantsView, error)
	StartPublicCheck(ctx context.Context, input verification.StartPublicCheckInput) (verification.PublicCheckView, error)
	GetPublicCheck(ctx context.Context, checkID uuid.UUID) (verification.PublicCheckView, error)
}

var _ Verification = (*verification.Orchestrator)(nil)

func (h *handler) requireVerification() (Verification, bool) {
	if h.verification == nil {
		return nil, false
	}
	return h.verification, true
}

func (h *handler) GetAdminVerificationCapabilities(ctx context.Context) (oas.GetAdminVerificationCapabilitiesRes, error) {
	svc, ok := h.requireVerification()
	if !ok {
		return nil, errors.New(errVerificationNotConfigured)
	}

	view, err := svc.Capabilities(ctx)
	if err != nil {
		return nil, err
	}
	return farmCapabilitiesDTO(view), nil
}

func (h *handler) StartAdminOfferFarmCheck(
	ctx context.Context,
	req oas.OptStartAdminFarmCheckRequest,
	params oas.StartAdminOfferFarmCheckParams,
) (oas.StartAdminOfferFarmCheckRes, error) {
	svc, ok := h.requireVerification()
	if !ok {
		return nil, errors.New(errVerificationNotConfigured)
	}

	input := verification.StartOfferCheckInput{
		OfferID:  params.ID,
		Priority: farmclient.PriorityAdmin,
	}
	if body, set := req.Get(); set {
		if body.Platform.Set {
			input.Platform = string(body.Platform.Value)
		}
		if body.CustomerType.Set {
			input.CustomerType = string(body.CustomerType.Value)
		}
		if body.Region.Set {
			input.Region = body.Region.Value
		}
		input.ForceRefresh = body.ForceRefresh.Value
	}

	view, err := svc.StartOfferCheck(ctx, input)
	if err != nil {
		return nil, err
	}
	dto := adminFarmCheckDTO(view)
	if view.Cached || view.Coalesced {
		res := oas.StartAdminOfferFarmCheckOK(dto)
		return &res, nil
	}
	res := oas.StartAdminOfferFarmCheckAccepted(dto)
	return &res, nil
}

func (h *handler) GetAdminCheck(ctx context.Context, params oas.GetAdminCheckParams) (oas.GetAdminCheckRes, error) {
	svc, ok := h.requireVerification()
	if !ok {
		return nil, errors.New(errVerificationNotConfigured)
	}

	view, err := svc.GetCheck(ctx, params.ID, params.Refresh.Value)
	if err != nil {
		return nil, err
	}
	dto := adminFarmCheckDTO(view)
	return &dto, nil
}

func (h *handler) CancelAdminCheck(ctx context.Context, params oas.CancelAdminCheckParams) (oas.CancelAdminCheckRes, error) {
	svc, ok := h.requireVerification()
	if !ok {
		return nil, errors.New(errVerificationNotConfigured)
	}

	view, err := svc.CancelCheck(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	dto := adminFarmCheckDTO(view)
	return &dto, nil
}

func farmCapabilitiesDTO(view verification.CapabilitiesView) *oas.AdminVerificationCapabilitiesResponse {
	merchants := make([]oas.FarmMerchantCapability, len(view.Merchants))
	for i := range view.Merchants {
		m := &view.Merchants[i]
		platforms := make([]oas.FarmPlatform, 0, len(m.Platforms))
		for _, p := range m.Platforms {
			switch oas.FarmPlatform(p) {
			case oas.FarmPlatformWeb, oas.FarmPlatformMobileWeb, oas.FarmPlatformApp:
				platforms = append(platforms, oas.FarmPlatform(p))
			}
		}
		customerTypes := make([]oas.FarmCustomerType, 0, len(m.CustomerTypes))
		for _, ct := range m.CustomerTypes {
			switch oas.FarmCustomerType(ct) {
			case oas.FarmCustomerTypeAll, oas.FarmCustomerTypeNew, oas.FarmCustomerTypeExisting:
				customerTypes = append(customerTypes, oas.FarmCustomerType(ct))
			}
		}
		regions := make([]string, len(m.Regions))
		copy(regions, m.Regions)

		merchants[i] = oas.FarmMerchantCapability{
			MerchantSlug:    m.MerchantSlug,
			DisplayName:     m.DisplayName,
			Platforms:       platforms,
			CustomerTypes:   customerTypes,
			Regions:         regions,
			Available:       m.Available,
			CircuitState:    m.CircuitState,
			HealthySessions: m.HealthySessions,
			OnlineSlots:     m.OnlineSlots,
		}
	}
	return &oas.AdminVerificationCapabilitiesResponse{
		Enabled:   view.Enabled,
		Merchants: merchants,
	}
}

func adminFarmCheckDTO(view verification.CheckOutcomeView) oas.AdminFarmCheckResponse {
	return oas.AdminFarmCheckResponse{
		ID:                 view.ID,
		OfferID:            view.OfferID,
		MerchantSlug:       view.MerchantSlug,
		FarmJobID:          optDTO(view.FarmJobID, oas.NewOptNilString),
		Method:             oas.FarmCheckMethod(view.Method),
		Status:             oas.FarmCheckStatus(view.Status),
		Cached:             view.Cached,
		Coalesced:          view.Coalesced,
		Platform:           oas.FarmPlatform(view.Platform),
		CustomerType:       oas.FarmCustomerType(view.CustomerType),
		Region:             view.Region,
		Discount:           optFarmDiscountDTO(view.Discount),
		RejectReason:       optDTO(view.RejectReason, oas.NewOptNilString),
		RawReason:          optDTO(view.RawReason, oas.NewOptNilString),
		InconclusiveReason: optDTO(view.InconclusiveReason, oas.NewOptNilString),
		ConditionsNote:     optDTO(view.ConditionsNote, oas.NewOptNilString),
		CreatedAt:          view.CreatedAt.UTC(),
		StartedAt:          optDTO(view.StartedAt, oas.NewOptNilDateTime),
		FinishedAt:         optDTO(view.FinishedAt, oas.NewOptNilDateTime),
	}
}

func optFarmDiscountDTO(d *verification.CheckDiscount) oas.OptNilAdminFarmCheckDiscount {
	if d == nil {
		return oas.OptNilAdminFarmCheckDiscount{}
	}
	return oas.NewOptNilAdminFarmCheckDiscount(oas.AdminFarmCheckDiscount{
		Minor:    optDTO(d.Minor, oas.NewOptNilInt64),
		Currency: optStringAs(d.Currency, oas.NewOptNilCurrency),
		Percent:  optDTO(d.Percent, oas.NewOptNilFloat64),
	})
}
