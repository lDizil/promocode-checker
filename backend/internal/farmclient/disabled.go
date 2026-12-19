package farmclient

import "context"

// DisabledClient implements Client when Checker Farm integration is turned off.
type DisabledClient struct{}

var _ Client = DisabledClient{}

func NewDisabledClient() DisabledClient {
	return DisabledClient{}
}

func (DisabledClient) Enabled() bool {
	return false
}

func (DisabledClient) Capabilities(_ context.Context) (CapabilitiesResponse, error) {
	return CapabilitiesResponse{Merchants: []MerchantCapability{}}, nil
}

func (DisabledClient) SubmitCheck(_ context.Context, _ SubmitCheckRequest) (SubmitCheckResponse, error) {
	return SubmitCheckResponse{}, ErrFarmDisabled
}

func (DisabledClient) GetCheck(_ context.Context, _ string) (CheckStatusResponse, error) {
	return CheckStatusResponse{}, ErrFarmDisabled
}

func (DisabledClient) CancelCheck(_ context.Context, _ string) (CancelCheckResponse, error) {
	return CancelCheckResponse{}, ErrFarmDisabled
}
