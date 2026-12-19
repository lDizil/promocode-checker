package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
)

func TestFindDuplicateOfferPostgres(t *testing.T) {
	db := openCatalogTest(t)

	visibleShop := db.merchant(t, "Ozon Test")
	hiddenShop := db.merchant(t, "Hidden Shop")
	db.flag(t, "merchant", &hiddenShop, "visible", false)
	archivedShop := db.merchant(t, "Archived Shop")
	_, err := db.store.ArchiveMerchant(db.ctx, archivedShop)
	require.NoError(t, err)

	lowScore := db.promo(t, visibleShop, "SAVE10", "electronics", catalog.PublicationStatusPublished)
	highScore := db.promo(t, visibleShop, "SAVE10", "electronics", catalog.PublicationStatusPublished)
	pendingPromo := db.promo(t, visibleShop, "PEND10", "electronics", catalog.PublicationStatusPending)
	personalPromo := db.promo(t, visibleShop, "PRIV10", "electronics", catalog.PublicationStatusCheckOnly)
	expiredPromo := db.promo(t, visibleShop, "OLD10", "electronics", catalog.PublicationStatusPublished)
	hiddenShopPromo := db.promo(t, hiddenShop, "HID10", "electronics", catalog.PublicationStatusPublished)
	archivedShopPromo := db.promo(t, archivedShop, "ARC10", "electronics", catalog.PublicationStatusPublished)

	_ = pendingPromo
	db.exec(t, `UPDATE promo_codes SET is_personal = true WHERE id = $1`, personalPromo)
	db.exec(t, `UPDATE promo_codes SET valid_until = now() - interval '1 day' WHERE id = $1`, expiredPromo)
	db.exec(t, `UPDATE promo_codes SET verification_score = 40, last_checked_at = now() - interval '2 hours' WHERE id = $1`, lowScore)
	db.exec(t, `UPDATE promo_codes SET verification_score = 95, last_checked_at = now() - interval '1 hour' WHERE id = $1`, highScore)

	// Match by merchant UUID and case-insensitive code picks highest verification_score.
	res, err := db.store.FindDuplicateOffer(db.ctx, catalog.DuplicateOfferQuery{
		MerchantID: &visibleShop,
		Code:       "save10",
	})
	require.NoError(t, err)
	require.NotNil(t, res.Duplicate)
	assert.Equal(t, highScore, res.Duplicate.ID)
	assert.Equal(t, visibleShop.String(), res.Duplicate.MerchantSlug)
	assert.Equal(t, "SAVE10", res.Duplicate.Code)
	require.NotNil(t, res.Duplicate.LastCheckedAt)

	// Match by merchant name (case-insensitive).
	resByName, err := db.store.FindDuplicateOffer(db.ctx, catalog.DuplicateOfferQuery{
		MerchantName: "ozon test",
		Code:         "SAVE10",
	})
	require.NoError(t, err)
	require.NotNil(t, resByName.Duplicate)
	assert.Equal(t, highScore, resByName.Duplicate.ID)

	// Non-public, hidden, archived, personal, and expired offers do not leak as duplicates.
	for _, tc := range []struct {
		name       string
		merchantID *uuid.UUID
		merchant   string
		code       string
	}{
		{name: "pending promo", merchantID: &visibleShop, code: "PEND10"},
		{name: "personal promo", merchantID: &visibleShop, code: "PRIV10"},
		{name: "expired promo", merchantID: &visibleShop, code: "OLD10"},
		{name: "hidden merchant", merchantID: &hiddenShop, code: "HID10"},
		{name: "archived merchant", merchantID: &archivedShop, code: "ARC10"},
		{name: "unknown code", merchant: "Ozon Test", code: "MISSING"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := db.store.FindDuplicateOffer(db.ctx, catalog.DuplicateOfferQuery{
				MerchantID:   tc.merchantID,
				MerchantName: tc.merchant,
				Code:         tc.code,
			})
			require.ErrorIs(t, err, catalog.ErrNotFound)
			_ = hiddenShopPromo
			_ = archivedShopPromo
		})
	}
}

