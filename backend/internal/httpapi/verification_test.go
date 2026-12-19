package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/farmclient"
	"github.com/lDizil/promocode-checker/backend/internal/httpapi/oas"
	"github.com/lDizil/promocode-checker/backend/internal/storage/postgres"
	"github.com/lDizil/promocode-checker/backend/internal/verification"
)

const (
	testAdminVerificationCapabilitiesURL = "/api/v1/admin/verification/capabilities"
	testAdminChecksBaseURL               = "/api/v1/admin/checks/"
	testFarmServiceToken                 = "synthetic-httpapi-farm-service-token-0123456789"
)

type verificationStub struct {
	listPublicCheckMerchants func(ctx context.Context) (verification.PublicCheckMerchantsView, error)
	startPublicCheck         func(ctx context.Context, input verification.StartPublicCheckInput) (verification.PublicCheckView, error)
	getPublicCheck           func(ctx context.Context, checkID uuid.UUID) (verification.PublicCheckView, error)
	capabilities             func(ctx context.Context) (verification.CapabilitiesView, error)
	startOfferCheck          func(ctx context.Context, input verification.StartOfferCheckInput) (verification.CheckOutcomeView, error)
	getCheck                 func(ctx context.Context, checkID uuid.UUID, refresh bool) (verification.CheckOutcomeView, error)
	cancelCheck              func(ctx context.Context, checkID uuid.UUID) (verification.CheckOutcomeView, error)
}

func (s verificationStub) Capabilities(ctx context.Context) (verification.CapabilitiesView, error) {
	return s.capabilities(ctx)
}

func (s verificationStub) StartOfferCheck(ctx context.Context, input verification.StartOfferCheckInput) (verification.CheckOutcomeView, error) {
	return s.startOfferCheck(ctx, input)
}

func (s verificationStub) GetCheck(ctx context.Context, checkID uuid.UUID, refresh bool) (verification.CheckOutcomeView, error) {
	return s.getCheck(ctx, checkID, refresh)
}

func (s verificationStub) CancelCheck(ctx context.Context, checkID uuid.UUID) (verification.CheckOutcomeView, error) {
	return s.cancelCheck(ctx, checkID)
}

func (s verificationStub) ListPublicCheckMerchants(ctx context.Context) (verification.PublicCheckMerchantsView, error) {
	if s.listPublicCheckMerchants != nil {
		return s.listPublicCheckMerchants(ctx)
	}
	return verification.PublicCheckMerchantsView{Enabled: false, Items: []verification.PublicCheckMerchantView{}}, nil
}

func (s verificationStub) StartPublicCheck(ctx context.Context, input verification.StartPublicCheckInput) (verification.PublicCheckView, error) {
	if s.startPublicCheck != nil {
		return s.startPublicCheck(ctx, input)
	}
	return verification.PublicCheckView{}, nil
}

func (s verificationStub) GetPublicCheck(ctx context.Context, checkID uuid.UUID) (verification.PublicCheckView, error) {
	if s.getPublicCheck != nil {
		return s.getPublicCheck(ctx, checkID)
	}
	return verification.PublicCheckView{}, verification.ErrNotFound
}

func newVerificationTestHandler(t *testing.T, stub Verification, adminCatalog AdminCatalog) (http.Handler, jwtTestTokens) {
	t.Helper()
	authenticator, tokens := newTestAuthAndTokens(t)
	h, err := New(Dependencies{
		Catalog:        catalog.New(nil),
		Writer:         writerStub{},
		AdminMerchants: adminMerchantsStub{},
		AdminCatalog:   adminCatalog,
		Verification:   stub,
		Auth:           authenticator,
	})
	require.NoError(t, err)
	return h, tokens
}

