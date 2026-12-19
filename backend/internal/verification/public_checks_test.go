package verification

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lDizil/promocode-checker/backend/internal/farmclient"
)

func TestIsSuspectedPersonalCodeHeuristic(t *testing.T) {
	allowedCodes := []string{
		"LAVKA300",
		"KUPER500",
		"SALE20",
		"FIRSTORDER",
		"WELCOME-2026",
		"SPRING_15",
		"BLACKFRIDAY2026",
		"YANDEX_LAVKA_FIRST_2026",
		"SUMMER-SALE-2026-NOW",
		"PROMO12345",
	}
	for _, code := range allowedCodes {
		t.Run("allow_"+code, func(t *testing.T) {
			suspected, reason := IsSuspectedPersonalCode(code)
			assert.False(t, suspected, "code %q must not be flagged, got reason=%q", code, reason)
		})
	}

	blockedCodes := []string{
		"PERSONAL20",
		"ONE_TIME_500",
		"SINGLE-USE-10",
		"550e8400-e29b-41d4-a716-446655440000",
		"550E8400E29B41D4A716446655440000",
		"A1B2C3D4E5F67890",
		"ABCD-1234-EFGH-5678",
		"X9K2M7P4Q8R1T5V3W6Y0",
		"LK9F8A2D4C7E1B3M",
	}
	for _, code := range blockedCodes {
		t.Run("block_"+code, func(t *testing.T) {
			suspected, reason := IsSuspectedPersonalCode(code)
			assert.True(t, suspected, "code %q should be flagged as personal/one-time", code)
			assert.NotEmpty(t, reason)
		})
	}
}

func TestOrchestratorListPublicCheckMerchants(t *testing.T) {
	lavkaID := uuid.New()
	kuperID := uuid.New()
	lavkaSlug := "yandex-lavka"
	kuperSlug := "kuper"

	t.Run("disabled farm returns enabled=false and empty list", func(t *testing.T) {
		orch := NewOrchestrator(&fakeRepo{}, farmclient.NewDisabledClient(), Config{Logger: slog.New(slog.DiscardHandler)})
		res, err := orch.ListPublicCheckMerchants(t.Context())
		require.NoError(t, err)
		assert.False(t, res.Enabled)
		assert.Empty(t, res.Items)
	})

	t.Run("unreachable farm degrades gracefully without error", func(t *testing.T) {
		farm := &fakeFarmClient{
			enabled: true,
			capabilities: func(context.Context) (farmclient.CapabilitiesResponse, error) {
				return farmclient.CapabilitiesResponse{}, farmclient.ErrUnavailable
			},
		}
		orch := NewOrchestrator(&fakeRepo{}, farm, Config{Logger: slog.New(slog.DiscardHandler)})
		res, err := orch.ListPublicCheckMerchants(t.Context())
		require.NoError(t, err)
		assert.False(t, res.Enabled)
		assert.Empty(t, res.Items)
	})

	t.Run("intersects farm capabilities with public merchants and verification_enabled", func(t *testing.T) {
		farm := &fakeFarmClient{
			enabled: true,
			capabilities: func(context.Context) (farmclient.CapabilitiesResponse, error) {
				return farmclient.CapabilitiesResponse{
					Merchants: []farmclient.MerchantCapability{
						{
							MerchantSlug:  "yandex-lavka",
							Platforms:     []string{"web", "mobile_web", "unsupported"},
							CustomerTypes: []string{"all", "new"},
							Regions:       []string{"RU-MOW"},
							Available:     true,
						},
						{
							MerchantSlug:  "kuper",
							Platforms:     []string{"web"},
							CustomerTypes: []string{"all"},
							Regions:       []string{"RU-MOW"},
							Available:     true,
						},
						{
							MerchantSlug: "hidden-only-on-farm",
							Platforms:    []string{"web"},
							Available:    true,
						},
					},
				}, nil
			},
		}
		repo := &fakeRepo{
			listPublicMerchFn: func(_ context.Context, slugs []string) ([]PublicMerchantInfo, error) {
				assert.ElementsMatch(t, []string{"yandex-lavka", "kuper", "hidden-only-on-farm"}, slugs)
				return []PublicMerchantInfo{
					{
						ID:                  lavkaID,
						Name:                "Яндекс Лавка",
						Slug:                &lavkaSlug,
						SiteURL:             "https://lavka.yandex.ru",
						VerificationEnabled: true,
					},
					{
						ID:                  kuperID,
						Name:                "Купер",
						Slug:                &kuperSlug,
						SiteURL:             "https://kuper.ru",
						VerificationEnabled: false,
					},
				}, nil
			},
		}
		orch := NewOrchestrator(repo, farm, Config{Logger: slog.New(slog.DiscardHandler)})
		res, err := orch.ListPublicCheckMerchants(t.Context())
		require.NoError(t, err)
		assert.True(t, res.Enabled)
		require.Len(t, res.Items, 2)

		assert.Equal(t, lavkaID, res.Items[0].ID)
		assert.True(t, res.Items[0].VerificationEnabled)
		assert.True(t, res.Items[0].Available)
		assert.Equal(t, []string{"web", "mobile_web"}, res.Items[0].Platforms)

		assert.Equal(t, kuperID, res.Items[1].ID)
		assert.False(t, res.Items[1].VerificationEnabled)
		assert.False(t, res.Items[1].Available, "available must be false when merchant verification_enabled=false")
	})
}

