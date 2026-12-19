package postgres

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/farmclient"
	"github.com/lDizil/promocode-checker/backend/internal/verification"
)

const testPGFarmToken = "synthetic-pg-farm-token-0123456789abcdef"

type mockFarmServer struct {
	mu           sync.Mutex
	server       *httptest.Server
	submitCount  atomic.Int32
	cancelCount  atomic.Int32
	submitErr    int
	jobs         map[string]farmclient.CheckStatusResponse
	nextJobSeq   int
	capabilities []farmclient.MerchantCapability
}

func newMockFarmServer(t *testing.T) *mockFarmServer {
	t.Helper()
	m := &mockFarmServer{
		jobs: make(map[string]farmclient.CheckStatusResponse),
		capabilities: []farmclient.MerchantCapability{
			{
				MerchantSlug:    "yandex-lavka",
				DisplayName:     "Яндекс Лавка",
				Platforms:       []string{"web", "mobile_web"},
				CustomerTypes:   []string{"new", "existing", "all"},
				Regions:         []string{"RU-MOW"},
				Available:       true,
				CircuitState:    "closed",
				HealthySessions: 2,
				OnlineSlots:     1,
			},
		},
	}

	m.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testPGFarmToken {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/internal/v1/capabilities":
			m.mu.Lock()
			caps := append([]farmclient.MerchantCapability(nil), m.capabilities...)
			m.mu.Unlock()
			_ = json.NewEncoder(w).Encode(farmclient.CapabilitiesResponse{
				GeneratedAt: time.Now().UTC(),
				Merchants:   caps,
			})
		case r.Method == http.MethodPost && r.URL.Path == "/internal/v1/checks":
			m.submitCount.Add(1)
			m.mu.Lock()
			errCode := m.submitErr
			m.mu.Unlock()
			if errCode != 0 {
				w.WriteHeader(errCode)
				_, _ = w.Write([]byte(`{"error":"simulated farm error"}`))
				return
			}
			var req farmclient.SubmitCheckRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			now := time.Now().UTC()
			m.mu.Lock()
			m.nextJobSeq++
			jobID := uuid.NewString()
			m.jobs[jobID] = farmclient.CheckStatusResponse{
				JobID:          jobID,
				IdempotencyKey: req.IdempotencyKey,
				MerchantSlug:   req.MerchantSlug,
				Platform:       req.Platform,
				CustomerType:   req.CustomerType,
				Region:         req.Region,
				Status:         farmclient.JobStatusQueued,
				CreatedAt:      now,
			}
			m.mu.Unlock()
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(farmclient.SubmitCheckResponse{
				JobID:     jobID,
				Status:    farmclient.JobStatusQueued,
				CreatedAt: now,
			})
		case r.Method == http.MethodPost && len(r.URL.Path) > len("/internal/v1/checks/") && r.URL.Path[len(r.URL.Path)-len("/cancel"):] == "/cancel":
			m.cancelCount.Add(1)
			jobID := r.URL.Path[len("/internal/v1/checks/") : len(r.URL.Path)-len("/cancel")]
			now := time.Now().UTC()
			outcome := farmclient.OutcomeInconclusive
			reason := farmclient.InconclusiveReasonCancelled
			m.mu.Lock()
			job, ok := m.jobs[jobID]
			if ok {
				job.Status = farmclient.JobStatusCancelled
				job.Outcome = &outcome
				job.InconclusiveReason = &reason
				job.FinishedAt = &now
				m.jobs[jobID] = job
			}
			m.mu.Unlock()
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(farmclient.CancelCheckResponse{
				JobID:              jobID,
				Status:             farmclient.JobStatusCancelled,
				Outcome:            &outcome,
				InconclusiveReason: &reason,
				FinishedAt:         &now,
			})
		case r.Method == http.MethodGet && len(r.URL.Path) > len("/internal/v1/checks/"):
			jobID := r.URL.Path[len("/internal/v1/checks/"):]
			m.mu.Lock()
			job, ok := m.jobs[jobID]
			m.mu.Unlock()
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(job)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(m.server.Close)
	return m
}

func (m *mockFarmServer) client(t *testing.T) *farmclient.HTTPClient {
	t.Helper()
	c, err := farmclient.NewHTTPClient(farmclient.Config{
		BaseURL:      m.server.URL,
		ServiceToken: testPGFarmToken,
		Timeout:      5 * time.Second,
	})
	require.NoError(t, err)
	return c
}

func (m *mockFarmServer) updateJob(jobID string, fn func(*farmclient.CheckStatusResponse)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	job := m.jobs[jobID]
	fn(&job)
	m.jobs[jobID] = job
}

func TestVerificationOrchestratorLifecycleCacheCoalesceAndInvariantsPostgres(t *testing.T) {
	db := openCatalogTest(t)
	farm := newMockFarmServer(t)

	// Seed Yandex Lavka with canonical slug and a published promo code.
	lavka, err := db.store.CreateAdminMerchant(db.ctx, catalog.CreateMerchantInput{
		Name:                "Яндекс Лавка",
		SiteURL:             "https://lavka.yandex.ru",
		Visible:             true,
		VerificationEnabled: true,
	})
	require.NoError(t, err)
	require.NotNil(t, lavka.Slug)
	assert.Equal(t, "yandex-lavka", *lavka.Slug)

	offerID := db.offer(t, offerSeed{
		merchantID:   lavka.ID,
		offerType:    "promo_code",
		title:        "Скидка 300 ₽ в Яндекс Лавке",
		code:         new("LAVKA300"),
		category:     "food",
		benefitKind:  "fixed",
		benefitValue: new("300"),
		currency:     new("RUB"),
		customerType: "new",
		lifecycle:    "active",
	})
	db.exec(t, `UPDATE promo_codes SET terms_updated_at = now() - interval '1 hour' WHERE id = $1`, offerID)

	orch := verification.NewOrchestrator(db.store, farm.client(t), verification.Config{
		CheckTimeout: 90 * time.Second,
		CacheTTL:     6 * time.Hour,
		Logger:       slog.New(slog.DiscardHandler),
	})

	// 1. StartOfferCheck queues cart_test check and submits to farm.
	started, err := orch.StartOfferCheck(db.ctx, verification.StartOfferCheckInput{
		OfferID:  offerID,
		Platform: farmclient.PlatformMobileWeb,
	})
	require.NoError(t, err)
	assert.Equal(t, verification.MethodCartTest, started.Method)
	assert.Equal(t, verification.StatusQueued, started.Status)
	assert.Equal(t, "yandex-lavka", started.MerchantSlug)
	assert.Equal(t, farmclient.PlatformMobileWeb, started.Platform)
	assert.Equal(t, farmclient.CustomerTypeNew, started.CustomerType)
	assert.False(t, started.Cached)
	assert.False(t, started.Coalesced)
	require.NotNil(t, started.FarmJobID)
	assert.Equal(t, int32(1), farm.submitCount.Load())

	// 2. Coalescing: second StartOfferCheck with same (offer, platform, customer_type) reuses active check.
	coalesced, err := orch.StartOfferCheck(db.ctx, verification.StartOfferCheckInput{
		OfferID:  offerID,
		Platform: farmclient.PlatformMobileWeb,
	})
	require.NoError(t, err)
	assert.Equal(t, started.ID, coalesced.ID)
	assert.True(t, coalesced.Coalesced)
	assert.False(t, coalesced.Cached)
	assert.Equal(t, int32(1), farm.submitCount.Load())

	// 3. Farm transitions queued -> running, SyncCheck mirrors state.
	runStart := time.Now().UTC().Add(-20 * time.Second).Truncate(time.Microsecond)
	farm.updateJob(*started.FarmJobID, func(job *farmclient.CheckStatusResponse) {
		job.Status = farmclient.JobStatusRunning
		job.StartedAt = &runStart
	})
	running, err := orch.GetCheck(db.ctx, started.ID, true)
	require.NoError(t, err)
	assert.Equal(t, verification.StatusRunning, running.Status)
	require.NotNil(t, running.StartedAt)

	// 4. Farm completes with outcome=applied -> updates promo_codes score, verification_method=cart_test, offer_history, public_offers.
	runFinish := time.Now().UTC().Add(-5 * time.Second).Truncate(time.Microsecond)
	farm.updateJob(*started.FarmJobID, func(job *farmclient.CheckStatusResponse) {
		outcome := farmclient.OutcomeApplied
		minor := int64(30000)
		cur := "RUB"
		note := "Корзина 1 650 ₽"
		job.Status = farmclient.JobStatusCompleted
		job.Outcome = &outcome
		job.DiscountMinor = &minor
		job.Currency = &cur
		job.AppliedConditionsNote = &note
		job.FinishedAt = &runFinish
	})

	applied, err := orch.SyncCheck(db.ctx, started.ID)
	require.NoError(t, err)
	assert.Equal(t, verification.StatusApplied, applied.Status)
	require.NotNil(t, applied.Discount)
	require.NotNil(t, applied.Discount.Minor)
	assert.Equal(t, int64(30000), *applied.Discount.Minor)
	require.NotNil(t, applied.ConditionsNote)
	assert.Equal(t, "Корзина 1 650 ₽", *applied.ConditionsNote)

	pubOffer, err := db.store.GetOffer(db.ctx, offerID)
	require.NoError(t, err)
	require.NotNil(t, pubOffer.Verification.Score)
	appliedScore := *pubOffer.Verification.Score
	assert.GreaterOrEqual(t, appliedScore, int32(80))
	require.NotNil(t, pubOffer.Verification.Method)
	assert.Equal(t, "cart_test", *pubOffer.Verification.Method)
	require.NotNil(t, pubOffer.Verification.CheckStatus)
	assert.Equal(t, "applied", *pubOffer.Verification.CheckStatus)
	require.NotNil(t, pubOffer.Verification.CheckContext)
	require.NotNil(t, pubOffer.Verification.CheckContext.Platform)
	assert.Equal(t, "web", *pubOffer.Verification.CheckContext.Platform, "mobile_web maps to public Platform enum web")
	require.NotNil(t, pubOffer.Verification.LastCheckedAt)
	appliedLastChecked := *pubOffer.Verification.LastCheckedAt

	var verifiedHistCount int
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM offer_history WHERE offer_id = $1 AND event_type = 'verified'`, offerID).Scan(&verifiedHistCount))
	assert.Equal(t, 1, verifiedHistCount)

	// 5. Idempotency: re-running SyncCheck does not duplicate offer_history or alter score.
	again, err := orch.SyncCheck(db.ctx, started.ID)
	require.NoError(t, err)
	assert.Equal(t, verification.StatusApplied, again.Status)
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM offer_history WHERE offer_id = $1 AND event_type = 'verified'`, offerID).Scan(&verifiedHistCount))
	assert.Equal(t, 1, verifiedHistCount)

	// 6. TTL cache hit when force_refresh=false.
	cached, err := orch.StartOfferCheck(db.ctx, verification.StartOfferCheckInput{
		OfferID:  offerID,
		Platform: farmclient.PlatformMobileWeb,
	})
	require.NoError(t, err)
	assert.Equal(t, started.ID, cached.ID)
	assert.True(t, cached.Cached)
	assert.False(t, cached.Coalesced)
	assert.Equal(t, int32(1), farm.submitCount.Load())

	// 7. force_refresh=true submits a new check; if farm returns inconclusive (captcha), offer score & applied check stay UNTOUCHED!
	forced, err := orch.StartOfferCheck(db.ctx, verification.StartOfferCheckInput{
		OfferID:      offerID,
		Platform:     farmclient.PlatformMobileWeb,
		ForceRefresh: true,
	})
	require.NoError(t, err)
	assert.NotEqual(t, started.ID, forced.ID)
	assert.False(t, forced.Cached)
	assert.Equal(t, int32(2), farm.submitCount.Load())

	incFinish := time.Now().UTC().Truncate(time.Microsecond)
	farm.updateJob(*forced.FarmJobID, func(job *farmclient.CheckStatusResponse) {
		outcome := farmclient.OutcomeInconclusive
		reason := farmclient.InconclusiveReasonCaptcha
		job.Status = farmclient.JobStatusCompleted
		job.Outcome = &outcome
		job.InconclusiveReason = &reason
		job.StartedAt = &incFinish
		job.FinishedAt = &incFinish
	})
	incRes, err := orch.SyncCheck(db.ctx, forced.ID)
	require.NoError(t, err)
	assert.Equal(t, verification.StatusInconclusive, incRes.Status)
	require.NotNil(t, incRes.InconclusiveReason)
	assert.Equal(t, farmclient.InconclusiveReasonCaptcha, *incRes.InconclusiveReason)

	// Verify inconclusive NEVER lowers score, NEVER replaces last_checked_at or applied status!
	afterInconclusive, err := db.store.GetOffer(db.ctx, offerID)
	require.NoError(t, err)
	require.NotNil(t, afterInconclusive.Verification.Score)
	assert.Equal(t, appliedScore, *afterInconclusive.Verification.Score)
	require.NotNil(t, afterInconclusive.Verification.CheckStatus)
	assert.Equal(t, "applied", *afterInconclusive.Verification.CheckStatus)
	require.NotNil(t, afterInconclusive.Verification.LastCheckedAt)
	assert.True(t, appliedLastChecked.Equal(*afterInconclusive.Verification.LastCheckedAt))
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM offer_history WHERE offer_id = $1 AND event_type = 'verified'`, offerID).Scan(&verifiedHistCount))
	assert.Equal(t, 1, verifiedHistCount)

	// 8. User feedback after cart_test preserves cart_test baseline via updated GetLatestDecisiveOfferCheck.
	now := time.Now().UTC()
	fbRes, err := db.store.UpsertOfferFeedback(db.ctx, catalog.SubmitFeedbackParams{
		OfferID:  offerID,
		NewGuest: &catalog.NewGuestSessionParams{TokenHash: testHash("cart-fb-guest"), Now: now, ExpiresAt: now.Add(time.Hour)},
		Input:    catalog.FeedbackInput{Verdict: catalog.FeedbackVerdictWorked},
	})
	require.NoError(t, err)
	assert.GreaterOrEqual(t, fbRes.Score, int32(85))
	afterFB, err := db.store.GetOffer(db.ctx, offerID)
	require.NoError(t, err)
	require.NotNil(t, afterFB.Verification.Method)
	assert.Equal(t, "cart_test", *afterFB.Verification.Method)

	// 9. Submit failure drains queued check so future requests can enqueue without coalescing onto a stuck row.
	farm.mu.Lock()
	farm.submitErr = http.StatusUnprocessableEntity
	farm.mu.Unlock()
	_, err = orch.StartOfferCheck(db.ctx, verification.StartOfferCheckInput{
		OfferID:      offerID,
		Platform:     farmclient.PlatformWeb,
		ForceRefresh: true,
	})
	require.ErrorIs(t, err, verification.ErrAdapterUnavailable)

	var activeCount int
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM promo_checks WHERE promo_code_id = $1 AND status IN ('queued', 'running')`, offerID).Scan(&activeCount))
	assert.Zero(t, activeCount)

	// 10. CancelCheck cancels a queued check on farm and transitions DB row to inconclusive (cancelled).
	farm.mu.Lock()
	farm.submitErr = 0
	farm.mu.Unlock()
	toCancel, err := orch.StartOfferCheck(db.ctx, verification.StartOfferCheckInput{
		OfferID:      offerID,
		Platform:     farmclient.PlatformWeb,
		ForceRefresh: true,
	})
	require.NoError(t, err)
	assert.Equal(t, verification.StatusQueued, toCancel.Status)

	cancelled, err := orch.CancelCheck(db.ctx, toCancel.ID)
	require.NoError(t, err)
	assert.Equal(t, verification.StatusInconclusive, cancelled.Status)
	require.NotNil(t, cancelled.InconclusiveReason)
	assert.Equal(t, farmclient.InconclusiveReasonCancelled, *cancelled.InconclusiveReason)
	assert.Equal(t, int32(1), farm.cancelCount.Load())

	// Second cancel returns ErrCheckNotCancellable.
	_, err = orch.CancelCheck(db.ctx, toCancel.ID)
	require.ErrorIs(t, err, verification.ErrCheckNotCancellable)

	// 11. Decisive rejected check lowers score and updates public_offers check_status='rejected'.
	rejCheck, err := orch.StartOfferCheck(db.ctx, verification.StartOfferCheckInput{
		OfferID:      offerID,
		Platform:     farmclient.PlatformWeb,
		ForceRefresh: true,
	})
	require.NoError(t, err)
	rejTime := time.Now().UTC().Truncate(time.Microsecond)
	farm.updateJob(*rejCheck.FarmJobID, func(job *farmclient.CheckStatusResponse) {
		outcome := farmclient.OutcomeRejected
		reason := farmclient.RejectReasonExpired
		raw := "Срок действия промокода истёк"
		job.Status = farmclient.JobStatusCompleted
		job.Outcome = &outcome
		job.RejectReason = &reason
		job.RawReason = &raw
		job.StartedAt = &rejTime
		job.FinishedAt = &rejTime
	})
	rejSynced, err := orch.SyncCheck(db.ctx, rejCheck.ID)
	require.NoError(t, err)
	assert.Equal(t, verification.StatusRejected, rejSynced.Status)
	require.NotNil(t, rejSynced.RejectReason)
	assert.Equal(t, farmclient.RejectReasonExpired, *rejSynced.RejectReason)

	afterReject, err := db.store.GetOffer(db.ctx, offerID)
	require.NoError(t, err)
	require.NotNil(t, afterReject.Verification.Score)
	assert.Less(t, *afterReject.Verification.Score, int32(40))
	require.NotNil(t, afterReject.Verification.CheckStatus)
	assert.Equal(t, "rejected", *afterReject.Verification.CheckStatus)
}

