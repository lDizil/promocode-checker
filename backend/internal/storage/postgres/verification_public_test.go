package postgres

import (
	"context"
	"log/slog"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/farmclient"
	"github.com/lDizil/promocode-checker/backend/internal/verification"
)

func TestPublicCheckLifecycleCheckOnlyCatalogReuseAndLimitsPostgres(t *testing.T) {
	db := openCatalogTest(t)
	farm := newMockFarmServer(t)

	lavka, err := db.store.CreateAdminMerchant(db.ctx, catalog.CreateMerchantInput{
		Name:                "Яндекс Лавка",
		SiteURL:             "https://lavka.yandex.ru",
		Visible:             true,
		VerificationEnabled: true,
	})
	require.NoError(t, err)

	kuper, err := db.store.CreateAdminMerchant(db.ctx, catalog.CreateMerchantInput{
		Name:                "Купер",
		SiteURL:             "https://kuper.ru",
		Visible:             false, // hidden!
		VerificationEnabled: true,
	})
	require.NoError(t, err)

	publishedID := db.offer(t, offerSeed{
		merchantID:   lavka.ID,
		offerType:    "promo_code",
		title:        "Скидка 300 ₽",
		code:         new("LAVKA300"),
		category:     "food",
		benefitKind:  "fixed",
		benefitValue: new("300"),
		currency:     new("RUB"),
		customerType: "all",
		lifecycle:    "active",
	})
	db.exec(t, `UPDATE promo_codes SET terms_updated_at = now() - interval '1 hour' WHERE id = $1`, publishedID)

	// Seed a personal promo code row in DB to verify ADR-02 DB rejection.
	db.exec(t, `
		INSERT INTO promo_codes (merchant_id, offer_type, code, is_personal, is_one_time, publication_status)
		VALUES ($1, 'promo_code', 'SECRET100', true, false, 'check_only')
	`, lavka.ID)

	orch := verification.NewOrchestrator(db.store, farm.client(t), verification.Config{
		CheckTimeout: 90 * time.Second,
		CacheTTL:     6 * time.Hour,
		Logger:       slog.New(slog.DiscardHandler),
	})

	// 1. ListPublicCheckMerchants returns only visible lavka (kuper is hidden).
	merchants, err := orch.ListPublicCheckMerchants(db.ctx)
	require.NoError(t, err)
	assert.True(t, merchants.Enabled)
	require.Len(t, merchants.Items, 1)
	assert.Equal(t, lavka.ID, merchants.Items[0].ID)
	assert.True(t, merchants.Items[0].Available)

	// Hidden merchant rejected with ErrNotFound.
	_, err = orch.StartPublicCheck(db.ctx, verification.StartPublicCheckInput{
		MerchantID: kuper.ID,
		Code:       "KUPER100",
	})
	require.ErrorIs(t, err, verification.ErrNotFound)

	// Personal code row in DB rejected with ErrPersonalCodeForbidden.
	_, err = orch.StartPublicCheck(db.ctx, verification.StartPublicCheckInput{
		MerchantID: lavka.ID,
		Code:       "secret100",
	})
	require.ErrorIs(t, err, verification.ErrPersonalCodeForbidden)

	// 2. Unknown code creates check_only row + lazy guest session and NEVER appears in public_offers / public_promo_codes.
	now := time.Now().UTC()
	var authCalls int
	var lastNeedsFarm, lastNeedsGuest bool
	newCheck, err := orch.StartPublicCheck(db.ctx, verification.StartPublicCheckInput{
		MerchantID: lavka.ID,
		Code:       "CHECKONLY50",
		Platform:   farmclient.PlatformMobileWeb,
		NewGuestSession: &verification.NewGuestSessionParams{
			TokenHash: testHash("pub-check-guest-1"),
			Now:       now,
			ExpiresAt: now.Add(24 * time.Hour),
		},
		AuthorizeNewCheck: func(_ context.Context, needsFarmSubmit, needsNewGuest bool) error {
			authCalls++
			lastNeedsFarm = needsFarmSubmit
			lastNeedsGuest = needsNewGuest
			return nil
		},
	})
	require.NoError(t, err)
	assert.Equal(t, 1, authCalls)
	assert.True(t, lastNeedsFarm)
	assert.True(t, lastNeedsGuest)
	assert.Equal(t, verification.StatusQueued, newCheck.Status)
	assert.False(t, newCheck.IsInCatalog)
	assert.Nil(t, newCheck.OfferID)
	require.NotNil(t, newCheck.CreatedGuestSessionID)
	guestID := *newCheck.CreatedGuestSessionID

	var pubOfferCount, pubPromoCount int
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM public_offers WHERE upper(code) = 'CHECKONLY50'`).Scan(&pubOfferCount))
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM public_promo_codes WHERE upper(code) = 'CHECKONLY50'`).Scan(&pubPromoCount))
	assert.Zero(t, pubOfferCount, "check_only code must NEVER appear in public_offers")
	assert.Zero(t, pubPromoCount, "check_only code must NEVER appear in public_promo_codes")

	// Verify promo_checks.guest_session_id is linked.
	var storedGuestID *uuid.UUID
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT guest_session_id FROM promo_checks WHERE id = $1`, newCheck.ID).Scan(&storedGuestID))
	require.NotNil(t, storedGuestID)
	assert.Equal(t, guestID, *storedGuestID)

	// 3. Coalescing onto active check does NOT charge global farm quota (needsFarmSubmit == false).
	authCalls = 0
	coalesced, err := orch.StartPublicCheck(db.ctx, verification.StartPublicCheckInput{
		MerchantID:     lavka.ID,
		Code:           "checkonly50",
		Platform:       farmclient.PlatformMobileWeb,
		GuestSessionID: &guestID,
		AuthorizeNewCheck: func(_ context.Context, needsFarmSubmit, needsNewGuest bool) error {
			authCalls++
			lastNeedsFarm = needsFarmSubmit
			lastNeedsGuest = needsNewGuest
			return nil
		},
	})
	require.NoError(t, err)
	assert.Equal(t, newCheck.ID, coalesced.ID)
	assert.True(t, coalesced.Coalesced)
	assert.Zero(t, authCalls, "coalesced check for existing guest must not charge farm or guest_create quotas")

	// 4. Existing published offer reused with is_in_catalog=true and offer_id set (2nd active check for same guest).
	pubCheck, err := orch.StartPublicCheck(db.ctx, verification.StartPublicCheckInput{
		MerchantID:     lavka.ID,
		Code:           "lavka300",
		Platform:       farmclient.PlatformWeb,
		GuestSessionID: &guestID,
	})
	require.NoError(t, err)
	assert.True(t, pubCheck.IsInCatalog)
	require.NotNil(t, pubCheck.OfferID)
	assert.Equal(t, publishedID, *pubCheck.OfferID)

	// 5. Max 2 active checks per guest_session_id blocks a 3rd distinct code with ActiveCheckLimitError(guest).
	_, err = orch.StartPublicCheck(db.ctx, verification.StartPublicCheckInput{
		MerchantID:     lavka.ID,
		Code:           "THIRDACTIVE",
		Platform:       farmclient.PlatformWeb,
		GuestSessionID: &guestID,
	})
	var limitErr *verification.ActiveCheckLimitError
	require.ErrorAs(t, err, &limitErr)
	assert.Equal(t, verification.ActiveCheckLimitScopeGuest, limitErr.Scope)
	assert.Equal(t, verification.MaxGuestActiveChecks, limitErr.Limit)

	// 6. GetPublicCheck reads from Core DB; hiding merchant makes it return ErrNotFound.
	loaded, err := orch.GetPublicCheck(db.ctx, pubCheck.ID)
	require.NoError(t, err)
	assert.Equal(t, pubCheck.ID, loaded.ID)
	assert.True(t, loaded.IsInCatalog)
	require.NotNil(t, loaded.OfferID)
	assert.Equal(t, publishedID, *loaded.OfferID)

	_, err = db.store.SetMerchantVisibility(db.ctx, lavka.ID, false)
	require.NoError(t, err)
	_, err = orch.GetPublicCheck(db.ctx, pubCheck.ID)
	require.ErrorIs(t, err, verification.ErrNotFound)
}

func TestPublicCheckConcurrentCheckOnlyCoalesceWithPool(t *testing.T) {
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

	orch := verification.NewOrchestrator(store, farm.client(t), verification.Config{
		CheckTimeout: 90 * time.Second,
		CacheTTL:     6 * time.Hour,
		Logger:       slog.New(slog.DiscardHandler),
	})

	const workers = 4
	start := make(chan struct{})
	results := make([]verification.PublicCheckView, workers)
	errs := make([]error, workers)
	now := time.Now().UTC()

	var wg sync.WaitGroup
	for i := range workers {
		wg.Go(func() {
			<-start
			results[i], errs[i] = orch.StartPublicCheck(ctx, verification.StartPublicCheckInput{
				MerchantID: lavka.ID,
				Code:       "CONCNEW77",
				Platform:   farmclient.PlatformWeb,
				NewGuestSession: &verification.NewGuestSessionParams{
					TokenHash: testHash("conc-pub-" + strconv.Itoa(i)),
					Now:       now,
					ExpiresAt: now.Add(time.Hour),
				},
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

	var checkOnlyRows int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM promo_codes WHERE merchant_id = $1 AND code = 'CONCNEW77'`, lavka.ID).Scan(&checkOnlyRows))
	assert.Equal(t, 1, checkOnlyRows, "concurrent public checks must create exactly one check_only offer row")
}