func TestCreateSubmissionLazySessionQuotaAndCleanupPostgres(t *testing.T) {
	db := openCatalogTest(t)
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	merchantID := db.merchant(t, "Яндекс Маркет")
	hiddenMerchant := db.merchant(t, "Hidden Shop")
	db.flag(t, "merchant", &hiddenMerchant, "visible", false)
	archivedMerchant := db.merchant(t, "Archived Shop")
	_, err := db.store.ArchiveMerchant(db.ctx, archivedMerchant)
	require.NoError(t, err)

	baseInput := func(code string) catalog.NormalizedSubmissionInput {
		return catalog.NormalizedSubmissionInput{
			MerchantName:   "Яндекс Маркет",
			MerchantID:     &merchantID,
			Code:           code,
			BenefitNote:    "Скидка 10%",
			FirstOrderOnly: true,
			MinOrderMinor:  new(int64(150000)),
			CategoriesNote: new("Электроника"),
			AppOnly:        true,
			ExpiresAt:      new(now.Add(72 * time.Hour)),
			SourceKind:     "telegram",
			SourceURL:      new("https://t.me/skidki/123"),
			SelfChecked:    true,
			NotPersonal:    true,
		}
	}

	// Failed creation (missing / hidden / archived merchant) must roll back lazy guest session creation.
	for _, tc := range []struct {
		name string
		id   uuid.UUID
		want error
	}{
		{name: "unknown merchant", id: uuid.New(), want: catalog.ErrNotFound},
		{name: "hidden merchant", id: hiddenMerchant, want: catalog.ErrNotFound},
		{name: "archived merchant", id: archivedMerchant, want: catalog.ErrMerchantArchived},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := baseInput("FAIL10")
			in.MerchantID = &tc.id
			authorizeCalled := false
			_, createErr := db.store.CreateSubmission(db.ctx, catalog.CreateSubmissionCommand{
				Input: in,
				NewGuestSession: &catalog.NewGuestSessionParams{
					TokenHash: testHash("fail-" + tc.name),
					Now:       now,
					ExpiresAt: now.Add(24 * time.Hour),
				},
				AuthorizeNewGuest: func(context.Context) error {
					authorizeCalled = true
					return nil
				},
				Now: now,
			})
			require.ErrorIs(t, createErr, tc.want)
			assert.False(t, authorizeCalled, "AuthorizeNewGuest must not burn quota when merchant check fails")
			assertSubmissionCounts(t, db, 0, 0)
		})
	}

	// Successful creation lazily creates 1 guest_session and links promo_submissions in the same tx.
	flagReason := "suspected personal token: personal"
	firstInput := baseInput("FIRST10")
	firstInput.IsPersonalSuspected = true
	firstInput.PersonalFlagReason = &flagReason
	created, err := db.store.CreateSubmission(db.ctx, catalog.CreateSubmissionCommand{
		Input: firstInput,
		NewGuestSession: &catalog.NewGuestSessionParams{
			TokenHash: testHash("guest-one"),
			Now:       now,
			ExpiresAt: now.Add(90 * 24 * time.Hour),
		},
		Now: now,
	})
	require.NoError(t, err)
	assert.Equal(t, catalog.SubmissionStatusPending, created.Status)
	assert.Equal(t, "FIRST10", created.Code)
	assert.True(t, created.IsPersonalSuspected)
	assert.Equal(t, &flagReason, created.PersonalFlagReason)
	assertSubmissionCounts(t, db, 1, 1)

	var guestID uuid.UUID
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT guest_session_id FROM promo_submissions WHERE id = $1`, created.ID).Scan(&guestID))
	require.NotEqual(t, uuid.Nil, guestID)

	// Returning guest reuses existing session up to MaxDailyGuestSubmissions (10), then triggers 24h PG quota.
	for i := 1; i < catalog.MaxDailyGuestSubmissions; i++ {
		_, err = db.store.CreateSubmission(db.ctx, catalog.CreateSubmissionCommand{
			Input:          baseInput(fmt.Sprintf("RET%d", i)),
			GuestSessionID: &guestID,
			Now:            now.Add(time.Duration(i) * time.Minute),
		})
		require.NoError(t, err)
	}
	assertSubmissionCounts(t, db, 1, catalog.MaxDailyGuestSubmissions)

	_, quotaErr := db.store.CreateSubmission(db.ctx, catalog.CreateSubmissionCommand{
		Input:          baseInput("OVERQUOTA"),
		GuestSessionID: &guestID,
		Now:            now.Add(30 * time.Minute),
	})
	var quotaExceeded *catalog.QuotaExceededError
	require.ErrorAs(t, quotaErr, &quotaExceeded)
	assert.Positive(t, quotaExceeded.RetryAfter)

	// Deleting the guest_session sets promo_submissions.guest_session_id = NULL without losing submissions.
	db.exec(t, `DELETE FROM guest_sessions WHERE id = $1`, guestID)
	var linkedGuest *uuid.UUID
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT guest_session_id FROM promo_submissions WHERE id = $1`, created.ID).Scan(&linkedGuest))
	assert.Nil(t, linkedGuest)
}