func TestVerificationOrchestratorConcurrentCoalesceAndIdempotencyWithPool(t *testing.T) {
	pool := openIsolatedAdminPool(t)
	store := NewCatalog(pool)
	farm := newMockFarmServer(t)

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	lavka, err := store.CreateAdminMerchant(ctx, catalog.CreateMerchantInput{
		Name:                "Яндекс Лавка",
		SiteURL:             "https://lavka.yandex.ru",
		Visible:             true,
		VerificationEnabled: true,
	})
	require.NoError(t, err)

	var offerID uuid.UUID
	require.NoError(t, pool.QueryRow(ctx, `
		INSERT INTO promo_codes (merchant_id, offer_type, title, code, category, publication_status, benefit_kind, terms_updated_at)
		VALUES ($1, 'promo_code', 'Test', 'CONC300', 'food', 'published', 'free_shipping', now() - interval '1 hour')
		RETURNING id
	`, lavka.ID).Scan(&offerID))

	orch := verification.NewOrchestrator(store, farm.client(t), verification.Config{
		CheckTimeout: 90 * time.Second,
		CacheTTL:     6 * time.Hour,
		Logger:       slog.New(slog.DiscardHandler),
	})

	// 4 concurrent StartOfferCheck calls must coalesce into exactly 1 farm submission.
	const workers = 4
	start := make(chan struct{})
	results := make([]verification.CheckOutcomeView, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Go(func() {
			<-start
			results[i], errs[i] = orch.StartOfferCheck(ctx, verification.StartOfferCheckInput{
				OfferID:      offerID,
				Platform:     farmclient.PlatformWeb,
				CustomerType: farmclient.CustomerTypeAll,
			})
		})
	}
	close(start)
	wg.Wait()

	var nonCoalesced, coalesced int
	checkID := uuid.Nil
	for i := range workers {
		require.NoError(t, errs[i])
		if checkID == uuid.Nil {
			checkID = results[i].ID
		}
		assert.Equal(t, checkID, results[i].ID)
		if results[i].Coalesced {
			coalesced++
		} else {
			nonCoalesced++
		}
	}
	assert.Equal(t, 1, nonCoalesced)
	assert.Equal(t, workers-1, coalesced)
	assert.Equal(t, int32(1), farm.submitCount.Load())

	// Concurrent SyncCheck on terminal job must finalize idempotently (exactly 1 offer_history verified row).
	rec, err := store.GetCheck(ctx, checkID)
	require.NoError(t, err)
	require.NotNil(t, rec.FarmJobID)

	ts := time.Now().UTC().Truncate(time.Microsecond)
	farm.updateJob(*rec.FarmJobID, func(job *farmclient.CheckStatusResponse) {
		outcome := farmclient.OutcomeApplied
		job.Status = farmclient.JobStatusCompleted
		job.Outcome = &outcome
		job.StartedAt = &ts
		job.FinishedAt = &ts
	})

	syncStart := make(chan struct{})
	syncErrs := make([]error, workers)
	var syncWG sync.WaitGroup
	for i := range workers {
		syncWG.Go(func() {
			<-syncStart
			_, syncErrs[i] = orch.SyncCheck(ctx, checkID)
		})
	}
	close(syncStart)
	syncWG.Wait()

	for i := range workers {
		require.NoError(t, syncErrs[i])
	}

	var histCount int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM offer_history WHERE offer_id = $1 AND event_type = 'verified'`, offerID).Scan(&histCount))
	assert.Equal(t, 1, histCount)
}

func TestVerificationOrchestratorCrowdVoteDoesNotOverrideDecisiveCartTestAndConflictMappingPostgres(t *testing.T) {
	db := openCatalogTest(t)
	farm := newMockFarmServer(t)

	lavka, err := db.store.CreateAdminMerchant(db.ctx, catalog.CreateMerchantInput{
		Name:                "Яндекс Лавка",
		SiteURL:             "https://lavka.yandex.ru",
		Visible:             true,
		VerificationEnabled: true,
	})
	require.NoError(t, err)

	offerID := db.offer(t, offerSeed{
		merchantID:   lavka.ID,
		offerType:    "promo_code",
		title:        "Скидка 300 ₽",
		code:         new("RACE300"),
		category:     "food",
		benefitKind:  "fixed",
		benefitValue: new("300"),
		currency:     new("RUB"),
		customerType: "all",
		lifecycle:    "active",
	})
	db.exec(t, `UPDATE promo_codes SET terms_updated_at = now() - interval '2 hours' WHERE id = $1`, offerID)

	orch := verification.NewOrchestrator(db.store, farm.client(t), verification.Config{
		CheckTimeout: 90 * time.Second,
		CacheTTL:     6 * time.Hour,
		Logger:       slog.New(slog.DiscardHandler),
	})

	// 1. Start cart_test check.
	started, err := orch.StartOfferCheck(db.ctx, verification.StartOfferCheckInput{
		OfferID:  offerID,
		Platform: farmclient.PlatformWeb,
	})
	require.NoError(t, err)
	require.NotNil(t, started.FarmJobID)

	// 2. While poll lags, a guest submits a positive crowd vote setting verification_method='crowd' and last_checked_at=now().
	now := time.Now().UTC()
	sess, err := db.store.CreateGuestSession(db.ctx, testHash("crowd-race-guest"), now, now.Add(24*time.Hour))
	require.NoError(t, err)
	_, err = db.store.UpsertOfferFeedback(db.ctx, catalog.SubmitFeedbackParams{
		OfferID:        offerID,
		GuestSessionID: &sess.ID,
		Input:          catalog.FeedbackInput{Verdict: catalog.FeedbackVerdictWorked},
	})
	require.NoError(t, err)

	// 3. Farm finished 10 seconds BEFORE the crowd vote with outcome=rejected.
	cartFinished := time.Now().UTC().Add(-10 * time.Second).Truncate(time.Microsecond)
	cartStarted := cartFinished.Add(-5 * time.Second)
	farm.updateJob(*started.FarmJobID, func(job *farmclient.CheckStatusResponse) {
		outcome := farmclient.OutcomeRejected
		reason := farmclient.RejectReasonExpired
		job.Status = farmclient.JobStatusCompleted
		job.Outcome = &outcome
		job.RejectReason = &reason
		job.StartedAt = &cartStarted
		job.FinishedAt = &cartFinished
	})

	synced, err := orch.SyncCheck(db.ctx, started.ID)
	require.NoError(t, err)
	assert.Equal(t, verification.StatusRejected, synced.Status)

	// Decisive rejected cart_test MUST supersede the newer crowd vote.
	var storedMethod *string
	var storedScore *int32
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT verification_method, verification_score FROM promo_codes WHERE id = $1`, offerID).Scan(&storedMethod, &storedScore))
	require.NotNil(t, storedMethod)
	assert.Equal(t, "cart_test", *storedMethod)
	require.NotNil(t, storedScore)
	assert.Less(t, *storedScore, int32(40), "rejected cart_test must supersede crowd baseline")

	pubOffer, err := db.store.GetOffer(db.ctx, offerID)
	require.NoError(t, err)
	require.NotNil(t, pubOffer.Verification.Method)
	assert.Equal(t, "cart_test", *pubOffer.Verification.Method)
	require.NotNil(t, pubOffer.Verification.CheckStatus)
	assert.Equal(t, "rejected", *pubOffer.Verification.CheckStatus)

	// 4. Same invariant for applied cart_test superseding a newer negative crowd vote.
	appliedOfferID := db.offer(t, offerSeed{
		merchantID:   lavka.ID,
		offerType:    "promo_code",
		title:        "Скидка 250 ₽",
		code:         new("RACE250"),
		category:     "food",
		benefitKind:  "fixed",
		benefitValue: new("250"),
		currency:     new("RUB"),
		customerType: "all",
		lifecycle:    "active",
	})
	db.exec(t, `UPDATE promo_codes SET terms_updated_at = now() - interval '2 hours' WHERE id = $1`, appliedOfferID)

	appliedStarted, err := orch.StartOfferCheck(db.ctx, verification.StartOfferCheckInput{
		OfferID:  appliedOfferID,
		Platform: farmclient.PlatformWeb,
	})
	require.NoError(t, err)
	require.NotNil(t, appliedStarted.FarmJobID)

	failReason := catalog.FailReasonMinOrder
	_, err = db.store.UpsertOfferFeedback(db.ctx, catalog.SubmitFeedbackParams{
		OfferID:        appliedOfferID,
		GuestSessionID: &sess.ID,
		Input:          catalog.FeedbackInput{Verdict: catalog.FeedbackVerdictFailed, Reason: &failReason},
	})
	require.NoError(t, err)

	farm.updateJob(*appliedStarted.FarmJobID, func(job *farmclient.CheckStatusResponse) {
		outcome := farmclient.OutcomeApplied
		job.Status = farmclient.JobStatusCompleted
		job.Outcome = &outcome
		job.StartedAt = &cartStarted
		job.FinishedAt = &cartFinished
	})
	appliedSynced, err := orch.SyncCheck(db.ctx, appliedStarted.ID)
	require.NoError(t, err)
	assert.Equal(t, verification.StatusApplied, appliedSynced.Status)

	var appliedMethod *string
	var appliedScore *int32
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT verification_method, verification_score FROM promo_codes WHERE id = $1`, appliedOfferID).Scan(&appliedMethod, &appliedScore))
	require.NotNil(t, appliedMethod)
	assert.Equal(t, "cart_test", *appliedMethod)
	require.NotNil(t, appliedScore)
	assert.GreaterOrEqual(t, *appliedScore, int32(70), "applied cart_test must supersede crowd baseline")

	// 5. Duplicate farm_job_id constraint violation maps to verification.ErrConflict (not ErrInvalidInput).
	second, err := db.store.ReserveOrReuseOfferCheck(db.ctx, verification.ReserveCheckParams{
		OfferID:        offerID,
		MerchantSlug:   "yandex-lavka",
		Platform:       farmclient.PlatformWeb,
		CustomerType:   farmclient.CustomerTypeAll,
		Region:         verification.DefaultRegion,
		Priority:       farmclient.PriorityAdmin,
		ForceRefresh:   true,
		CacheTTL:       6 * time.Hour,
		Now:            time.Now().UTC(),
		NewCheckID:     uuid.New(),
		IdempotencyKey: "check-" + uuid.NewString(),
	})
	require.NoError(t, err)
	_, err = db.store.AttachFarmJobID(db.ctx, second.Record.ID, *started.FarmJobID, time.Now().UTC())
	require.ErrorIs(t, err, verification.ErrConflict)
	assert.NotErrorIs(t, err, verification.ErrInvalidInput)
}