func TestCatalogRecheckSchedulerPostgres(t *testing.T) {
	db := openCatalogTest(t)
	farm := newMockFarmServer(t)

	lavka, err := db.store.CreateAdminMerchant(db.ctx, catalog.CreateMerchantInput{
		Name:                "Яндекс Лавка",
		SiteURL:             "https://lavka.yandex.ru",
		Visible:             true,
		VerificationEnabled: true,
	})
	require.NoError(t, err)

	kuper, err := db.store.CreateAdminMerchant(db.ctx, catalog.CreateMerchantInput{
		Name:                "Купер",
		SiteURL:             "https://kuper.ru",
		Visible:             true,
		VerificationEnabled: true,
	})
	require.NoError(t, err)

	// 1. Never checked (last_checked_at IS NULL), high score -> highest priority.
	nullOfferID := db.offer(t, offerSeed{
		merchantID: lavka.ID, offerType: "promo_code", title: "Never checked", code: new("NULL100"),
		category: "food", benefitKind: "percent", benefitValue: new("10"), customerType: "all", lifecycle: "active",
	})
	// 2. Stale (>24h ago) -> due for recheck.
	staleOfferID := db.offer(t, offerSeed{
		merchantID: lavka.ID, offerType: "promo_code", title: "Stale offer", code: new("STALE200"),
		category: "food", benefitKind: "percent", benefitValue: new("15"), customerType: "new", lifecycle: "active",
	})
	db.exec(t, `UPDATE promo_codes SET last_checked_at = now() - interval '30 hours', verification_method = 'cart_test', terms_updated_at = now() - interval '48 hours' WHERE id = $1`, staleOfferID)

	// 3. Fresh (<24h ago) cart_test -> MUST be skipped.
	freshOfferID := db.offer(t, offerSeed{
		merchantID: lavka.ID, offerType: "promo_code", title: "Fresh offer", code: new("FRESH300"),
		category: "food", benefitKind: "percent", benefitValue: new("20"), customerType: "all", lifecycle: "active",
	})
	db.exec(t, `UPDATE promo_codes SET last_checked_at = now() - interval '2 hours', verification_method = 'cart_test', terms_updated_at = now() - interval '48 hours' WHERE id = $1`, freshOfferID)

	// 4. Crowd-only checked 1h ago without fresh cart_test -> due for recheck!
	crowdOfferID := db.offer(t, offerSeed{
		merchantID: lavka.ID, offerType: "promo_code", title: "Crowd only", code: new("CROWD400"),
		category: "food", benefitKind: "percent", benefitValue: new("5"), customerType: "all", lifecycle: "active",
	})
	db.exec(t, `UPDATE promo_codes SET last_checked_at = now() - interval '1 hour', verification_method = 'crowd', terms_updated_at = now() - interval '48 hours' WHERE id = $1`, crowdOfferID)

	// 5. Offer on unavailable merchant (kuper not in farm capabilities) -> MUST be skipped.
	_ = db.offer(t, offerSeed{
		merchantID: kuper.ID, offerType: "promo_code", title: "Kuper unavailable", code: new("KUPER500"),
		category: "food", benefitKind: "percent", benefitValue: new("10"), customerType: "all", lifecycle: "active",
	})

	// 6. check_only offer -> MUST be skipped (scheduler only rechecks published catalog offers).
	db.exec(t, `INSERT INTO promo_codes (merchant_id, offer_type, code, publication_status) VALUES ($1, 'promo_code', 'ONLYCHK', 'check_only')`, lavka.ID)

	// 7. Personal offer -> MUST be skipped.
	db.exec(t, `INSERT INTO promo_codes (merchant_id, offer_type, code, is_personal, publication_status) VALUES ($1, 'promo_code', 'PERS99', true, 'check_only')`, lavka.ID)

	// 8. Expired offer -> MUST be skipped.
	expOfferID := db.offer(t, offerSeed{
		merchantID: lavka.ID, offerType: "promo_code", title: "Expired", code: new("EXP600"),
		category: "food", benefitKind: "percent", benefitValue: new("10"), customerType: "all", lifecycle: "active",
	})
	db.exec(t, `UPDATE promo_codes SET valid_until = now() - interval '1 hour' WHERE id = $1`, expOfferID)

	orch := verification.NewOrchestrator(db.store, farm.client(t), verification.Config{
		CheckTimeout: 90 * time.Second,
		CacheTTL:     6 * time.Hour,
		Logger:       slog.New(slog.DiscardHandler),
	})
	// Limit batchSize to 2 first to verify ordering & batch cap!
	sched := verification.NewRecheckScheduler(orch, verification.RecheckConfig{
		FreshnessTTL:    24 * time.Hour,
		BatchSize:       2,
		MaxActiveGlobal: 10,
		Logger:          slog.New(slog.DiscardHandler),
	})

	stats1, err := sched.RunRecheckCycle(db.ctx)
	require.NoError(t, err)
	assert.Equal(t, verification.RecheckCycleStats{Checked: 2}, stats1)
	assert.Equal(t, int32(2), farm.submitCount.Load())

	// Second cycle picks up remaining 1 due offer (crowdOfferID) and ignores the 2 already-queued offers & fresh/expired/unavailable ones!
	stats2, err := sched.RunRecheckCycle(db.ctx)
	require.NoError(t, err)
	assert.Equal(t, verification.RecheckCycleStats{Checked: 1}, stats2)
	assert.Equal(t, int32(3), farm.submitCount.Load())

	// Third cycle finds nothing left to queue.
	stats3, err := sched.RunRecheckCycle(db.ctx)
	require.NoError(t, err)
	assert.Equal(t, verification.RecheckCycleStats{}, stats3)

	// Verify all 3 queued checks have priority='scheduled' and belong to expected offers.
	rows, err := db.tx.Query(db.ctx, `SELECT promo_code_id, priority FROM promo_checks ORDER BY created_at ASC`)
	require.NoError(t, err)
	defer rows.Close()
	var checkedIDs []uuid.UUID
	for rows.Next() {
		var offerID uuid.UUID
		var priority string
		require.NoError(t, rows.Scan(&offerID, &priority))
		assert.Equal(t, farmclient.PriorityScheduled, priority)
		checkedIDs = append(checkedIDs, offerID)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []uuid.UUID{nullOfferID, staleOfferID, crowdOfferID}, checkedIDs)
}