func TestCreateSubmissionPendingCapConcurrencyPostgres(t *testing.T) {
	pool := openIsolatedAdminPool(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	store := NewCatalog(pool)
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)

	// Seed MaxPendingSubmissions - 1 pending submissions directly so 1 slot remains.
	_, err := pool.Exec(ctx, `
		INSERT INTO promo_submissions (
			submitted_merchant_name, code, benefit_note, source_kind, self_checked, not_personal, status
		)
		SELECT
			'Shop',
			'SEED' || gs::text,
			'10%',
			'site',
			false,
			true,
			'pending'
		FROM generate_series(1, $1) AS gs
	`, catalog.MaxPendingSubmissions-1)
	require.NoError(t, err)

	start := make(chan struct{})
	var wg sync.WaitGroup
	results := make(chan error, 2)

	for _, racer := range []struct {
		tok  string
		code string
	}{
		{tok: "race-guest-a", code: "RACEA1"},
		{tok: "race-guest-b", code: "RACEB1"},
	} {
		wg.Go(func() {
			<-start
			_, createErr := store.CreateSubmission(ctx, catalog.CreateSubmissionCommand{
				Input: catalog.NormalizedSubmissionInput{
					MerchantName: "Shop",
					Code:         racer.code,
					BenefitNote:  "15% off",
					SourceKind:   "telegram",
					NotPersonal:  true,
				},
				NewGuestSession: &catalog.NewGuestSessionParams{
					TokenHash: testHash(racer.tok),
					Now:       now,
					ExpiresAt: now.Add(24 * time.Hour),
				},
				Now: now,
			})
			results <- createErr
		})
	}
	close(start)
	wg.Wait()
	close(results)

	var successes, queueFull int
	for resErr := range results {
		switch {
		case resErr == nil:
			successes++
		case errors.Is(resErr, catalog.ErrSubmissionQueueFull):
			queueFull++
		default:
			t.Fatalf("unexpected concurrent CreateSubmission error: %v", resErr)
		}
	}
	assert.Equal(t, 1, successes)
	assert.Equal(t, 1, queueFull)

	// Rolled-back request must not leave an orphan guest_session or exceed MaxPendingSubmissions.
	var pendingCount, guestCount int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM promo_submissions WHERE status = 'pending'`).Scan(&pendingCount))
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM guest_sessions`).Scan(&guestCount))
	assert.Equal(t, catalog.MaxPendingSubmissions, pendingCount)
	assert.Equal(t, 1, guestCount)
}