func performStaffRequest(
	t *testing.T,
	h http.Handler,
	method, path, authorization string,
	body io.Reader,
	contentType string,
) *httptest.ResponseRecorder {
	t.Helper()
	if body == nil {
		body = http.NoBody
	}
	req := httptest.NewRequestWithContext(t.Context(), method, path, body)
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func sampleCheckOutcome(checkID, offerID uuid.UUID) verification.CheckOutcomeView {
	jobID := "farm-job-1"
	minor := int64(30000)
	currency := "RUB"
	note := "Корзина 1 650 ₽"
	now := testHTTPNow
	return verification.CheckOutcomeView{
		ID:             checkID,
		OfferID:        offerID,
		MerchantSlug:   "yandex-lavka",
		FarmJobID:      &jobID,
		Method:         verification.MethodCartTest,
		Status:         verification.StatusQueued,
		Platform:       farmclient.PlatformWeb,
		CustomerType:   farmclient.CustomerTypeNew,
		Region:         verification.DefaultRegion,
		Discount:       &verification.CheckDiscount{Minor: &minor, Currency: &currency},
		ConditionsNote: &note,
		CreatedAt:      now,
	}
}

func TestAdminVerificationRBAC(t *testing.T) {
	offerID := uuid.New()
	checkID := uuid.New()
	stub := verificationStub{
		capabilities: func(context.Context) (verification.CapabilitiesView, error) {
			return verification.CapabilitiesView{Enabled: false}, nil
		},
		startOfferCheck: func(context.Context, verification.StartOfferCheckInput) (verification.CheckOutcomeView, error) {
			return sampleCheckOutcome(checkID, offerID), nil
		},
		getCheck: func(context.Context, uuid.UUID, bool) (verification.CheckOutcomeView, error) {
			return sampleCheckOutcome(checkID, offerID), nil
		},
		cancelCheck: func(context.Context, uuid.UUID) (verification.CheckOutcomeView, error) {
			out := sampleCheckOutcome(checkID, offerID)
			out.Status = verification.StatusInconclusive
			return out, nil
		},
	}
	h, tokens := newVerificationTestHandler(t, stub, nil)

	endpoints := []struct {
		name           string
		method         string
		path           string
		expectedStatus int
	}{
		{"capabilities", http.MethodGet, testAdminVerificationCapabilitiesURL, http.StatusOK},
		{"start farm check", http.MethodPost, testAdminOffersURL + "/" + offerID.String() + "/checks/farm", http.StatusAccepted},
		{"get check", http.MethodGet, testAdminChecksBaseURL + checkID.String(), http.StatusOK},
		{"cancel check", http.MethodPost, testAdminChecksBaseURL + checkID.String() + "/cancel", http.StatusOK},
	}

	for _, ep := range endpoints {
		t.Run(ep.name, func(t *testing.T) {
			wAnon := performStaffRequest(t, h, ep.method, ep.path, "", nil, "")
			assert.Equal(t, http.StatusUnauthorized, wAnon.Code)
			assert.Equal(t, "Bearer", wAnon.Header().Get("WWW-Authenticate"))

			wExpired := performStaffRequest(t, h, ep.method, ep.path, "Bearer "+tokens.expired, nil, "")
			assert.Equal(t, http.StatusUnauthorized, wExpired.Code)

			wMissing := performStaffRequest(t, h, ep.method, ep.path, "Bearer "+tokens.missing, nil, "")
			assert.Equal(t, http.StatusForbidden, wMissing.Code)

			wEditor := performStaffRequest(t, h, ep.method, ep.path, "Bearer "+tokens.editor, nil, "")
			assert.Equal(t, ep.expectedStatus, wEditor.Code)

			wAdmin := performStaffRequest(t, h, ep.method, ep.path, "Bearer "+tokens.admin, nil, "")
			assert.Equal(t, ep.expectedStatus, wAdmin.Code)
		})
	}
}

func TestAdminVerificationCapabilitiesResponses(t *testing.T) {
	t.Run("disabled mode returns empty merchant list", func(t *testing.T) {
		h, tokens := newVerificationTestHandler(t, verificationStub{
			capabilities: func(context.Context) (verification.CapabilitiesView, error) {
				return verification.CapabilitiesView{Enabled: false, Merchants: nil}, nil
			},
		}, nil)

		w := performStaffRequest(t, h, http.MethodGet, testAdminVerificationCapabilitiesURL, "Bearer "+tokens.editor, nil, "")
		require.Equal(t, http.StatusOK, w.Code)
		assert.JSONEq(t, `{"enabled":false,"merchants":[]}`, w.Body.String())
	})

	t.Run("enabled mode serializes merchants", func(t *testing.T) {
		h, tokens := newVerificationTestHandler(t, verificationStub{
			capabilities: func(context.Context) (verification.CapabilitiesView, error) {
				return verification.CapabilitiesView{
					Enabled: true,
					Merchants: []farmclient.MerchantCapability{
						{
							MerchantSlug:    "yandex-lavka",
							DisplayName:     "Яндекс Лавка",
							Platforms:       []string{"web", "mobile_web"},
							CustomerTypes:   []string{"new", "existing"},
							Regions:         []string{"RU-MOW"},
							Available:       true,
							CircuitState:    "closed",
							HealthySessions: 2,
							OnlineSlots:     1,
						},
					},
				}, nil
			},
		}, nil)

		w := performStaffRequest(t, h, http.MethodGet, testAdminVerificationCapabilitiesURL, "Bearer "+tokens.admin, nil, "")
		require.Equal(t, http.StatusOK, w.Code)
		var resp oas.AdminVerificationCapabilitiesResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		assert.True(t, resp.Enabled)
		require.Len(t, resp.Merchants, 1)
		assert.Equal(t, "yandex-lavka", resp.Merchants[0].MerchantSlug)
		assert.Equal(t, []oas.FarmPlatform{oas.FarmPlatformWeb, oas.FarmPlatformMobileWeb}, resp.Merchants[0].Platforms)
		assert.Equal(t, []oas.FarmCustomerType{oas.FarmCustomerTypeNew, oas.FarmCustomerTypeExisting}, resp.Merchants[0].CustomerTypes)
		assert.Equal(t, 2, resp.Merchants[0].HealthySessions)
	})

	t.Run("adapter unavailable returns 503", func(t *testing.T) {
		h, tokens := newVerificationTestHandler(t, verificationStub{
			capabilities: func(context.Context) (verification.CapabilitiesView, error) {
				return verification.CapabilitiesView{}, verification.ErrAdapterUnavailable
			},
		}, nil)

		w := performStaffRequest(t, h, http.MethodGet, testAdminVerificationCapabilitiesURL, "Bearer "+tokens.admin, nil, "")
		assertCatalogWriteError(t, w, http.StatusServiceUnavailable, "checker farm adapter is unavailable")
	})
}

func TestStartAdminOfferFarmCheckStatusAndBodyHandling(t *testing.T) {
	offerID := uuid.New()
	checkID := uuid.New()

	var lastInput verification.StartOfferCheckInput
	nextOutcome := sampleCheckOutcome(checkID, offerID)
	var nextErr error

	h, tokens := newVerificationTestHandler(t, verificationStub{
		startOfferCheck: func(_ context.Context, input verification.StartOfferCheckInput) (verification.CheckOutcomeView, error) {
			lastInput = input
			if nextErr != nil {
				return verification.CheckOutcomeView{}, nextErr
			}
			return nextOutcome, nil
		},
	}, nil)

	path := testAdminOffersURL + "/" + offerID.String() + "/checks/farm"

	// 1. Empty body with zero ContentLength and no Content-Type -> 202 Accepted.
	wEmpty := performStaffRequest(t, h, http.MethodPost, path, "Bearer "+tokens.editor, bytes.NewReader(nil), "")
	require.Equal(t, http.StatusAccepted, wEmpty.Code)
	assert.Equal(t, offerID, lastInput.OfferID)
	assert.Equal(t, farmclient.PriorityAdmin, lastInput.Priority)
	assert.Empty(t, lastInput.Platform)

	// 2. JSON body with options -> 202 Accepted and fields forwarded.
	wJSON := performStaffRequest(
		t,
		h,
		http.MethodPost,
		path,
		"Bearer "+tokens.admin,
		strings.NewReader(`{"platform":"mobile_web","customer_type":"new","region":"RU-SPE","force_refresh":true}`),
		"application/json",
	)
	require.Equal(t, http.StatusAccepted, wJSON.Code)
	assert.Equal(t, farmclient.PlatformMobileWeb, lastInput.Platform)
	assert.Equal(t, farmclient.CustomerTypeNew, lastInput.CustomerType)
	assert.Equal(t, "RU-SPE", lastInput.Region)
	assert.True(t, lastInput.ForceRefresh)

	// 3. Cached -> 200 OK.
	nextOutcome = sampleCheckOutcome(checkID, offerID)
	nextOutcome.Status = verification.StatusApplied
	nextOutcome.Cached = true
	wCached := performStaffRequest(t, h, http.MethodPost, path, "Bearer "+tokens.editor, nil, "")
	require.Equal(t, http.StatusOK, wCached.Code)
	var cachedResp oas.AdminFarmCheckResponse
	require.NoError(t, json.Unmarshal(wCached.Body.Bytes(), &cachedResp))
	assert.True(t, cachedResp.Cached)
	assert.Equal(t, oas.FarmCheckStatusApplied, cachedResp.Status)

	// 4. Coalesced -> 200 OK.
	nextOutcome = sampleCheckOutcome(checkID, offerID)
	nextOutcome.Coalesced = true
	wCoalesced := performStaffRequest(t, h, http.MethodPost, path, "Bearer "+tokens.editor, nil, "")
	require.Equal(t, http.StatusOK, wCoalesced.Code)
	var coalescedResp oas.AdminFarmCheckResponse
	require.NoError(t, json.Unmarshal(wCoalesced.Body.Bytes(), &coalescedResp))
	assert.True(t, coalescedResp.Coalesced)

	// 5. Validation, content-type, and body size errors.
	wBadID := performStaffRequest(t, h, http.MethodPost, testAdminOffersURL+"/not-a-uuid/checks/farm", "Bearer "+tokens.editor, nil, "")
	assertCatalogWriteError(t, wBadID, http.StatusBadRequest, "offer ID must be a UUID")

	wBadEnum := performStaffRequest(t, h, http.MethodPost, path, "Bearer "+tokens.editor, strings.NewReader(`{"platform":"desktop"}`), "application/json")
	assertCatalogWriteError(t, wBadEnum, http.StatusBadRequest, "invalid request body: platform")

	wNoCT := performStaffRequest(t, h, http.MethodPost, path, "Bearer "+tokens.editor, strings.NewReader(`{"platform":"web"}`), "")
	assertCatalogWriteError(t, wNoCT, http.StatusUnsupportedMediaType, "request body must use application/json")

	oversized := `{"region":"` + strings.Repeat("a", maxCatalogPatchBytes+10) + `"}`
	wTooLarge := performStaffRequest(t, h, http.MethodPost, path, "Bearer "+tokens.editor, strings.NewReader(oversized), "application/json")
	assertCatalogWriteError(t, wTooLarge, http.StatusRequestEntityTooLarge, "request body exceeds 64 KiB")
}

func TestStartAdminOfferFarmCheckDomainErrorMapping(t *testing.T) {
	offerID := uuid.New()
	path := testAdminOffersURL + "/" + offerID.String() + "/checks/farm"

	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantMsg    string
	}{
		{"invalid input", fmt.Errorf("%w: non-promo", verification.ErrInvalidInput), http.StatusBadRequest, "invalid input"},
		{"not found", verification.ErrNotFound, http.StatusNotFound, "not found"},
		{"merchant archived", verification.ErrMerchantArchived, http.StatusConflict, "merchant is archived"},
		{"merchant not configured", verification.ErrMerchantNotConfigured, http.StatusUnprocessableEntity, "merchant is not configured for farm verification"},
		{"verification disabled", verification.ErrVerificationDisabled, http.StatusServiceUnavailable, catalog.VerificationUnavailableMessage},
		{"personal code forbidden", verification.ErrPersonalCodeForbidden, http.StatusConflict, "personal or one-time promo codes cannot be verified automatically"},
		{"conflict", verification.ErrConflict, http.StatusConflict, "verification check conflict"},
		{"farm disabled", verification.ErrFarmDisabled, http.StatusServiceUnavailable, "checker farm is disabled"},
		{"adapter unavailable", verification.ErrAdapterUnavailable, http.StatusServiceUnavailable, "checker farm adapter is unavailable"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, tokens := newVerificationTestHandler(t, verificationStub{
				startOfferCheck: func(context.Context, verification.StartOfferCheckInput) (verification.CheckOutcomeView, error) {
					return verification.CheckOutcomeView{}, tc.err
				},
			}, nil)

			w := performStaffRequest(t, h, http.MethodPost, path, "Bearer "+tokens.editor, nil, "")
			assertCatalogWriteError(t, w, tc.wantStatus, tc.wantMsg)
		})
	}
}