func TestPublicCheckVisibilityGuardsAndAbandonedDrainPostgres(t *testing.T) {
	db := openCatalogTest(t)
	farm := newMockFarmServer(t)

	lavka, err := db.store.CreateAdminMerchant(db.ctx, catalog.CreateMerchantInput{
		Name:                "Яндекс Лавка",
		SiteURL:             "https://lavka.yandex.ru",
		Visible:             true,
		VerificationEnabled: true,
	})
	require.NoError(t, err)

	// Seed offers: pending, rejected, hidden published, visible published (for manual check).
	var pendingID, rejectedID uuid.UUID
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		INSERT INTO promo_codes (merchant_id, offer_type, code, publication_status)
		VALUES ($1, 'promo_code', 'PEND10', 'pending') RETURNING id
	`, lavka.ID).Scan(&pendingID))
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		INSERT INTO promo_codes (merchant_id, offer_type, code, publication_status)
		VALUES ($1, 'promo_code', 'REJ10', 'rejected') RETURNING id
	`, lavka.ID).Scan(&rejectedID))

	hiddenPubID := db.offer(t, offerSeed{
		merchantID: lavka.ID, offerType: "promo_code", title: "Hidden published", code: new("HIDPUB10"),
		category: "food", benefitKind: "percent", benefitValue: new("10"), customerType: "all", lifecycle: "active",
	})
	db.exec(t, `INSERT INTO feature_flags (scope, scope_id, flag, enabled) VALUES ('promo_code', $1, 'visible', false)`, hiddenPubID)

	visiblePubID := db.offer(t, offerSeed{
		merchantID: lavka.ID, offerType: "promo_code", title: "Visible published", code: new("VISPUB10"),
		category: "food", benefitKind: "percent", benefitValue: new("10"), customerType: "all", lifecycle: "active",
	})

	insertCheck := func(offerID uuid.UUID, method, status string) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		require.NoError(t, db.tx.QueryRow(db.ctx, `
			INSERT INTO promo_checks (
				promo_code_id, method, status, result,
				merchant_slug, requested_platform, requested_customer_type, region,
				started_at, finished_at
			)
			VALUES ($1, $2, $3, '{"context":{"platform":"web","customer_type":"all"}}'::jsonb, 'yandex-lavka', 'web', 'all', 'RU-MOW', now(), now())
			RETURNING id
		`, offerID, method, status).Scan(&id))
		return id
	}

	pendingCheckID := insertCheck(pendingID, "cart_test", "applied")
	rejectedCheckID := insertCheck(rejectedID, "cart_test", "applied")
	hiddenCheckID := insertCheck(hiddenPubID, "cart_test", "applied")
	manualCheckID := insertCheck(visiblePubID, "manual", "applied")

	for name, id := range map[string]uuid.UUID{
		"pending_offer":          pendingCheckID,
		"rejected_offer":         rejectedCheckID,
		"hidden_published_offer": hiddenCheckID,
		"manual_check":           manualCheckID,
	} {
		_, getErr := db.store.GetPublicCheck(db.ctx, id)
		require.ErrorIs(t, getErr, verification.ErrNotFound, "case %s must return ErrNotFound", name)
	}

	// Abandoned unattached check (farm_job_id IS NULL, created >60s ago) blocks guest active slot & coalescing
	// until SyncActiveChecks drains it to inconclusive (farm_submit_abandoned).
	now := time.Now().UTC()
	sess, err := db.store.CreateGuestSession(db.ctx, testHash("abandoned-guest"), now, now.Add(time.Hour))
	require.NoError(t, err)

	orch := verification.NewOrchestrator(db.store, farm.client(t), verification.Config{
		CheckTimeout: 90 * time.Second,
		CacheTTL:     6 * time.Hour,
		Logger:       slog.New(slog.DiscardHandler),
	})

	// 1st active check via orchestrator (attached to farm job).
	_, err = orch.StartPublicCheck(db.ctx, verification.StartPublicCheckInput{
		MerchantID:     lavka.ID,
		Code:           "ALIVE10",
		Platform:       farmclient.PlatformWeb,
		GuestSessionID: &sess.ID,
	})
	require.NoError(t, err)

	// 2nd active check is a crashed/abandoned unattached row (farm_job_id IS NULL, 2 minutes old).
	var abandonedOfferID, abandonedCheckID uuid.UUID
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		INSERT INTO promo_codes (merchant_id, offer_type, code, publication_status)
		VALUES ($1, 'promo_code', 'STUCK10', 'check_only') RETURNING id
	`, lavka.ID).Scan(&abandonedOfferID))
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		INSERT INTO promo_checks (
			promo_code_id, guest_session_id, method, status, farm_job_id,
			merchant_slug, requested_platform, requested_customer_type, region, created_at, updated_at
		)
		VALUES ($1, $2, 'cart_test', 'queued', NULL, 'yandex-lavka', 'web', 'all', 'RU-MOW', $3, $3)
		RETURNING id
	`, abandonedOfferID, sess.ID, now.Add(-2*time.Minute)).Scan(&abandonedCheckID))

	// Guest now has 2 active checks -> 3rd distinct check is blocked by active cap.
	_, err = orch.StartPublicCheck(db.ctx, verification.StartPublicCheckInput{
		MerchantID:     lavka.ID,
		Code:           "BLOCKED10",
		Platform:       farmclient.PlatformWeb,
		GuestSessionID: &sess.ID,
	})
	var limitErr *verification.ActiveCheckLimitError
	require.ErrorAs(t, err, &limitErr)
	assert.Equal(t, verification.ActiveCheckLimitScopeGuest, limitErr.Scope)

	// SyncActiveChecks drains abandoned unattached check!
	syncStats, err := orch.SyncActiveChecks(db.ctx, 10)
	require.NoError(t, err)
	assert.Equal(t, int64(1), syncStats.Abandoned)

	var abandonedStatus, reasonCode string
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		SELECT status, COALESCE(result->>'reason_code', '') FROM promo_checks WHERE id = $1
	`, abandonedCheckID).Scan(&abandonedStatus, &reasonCode))
	assert.Equal(t, verification.StatusInconclusive, abandonedStatus)
	assert.Equal(t, "farm_submit_abandoned", reasonCode)

	// Guest slot is now free AND coalescing on STUCK10 is unblocked (creates a fresh queued check).
	unblocked, err := orch.StartPublicCheck(db.ctx, verification.StartPublicCheckInput{
		MerchantID:     lavka.ID,
		Code:           "STUCK10",
		Platform:       farmclient.PlatformWeb,
		GuestSessionID: &sess.ID,
	})
	require.NoError(t, err)
	assert.False(t, unblocked.Coalesced)
	assert.NotEqual(t, abandonedCheckID, unblocked.ID)
	assert.Equal(t, verification.StatusQueued, unblocked.Status)
}

func TestPublicCheckDailyQuotaPersistencePostgres(t *testing.T) {
	db := openCatalogTest(t)
	farm := newMockFarmServer(t)

	lavka, err := db.store.CreateAdminMerchant(db.ctx, catalog.CreateMerchantInput{
		Name:                "Яндекс Лавка",
		SiteURL:             "https://lavka.yandex.ru",
		Visible:             true,
		VerificationEnabled: true,
	})
	require.NoError(t, err)

	now := time.Now().UTC()
	sess, err := db.store.CreateGuestSession(db.ctx, testHash("daily-quota-guest"), now, now.Add(48*time.Hour))
	require.NoError(t, err)

	// Insert 1 old check (>24h ago, must NOT count) and 15 checks within 24h (all completed, 0 active).
	var dummyOfferID uuid.UUID
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		INSERT INTO promo_codes (merchant_id, offer_type, code, publication_status)
		VALUES ($1, 'promo_code', 'HISTBASE', 'check_only') RETURNING id
	`, lavka.ID).Scan(&dummyOfferID))

	db.exec(t, `
		INSERT INTO promo_checks (promo_code_id, guest_session_id, method, status, result, created_at, finished_at, updated_at)
		VALUES ($1, $2, 'cart_test', 'inconclusive', '{"context":{"platform":"web","customer_type":"all"},"inconclusive_reason":"timeout"}'::jsonb, $3, $3, $3)
	`, dummyOfferID, sess.ID, now.Add(-25*time.Hour))

	oldestRecent := now.Add(-2 * time.Hour)
	for i := range int(verification.MaxDailyGuestChecks) {
		ts := oldestRecent.Add(time.Duration(i) * time.Minute)
		db.exec(t, `
			INSERT INTO promo_checks (promo_code_id, guest_session_id, method, status, result, created_at, finished_at, updated_at)
			VALUES ($1, $2, 'cart_test', 'inconclusive', '{"context":{"platform":"web","customer_type":"all"},"inconclusive_reason":"timeout"}'::jsonb, $3, $3, $3)
		`, dummyOfferID, sess.ID, ts)
	}

	orch := verification.NewOrchestrator(db.store, farm.client(t), verification.Config{
		CheckTimeout: 90 * time.Second,
		CacheTTL:     6 * time.Hour,
		Now:          func() time.Time { return now },
		Logger:       slog.New(slog.DiscardHandler),
	})

	_, err = orch.StartPublicCheck(db.ctx, verification.StartPublicCheckInput{
		MerchantID:     lavka.ID,
		Code:           "DAILY16TH",
		Platform:       farmclient.PlatformWeb,
		GuestSessionID: &sess.ID,
	})
	var limitErr *verification.ActiveCheckLimitError
	require.ErrorAs(t, err, &limitErr)
	assert.Equal(t, verification.ActiveCheckLimitScopeDaily, limitErr.Scope)
	assert.Equal(t, verification.MaxDailyGuestChecks, limitErr.Limit)
	assert.GreaterOrEqual(t, limitErr.RetryAfter, 21*time.Hour)
	assert.LessOrEqual(t, limitErr.RetryAfter, 22*time.Hour+time.Minute)
	assert.Zero(t, farm.submitCount.Load())
}

