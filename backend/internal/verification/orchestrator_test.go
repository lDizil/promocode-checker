package verification

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lDizil/promocode-checker/backend/internal/farmclient"
)

type fakeFarmClient struct {
	enabled      bool
	capabilities func(ctx context.Context) (farmclient.CapabilitiesResponse, error)
	submitCheck  func(ctx context.Context, req farmclient.SubmitCheckRequest) (farmclient.SubmitCheckResponse, error)
	getCheck     func(ctx context.Context, jobID string) (farmclient.CheckStatusResponse, error)
	cancelCheck  func(ctx context.Context, jobID string) (farmclient.CancelCheckResponse, error)
}

func (f *fakeFarmClient) Enabled() bool { return f.enabled }

func (f *fakeFarmClient) Capabilities(ctx context.Context) (farmclient.CapabilitiesResponse, error) {
	return f.capabilities(ctx)
}

func (f *fakeFarmClient) SubmitCheck(ctx context.Context, req farmclient.SubmitCheckRequest) (farmclient.SubmitCheckResponse, error) {
	return f.submitCheck(ctx, req)
}

func (f *fakeFarmClient) GetCheck(ctx context.Context, jobID string) (farmclient.CheckStatusResponse, error) {
	return f.getCheck(ctx, jobID)
}

func (f *fakeFarmClient) CancelCheck(ctx context.Context, jobID string) (farmclient.CancelCheckResponse, error) {
	return f.cancelCheck(ctx, jobID)
}

type fakeRepo struct {
	target            OfferTarget
	targetErr         error
	reserveResult     ReserveCheckResult
	reserveErr        error
	lastReserve       ReserveCheckParams
	attachFn          func(ctx context.Context, checkID uuid.UUID, farmJobID string, now time.Time) (CheckRecord, error)
	submitFailedFn    func(ctx context.Context, checkID uuid.UUID, resultJSON json.RawMessage, now time.Time) (CheckRecord, error)
	getCheckFn        func(ctx context.Context, checkID uuid.UUID) (CheckRecord, error)
	touchFn           func(ctx context.Context, checkID uuid.UUID, now time.Time) error
	markRunningFn     func(ctx context.Context, checkID uuid.UUID, startedAt, now time.Time) (CheckRecord, error)
	cancelQueuedFn    func(ctx context.Context, checkID uuid.UUID, resultJSON json.RawMessage, now time.Time) (CheckRecord, error)
	finalizeFn        func(ctx context.Context, params FinalizeCheckParams) (CheckRecord, error)
	listActiveFn      func(ctx context.Context, limit int) ([]CheckRecord, error)
	drainAbandonedFn  func(ctx context.Context, abandonedBefore, now time.Time) (int64, error)
	listPublicMerchFn func(ctx context.Context, slugs []string) ([]PublicMerchantInfo, error)
	getPublicMerchFn  func(ctx context.Context, merchantID uuid.UUID) (PublicMerchantInfo, error)
	reservePublicFn   func(ctx context.Context, params ReservePublicCheckParams) (ReservePublicCheckResult, error)
	getPublicCheckFn  func(ctx context.Context, checkID uuid.UUID) (PublicCheckRecord, error)
	countActiveGlobal func(ctx context.Context) (int64, error)
	listDueRecheckFn  func(ctx context.Context, params ListOffersDueForRecheckParams) ([]RecheckOfferCandidate, error)
	submitFailCalls   int
}

func (r *fakeRepo) GetOfferVerificationTarget(_ context.Context, _ uuid.UUID) (OfferTarget, error) {
	if r.targetErr != nil {
		return OfferTarget{}, r.targetErr
	}
	return r.target, nil
}