func TestGetAndCancelAdminCheck(t *testing.T) {
	checkID := uuid.New()
	offerID := uuid.New()

	var gotRefresh bool
	var getErr error
	var cancelErr error

	h, tokens := newVerificationTestHandler(t, verificationStub{
		getCheck: func(_ context.Context, id uuid.UUID, refresh bool) (verification.CheckOutcomeView, error) {
			assert.Equal(t, checkID, id)
			gotRefresh = refresh
			if getErr != nil {
				return verification.CheckOutcomeView{}, getErr
			}
			return sampleCheckOutcome(checkID, offerID), nil
		},
		cancelCheck: func(_ context.Context, id uuid.UUID) (verification.CheckOutcomeView, error) {
			assert.Equal(t, checkID, id)
			if cancelErr != nil {
				return verification.CheckOutcomeView{}, cancelErr
			}
			out := sampleCheckOutcome(checkID, offerID)
			out.Status = verification.StatusInconclusive
			reason := farmclient.InconclusiveReasonCancelled
			out.InconclusiveReason = &reason
			return out, nil
		},
	}, nil)

	// GET with refresh=true
	wGet := performStaffRequest(t, h, http.MethodGet, testAdminChecksBaseURL+checkID.String()+"?refresh=true", "Bearer "+tokens.editor, nil, "")
	require.Equal(t, http.StatusOK, wGet.Code)
	assert.True(t, gotRefresh)

	// GET with invalid refresh boolean -> 400
	wBadRefresh := performStaffRequest(t, h, http.MethodGet, testAdminChecksBaseURL+checkID.String()+"?refresh=maybe", "Bearer "+tokens.editor, nil, "")
	assertCatalogWriteError(t, wBadRefresh, http.StatusBadRequest, "refresh must be a single boolean")

	// Malformed query string requires auth first, then returns 400.
	wMalformedAnon := performStaffRequest(t, h, http.MethodGet, testAdminChecksBaseURL+checkID.String()+"?refresh=%ZZ", "", nil, "")
	assert.Equal(t, http.StatusUnauthorized, wMalformedAnon.Code)
	wMalformedAuth := performStaffRequest(t, h, http.MethodGet, testAdminChecksBaseURL+checkID.String()+"?refresh=%ZZ", "Bearer "+tokens.editor, nil, "")
	assertCatalogWriteError(t, wMalformedAuth, http.StatusBadRequest, "invalid query string")

	// Bad UUIDs
	wBadGetID := performStaffRequest(t, h, http.MethodGet, testAdminChecksBaseURL+"bad-uuid", "Bearer "+tokens.editor, nil, "")
	assertCatalogWriteError(t, wBadGetID, http.StatusBadRequest, "check ID must be a UUID")
	wBadCancelID := performStaffRequest(t, h, http.MethodPost, testAdminChecksBaseURL+"bad-uuid/cancel", "Bearer "+tokens.editor, nil, "")
	assertCatalogWriteError(t, wBadCancelID, http.StatusBadRequest, "check ID must be a UUID")

	// GET not found -> 404
	getErr = verification.ErrNotFound
	wNotFound := performStaffRequest(t, h, http.MethodGet, testAdminChecksBaseURL+checkID.String(), "Bearer "+tokens.editor, nil, "")
	assertCatalogWriteError(t, wNotFound, http.StatusNotFound, "not found")

	// Cancel -> 200
	wCancel := performStaffRequest(t, h, http.MethodPost, testAdminChecksBaseURL+checkID.String()+"/cancel", "Bearer "+tokens.editor, nil, "")
	require.Equal(t, http.StatusOK, wCancel.Code)
	var cancelResp oas.AdminFarmCheckResponse
	require.NoError(t, json.Unmarshal(wCancel.Body.Bytes(), &cancelResp))
	assert.Equal(t, oas.FarmCheckStatusInconclusive, cancelResp.Status)
	assert.Equal(t, farmclient.InconclusiveReasonCancelled, cancelResp.InconclusiveReason.Value)

	// Cancel non-cancellable -> 409
	cancelErr = verification.ErrCheckNotCancellable
	wConflict := performStaffRequest(t, h, http.MethodPost, testAdminChecksBaseURL+checkID.String()+"/cancel", "Bearer "+tokens.editor, nil, "")
	assertCatalogWriteError(t, wConflict, http.StatusConflict, "check cannot be cancelled in its current state")
}