func TestOrchestratorStartPublicCheckGuardsAndDefaults(t *testing.T) {
	merchantID := uuid.New()
	slug := "yandex-lavka"
	now := time.Date(2026, 12, 19, 15, 0, 0, 0, time.UTC)

	t.Run("validation and personal heuristic reject before DB or farm", func(t *testing.T) {
		orch := NewOrchestrator(&fakeRepo{}, farmclient.NewDisabledClient(), Config{Logger: slog.New(slog.DiscardHandler)})

		_, err := orch.StartPublicCheck(t.Context(), StartPublicCheckInput{MerchantID: uuid.Nil, Code: "LAVKA300"})
		require.ErrorIs(t, err, ErrInvalidInput)

		_, err = orch.StartPublicCheck(t.Context(), StartPublicCheckInput{MerchantID: merchantID, Code: "A"})
		require.ErrorIs(t, err, ErrInvalidInput)

		_, err = orch.StartPublicCheck(t.Context(), StartPublicCheckInput{MerchantID: merchantID, Code: "BAD CODE!"})
		require.ErrorIs(t, err, ErrInvalidInput)

		_, err = orch.StartPublicCheck(t.Context(), StartPublicCheckInput{
			MerchantID: merchantID,
			Code:       "550e8400-e29b-41d4-a716-446655440000",
		})
		require.ErrorIs(t, err, ErrPersonalCodeForbidden)
	})

	t.Run("defaults platform from first capability, customer_type=all, region=RU-MOW, priority=user_request", func(t *testing.T) {
		var capturedReserve ReservePublicCheckParams
		var capturedSubmit farmclient.SubmitCheckRequest
		offerID := uuid.New()
		repo := &fakeRepo{
			getPublicMerchFn: func(context.Context, uuid.UUID) (PublicMerchantInfo, error) {
				return PublicMerchantInfo{
					ID:                  merchantID,
					Name:                "Яндекс Лавка",
					Slug:                &slug,
					VerificationEnabled: true,
				}, nil
			},
			reservePublicFn: func(_ context.Context, params ReservePublicCheckParams) (ReservePublicCheckResult, error) {
				capturedReserve = params
				code := params.Code
				return ReservePublicCheckResult{
					Record: CheckRecord{
						ID:                    params.NewCheckID,
						PromoCodeID:           offerID,
						Method:                MethodCartTest,
						Status:                StatusQueued,
						MerchantSlug:          &params.MerchantSlug,
						RequestedPlatform:     &params.Platform,
						RequestedCustomerType: &params.CustomerType,
						Region:                &params.Region,
						Priority:              farmclient.PriorityUserRequest,
						CreatedAt:             params.Now,
						UpdatedAt:             params.Now,
					},
					Target: OfferTarget{
						OfferID:    offerID,
						MerchantID: &merchantID,
						Code:       &code,
					},
					MerchantID:   merchantID,
					MerchantName: "Яндекс Лавка",
					Code:         code,
					IsInCatalog:  false,
				}, nil
			},
		}
		farm := &fakeFarmClient{
			enabled: true,
			capabilities: func(context.Context) (farmclient.CapabilitiesResponse, error) {
				return farmclient.CapabilitiesResponse{
					Merchants: []farmclient.MerchantCapability{{
						MerchantSlug: slug,
						Platforms:    []string{farmclient.PlatformMobileWeb, farmclient.PlatformWeb},
						Available:    true,
					}},
				}, nil
			},
			submitCheck: func(_ context.Context, req farmclient.SubmitCheckRequest) (farmclient.SubmitCheckResponse, error) {
				capturedSubmit = req
				return farmclient.SubmitCheckResponse{JobID: "farm-job-pub-1", Status: farmclient.JobStatusQueued}, nil
			},
		}

		orch := NewOrchestrator(repo, farm, Config{Now: func() time.Time { return now }, Logger: slog.New(slog.DiscardHandler)})
		view, err := orch.StartPublicCheck(t.Context(), StartPublicCheckInput{
			MerchantID: merchantID,
			Code:       "  lavka300  ",
		})
		require.NoError(t, err)
		assert.Equal(t, "LAVKA300", capturedReserve.Code)
		assert.Equal(t, farmclient.PlatformMobileWeb, capturedReserve.Platform)
		assert.Equal(t, farmclient.CustomerTypeAll, capturedReserve.CustomerType)
		assert.Equal(t, DefaultRegion, capturedReserve.Region)
		assert.Equal(t, farmclient.PriorityUserRequest, capturedSubmit.Priority)
		assert.Equal(t, "LAVKA300", view.Code)
		assert.False(t, view.IsInCatalog)
		assert.Nil(t, view.OfferID)
	})

	t.Run("GetPublicCheck never touches farm and hides offer_id when not in catalog", func(t *testing.T) {
		checkID := uuid.New()
		offerID := uuid.New()
		repo := &fakeRepo{
			getPublicCheckFn: func(_ context.Context, id uuid.UUID) (PublicCheckRecord, error) {
				return PublicCheckRecord{
					CheckRecord: CheckRecord{
						ID:                    id,
						PromoCodeID:           offerID,
						Method:                MethodCartTest,
						Status:                StatusRunning,
						RequestedPlatform:     new(farmclient.PlatformWeb),
						RequestedCustomerType: new(farmclient.CustomerTypeAll),
						Region:                new(DefaultRegion),
						CreatedAt:             now,
					},
					MerchantID:   merchantID,
					MerchantName: "Яндекс Лавка",
					Code:         "LAVKA300",
					IsInCatalog:  false,
				}, nil
			},
		}
		farm := &fakeFarmClient{
			enabled: true,
			getCheck: func(context.Context, string) (farmclient.CheckStatusResponse, error) {
				t.Fatal("GetPublicCheck must read only from Core DB and never call farm")
				return farmclient.CheckStatusResponse{}, nil
			},
		}
		orch := NewOrchestrator(repo, farm, Config{Logger: slog.New(slog.DiscardHandler)})
		view, err := orch.GetPublicCheck(t.Context(), checkID)
		require.NoError(t, err)
		assert.Equal(t, checkID, view.ID)
		assert.Equal(t, StatusRunning, view.Status)
		assert.False(t, view.IsInCatalog)
		assert.Nil(t, view.OfferID)
	})

	t.Run("StartPublicCheck preserves CreatedGuestSessionID when farm submit fails", func(t *testing.T) {
		createdGuestID := uuid.New()
		offerID := uuid.New()
		checkID := uuid.New()
		repo := &fakeRepo{
			getPublicMerchFn: func(_ context.Context, id uuid.UUID) (PublicMerchantInfo, error) {
				return PublicMerchantInfo{
					ID:                  id,
					Name:                "Яндекс Лавка",
					Slug:                &slug,
					VerificationEnabled: true,
				}, nil
			},
			reservePublicFn: func(_ context.Context, params ReservePublicCheckParams) (ReservePublicCheckResult, error) {
				assert.Equal(t, MaxDailyGuestChecks, params.MaxGuestDaily)
				return ReservePublicCheckResult{
					Record: CheckRecord{
						ID:                    checkID,
						PromoCodeID:           offerID,
						Method:                MethodCartTest,
						Status:                StatusQueued,
						RequestedPlatform:     &params.Platform,
						RequestedCustomerType: &params.CustomerType,
						Region:                &params.Region,
						CreatedAt:             params.Now,
					},
					Target: OfferTarget{
						OfferID:      offerID,
						MerchantSlug: &slug,
						Code:         &params.Code,
					},
					MerchantID:            merchantID,
					MerchantName:          "Яндекс Лавка",
					Code:                  params.Code,
					CreatedGuestSessionID: &createdGuestID,
				}, nil
			},
		}
		farm := &fakeFarmClient{
			enabled: true,
			capabilities: func(context.Context) (farmclient.CapabilitiesResponse, error) {
				return farmclient.CapabilitiesResponse{
					Merchants: []farmclient.MerchantCapability{{MerchantSlug: slug, Platforms: []string{"web"}, Available: true}},
				}, nil
			},
			submitCheck: func(context.Context, farmclient.SubmitCheckRequest) (farmclient.SubmitCheckResponse, error) {
				return farmclient.SubmitCheckResponse{}, farmclient.ErrUnavailable
			},
		}

		orch := NewOrchestrator(repo, farm, Config{Now: func() time.Time { return now }, Logger: slog.New(slog.DiscardHandler)})
		view, err := orch.StartPublicCheck(t.Context(), StartPublicCheckInput{
			MerchantID: merchantID,
			Code:       "FAIL503",
		})
		require.ErrorIs(t, err, ErrAdapterUnavailable)
		require.NotNil(t, view.CreatedGuestSessionID)
		assert.Equal(t, createdGuestID, *view.CreatedGuestSessionID)
		assert.Equal(t, 1, repo.submitFailCalls)
	})
}