func (r *fakeRepo) ReserveOrReuseOfferCheck(_ context.Context, params ReserveCheckParams) (ReserveCheckResult, error) {
	r.lastReserve = params
	if r.reserveErr != nil {
		return ReserveCheckResult{}, r.reserveErr
	}
	if r.reserveResult.Record.ID == uuid.Nil {
		return ReserveCheckResult{
			Record: CheckRecord{
				ID:                    params.NewCheckID,
				PromoCodeID:           params.OfferID,
				Method:                MethodCartTest,
				Status:                StatusQueued,
				IdempotencyKey:        &params.IdempotencyKey,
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
	return r.reserveResult, nil
}

func (r *fakeRepo) AttachFarmJobID(ctx context.Context, checkID uuid.UUID, farmJobID string, now time.Time) (CheckRecord, error) {
	if r.attachFn != nil {
		return r.attachFn(ctx, checkID, farmJobID, now)
	}
	return CheckRecord{
		ID:                    checkID,
		PromoCodeID:           r.lastReserve.OfferID,
		Method:                MethodCartTest,
		Status:                StatusQueued,
		FarmJobID:             &farmJobID,
		MerchantSlug:          &r.lastReserve.MerchantSlug,
		RequestedPlatform:     &r.lastReserve.Platform,
		RequestedCustomerType: &r.lastReserve.CustomerType,
		Region:                &r.lastReserve.Region,
		CreatedAt:             r.lastReserve.Now,
		UpdatedAt:             now,
	}, nil
}

func (r *fakeRepo) MarkCheckSubmitFailed(ctx context.Context, checkID uuid.UUID, resultJSON json.RawMessage, now time.Time) (CheckRecord, error) {
	r.submitFailCalls++
	if r.submitFailedFn != nil {
		return r.submitFailedFn(ctx, checkID, resultJSON, now)
	}
	return CheckRecord{ID: checkID, Status: StatusInconclusive, Result: resultJSON, FinishedAt: &now}, nil
}

func (r *fakeRepo) GetCheck(ctx context.Context, checkID uuid.UUID) (CheckRecord, error) {
	return r.getCheckFn(ctx, checkID)
}

func (r *fakeRepo) TouchCheckUpdatedAt(ctx context.Context, checkID uuid.UUID, now time.Time) error {
	if r.touchFn != nil {
		return r.touchFn(ctx, checkID, now)
	}
	return nil
}

func (r *fakeRepo) MarkCheckRunning(ctx context.Context, checkID uuid.UUID, startedAt, now time.Time) (CheckRecord, error) {
	return r.markRunningFn(ctx, checkID, startedAt, now)
}

func (r *fakeRepo) CancelQueuedCheck(ctx context.Context, checkID uuid.UUID, resultJSON json.RawMessage, now time.Time) (CheckRecord, error) {
	return r.cancelQueuedFn(ctx, checkID, resultJSON, now)
}

func (r *fakeRepo) FinalizeCheck(ctx context.Context, params FinalizeCheckParams) (CheckRecord, error) {
	return r.finalizeFn(ctx, params)
}

func (r *fakeRepo) ListActiveFarmChecks(ctx context.Context, limit int) ([]CheckRecord, error) {
	return r.listActiveFn(ctx, limit)
}

func (r *fakeRepo) DrainAbandonedUnattachedChecks(ctx context.Context, abandonedBefore, now time.Time) (int64, error) {
	if r.drainAbandonedFn != nil {
		return r.drainAbandonedFn(ctx, abandonedBefore, now)
	}
	return 0, nil
}

func (r *fakeRepo) ListPublicMerchantsBySlugs(ctx context.Context, slugs []string) ([]PublicMerchantInfo, error) {
	if r.listPublicMerchFn != nil {
		return r.listPublicMerchFn(ctx, slugs)
	}
	return nil, nil
}

func (r *fakeRepo) GetPublicCheckMerchant(ctx context.Context, merchantID uuid.UUID) (PublicMerchantInfo, error) {
	if r.getPublicMerchFn != nil {
		return r.getPublicMerchFn(ctx, merchantID)
	}
	return PublicMerchantInfo{}, ErrNotFound
}

func (r *fakeRepo) ReserveOrReusePublicCheck(ctx context.Context, params ReservePublicCheckParams) (ReservePublicCheckResult, error) {
	if r.reservePublicFn != nil {
		return r.reservePublicFn(ctx, params)
	}
	return ReservePublicCheckResult{}, nil
}

func (r *fakeRepo) GetPublicCheck(ctx context.Context, checkID uuid.UUID) (PublicCheckRecord, error) {
	if r.getPublicCheckFn != nil {
		return r.getPublicCheckFn(ctx, checkID)
	}
	return PublicCheckRecord{}, ErrNotFound
}

func (r *fakeRepo) CountActiveChecksGlobal(ctx context.Context) (int64, error) {
	if r.countActiveGlobal != nil {
		return r.countActiveGlobal(ctx)
	}
	return 0, nil
}

func (r *fakeRepo) ListOffersDueForRecheck(ctx context.Context, params ListOffersDueForRecheckParams) ([]RecheckOfferCandidate, error) {
	if r.listDueRecheckFn != nil {
		return r.listDueRecheckFn(ctx, params)
	}
	return nil, nil
}

func validOfferTarget() OfferTarget {
	mID := uuid.New()
	slug := "yandex-lavka"
	code := "LAVKA300"
	cat := "food"
	minOrd := int64(150000)
	cur := "RUB"
	return OfferTarget{
		OfferID:             uuid.New(),
		MerchantID:          &mID,
		MerchantSlug:        &slug,
		OfferType:           "promo_code",
		Code:                &code,
		Category:            &cat,
		CustomerType:        "new",
		Platform:            "web",
		MinOrderMinor:       &minOrd,
		MinOrderCurrency:    &cur,
		TermsUpdatedAt:      time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC),
		VerificationEnabled: true,
	}
}

func TestOrchestratorCapabilitiesDisabledAndEnabled(t *testing.T) {
	orchDisabled := NewOrchestrator(&fakeRepo{}, farmclient.NewDisabledClient(), Config{Logger: slog.New(slog.DiscardHandler)})
	caps, err := orchDisabled.Capabilities(t.Context())
	require.NoError(t, err)
	assert.False(t, caps.Enabled)
	assert.Empty(t, caps.Merchants)

	farm := &fakeFarmClient{
		enabled: true,
		capabilities: func(context.Context) (farmclient.CapabilitiesResponse, error) {
			return farmclient.CapabilitiesResponse{
				Merchants: []farmclient.MerchantCapability{{MerchantSlug: "yandex-lavka", Available: true}},
			}, nil
		},
	}
	orchEnabled := NewOrchestrator(&fakeRepo{}, farm, Config{Logger: slog.New(slog.DiscardHandler)})
	caps, err = orchEnabled.Capabilities(t.Context())
	require.NoError(t, err)
	assert.True(t, caps.Enabled)
	require.Len(t, caps.Merchants, 1)
	assert.Equal(t, "yandex-lavka", caps.Merchants[0].MerchantSlug)
}

func TestOrchestratorStartOfferCheckGuards(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

	t.Run("invalid platform rejected", func(t *testing.T) {
		orch := NewOrchestrator(&fakeRepo{}, farmclient.NewDisabledClient(), Config{Logger: slog.New(slog.DiscardHandler)})
		_, err := orch.StartOfferCheck(t.Context(), StartOfferCheckInput{OfferID: uuid.New(), Platform: "ios"})
		require.ErrorIs(t, err, ErrInvalidInput)
	})

	t.Run("non-promo offer rejected", func(t *testing.T) {
		target := validOfferTarget()
		target.OfferType = "sale"
		orch := NewOrchestrator(&fakeRepo{target: target}, &fakeFarmClient{enabled: true}, Config{Logger: slog.New(slog.DiscardHandler)})
		_, err := orch.StartOfferCheck(t.Context(), StartOfferCheckInput{OfferID: target.OfferID})
		require.ErrorIs(t, err, ErrInvalidInput)
	})

	t.Run("ADR-02 personal and one-time codes forbidden", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			oneTime bool
		}{
			{name: "personal", oneTime: false},
			{name: "one_time", oneTime: true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				target := validOfferTarget()
				target.IsPersonal = !tc.oneTime
				target.IsOneTime = tc.oneTime
				orch := NewOrchestrator(&fakeRepo{target: target}, &fakeFarmClient{enabled: true}, Config{Logger: slog.New(slog.DiscardHandler)})
				_, err := orch.StartOfferCheck(t.Context(), StartOfferCheckInput{OfferID: target.OfferID})
				require.ErrorIs(t, err, ErrPersonalCodeForbidden)
			})
		}
	})

	t.Run("archived merchant rejected", func(t *testing.T) {
		target := validOfferTarget()
		target.MerchantArchivedAt = &now
		orch := NewOrchestrator(&fakeRepo{target: target}, &fakeFarmClient{enabled: true}, Config{Logger: slog.New(slog.DiscardHandler)})
		_, err := orch.StartOfferCheck(t.Context(), StartOfferCheckInput{OfferID: target.OfferID})
		require.ErrorIs(t, err, ErrMerchantArchived)
	})

	t.Run("verification disabled rejected", func(t *testing.T) {
		target := validOfferTarget()
		target.VerificationEnabled = false
		orch := NewOrchestrator(&fakeRepo{target: target}, &fakeFarmClient{enabled: true}, Config{Logger: slog.New(slog.DiscardHandler)})
		_, err := orch.StartOfferCheck(t.Context(), StartOfferCheckInput{OfferID: target.OfferID})
		require.ErrorIs(t, err, ErrVerificationDisabled)
	})

	t.Run("farm disabled rejected", func(t *testing.T) {
		target := validOfferTarget()
		orch := NewOrchestrator(&fakeRepo{target: target}, farmclient.NewDisabledClient(), Config{Logger: slog.New(slog.DiscardHandler)})
		_, err := orch.StartOfferCheck(t.Context(), StartOfferCheckInput{OfferID: target.OfferID})
		require.ErrorIs(t, err, ErrFarmDisabled)
	})

	t.Run("missing merchant slug rejected with ErrMerchantNotConfigured", func(t *testing.T) {
		target := validOfferTarget()
		target.MerchantSlug = nil
		orch := NewOrchestrator(&fakeRepo{target: target}, &fakeFarmClient{enabled: true}, Config{Logger: slog.New(slog.DiscardHandler)})
		_, err := orch.StartOfferCheck(t.Context(), StartOfferCheckInput{OfferID: target.OfferID})
		require.ErrorIs(t, err, ErrMerchantNotConfigured)
		assert.NotErrorIs(t, err, ErrFarmDisabled)
	})
}