func TestCreateAdminMerchantSlugHandling(t *testing.T) {
	merchantID := uuid.New()
	var gotSlug *string
	var nextErr error

	h, tokens := newVerificationTestHandler(t, nil, adminCatalogStub{
		createAdminMerchant: func(_ context.Context, input catalog.CreateMerchantInput) (catalog.AdminMerchant, error) {
			gotSlug = input.Slug
			if nextErr != nil {
				return catalog.AdminMerchant{}, nextErr
			}
			return catalog.AdminMerchant{
				ID:                           merchantID,
				Slug:                         input.Slug,
				Name:                         input.Name,
				SiteURL:                      input.SiteURL,
				VisibilityStatus:             catalog.VisibilityVisible,
				Visible:                      true,
				EffectiveVisible:             true,
				VerificationEnabled:          true,
				EffectiveVerificationEnabled: true,
			}, nil
		},
	})

	w := performStaffRequest(
		t,
		h,
		http.MethodPost,
		testAdminMerchantsURL,
		"Bearer "+tokens.editor,
		strings.NewReader(`{"name":"Дикси","site_url":"https://dixy.ru","slug":"dixy-market"}`),
		"application/json",
	)
	require.Equal(t, http.StatusCreated, w.Code)
	require.NotNil(t, gotSlug)
	assert.Equal(t, "dixy-market", *gotSlug)

	var created oas.AdminMerchant
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &created))
	assert.True(t, created.Slug.Set)
	assert.Equal(t, "dixy-market", created.Slug.Value)

	nextErr = catalog.ErrMerchantSlugTaken
	wConflict := performStaffRequest(
		t,
		h,
		http.MethodPost,
		testAdminMerchantsURL,
		"Bearer "+tokens.editor,
		strings.NewReader(`{"name":"Дикси 2","site_url":"https://dixy2.ru","slug":"dixy-market"}`),
		"application/json",
	)
	assertCatalogWriteError(t, wConflict, http.StatusConflict, "merchant slug is already in use")
}