func TestSyncActiveChecksDrainsAbandonedUnattachedChecks(t *testing.T) {
	now := time.Date(2026, 12, 19, 17, 0, 0, 0, time.UTC)
	var capturedCutoff time.Time
	repo := &fakeRepo{
		drainAbandonedFn: func(_ context.Context, abandonedBefore, ts time.Time) (int64, error) {
			capturedCutoff = abandonedBefore
			assert.True(t, now.Equal(ts))
			return 2, nil
		},
		listActiveFn: func(context.Context, int) ([]CheckRecord, error) {
			return nil, nil
		},
	}
	farm := &fakeFarmClient{enabled: true}
	orch := NewOrchestrator(repo, farm, Config{Now: func() time.Time { return now }, Logger: slog.New(slog.DiscardHandler)})

	stats, err := orch.SyncActiveChecks(t.Context(), 10)
	require.NoError(t, err)
	assert.Equal(t, int64(2), stats.Abandoned)
	assert.True(t, now.Add(-DefaultAbandonedUnattachedAge).Equal(capturedCutoff))
}

func TestRecheckSchedulerRunRecheckCycle(t *testing.T) {
	now := time.Date(2026, 12, 19, 16, 0, 0, 0, time.UTC)

	t.Run("skips when farm disabled", func(t *testing.T) {
		orch := NewOrchestrator(&fakeRepo{}, farmclient.NewDisabledClient(), Config{Logger: slog.New(slog.DiscardHandler)})
		sched := NewRecheckScheduler(orch, RecheckConfig{Logger: slog.New(slog.DiscardHandler)})
		stats, err := sched.RunRecheckCycle(t.Context())
		require.NoError(t, err)
		assert.Equal(t, RecheckCycleStats{}, stats)
	})

	t.Run("backs off when active global checks reach maxActiveGlobal", func(t *testing.T) {
		farm := &fakeFarmClient{
			enabled: true,
			capabilities: func(context.Context) (farmclient.CapabilitiesResponse, error) {
				return farmclient.CapabilitiesResponse{
					Merchants: []farmclient.MerchantCapability{{MerchantSlug: "yandex-lavka", Platforms: []string{"web"}, Available: true}},
				}, nil
			},
		}
		repo := &fakeRepo{
			countActiveGlobal: func(context.Context) (int64, error) { return 20, nil },
			listDueRecheckFn: func(context.Context, ListOffersDueForRecheckParams) ([]RecheckOfferCandidate, error) {
				t.Fatal("ListOffersDueForRecheck must not be called when active count >= maxActiveGlobal")
				return nil, nil
			},
		}
		orch := NewOrchestrator(repo, farm, Config{Logger: slog.New(slog.DiscardHandler)})
		sched := NewRecheckScheduler(orch, RecheckConfig{MaxActiveGlobal: 20, BatchSize: 5, Logger: slog.New(slog.DiscardHandler)})
		stats, err := sched.RunRecheckCycle(t.Context())
		require.NoError(t, err)
		assert.Equal(t, RecheckCycleStats{}, stats)
	})

	t.Run("respects headroom, skips incompatible app-only and customer_type offers, submits scheduled checks", func(t *testing.T) {
		offerWebID := uuid.New()
		offerAppOnlyID := uuid.New()
		offerBadCustomerTypeID := uuid.New()
		offerCoalescedID := uuid.New()
		offerErrID := uuid.New()
		slug := "yandex-lavka"
		mID := uuid.New()

		var capturedDueParams ListOffersDueForRecheckParams
		var submittedPriorities []string

		targets := map[uuid.UUID]OfferTarget{
			offerWebID: {
				OfferID: offerWebID, MerchantID: &mID, MerchantSlug: &slug, OfferType: "promo_code",
				Code: new("WEB300"), CustomerType: "all", Platform: "both", VerificationEnabled: true,
			},
			offerCoalescedID: {
				OfferID: offerCoalescedID, MerchantID: &mID, MerchantSlug: &slug, OfferType: "promo_code",
				Code: new("COAL300"), CustomerType: "new", Platform: "web", VerificationEnabled: true,
			},
			offerErrID: {
				OfferID: offerErrID, MerchantID: &mID, MerchantSlug: &slug, OfferType: "promo_code",
				Code: new("ERR300"), CustomerType: "unknown", Platform: "web", VerificationEnabled: true,
			},
		}

		repo := &fakeRepo{
			countActiveGlobal: func(context.Context) (int64, error) { return 16, nil },
			listDueRecheckFn: func(_ context.Context, p ListOffersDueForRecheckParams) ([]RecheckOfferCandidate, error) {
				capturedDueParams = p
				return []RecheckOfferCandidate{
					{OfferID: offerWebID, MerchantSlug: slug, Platform: "both", CustomerType: "all"},
					{OfferID: offerAppOnlyID, MerchantSlug: slug, Platform: "app", CustomerType: "all"},
					{OfferID: offerBadCustomerTypeID, MerchantSlug: slug, Platform: "web", CustomerType: "existing"},
					{OfferID: offerCoalescedID, MerchantSlug: slug, Platform: "web", CustomerType: "new"},
					{OfferID: offerErrID, MerchantSlug: slug, Platform: "web", CustomerType: "unknown"},
				}, nil
			},
		}
		// Override target lookup per offer by wrapping fakeRepo.
		multiRepo := &multiTargetFakeRepo{
			fakeRepo:         repo,
			targets:          targets,
			coalescedOfferID: offerCoalescedID,
		}
		farm := &fakeFarmClient{
			enabled: true,
			capabilities: func(context.Context) (farmclient.CapabilitiesResponse, error) {
				return farmclient.CapabilitiesResponse{
					Merchants: []farmclient.MerchantCapability{
						{MerchantSlug: slug, Platforms: []string{"web", "mobile_web"}, CustomerTypes: []string{"new"}, Available: true},
						{MerchantSlug: "kuper", Platforms: []string{"web"}, Available: false},
					},
				}, nil
			},
			submitCheck: func(_ context.Context, req farmclient.SubmitCheckRequest) (farmclient.SubmitCheckResponse, error) {
				submittedPriorities = append(submittedPriorities, req.Priority)
				assert.Equal(t, farmclient.CustomerTypeNew, req.CustomerType)
				if req.Code == "ERR300" {
					return farmclient.SubmitCheckResponse{}, errors.New("temporary farm failure")
				}
				return farmclient.SubmitCheckResponse{JobID: "sched-job-1", Status: farmclient.JobStatusQueued}, nil
			},
		}

		orch := NewOrchestrator(multiRepo, farm, Config{Now: func() time.Time { return now }, Logger: slog.New(slog.DiscardHandler)})
		sched := NewRecheckScheduler(orch, RecheckConfig{
			FreshnessTTL:    24 * time.Hour,
			BatchSize:       10,
			MaxActiveGlobal: 20, // headroom = 20 - 16 = 4 < batchSize 10
			Now:             func() time.Time { return now },
			Logger:          slog.New(slog.DiscardHandler),
		})

		stats, err := sched.RunRecheckCycle(t.Context())
		require.NoError(t, err)
		assert.Equal(t, []string{slug}, capturedDueParams.WebSlugs)
		assert.Empty(t, capturedDueParams.AppSlugs)
		assert.Equal(t, 4, capturedDueParams.Limit, "limit must be min(batchSize, headroom)")
		assert.True(t, now.Add(-24*time.Hour).Equal(capturedDueParams.StaleBefore))
		assert.Equal(t, RecheckCycleStats{Checked: 1, Coalesced: 1, Skipped: 2, Errors: 1}, stats)
		assert.Equal(t, []string{farmclient.PriorityScheduled, farmclient.PriorityScheduled}, submittedPriorities)
	})
}