func TestOrchestratorStartOfferCheckSubmitAndDrainFailure(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	target := validOfferTarget()

	t.Run("cached hit skips farm submit", func(t *testing.T) {
		cachedID := uuid.New()
		repo := &fakeRepo{
			target: target,
			reserveResult: ReserveCheckResult{
				Cached: true,
				Record: CheckRecord{
					ID:                    cachedID,
					PromoCodeID:           target.OfferID,
					Method:                MethodCartTest,
					Status:                StatusApplied,
					MerchantSlug:          target.MerchantSlug,
					RequestedPlatform:     new(farmclient.PlatformWeb),
					RequestedCustomerType: new(farmclient.CustomerTypeNew),
					Region:                new(DefaultRegion),
					CreatedAt:             now.Add(-time.Hour),
					FinishedAt:            new(now.Add(-30 * time.Minute)),
				},
			},
		}
		farm := &fakeFarmClient{
			enabled: true,
			submitCheck: func(context.Context, farmclient.SubmitCheckRequest) (farmclient.SubmitCheckResponse, error) {
				t.Fatal("SubmitCheck must not be called on cache hit")
				return farmclient.SubmitCheckResponse{}, nil
			},
		}
		orch := NewOrchestrator(repo, farm, Config{Now: func() time.Time { return now }, Logger: slog.New(slog.DiscardHandler)})
		res, err := orch.StartOfferCheck(t.Context(), StartOfferCheckInput{OfferID: target.OfferID})
		require.NoError(t, err)
		assert.Equal(t, cachedID, res.ID)
		assert.True(t, res.Cached)
		assert.False(t, res.Coalesced)
	})

	t.Run("farm submit error drains queued check to inconclusive", func(t *testing.T) {
		repo := &fakeRepo{target: target}
		var capturedResult []byte
		repo.submitFailedFn = func(_ context.Context, checkID uuid.UUID, resultJSON json.RawMessage, ts time.Time) (CheckRecord, error) {
			capturedResult = resultJSON
			return CheckRecord{ID: checkID, Status: StatusInconclusive, Result: resultJSON, FinishedAt: &ts}, nil
		}
		farm := &fakeFarmClient{
			enabled: true,
			submitCheck: func(context.Context, farmclient.SubmitCheckRequest) (farmclient.SubmitCheckResponse, error) {
				return farmclient.SubmitCheckResponse{}, farmclient.ErrAdapterUnavailable
			},
		}
		orch := NewOrchestrator(repo, farm, Config{Now: func() time.Time { return now }, Logger: slog.New(slog.DiscardHandler)})
		_, err := orch.StartOfferCheck(t.Context(), StartOfferCheckInput{OfferID: target.OfferID})
		require.ErrorIs(t, err, ErrAdapterUnavailable)
		assert.Equal(t, 1, repo.submitFailCalls)

		var decoded map[string]any
		require.NoError(t, json.Unmarshal(capturedResult, &decoded))
		assert.Equal(t, "farm_submit_failed", decoded["reason_code"])
	})

	t.Run("attach failure cancels orphan farm job and drains local queued check", func(t *testing.T) {
		var capturedResult []byte
		var attachCtxErr error
		var cancelledJobID string
		repo := &fakeRepo{
			target: target,
			attachFn: func(ctx context.Context, _ uuid.UUID, _ string, _ time.Time) (CheckRecord, error) {
				attachCtxErr = ctx.Err()
				return CheckRecord{}, errors.New("db write failure")
			},
			submitFailedFn: func(_ context.Context, checkID uuid.UUID, resultJSON json.RawMessage, ts time.Time) (CheckRecord, error) {
				capturedResult = resultJSON
				return CheckRecord{ID: checkID, Status: StatusInconclusive, Result: resultJSON, FinishedAt: &ts}, nil
			},
		}
		parentCtx, cancelParent := context.WithCancel(t.Context())
		farm := &fakeFarmClient{
			enabled: true,
			submitCheck: func(context.Context, farmclient.SubmitCheckRequest) (farmclient.SubmitCheckResponse, error) {
				// Simulate caller context cancelling right after farm accepted the job.
				cancelParent()
				return farmclient.SubmitCheckResponse{JobID: "orphan-job-77", Status: farmclient.JobStatusQueued}, nil
			},
			cancelCheck: func(ctx context.Context, jobID string) (farmclient.CancelCheckResponse, error) {
				assert.NoError(t, ctx.Err(), "orphan cancel must run on detached context")
				cancelledJobID = jobID
				return farmclient.CancelCheckResponse{JobID: jobID, Status: farmclient.JobStatusCancelled}, nil
			},
		}

		orch := NewOrchestrator(repo, farm, Config{Now: func() time.Time { return now }, Logger: slog.New(slog.DiscardHandler)})
		_, err := orch.StartOfferCheck(parentCtx, StartOfferCheckInput{OfferID: target.OfferID})
		require.Error(t, err)
		require.NoError(t, attachCtxErr, "AttachFarmJobID must run on detached context")
		assert.Equal(t, "orphan-job-77", cancelledJobID)
		assert.Equal(t, 1, repo.submitFailCalls)

		var decoded map[string]any
		require.NoError(t, json.Unmarshal(capturedResult, &decoded))
		assert.Equal(t, "farm_attach_failed", decoded["reason_code"])
	})
}