type mockFarmServerState struct {
	mu           sync.Mutex
	slug         string
	submitCount  int
	cancelCount  int
	jobs         map[string]farmclient.CheckStatusResponse
	lastAuthSeen string
}

func newMockFarmServer(t *testing.T, merchantSlug string) (*httptest.Server, *mockFarmServerState) {
	t.Helper()
	state := &mockFarmServerState{
		slug: merchantSlug,
		jobs: make(map[string]farmclient.CheckStatusResponse),
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		state.mu.Lock()
		defer state.mu.Unlock()

		state.lastAuthSeen = r.Header.Get("Authorization")
		if state.lastAuthSeen != "Bearer "+testFarmServiceToken {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
			return
		}

		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/internal/v1/capabilities":
			_ = json.NewEncoder(w).Encode(farmclient.CapabilitiesResponse{
				GeneratedAt: time.Now().UTC(),
				Merchants: []farmclient.MerchantCapability{
					{
						MerchantSlug:    state.slug,
						DisplayName:     "Mock Merchant",
						Platforms:       []string{"web", "mobile_web"},
						CustomerTypes:   []string{"all", "new", "existing"},
						Regions:         []string{"RU-MOW"},
						Available:       true,
						CircuitState:    "closed",
						HealthySessions: 2,
						OnlineSlots:     1,
					},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/internal/v1/checks":
			var req farmclient.SubmitCheckRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			state.submitCount++
			jobID := fmt.Sprintf("farm-e2e-job-%d-%s", state.submitCount, uuid.NewString()[:8])
			now := time.Now().UTC()
			state.jobs[jobID] = farmclient.CheckStatusResponse{
				JobID:          jobID,
				IdempotencyKey: req.IdempotencyKey,
				MerchantSlug:   req.MerchantSlug,
				Platform:       req.Platform,
				CustomerType:   req.CustomerType,
				Region:         req.Region,
				Status:         farmclient.JobStatusQueued,
				CreatedAt:      now,
			}
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(farmclient.SubmitCheckResponse{
				JobID:     jobID,
				Status:    farmclient.JobStatusQueued,
				CreatedAt: now,
			})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/internal/v1/checks/"):
			jobID := strings.TrimPrefix(r.URL.Path, "/internal/v1/checks/")
			job, ok := state.jobs[jobID]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(job)
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/internal/v1/checks/") && strings.HasSuffix(r.URL.Path, "/cancel"):
			jobID := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/internal/v1/checks/"), "/cancel")
			job, ok := state.jobs[jobID]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			state.cancelCount++
			now := time.Now().UTC()
			outcome := farmclient.OutcomeInconclusive
			reason := farmclient.InconclusiveReasonCancelled
			job.Status = farmclient.JobStatusCancelled
			job.Outcome = &outcome
			job.InconclusiveReason = &reason
			job.FinishedAt = &now
			state.jobs[jobID] = job
			_ = json.NewEncoder(w).Encode(farmclient.CancelCheckResponse{
				JobID:              jobID,
				Status:             farmclient.JobStatusCancelled,
				Outcome:            &outcome,
				InconclusiveReason: &reason,
				FinishedAt:         &now,
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, state
}

func TestVerificationHTTPFlowWithPostgresAndMockFarm(t *testing.T) {
	dsn := os.Getenv("PROMOCODE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("PROMOCODE_TEST_DATABASE_URL is not set")
	}

	cfg, err := pgx.ParseConfig(dsn)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)

	conn, err := pgx.ConnectConfig(ctx, cfg)
	require.NoError(t, err)
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_ = conn.Close(cleanupCtx)
	})

	tx, err := conn.Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_ = tx.Rollback(cleanupCtx)
	})

	suffix := uuid.NewString()[:8]
	slug := "e2e-lavka-" + suffix
	merchantName := "Е2Е Тест Магазин " + suffix
	farmServer, farmState := newMockFarmServer(t, slug)

	farmClient, err := farmclient.NewHTTPClient(farmclient.Config{
		BaseURL:      farmServer.URL,
		ServiceToken: testFarmServiceToken,
		Timeout:      5 * time.Second,
	})
	require.NoError(t, err)

	store := postgres.NewCatalog(tx)
	orchestrator := verification.NewOrchestrator(store, farmClient, verification.Config{
		CheckTimeout: 90 * time.Second,
		CacheTTL:     6 * time.Hour,
	})

	authenticator, tokens := newTestAuthAndTokens(t)
	h, err := New(Dependencies{
		Catalog:        catalog.New(store),
		Offers:         catalog.NewOfferService(store),
		AdminCatalog:   catalog.NewAdminCatalogService(store),
		Writer:         catalog.NewEditor(store),
		AdminMerchants: catalog.NewAdminService(store),
		Verification:   orchestrator,
		Auth:           authenticator,
	})
	require.NoError(t, err)

	// Seed a pending submission matching merchantName before merchant creation.
	subID := uuid.New()
	_, err = tx.Exec(ctx, `
		INSERT INTO promo_submissions (
			id, status, submitted_merchant_name, code, benefit_note, source_kind, self_checked, not_personal
		) VALUES ($1, 'pending', $2, 'E2E300', '300 ₽', 'site', 'yes', true)
	`, subID, "  "+strings.ToLower(merchantName)+"  ")
	require.NoError(t, err)

	// 1. Create merchant with explicit slug -> auto-links pending submission.
	createMerchantBody := fmt.Sprintf(`{"name":%q,"site_url":"https://e2e-%s.example.ru","slug":%q}`, merchantName, suffix, slug)
	wMerchant := performStaffRequest(t, h, http.MethodPost, testAdminMerchantsURL, "Bearer "+tokens.editor, strings.NewReader(createMerchantBody), "application/json")
	require.Equal(t, http.StatusCreated, wMerchant.Code, wMerchant.Body.String())
	var createdMerchant oas.AdminMerchant
	require.NoError(t, json.Unmarshal(wMerchant.Body.Bytes(), &createdMerchant))
	assert.Equal(t, slug, createdMerchant.Slug.Value)

	var linkedMerchantID *uuid.UUID
	require.NoError(t, tx.QueryRow(ctx, `SELECT merchant_id FROM promo_submissions WHERE id = $1`, subID).Scan(&linkedMerchantID))
	require.NotNil(t, linkedMerchantID)
	assert.Equal(t, createdMerchant.ID, *linkedMerchantID)

	// 2. Create published promo_code offer.
	createOfferBody := fmt.Sprintf(`{
		"merchant_id": %q,
		"offer_type": "promo_code",
		"code": "E2E300",
		"category": "Еда",
		"benefit": {"kind": "fixed", "value": "300", "currency": "RUB"},
		"conditions": {"customer_type": "new", "platform": "web", "min_order_minor": 150000, "min_order_currency": "RUB"}
	}`, createdMerchant.ID.String())
	wOffer := performStaffRequest(t, h, http.MethodPost, testAdminOffersURL, "Bearer "+tokens.editor, strings.NewReader(createOfferBody), "application/json")
	require.Equal(t, http.StatusCreated, wOffer.Code, wOffer.Body.String())
	var createdOffer oas.Offer
	require.NoError(t, json.Unmarshal(wOffer.Body.Bytes(), &createdOffer))

	// 3. Capabilities endpoint reflects mock farm.
	wCaps := performStaffRequest(t, h, http.MethodGet, testAdminVerificationCapabilitiesURL, "Bearer "+tokens.editor, nil, "")
	require.Equal(t, http.StatusOK, wCaps.Code)
	var caps oas.AdminVerificationCapabilitiesResponse
	require.NoError(t, json.Unmarshal(wCaps.Body.Bytes(), &caps))
	assert.True(t, caps.Enabled)
	require.Len(t, caps.Merchants, 1)
	assert.Equal(t, slug, caps.Merchants[0].MerchantSlug)

	// 4. Start farm check -> 202 Accepted; immediate duplicate -> 200 OK coalesced.
	startPath := testAdminOffersURL + "/" + createdOffer.ID.String() + "/checks/farm"
	wStart := performStaffRequest(t, h, http.MethodPost, startPath, "Bearer "+tokens.editor, nil, "")
	require.Equal(t, http.StatusAccepted, wStart.Code, wStart.Body.String())
	var firstCheck oas.AdminFarmCheckResponse
	require.NoError(t, json.Unmarshal(wStart.Body.Bytes(), &firstCheck))
	assert.Equal(t, oas.FarmCheckStatusQueued, firstCheck.Status)
	assert.True(t, firstCheck.FarmJobID.Set)

	wCoalesced := performStaffRequest(t, h, http.MethodPost, startPath, "Bearer "+tokens.editor, nil, "")
	require.Equal(t, http.StatusOK, wCoalesced.Code)
	var coalescedCheck oas.AdminFarmCheckResponse
	require.NoError(t, json.Unmarshal(wCoalesced.Body.Bytes(), &coalescedCheck))
	assert.Equal(t, firstCheck.ID, coalescedCheck.ID)
	assert.True(t, coalescedCheck.Coalesced)

	// 5. Mock farm completes job as applied -> GET ?refresh=true syncs and updates public offer.
	farmState.mu.Lock()
	job := farmState.jobs[firstCheck.FarmJobID.Value]
	startedAt := time.Now().UTC()
	finishedAt := startedAt.Add(2 * time.Second)
	outcome := farmclient.OutcomeApplied
	discountMinor := int64(30000)
	currency := "RUB"
	note := "Корзина 1 650 ₽"
	job.Status = farmclient.JobStatusCompleted
	job.Outcome = &outcome
	job.DiscountMinor = &discountMinor
	job.Currency = &currency
	job.AppliedConditionsNote = &note
	job.StartedAt = &startedAt
	job.FinishedAt = &finishedAt
	farmState.jobs[firstCheck.FarmJobID.Value] = job
	farmState.mu.Unlock()

	wRefresh := performStaffRequest(t, h, http.MethodGet, testAdminChecksBaseURL+firstCheck.ID.String()+"?refresh=true", "Bearer "+tokens.editor, nil, "")
	require.Equal(t, http.StatusOK, wRefresh.Code, wRefresh.Body.String())
	var synced oas.AdminFarmCheckResponse
	require.NoError(t, json.Unmarshal(wRefresh.Body.Bytes(), &synced))
	assert.Equal(t, oas.FarmCheckStatusApplied, synced.Status)
	assert.Equal(t, int64(30000), synced.Discount.Value.Minor.Value)

	// 6. Repeat start within TTL -> 200 OK cached without new farm submission.
	wCached := performStaffRequest(t, h, http.MethodPost, startPath, "Bearer "+tokens.editor, nil, "")
	require.Equal(t, http.StatusOK, wCached.Code)
	var cachedCheck oas.AdminFarmCheckResponse
	require.NoError(t, json.Unmarshal(wCached.Body.Bytes(), &cachedCheck))
	assert.True(t, cachedCheck.Cached)
	assert.Equal(t, firstCheck.ID, cachedCheck.ID)

	farmState.mu.Lock()
	assert.Equal(t, 1, farmState.submitCount)
	farmState.mu.Unlock()

	// Public offer now surfaces cart_test applied check and cart_test baseline score (88).
	pubOffer := getJSON[oas.Offer](t, h, "/api/v1/offers/"+createdOffer.ID.String(), http.StatusOK)
	assert.Equal(t, oas.VerificationMethodCartTest, pubOffer.Verification.Method.Value)
	assert.Equal(t, oas.CheckStatusApplied, pubOffer.Verification.CheckStatus.Value)
	assert.Equal(t, 88, pubOffer.Verification.Score.Value)

	// 7. force_refresh creates new queued check; cancel turns it inconclusive without overwriting prior applied offer state.
	wForce := performStaffRequest(t, h, http.MethodPost, startPath, "Bearer "+tokens.admin, strings.NewReader(`{"force_refresh":true}`), "application/json")
	require.Equal(t, http.StatusAccepted, wForce.Code, wForce.Body.String())
	var secondCheck oas.AdminFarmCheckResponse
	require.NoError(t, json.Unmarshal(wForce.Body.Bytes(), &secondCheck))
	assert.NotEqual(t, firstCheck.ID, secondCheck.ID)

	wCancel := performStaffRequest(t, h, http.MethodPost, testAdminChecksBaseURL+secondCheck.ID.String()+"/cancel", "Bearer "+tokens.admin, nil, "")
	require.Equal(t, http.StatusOK, wCancel.Code, wCancel.Body.String())
	var cancelledCheck oas.AdminFarmCheckResponse
	require.NoError(t, json.Unmarshal(wCancel.Body.Bytes(), &cancelledCheck))
	assert.Equal(t, oas.FarmCheckStatusInconclusive, cancelledCheck.Status)
	assert.Equal(t, farmclient.InconclusiveReasonCancelled, cancelledCheck.InconclusiveReason.Value)

	pubOfferAfterCancel := getJSON[oas.Offer](t, h, "/api/v1/offers/"+createdOffer.ID.String(), http.StatusOK)
	assert.Equal(t, oas.CheckStatusApplied, pubOfferAfterCancel.Verification.CheckStatus.Value)
	assert.Equal(t, 88, pubOfferAfterCancel.Verification.Score.Value)

	// 8. Disabling auto_check on merchant makes POST /checks/farm return 503 ("Проверка временно недоступна").
	wDisable := performStaffRequest(
		t,
		h,
		http.MethodPut,
		testAdminMerchantsURL+"/"+createdMerchant.ID.String()+"/verification",
		"Bearer "+tokens.admin,
		strings.NewReader(`{"enabled":false}`),
		"application/json",
	)
	require.Equal(t, http.StatusOK, wDisable.Code, wDisable.Body.String())
	wDisabledCheck := performStaffRequest(t, h, http.MethodPost, startPath, "Bearer "+tokens.editor, strings.NewReader(`{"force_refresh":true}`), "application/json")
	assertCatalogWriteError(t, wDisabledCheck, http.StatusServiceUnavailable, catalog.VerificationUnavailableMessage)
}

func TestStartAdminOfferFarmCheckTimeoutReturns503(t *testing.T) {
	unblock := make(chan struct{})
	slowFarm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-unblock
		w.WriteHeader(http.StatusAccepted)
	}))
	defer func() {
		close(unblock)
		slowFarm.Close()
	}()

	farmClient, err := farmclient.NewHTTPClient(farmclient.Config{
		BaseURL:      slowFarm.URL,
		ServiceToken: testFarmServiceToken,
		Timeout:      40 * time.Millisecond,
	})
	require.NoError(t, err)

	offerID := uuid.New()
	merchantID := uuid.New()
	slug := "yandex-lavka"
	code := "TIMEOUT100"
	drained := false
	repo := &timeoutVerificationRepoStub{
		target: verification.OfferTarget{
			OfferID:             offerID,
			MerchantID:          &merchantID,
			MerchantSlug:        &slug,
			OfferType:           "promo_code",
			Code:                &code,
			CustomerType:        "all",
			Platform:            "web",
			VerificationEnabled: true,
		},
		onDrain: func() { drained = true },
	}
	orch := verification.NewOrchestrator(repo, farmClient, verification.Config{})
	h, tokens := newVerificationTestHandler(t, orch, nil)

	w := performStaffRequest(t, h, http.MethodPost, testAdminOffersURL+"/"+offerID.String()+"/checks/farm", "Bearer "+tokens.editor, nil, "")
	assertCatalogWriteError(t, w, http.StatusServiceUnavailable, "checker farm adapter is unavailable")
	assert.True(t, drained, "timed-out farm submit must drain the local queued check")
	assert.Equal(t, verificationRequestTimeout, requestTimeoutForPath(testAdminOffersURL+"/"+offerID.String()+"/checks/farm"))
	assert.Equal(t, defaultRequestTimeout, requestTimeoutForPath("/api/v1/offers"))
}