func TestCatalogRecheckSchedulerNoStarvationOnAppOnlyOffersPostgres(t *testing.T) {
	db := openCatalogTest(t)
	farm := newMockFarmServer(t)

	lavka, err := db.store.CreateAdminMerchant(db.ctx, catalog.CreateMerchantInput{
		Name:                "Яндекс Лавка",
		SiteURL:             "https://lavka.yandex.ru",
		Visible:             true,
		VerificationEnabled: true,
	})
	require.NoError(t, err)

	// Seed 5 app-only published offers with last_checked_at IS NULL (highest ORDER BY priority if unfiltered!).
	for i := range 5 {
		appID := db.offer(t, offerSeed{
			merchantID: lavka.ID, offerType: "promo_code", title: "App only " + strconv.Itoa(i), code: new("APPONLY" + strconv.Itoa(i)),
			category: "food", benefitKind: "percent", benefitValue: new("10"), customerType: "all", lifecycle: "active",
		})
		db.exec(t, `UPDATE promo_codes SET platform = 'app', last_checked_at = NULL WHERE id = $1`, appID)
	}

	// Seed 2 stale web published offers (last_checked_at > 24h ago).
	web1 := db.offer(t, offerSeed{
		merchantID: lavka.ID, offerType: "promo_code", title: "Stale web 1", code: new("WEBSTALE1"),
		category: "food", benefitKind: "percent", benefitValue: new("10"), customerType: "all", lifecycle: "active",
	})
	web2 := db.offer(t, offerSeed{
		merchantID: lavka.ID, offerType: "promo_code", title: "Stale web 2", code: new("WEBSTALE2"),
		category: "food", benefitKind: "percent", benefitValue: new("15"), customerType: "new", lifecycle: "active",
	})
	db.exec(t, `UPDATE promo_codes SET platform = 'web', last_checked_at = now() - interval '30 hours', terms_updated_at = now() - interval '48 hours' WHERE id IN ($1, $2)`, web1, web2)

	orch := verification.NewOrchestrator(db.store, farm.client(t), verification.Config{
		CheckTimeout: 90 * time.Second,
		CacheTTL:     6 * time.Hour,
		Logger:       slog.New(slog.DiscardHandler),
	})
	sched := verification.NewRecheckScheduler(orch, verification.RecheckConfig{
		FreshnessTTL:    24 * time.Hour,
		BatchSize:       2, // Strictly smaller than the 5 app-only offers!
		MaxActiveGlobal: 10,
		Logger:          slog.New(slog.DiscardHandler),
	})

	// Both stale web offers MUST be picked up on the very first cycle with zero starvation!
	stats, err := sched.RunRecheckCycle(db.ctx)
	require.NoError(t, err)
	assert.Equal(t, verification.RecheckCycleStats{Checked: 2}, stats)
	assert.Equal(t, int32(2), farm.submitCount.Load())
}