type multiTargetFakeRepo struct {
	*fakeRepo
	targets          map[uuid.UUID]OfferTarget
	coalescedOfferID uuid.UUID
}

func (r *multiTargetFakeRepo) GetOfferVerificationTarget(_ context.Context, id uuid.UUID) (OfferTarget, error) {
	t, ok := r.targets[id]
	if !ok {
		return OfferTarget{}, ErrNotFound
	}
	return t, nil
}

func (r *multiTargetFakeRepo) ReserveOrReuseOfferCheck(ctx context.Context, params ReserveCheckParams) (ReserveCheckResult, error) {
	r.lastReserve = params
	if params.OfferID == r.coalescedOfferID {
		return ReserveCheckResult{
			Coalesced: true,
			Record: CheckRecord{
				ID:                    uuid.New(),
				PromoCodeID:           params.OfferID,
				Method:                MethodCartTest,
				Status:                StatusQueued,
				MerchantSlug:          &params.MerchantSlug,
				RequestedPlatform:     &params.Platform,
				RequestedCustomerType: &params.CustomerType,
				Region:                &params.Region,
				Priority:              params.Priority,
				CreatedAt:             params.Now,
				UpdatedAt:             params.Now,
			},
		}, nil
	}
	return r.fakeRepo.ReserveOrReuseOfferCheck(ctx, params)
}