func TestOrchestratorSyncActiveChecksContinuesOnPerCheckFailure(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	id1, id2 := uuid.New(), uuid.New()
	job1, job2 := "job-fail", "job-ok"

	records := map[uuid.UUID]CheckRecord{
		id1: {ID: id1, PromoCodeID: uuid.New(), Method: MethodCartTest, Status: StatusQueued, FarmJobID: &job1, CreatedAt: now},
		id2: {ID: id2, PromoCodeID: uuid.New(), Method: MethodCartTest, Status: StatusQueued, FarmJobID: &job2, CreatedAt: now},
	}

	repo := &fakeRepo{
		listActiveFn: func(context.Context, int) ([]CheckRecord, error) {
			return []CheckRecord{records[id1], records[id2]}, nil
		},
		getCheckFn: func(_ context.Context, checkID uuid.UUID) (CheckRecord, error) {
			return records[checkID], nil
		},
		markRunningFn: func(_ context.Context, checkID uuid.UUID, startedAt, ts time.Time) (CheckRecord, error) {
			rec := records[checkID]
			rec.Status = StatusRunning
			rec.StartedAt = &startedAt
			rec.UpdatedAt = ts
			return rec, nil
		},
	}
	farm := &fakeFarmClient{
		enabled: true,
		getCheck: func(_ context.Context, jobID string) (farmclient.CheckStatusResponse, error) {
			if jobID == job1 {
				return farmclient.CheckStatusResponse{}, errors.New("temporary error")
			}
			return farmclient.CheckStatusResponse{
				JobID:     job2,
				Status:    farmclient.JobStatusRunning,
				StartedAt: &now,
			}, nil
		},
	}

	orch := NewOrchestrator(repo, farm, Config{Now: func() time.Time { return now }, Logger: slog.New(slog.DiscardHandler)})
	stats, err := orch.SyncActiveChecks(t.Context(), 10)
	require.NoError(t, err)
	assert.Equal(t, SyncBatchStats{Checked: 2, Synced: 1, Failed: 1}, stats)
}