func TestAdminSubmissionsListPublishAndRejectPostgres(t *testing.T) {
	db := openCatalogTest(t)
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)

	merchantID := db.merchant(t, "Lamoda")
	archivedID := db.merchant(t, "Old Shop")
	_, err := db.store.ArchiveMerchant(db.ctx, archivedID)
	require.NoError(t, err)
	actorID := uuid.New()
	db.exec(t, `INSERT INTO users (id, auth_subject, role) VALUES ($1, 'editor@example.com', 'editor')`, actorID)
	actor := catalog.ModerationActor{UserID: &actorID, Subject: "editor@example.com"}

	subPub, err := db.store.CreateSubmission(db.ctx, catalog.CreateSubmissionCommand{
		Input: catalog.NormalizedSubmissionInput{
			MerchantName: "Lamoda",
			Code:         "STYLE20",
			BenefitNote:  "20% на всё",
			SourceKind:   "telegram",
			SourceURL:    new("https://t.me/fashion/77"),
			NotPersonal:  true,
		},
		NewGuestSession: &catalog.NewGuestSessionParams{
			TokenHash: testHash("submitter-a"),
			Now:       now,
			ExpiresAt: now.Add(24 * time.Hour),
		},
		Now: now,
	})
	require.NoError(t, err)

	subRej, err := db.store.CreateSubmission(db.ctx, catalog.CreateSubmissionCommand{
		Input: catalog.NormalizedSubmissionInput{
			MerchantName:        "Lamoda",
			MerchantID:          &merchantID,
			Code:                "PERSONAL99",
			BenefitNote:         "Личный код",
			SourceKind:          "other",
			NotPersonal:         true,
			IsPersonalSuspected: true,
			PersonalFlagReason:  new("личные слова"),
		},
		NewGuestSession: &catalog.NewGuestSessionParams{
			TokenHash: testHash("submitter-b"),
			Now:       now,
			ExpiresAt: now.Add(24 * time.Hour),
		},
		Now: now,
	})
	require.NoError(t, err)

	// Filtering & pagination.
	suspectedOnly := true
	items, total, err := db.store.ListAdminSubmissions(db.ctx, catalog.AdminSubmissionFilter{
		Page:              catalog.Page{Limit: 10},
		Status:            catalog.SubmissionStatusPending,
		MerchantID:        &merchantID,
		PersonalSuspected: &suspectedOnly,
		Query:             "personal99",
	})
	require.NoError(t, err)
	assert.Equal(t, int64(1), total)
	require.Len(t, items, 1)
	assert.Equal(t, subRej.ID, items[0].ID)

	// Publishing into an archived merchant is rejected with ErrMerchantArchived and keeps submission pending.
	publishBase := catalog.PublishSubmissionInput{
		MerchantID: &merchantID,
		OfferCoreInput: catalog.OfferCoreInput{
			OfferType: "promo_code",
			Code:      new("STYLE20"),
			Category:  "fashion",
			Benefit:   catalog.OfferBenefitInput{Kind: "percent", Value: new("20")},
		},
		Conditions: &catalog.OfferConditionsInput{CustomerType: "all", Platform: "both"},
		OfferDetails: catalog.OfferDetails{
			Title: new("Скидка 20% в Lamoda"),
		},
	}
	archivedPublish := publishBase
	archivedPublish.MerchantID = &archivedID
	_, err = db.store.PublishSubmission(db.ctx, subPub.ID, archivedPublish, actor)
	require.ErrorIs(t, err, catalog.ErrMerchantArchived)

	// Valid publish creates published offer, attaches submitted_by_guest_session_id, logs offer_history, marks submission.
	published, err := db.store.PublishSubmission(db.ctx, subPub.ID, publishBase, actor)
	require.NoError(t, err)
	assert.Equal(t, catalog.SubmissionStatusPublished, published.Submission.Status)
	require.NotNil(t, published.Submission.PromoCodeID)
	assert.Equal(t, *published.Submission.PromoCodeID, published.Offer.ID)
	assert.Equal(t, "STYLE20", *published.Offer.Code)

	var guestOnOffer, subGuest *uuid.UUID
	var historyEvent string
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT submitted_by_guest_session_id FROM promo_codes WHERE id = $1`, published.Offer.ID).Scan(&guestOnOffer))
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT guest_session_id FROM promo_submissions WHERE id = $1`, subPub.ID).Scan(&subGuest))
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT event_type FROM offer_history WHERE offer_id = $1`, published.Offer.ID).Scan(&historyEvent))
	require.NotNil(t, guestOnOffer)
	assert.Equal(t, *subGuest, *guestOnOffer)
	assert.Equal(t, "created", historyEvent)

	// Re-moderating returns ErrSubmissionAlreadyModerated.
	_, err = db.store.RejectSubmission(db.ctx, subPub.ID, "too late", actor)
	require.ErrorIs(t, err, catalog.ErrSubmissionAlreadyModerated)

	// Rejecting updates status & reason.
	rejected, err := db.store.RejectSubmission(db.ctx, subRej.ID, "Персональный промокод по ADR-02", actor)
	require.NoError(t, err)
	assert.Equal(t, catalog.SubmissionStatusRejected, rejected.Status)
	require.NotNil(t, rejected.RejectionReason)
	assert.Equal(t, "Персональный промокод по ADR-02", *rejected.RejectionReason)

	_, err = db.store.PublishSubmission(db.ctx, subRej.ID, publishBase, actor)
	require.ErrorIs(t, err, catalog.ErrSubmissionAlreadyModerated)
	_, err = db.store.GetAdminSubmission(db.ctx, uuid.New())
	require.ErrorIs(t, err, catalog.ErrNotFound)
}

func TestAdminSubmissionConcurrentModerationPostgres(t *testing.T) {
	pool := openIsolatedAdminPool(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	store := NewCatalog(pool)
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)

	merchant, err := store.CreateAdminMerchant(ctx, catalog.CreateMerchantInput{
		Name: "Concurrent Shop", SiteURL: "https://concurrent.example", Visible: true, VerificationEnabled: true,
	})
	require.NoError(t, err)

	sub, err := store.CreateSubmission(ctx, catalog.CreateSubmissionCommand{
		Input: catalog.NormalizedSubmissionInput{
			MerchantName: "Concurrent Shop",
			MerchantID:   &merchant.ID,
			Code:         "CONC10",
			BenefitNote:  "10% off",
			SourceKind:   "site",
			NotPersonal:  true,
		},
		NewGuestSession: &catalog.NewGuestSessionParams{
			TokenHash: testHash("conc-guest"),
			Now:       now,
			ExpiresAt: now.Add(24 * time.Hour),
		},
		Now: now,
	})
	require.NoError(t, err)

	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, 2)

	wg.Go(func() {
		<-start
		_, pubErr := store.PublishSubmission(ctx, sub.ID, catalog.PublishSubmissionInput{
			OfferCoreInput: catalog.OfferCoreInput{
				OfferType: "promo_code",
				Code:      new("CONC10"),
				Category:  "groceries",
				Benefit:   catalog.OfferBenefitInput{Kind: "percent", Value: new("10")},
			},
			Conditions: &catalog.OfferConditionsInput{CustomerType: "all", Platform: "both"},
		}, catalog.ModerationActor{Subject: "static-admin"})
		errs <- pubErr
	})
	wg.Go(func() {
		<-start
		_, rejErr := store.RejectSubmission(ctx, sub.ID, "duplicate", catalog.ModerationActor{Subject: "static-admin"})
		errs <- rejErr
	})

	close(start)
	wg.Wait()
	close(errs)

	var okCount, conflictCount int
	for opErr := range errs {
		switch {
		case opErr == nil:
			okCount++
		case errors.Is(opErr, catalog.ErrSubmissionAlreadyModerated):
			conflictCount++
		default:
			t.Fatalf("unexpected concurrent moderation error: %v", opErr)
		}
	}
	assert.Equal(t, 1, okCount)
	assert.Equal(t, 1, conflictCount)
}

func TestAdminCreateMerchantOfferAndManualCheckPostgres(t *testing.T) {
	db := openCatalogTest(t)

	// Create merchant with visibility=false and verification_enabled=false.
	merchant, err := db.store.CreateAdminMerchant(db.ctx, catalog.CreateMerchantInput{
		Name:                "Ozon Fresh",
		SiteURL:             "https://fresh.ozon.ru",
		Description:         new("Доставка продуктов"),
		Category:            new("groceries"),
		LogoURL:             new("/logos/ozon-fresh.svg"),
		Featured:            true,
		HowToApply:          []string{"Откройте корзину", "Введите код"},
		FAQ:                 []catalog.MerchantFAQItem{{Question: "Как применить?", Answer: "На шаге оплаты"}},
		Visible:             false,
		VerificationEnabled: false,
	})
	require.NoError(t, err)
	assert.False(t, merchant.Visible)
	assert.False(t, merchant.VerificationEnabled)
	assert.Equal(t, catalog.VisibilityHidden, merchant.VisibilityStatus)

	// ADR-02: published personal offer is rejected by DB constraint.
	_, err = db.store.CreateAdminOffer(db.ctx, catalog.CreateOfferInput{
		MerchantID: merchant.ID,
		OfferCoreInput: catalog.OfferCoreInput{
			OfferType:  "promo_code",
			Code:       new("PERS10"),
			Category:   "groceries",
			Benefit:    catalog.OfferBenefitInput{Kind: "percent", Value: new("10")},
			IsPersonal: true,
		},
		Conditions:        catalog.OfferConditionsInput{CustomerType: "all", Platform: "both"},
		PublicationStatus: catalog.PublicationStatusPublished,
	})
	require.ErrorIs(t, err, catalog.ErrInvalidInput)

	// Personal check_only offer is allowed; hidden fallback must preserve disabled auto_check, benefit title, and official_page source.
	checkOnly, err := db.store.CreateAdminOffer(db.ctx, catalog.CreateOfferInput{
		MerchantID: merchant.ID,
		OfferCoreInput: catalog.OfferCoreInput{
			OfferType:  "promo_code",
			Code:       new("CHK10"),
			Category:   "groceries",
			Benefit:    catalog.OfferBenefitInput{Kind: "percent", Value: new("10")},
			IsPersonal: true,
		},
		Conditions:        catalog.OfferConditionsInput{CustomerType: "all", Platform: "both"},
		SourceURL:         new("https://fresh.ozon.ru/promo"),
		PublicationStatus: catalog.PublicationStatusCheckOnly,
	})
	require.NoError(t, err)
	require.NotNil(t, checkOnly.Code)
	assert.Equal(t, "CHK10", *checkOnly.Code)
	assert.False(t, checkOnly.VerificationEnabled)
	assert.Equal(t, "Скидка 10% в Ozon Fresh", checkOnly.Title)
	require.NotNil(t, checkOnly.Source)
	assert.Equal(t, "official_page", checkOnly.Source.Kind)
	require.NotNil(t, checkOnly.Source.URL)
	assert.Equal(t, "https://fresh.ozon.ru/promo", *checkOnly.Source.URL)
	var dbIsPersonal bool
	var dbPubStatus string
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT is_personal, publication_status FROM promo_codes WHERE id = $1`, checkOnly.ID).Scan(&dbIsPersonal, &dbPubStatus))
	assert.True(t, dbIsPersonal)
	assert.Equal(t, catalog.PublicationStatusCheckOnly, dbPubStatus)

	// Hidden offer with past valid_until resolves effective_lifecycle="expired".
	pastStart := time.Now().UTC().Add(-48 * time.Hour)
	pastEnd := time.Now().UTC().Add(-time.Hour)
	expiredHidden, err := db.store.CreateAdminOffer(db.ctx, catalog.CreateOfferInput{
		MerchantID: merchant.ID,
		OfferCoreInput: catalog.OfferCoreInput{
			OfferType: "sale",
			Category:  "groceries",
			Benefit:   catalog.OfferBenefitInput{Kind: "free_shipping"},
		},
		Conditions:        catalog.OfferConditionsInput{CustomerType: "all", Platform: "both"},
		ValidFrom:         &pastStart,
		ValidUntil:        &pastEnd,
		PublicationStatus: catalog.PublicationStatusPending,
	})
	require.NoError(t, err)
	assert.Equal(t, "expired", expiredHidden.Lifecycle)
	assert.Equal(t, "Бесплатная доставка в Ozon Fresh", expiredHidden.Title)

	// Published non-personal offer logs offer_history.
	offer, err := db.store.CreateAdminOffer(db.ctx, catalog.CreateOfferInput{
		MerchantID: merchant.ID,
		OfferCoreInput: catalog.OfferCoreInput{
			OfferType: "promo_code",
			Code:      new("FRESH15"),
			Category:  "groceries",
			Benefit:   catalog.OfferBenefitInput{Kind: "percent", Value: new("15")},
		},
		Conditions:        catalog.OfferConditionsInput{CustomerType: "new", Platform: "app"},
		PublicationStatus: catalog.PublicationStatusPublished,
	})
	require.NoError(t, err)

	// Manual check works even when merchant auto_check=false; reason_code stays out of offer_history.
	baseTermsTime := time.Now().UTC().Add(-4 * time.Hour).Truncate(time.Microsecond)
	db.exec(t, `UPDATE promo_codes SET terms_updated_at = $2 WHERE id = $1`, offer.ID, baseTermsTime)

	checkedAt1 := baseTermsTime.Add(time.Hour)
	reasonCode := "NOT_ELIGIBLE_INTERNAL"
	appliedRes, err := db.store.RecordManualCheck(db.ctx, offer.ID, catalog.ManualCheckInput{
		Status:       catalog.CheckStatusApplied,
		CheckedAt:    &checkedAt1,
		CustomerType: "new",
		Platform:     "app",
		Discount:     &catalog.OfferBenefitInput{Kind: "percent", Value: new("15")},
		ReasonCode:   &reasonCode,
		Note:         new("Проверено редактором"),
	})
	require.NoError(t, err)
	assert.Equal(t, "manual", appliedRes.Method)
	assert.Equal(t, checkedAt1, appliedRes.CheckedAt)

	var promoLastChecked *time.Time
	var promoMethod *string
	var rawResult, rawHistory []byte
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT last_checked_at, verification_method FROM promo_codes WHERE id = $1`, offer.ID).Scan(&promoLastChecked, &promoMethod))
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT result FROM promo_checks WHERE id = $1`, appliedRes.ID).Scan(&rawResult))
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT new_values FROM offer_history WHERE offer_id = $1 AND event_type = 'verified'`, offer.ID).Scan(&rawHistory))
	require.NotNil(t, promoLastChecked)
	assert.Equal(t, checkedAt1, promoLastChecked.UTC())
	require.NotNil(t, promoMethod)
	assert.Equal(t, "manual", *promoMethod)

	var decodedResult, decodedHistory map[string]any
	require.NoError(t, json.Unmarshal(rawResult, &decodedResult))
	require.NoError(t, json.Unmarshal(rawHistory, &decodedHistory))
	assert.Equal(t, reasonCode, decodedResult["reason_code"])
	assert.NotContains(t, decodedHistory, "reason_code")

	// Backdated check before terms_updated_at is kept in history without polluting promo_codes.last_checked_at.
	beforeTermsAt := baseTermsTime.Add(-30 * time.Minute)
	_, err = db.store.RecordManualCheck(db.ctx, offer.ID, catalog.ManualCheckInput{
		Status:       catalog.CheckStatusRejected,
		CheckedAt:    &beforeTermsAt,
		CustomerType: "all",
		Platform:     "web",
	})
	require.NoError(t, err)

	var afterBeforeTerms *time.Time
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT last_checked_at FROM promo_codes WHERE id = $1`, offer.ID).Scan(&afterBeforeTerms))
	require.NotNil(t, afterBeforeTerms)
	assert.Equal(t, checkedAt1, afterBeforeTerms.UTC())

	// Inconclusive manual check MUST NOT overwrite last_checked_at or verification_method.
	checkedAt2 := checkedAt1.Add(time.Hour)
	_, err = db.store.RecordManualCheck(db.ctx, offer.ID, catalog.ManualCheckInput{
		Status:       catalog.CheckStatusInconclusive,
		CheckedAt:    &checkedAt2,
		CustomerType: "all",
		Platform:     "web",
	})
	require.NoError(t, err)

	var afterInconclusive *time.Time
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT last_checked_at FROM promo_codes WHERE id = $1`, offer.ID).Scan(&afterInconclusive))
	require.NotNil(t, afterInconclusive)
	assert.Equal(t, checkedAt1, afterInconclusive.UTC())

	// Backdated manual check earlier than a newer api check preserves both last_checked_at and verification_method='api'.
	newerAPIAt := checkedAt2.Add(30 * time.Minute)
	db.exec(t, `UPDATE promo_codes SET last_checked_at = $2, verification_method = 'api' WHERE id = $1`, offer.ID, newerAPIAt)
	olderManualAt := checkedAt2.Add(15 * time.Minute)
	_, err = db.store.RecordManualCheck(db.ctx, offer.ID, catalog.ManualCheckInput{
		Status:       catalog.CheckStatusApplied,
		CheckedAt:    &olderManualAt,
		CustomerType: "all",
		Platform:     "web",
	})
	require.NoError(t, err)

	var preservedAt *time.Time
	var preservedMethod *string
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT last_checked_at, verification_method FROM promo_codes WHERE id = $1`, offer.ID).Scan(&preservedAt, &preservedMethod))
	require.NotNil(t, preservedAt)
	assert.Equal(t, newerAPIAt, preservedAt.UTC())
	require.NotNil(t, preservedMethod)
	assert.Equal(t, "api", *preservedMethod)

	// Rejected manual check newer than current advances last_checked_at and sets verification_method='manual'.
	checkedAt3 := checkedAt2.Add(time.Hour)
	_, err = db.store.RecordManualCheck(db.ctx, offer.ID, catalog.ManualCheckInput{
		Status:       catalog.CheckStatusRejected,
		CheckedAt:    &checkedAt3,
		CustomerType: "existing",
		Platform:     "web",
	})
	require.NoError(t, err)

	var afterRejected *time.Time
	var methodAfterRejected *string
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT last_checked_at, verification_method FROM promo_codes WHERE id = $1`, offer.ID).Scan(&afterRejected, &methodAfterRejected))
	require.NotNil(t, afterRejected)
	assert.Equal(t, checkedAt3, afterRejected.UTC())
	require.NotNil(t, methodAfterRejected)
	assert.Equal(t, "manual", *methodAfterRejected)

	// Omitted audience defaults to SQL NULL so public audience=individual filter returns FRESH15 once visible.
	_, err = db.store.SetMerchantVisibility(db.ctx, merchant.ID, true)
	require.NoError(t, err)
	pubOffers, pubTotal, err := db.store.ListOffers(db.ctx, catalog.OfferFilter{
		MerchantID: &merchant.ID,
		Audiences:  []string{"individual"},
		Sort:       "reliable",
		Page:       catalog.Page{Limit: 20},
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), pubTotal)
	assert.Equal(t, offer.ID, pubOffers[0].ID)

	// Archiving merchant triggers promo_checks_merchant_archived for manual checks too, and blocks CreateAdminOffer.
	_, err = db.store.ArchiveMerchant(db.ctx, merchant.ID)
	require.NoError(t, err)

	_, err = db.store.RecordManualCheck(db.ctx, offer.ID, catalog.ManualCheckInput{
		Status:       catalog.CheckStatusApplied,
		CustomerType: "all",
		Platform:     "both",
	})
	require.ErrorIs(t, err, catalog.ErrMerchantArchived)

	_, err = db.store.CreateAdminOffer(db.ctx, catalog.CreateOfferInput{
		MerchantID: merchant.ID,
		OfferCoreInput: catalog.OfferCoreInput{
			OfferType: "promo_code",
			Code:      new("ARCH10"),
			Category:  "groceries",
			Benefit:   catalog.OfferBenefitInput{Kind: "percent", Value: new("10")},
		},
		Conditions:        catalog.OfferConditionsInput{CustomerType: "all", Platform: "both"},
		PublicationStatus: catalog.PublicationStatusPublished,
	})
	require.ErrorIs(t, err, catalog.ErrMerchantArchived)
}

func TestCreateAdminMerchantAutoLinksPendingSubmissionsAndGeneratesSlugPostgres(t *testing.T) {
	db := openCatalogTest(t)
	otherMerchant := db.merchant(t, "Другой Магазин")
	existingPromo := db.promo(t, otherMerchant, "DIXYPUB", "food", "published")

	// Seed pre-existing submissions for "Дикси" across statuses and casing/whitespace/ё variants.
	var subPendingExact, subPendingCase, subPublished, subRejected, subAlreadyLinked, subOtherName, subYoPending uuid.UUID
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		INSERT INTO promo_submissions (submitted_merchant_name, code, benefit_note, source_kind, self_checked, not_personal, status)
		VALUES ('Дикси', 'DIXY100', '100 ₽', 'telegram', false, true, 'pending') RETURNING id
	`).Scan(&subPendingExact))
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		INSERT INTO promo_submissions (submitted_merchant_name, code, benefit_note, source_kind, self_checked, not_personal, status)
		VALUES ('  дикси  ', 'DIXY200', '200 ₽', 'site', false, true, 'pending') RETURNING id
	`).Scan(&subPendingCase))
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		INSERT INTO promo_submissions (merchant_id, submitted_merchant_name, code, benefit_note, source_kind, self_checked, not_personal, status, promo_code_id, moderated_at)
		VALUES ($1, 'Дикси', 'DIXYPUB', '10%', 'site', false, true, 'published', $2, clock_timestamp()) RETURNING id
	`, otherMerchant, existingPromo).Scan(&subPublished))
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		INSERT INTO promo_submissions (submitted_merchant_name, code, benefit_note, source_kind, self_checked, not_personal, status, rejection_reason, moderated_at)
		VALUES ('Дикси', 'DIXYREJ', '10%', 'site', false, true, 'rejected', 'duplicate', clock_timestamp()) RETURNING id
	`).Scan(&subRejected))
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		INSERT INTO promo_submissions (merchant_id, submitted_merchant_name, code, benefit_note, source_kind, self_checked, not_personal, status)
		VALUES ($1, 'Дикси', 'DIXYLINKED', '15%', 'site', false, true, 'pending') RETURNING id
	`, otherMerchant).Scan(&subAlreadyLinked))
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		INSERT INTO promo_submissions (submitted_merchant_name, code, benefit_note, source_kind, self_checked, not_personal, status)
		VALUES ('Лента', 'LENTA10', '10%', 'site', false, true, 'pending') RETURNING id
	`).Scan(&subOtherName))
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		INSERT INTO promo_submissions (submitted_merchant_name, code, benefit_note, source_kind, self_checked, not_personal, status)
		VALUES ('Пятерочка', 'FIVE10', '10%', 'telegram', false, true, 'pending') RETURNING id
	`).Scan(&subYoPending))

	// Create merchant "Дикси" -> auto-generates slug and links only unlinked pending matching submissions.
	dixy, err := db.store.CreateAdminMerchant(db.ctx, catalog.CreateMerchantInput{
		Name:                "Дикси",
		SiteURL:             "https://dixy.ru",
		Visible:             true,
		VerificationEnabled: true,
	})
	require.NoError(t, err)
	require.NotNil(t, dixy.Slug)
	assert.Equal(t, "dixi", *dixy.Slug)

	loadSubMerchantID := func(subID uuid.UUID) *uuid.UUID {
		t.Helper()
		var mID *uuid.UUID
		require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT merchant_id FROM promo_submissions WHERE id = $1`, subID).Scan(&mID))
		return mID
	}

	require.Equal(t, &dixy.ID, loadSubMerchantID(subPendingExact))
	require.Equal(t, &dixy.ID, loadSubMerchantID(subPendingCase))
	require.Equal(t, &otherMerchant, loadSubMerchantID(subPublished), "published submission must not be modified")
	assert.Nil(t, loadSubMerchantID(subRejected), "rejected submission must not be modified")
	require.Equal(t, &otherMerchant, loadSubMerchantID(subAlreadyLinked), "already linked submission must keep existing merchant_id")
	assert.Nil(t, loadSubMerchantID(subOtherName), "unrelated merchant submission must remain unlinked")

	// ё/е normalization works when creating "Пятёрочка".
	pyat, err := db.store.CreateAdminMerchant(db.ctx, catalog.CreateMerchantInput{
		Name:                "Пятёрочка",
		SiteURL:             "https://5ka.ru",
		Visible:             true,
		VerificationEnabled: true,
	})
	require.NoError(t, err)
	require.NotNil(t, pyat.Slug)
	assert.Equal(t, "pyaterochka", *pyat.Slug)
	require.Equal(t, &pyat.ID, loadSubMerchantID(subYoPending))

	// Creating another merchant with the same name auto-suffixes slug cleanly instead of failing.
	dixy2, err := db.store.CreateAdminMerchant(db.ctx, catalog.CreateMerchantInput{
		Name:                "Дикси",
		SiteURL:             "https://dixy.ru/express",
		Visible:             true,
		VerificationEnabled: true,
	})
	require.NoError(t, err)
	require.NotNil(t, dixy2.Slug)
	assert.NotEqual(t, *dixy.Slug, *dixy2.Slug)
	assert.Contains(t, *dixy2.Slug, "dixi-")

	// Explicit duplicate slug fails with ErrMerchantSlugTaken.
	withSavepoint(t, db, func(tx pgx.Tx) {
		_, dupErr := NewCatalog(tx).CreateAdminMerchant(db.ctx, catalog.CreateMerchantInput{
			Name:                "Дикси Экспресс",
			SiteURL:             "https://dixy.example",
			Slug:                new("dixi"),
			Visible:             true,
			VerificationEnabled: true,
		})
		require.ErrorIs(t, dupErr, catalog.ErrMerchantSlugTaken)
	})
}

func assertSubmissionCounts(t *testing.T, db catalogTestDB, wantGuests, wantSubmissions int) {
	t.Helper()
	var guests, submissions int
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM guest_sessions`).Scan(&guests))
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM promo_submissions`).Scan(&submissions))
	assert.Equal(t, wantGuests, guests)
	assert.Equal(t, wantSubmissions, submissions)
}