type timeoutVerificationRepoStub struct {
	verification.Repository
	target  verification.OfferTarget
	onDrain func()
}

func (s *timeoutVerificationRepoStub) GetOfferVerificationTarget(context.Context, uuid.UUID) (verification.OfferTarget, error) {
	return s.target, nil
}

func (s *timeoutVerificationRepoStub) ReserveOrReuseOfferCheck(_ context.Context, p verification.ReserveCheckParams) (verification.ReserveCheckResult, error) {
	return verification.ReserveCheckResult{
		Record: verification.CheckRecord{
			ID:                    p.NewCheckID,
			PromoCodeID:           p.OfferID,
			Method:                verification.MethodCartTest,
			Status:                verification.StatusQueued,
			MerchantSlug:          &p.MerchantSlug,
			RequestedPlatform:     &p.Platform,
			RequestedCustomerType: &p.CustomerType,
			Region:                &p.Region,
			CreatedAt:             p.Now,
			UpdatedAt:             p.Now,
		},
	}, nil
}

func (s *timeoutVerificationRepoStub) MarkCheckSubmitFailed(_ context.Context, checkID uuid.UUID, resultJSON json.RawMessage, now time.Time) (verification.CheckRecord, error) {
	if s.onDrain != nil {
		s.onDrain()
	}
	return verification.CheckRecord{ID: checkID, Status: verification.StatusInconclusive, Result: resultJSON, FinishedAt: &now}, nil
}
