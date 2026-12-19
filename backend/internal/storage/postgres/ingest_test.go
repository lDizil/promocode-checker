package postgres

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/ingest"
)

func TestIngestSubmissionsModerationBridgeAndCheckIsolation(t *testing.T) {
	db := openCatalogTest(t)

	lavkaID := db.merchantWithMeta(t, "Яндекс Лавка", "food", true, "https://lavka.yandex.ru")
	hiddenID := db.merchantWithMeta(t, "Скрытый магазин", "food", false, "https://hidden.example")
	archivedID := db.merchantWithMeta(t, "Архивный магазин", "food", false, "https://archived.example")
	db.flag(t, "merchant", &hiddenID, "visible", false)
	db.exec(t, `UPDATE merchants SET archived_at = clock_timestamp() WHERE id = $1`, archivedID)

	actorID := uuid.New()
	db.exec(t, `INSERT INTO users (id, auth_subject, role) VALUES ($1, 'editor@example.com', 'editor')`, actorID)
	actor := catalog.ModerationActor{UserID: &actorID, Subject: "editor@example.com"}

	t1 := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(2 * time.Hour)
	t3 := t1.Add(4 * time.Hour)
	t4 := t1.Add(6 * time.Hour)
	pct := "percent"
	val20 := "20"
	val25 := "25"
	val30 := "30"
	catFood := "food"
	srcURL := "https://t.me/yandex_lavka_tg/2320"
	targetURL := "https://lavka.yandex.ru"
	excerpt := "Скидка 20% на первый заказ в Яндекс Лавке по промокоду LAVKA20"

	baseOffer := ingest.NormalizedOffer{
		SourceAdapter:     ingest.AdapterTelegramChannel,
		SourceKind:        ingest.SourceKindOfficialPage,
		SourceKey:         "yandex_lavka_tg",
		SourceName:        "Яндекс Лавка (@yandex_lavka_tg)",
		ExternalID:        "msg_2320:LAVKA20",
		SourceURL:         &srcURL,
		SourceSeenAt:      t1,
		RawExcerpt:        &excerpt,
		MerchantID:        &lavkaID,
		OfferType:         "promo_code",
		Code:              "lavka20",
		Category:          &catFood,
		Benefit:           ingest.ExtractedBenefit{Kind: &pct, Value: &val20},
		CustomerType:      "new",
		Platform:          "app",
		TargetURL:         &targetURL,
		PublicationStatus: ingest.QuarantinePending,
	}

	// 1. Initial ingest inserts into promo_submissions (pending), never promo_codes or public_offers.
	res1, err := db.store.UpsertOffer(db.ctx, baseOffer)
	require.NoError(t, err)
	require.Equal(t, ingest.UpsertInserted, res1.Action)

	var promoCount int
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM promo_codes`).Scan(&promoCount))
	require.Equal(t, 0, promoCount)

	sub, err := db.store.GetAdminSubmission(db.ctx, res1.OfferID)
	require.NoError(t, err)
	assert.Equal(t, catalog.SubmissionStatusPending, sub.Status)
	assert.Equal(t, "LAVKA20", sub.Code)
	assert.Equal(t, "Скидка 20%", sub.Value)
	assert.Equal(t, "telegram", sub.SourceKind)
	assert.Equal(t, "Яндекс Лавка", sub.SubmittedMerchant)
	require.NotNil(t, sub.MerchantID)
	assert.Equal(t, lavkaID, *sub.MerchantID)
	assert.True(t, sub.FirstOrderOnly)
	assert.True(t, sub.AppOnly)
	assert.False(t, sub.SelfChecked)
	assert.True(t, sub.NotPersonal)

	var (
		subGuestID  *uuid.UUID
		subAdapter  *string
		subKey      *string
		subExtID    *string
		subSeenAt   *time.Time
		subHash1    *string
		subExcerpt  *string
		subOrigKind *string
		subOrigName *string
	)
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		SELECT guest_session_id, source_adapter, source_key, external_id,
		       source_seen_at, change_hash, raw_excerpt, ingest_source_kind, ingest_source_name
		FROM promo_submissions WHERE id = $1`, res1.OfferID).
		Scan(&subGuestID, &subAdapter, &subKey, &subExtID, &subSeenAt, &subHash1, &subExcerpt, &subOrigKind, &subOrigName))
	assert.Nil(t, subGuestID)
	require.NotNil(t, subAdapter)
	assert.Equal(t, "telegram_channel", *subAdapter)
	require.NotNil(t, subKey)
	assert.Equal(t, "yandex_lavka_tg", *subKey)
	require.NotNil(t, subExtID)
	assert.Equal(t, "msg_2320:LAVKA20", *subExtID)
	require.NotNil(t, subSeenAt)
	assert.True(t, subSeenAt.Equal(t1))
	require.NotNil(t, subHash1)
	require.NotNil(t, subExcerpt)
	assert.Equal(t, excerpt, *subExcerpt)
	require.NotNil(t, subOrigKind)
	assert.Equal(t, "official_page", *subOrigKind)
	require.NotNil(t, subOrigName)
	assert.Equal(t, "Яндекс Лавка (@yandex_lavka_tg)", *subOrigName)

	// 1b. Repeat ingest while pending with identical change_hash -> touches source_seen_at without duplicates.
	samePending := baseOffer
	samePending.SourceSeenAt = t2
	resPendingSame, err := db.store.UpsertOffer(db.ctx, samePending)
	require.NoError(t, err)
	assert.Equal(t, ingest.UpsertSeenUnchanged, resPendingSame.Action)
	assert.Equal(t, res1.OfferID, resPendingSame.OfferID)

	var subCount int
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM promo_submissions`).Scan(&subCount))
	assert.Equal(t, 1, subCount)
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT source_seen_at FROM promo_submissions WHERE id = $1`, res1.OfferID).Scan(&subSeenAt))
	require.NotNil(t, subSeenAt)
	assert.True(t, subSeenAt.Equal(t2))

	// 1c. Repeat ingest while pending with updated benefit -> updates pending submission in place.
	updatedPending := baseOffer
	updatedPending.SourceSeenAt = t2.Add(10 * time.Minute)
	updatedPending.Benefit.Value = &val25
	resPendingUpd, err := db.store.UpsertOffer(db.ctx, updatedPending)
	require.NoError(t, err)
	assert.Equal(t, ingest.UpsertTermsUpdated, resPendingUpd.Action)
	assert.Equal(t, res1.OfferID, resPendingUpd.OfferID)

	subAfterUpd, err := db.store.GetAdminSubmission(db.ctx, res1.OfferID)
	require.NoError(t, err)
	assert.Equal(t, "Скидка 25%", subAfterUpd.Value)

	// 2. Publish submission via moderation API -> propagates source identity & metadata to promo_codes.
	published, err := db.store.PublishSubmission(db.ctx, res1.OfferID, catalog.PublishSubmissionInput{
		OfferCoreInput: catalog.OfferCoreInput{
			OfferType: "promo_code",
			Code:      new("LAVKA20"),
			Category:  "food",
			Benefit:   catalog.OfferBenefitInput{Kind: "percent", Value: new("25")},
		},
		Conditions: &catalog.OfferConditionsInput{CustomerType: "new", Platform: "app"},
		OfferDetails: catalog.OfferDetails{
			Title: new("Скидка 25% в Яндекс Лавке"),
		},
	}, actor)
	require.NoError(t, err)
	assert.Equal(t, catalog.SubmissionStatusPublished, published.Submission.Status)
	require.NotNil(t, published.Submission.PromoCodeID)
	offerID := published.Offer.ID

	var (
		pubStatus     string
		seenAt        time.Time
		termsUpdated1 time.Time
		lastCheckedAt *time.Time
		gotAdapter    *string
		gotKey        *string
		gotExtID      *string
		gotHash       *string
		gotExcerpt    *string
		gotSourceKind *string
		gotSourceName *string
		historyCount  int
		promoCheckCnt int
	)
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		SELECT publication_status, source_seen_at, terms_updated_at, last_checked_at,
		       source_adapter, source_key, external_id, change_hash, raw_excerpt,
		       source_kind, source_name
		FROM promo_codes WHERE id = $1`, offerID).
		Scan(&pubStatus, &seenAt, &termsUpdated1, &lastCheckedAt, &gotAdapter, &gotKey, &gotExtID, &gotHash, &gotExcerpt, &gotSourceKind, &gotSourceName))
	assert.Equal(t, "published", pubStatus)
	assert.True(t, seenAt.Equal(t2.Add(10*time.Minute)))
	assert.Nil(t, lastCheckedAt)
	require.NotNil(t, gotAdapter)
	assert.Equal(t, "telegram_channel", *gotAdapter)
	require.NotNil(t, gotKey)
	assert.Equal(t, "yandex_lavka_tg", *gotKey)
	require.NotNil(t, gotExtID)
	assert.Equal(t, "msg_2320:LAVKA20", *gotExtID)
	require.NotNil(t, gotHash)
	assert.NotEmpty(t, *gotHash)
	require.NotNil(t, gotExcerpt)
	assert.Equal(t, excerpt, *gotExcerpt)
	require.NotNil(t, gotSourceKind)
	assert.Equal(t, "official_page", *gotSourceKind)
	require.NotNil(t, gotSourceName)
	assert.Equal(t, "Яндекс Лавка (@yandex_lavka_tg)", *gotSourceName)

	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM promo_checks WHERE promo_code_id = $1`, offerID).Scan(&promoCheckCnt))
	assert.Equal(t, 0, promoCheckCnt)
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM offer_history WHERE offer_id = $1`, offerID).Scan(&historyCount))
	assert.Equal(t, 1, historyCount)

	// Simulate manual check before re-ingest.
	checkedAt := t2.Add(30 * time.Minute)
	db.exec(t, `
		UPDATE promo_codes
		SET last_checked_at = $2, verification_method = 'manual'
		WHERE id = $1`, offerID, checkedAt)

	// 3. Repeat ingest with identical change_hash -> updates promo_codes.source_seen_at ONLY, no duplicate submission.
	postPubSame := updatedPending
	postPubSame.SourceSeenAt = t3
	res2, err := db.store.UpsertOffer(db.ctx, postPubSame)
	require.NoError(t, err)
	assert.Equal(t, ingest.UpsertSeenUnchanged, res2.Action)
	assert.Equal(t, offerID, res2.OfferID)

	var termsUpdated2 time.Time
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		SELECT publication_status, source_seen_at, terms_updated_at, last_checked_at
		FROM promo_codes WHERE id = $1`, offerID).Scan(&pubStatus, &seenAt, &termsUpdated2, &lastCheckedAt))
	assert.Equal(t, "published", pubStatus)
	assert.True(t, seenAt.Equal(t3))
	assert.True(t, termsUpdated2.Equal(termsUpdated1))
	require.NotNil(t, lastCheckedAt)
	assert.True(t, lastCheckedAt.Equal(checkedAt))
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM promo_submissions`).Scan(&subCount))
	assert.Equal(t, 1, subCount)

	// 4. Repeat ingest with changed benefit -> updates promo_codes terms, lifecycle='changed', history, preserves last_checked_at & promo_checks.
	postPubChanged := updatedPending
	postPubChanged.SourceSeenAt = t4
	postPubChanged.Benefit.Value = &val30
	res3, err := db.store.UpsertOffer(db.ctx, postPubChanged)
	require.NoError(t, err)
	assert.Equal(t, ingest.UpsertTermsUpdated, res3.Action)
	assert.Equal(t, offerID, res3.OfferID)

	var (
		termsUpdated3 time.Time
		lifecycle     string
		benefitVal    string
	)
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		SELECT publication_status, lifecycle, benefit_value::text, source_seen_at, terms_updated_at, last_checked_at
		FROM promo_codes WHERE id = $1`, offerID).Scan(&pubStatus, &lifecycle, &benefitVal, &seenAt, &termsUpdated3, &lastCheckedAt))
	assert.Equal(t, "published", pubStatus)
	assert.Equal(t, "changed", lifecycle)
	assert.Equal(t, "30", benefitVal)
	assert.True(t, seenAt.Equal(t4))
	assert.True(t, termsUpdated3.After(termsUpdated2))
	require.NotNil(t, lastCheckedAt)
	assert.True(t, lastCheckedAt.Equal(checkedAt))
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM promo_checks WHERE promo_code_id = $1`, offerID).Scan(&promoCheckCnt))
	assert.Equal(t, 0, promoCheckCnt)
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM offer_history WHERE offer_id = $1`, offerID).Scan(&historyCount))
	assert.Equal(t, 2, historyCount)

	// 4b. Unformalisable benefit on already-published offer demotes publication_status to pending instead of violating CHECK.
	unformalOffer := postPubChanged
	unformalOffer.SourceSeenAt = t4.Add(time.Hour)
	unformalOffer.Benefit = ingest.ExtractedBenefit{}
	_, err = db.store.UpsertOffer(db.ctx, unformalOffer)
	require.NoError(t, err)
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT publication_status FROM promo_codes WHERE id = $1`, offerID).Scan(&pubStatus))
	assert.Equal(t, "pending", pubStatus)

	// 5. Rejected submission is NEVER resurrected by repeat ingest (even if terms change).
	rejOffer := baseOffer
	rejOffer.ExternalID = "msg_2321:REJECTME"
	rejOffer.Code = "REJECTME"
	rejIns, err := db.store.UpsertOffer(db.ctx, rejOffer)
	require.NoError(t, err)
	require.Equal(t, ingest.UpsertInserted, rejIns.Action)

	_, err = db.store.RejectSubmission(db.ctx, rejIns.OfferID, "Код больше не действует", actor)
	require.NoError(t, err)

	rejOfferChanged := rejOffer
	rejOfferChanged.SourceSeenAt = t4
	rejOfferChanged.Benefit.Value = &val30
	rejRepeat, err := db.store.UpsertOffer(db.ctx, rejOfferChanged)
	require.NoError(t, err)
	assert.Equal(t, ingest.UpsertSeenUnchanged, rejRepeat.Action)
	assert.Equal(t, rejIns.OfferID, rejRepeat.OfferID)

	rejReloaded, err := db.store.GetAdminSubmission(db.ctx, rejIns.OfferID)
	require.NoError(t, err)
	assert.Equal(t, catalog.SubmissionStatusRejected, rejReloaded.Status)
	require.NotNil(t, rejReloaded.RejectionReason)
	assert.Equal(t, "Код больше не действует", *rejReloaded.RejectionReason)

	// 6. Hidden, archived, and unresolved merchants enter promo_submissions as pending and never auto-publish.
	for _, tc := range []struct {
		name       string
		merchantID *uuid.UUID
		submitted  *string
		extID      string
		code       string
	}{
		{name: "hidden", merchantID: &hiddenID, extID: "msg_h:HIDE1", code: "HIDE1"},
		{name: "archived", merchantID: &archivedID, extID: "msg_a:ARCH1", code: "ARCH1"},
		{name: "unresolved", submitted: new("Неизвестный магазин"), extID: "msg_u:UNKN1", code: "UNKN1"},
	} {
		out, upErr := db.store.UpsertOffer(db.ctx, ingest.NormalizedOffer{
			SourceAdapter:         ingest.AdapterTelegramChannel,
			SourceKind:            ingest.SourceKindPartnerChannel,
			SourceKey:             "deals",
			SourceName:            "@deals",
			ExternalID:            tc.extID,
			SourceSeenAt:          t1,
			MerchantID:            tc.merchantID,
			SubmittedMerchantName: tc.submitted,
			OfferType:             "promo_code",
			Code:                  tc.code,
			Category:              &catFood,
			Benefit:               ingest.ExtractedBenefit{Kind: &pct, Value: &val20},
			CustomerType:          "all",
			Platform:              "both",
			PublicationStatus:     ingest.QuarantinePending,
		})
		require.NoError(t, upErr, tc.name)
		assert.Equal(t, ingest.UpsertInserted, out.Action)

		queued, getSubErr := db.store.GetAdminSubmission(db.ctx, out.OfferID)
		require.NoError(t, getSubErr)
		assert.Equal(t, catalog.SubmissionStatusPending, queued.Status)
		_, getOfferErr := db.store.GetOffer(db.ctx, out.OfferID)
		require.ErrorIs(t, getOfferErr, catalog.ErrNotFound)
	}

	// 7. Non-ASCII promo code (incompatible with promo_submissions ASCII CHECK) returns ErrInvalidOffer cleanly.
	_, cyrErr := db.store.UpsertOffer(db.ctx, ingest.NormalizedOffer{
		SourceAdapter: ingest.AdapterTelegramChannel,
		SourceKind:    ingest.SourceKindOfficialPage,
		SourceKey:     "kuper_ru",
		ExternalID:    "msg_5090:40ВАУ",
		SourceSeenAt:  t1,
		MerchantID:    &lavkaID,
		OfferType:     "promo_code",
		Code:          "40вау",
	})
	require.ErrorIs(t, cyrErr, ingest.ErrInvalidOffer)
}

func TestIngestQueueCapPreservesUserHeadroomPostgres(t *testing.T) {
	db := openCatalogTest(t)
	lavkaID := db.merchantWithMeta(t, "Яндекс Лавка", "food", true, "https://lavka.yandex.ru")
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

	// Insert one already-published ingested offer so we can verify updates keep working when queue is full.
	publishedOfferID := uuid.New()
	db.exec(t, `
		INSERT INTO promo_codes (
			id, merchant_id, offer_type, code, category, benefit_kind, benefit_value,
			customer_type, platform, source_kind, source_adapter, source_key, external_id,
			change_hash, source_seen_at, publication_status, lifecycle
		) VALUES (
			$1, $2, 'promo_code', 'EXIST10', 'food', 'percent', 10,
			'all', 'both', 'official_page', 'telegram_channel', 'yandex_lavka_tg', 'msg_1:EXIST10',
			'old-hash', $3, 'published', 'active'
		)`, publishedOfferID, lavkaID, now)

	// Fill promo_submissions to MaxIngestPendingSubmissions (1500 out of 2000).
	db.exec(t, `
		INSERT INTO promo_submissions (
			submitted_merchant_name, code, benefit_note, source_kind, self_checked, not_personal, status
		)
		SELECT
			'Shop',
			'CAP' || gs::text,
			'Скидка 10%',
			'telegram',
			false,
			true,
			'pending'
		FROM generate_series(1, $1) AS gs
	`, catalog.MaxIngestPendingSubmissions)

	pct := "percent"
	val15 := "15"

	// 1. New ingest candidate skips gracefully with UpsertSkippedQueueFull (no error, queue stays at cap).
	skipped, err := db.store.UpsertOffer(db.ctx, ingest.NormalizedOffer{
		SourceAdapter: ingest.AdapterTelegramChannel,
		SourceKind:    ingest.SourceKindOfficialPage,
		SourceKey:     "yandex_lavka_tg",
		ExternalID:    "msg_999:NEWCODE",
		SourceSeenAt:  now,
		MerchantID:    &lavkaID,
		OfferType:     "promo_code",
		Code:          "NEWCODE",
		Benefit:       ingest.ExtractedBenefit{Kind: &pct, Value: &val15},
	})
	require.NoError(t, err)
	assert.Equal(t, ingest.UpsertSkippedQueueFull, skipped.Action)

	var pendingCount int
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM promo_submissions WHERE status = 'pending'`).Scan(&pendingCount))
	assert.Equal(t, catalog.MaxIngestPendingSubmissions, pendingCount)

	// 2. Updates to already-published promo_codes still succeed even when pending queue is at ingest cap.
	upd, err := db.store.UpsertOffer(db.ctx, ingest.NormalizedOffer{
		SourceAdapter: ingest.AdapterTelegramChannel,
		SourceKind:    ingest.SourceKindOfficialPage,
		SourceKey:     "yandex_lavka_tg",
		ExternalID:    "msg_1:EXIST10",
		SourceSeenAt:  now.Add(time.Hour),
		MerchantID:    &lavkaID,
		OfferType:     "promo_code",
		Code:          "EXIST10",
		Benefit:       ingest.ExtractedBenefit{Kind: &pct, Value: &val15},
	})
	require.NoError(t, err)
	assert.Equal(t, ingest.UpsertTermsUpdated, upd.Action)
	assert.Equal(t, publishedOfferID, upd.OfferID)

	// 3. Human user submission STILL succeeds because ingest leaves 500 slots of headroom below MaxPendingSubmissions (2000).
	userSub, err := db.store.CreateSubmission(db.ctx, catalog.CreateSubmissionCommand{
		Input: catalog.NormalizedSubmissionInput{
			MerchantName: "Яндекс Лавка",
			MerchantID:   &lavkaID,
			Code:         "USEROK10",
			BenefitNote:  "Скидка 10%",
			SourceKind:   "telegram",
			SelfChecked:  true,
			NotPersonal:  true,
		},
		NewGuestSession: &catalog.NewGuestSessionParams{
			TokenHash: testHash("headroom-user"),
			Now:       now,
			ExpiresAt: now.Add(24 * time.Hour),
		},
		Now: now,
	})
	require.NoError(t, err)
	assert.Equal(t, catalog.SubmissionStatusPending, userSub.Status)
}

func TestIngestSourceStateChangeHashAndSnapshotSoftEnd(t *testing.T) {
	db := openCatalogTest(t)
	lavkaID := db.merchantWithMeta(t, "Яндекс Лавка", "food", true, "https://lavka.yandex.ru")
	actor := catalog.ModerationActor{Subject: "static-admin"}

	t1 := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Hour)
	t3 := t1.Add(2 * time.Hour)
	hash1 := "sha256-hash-1"
	hash2 := "sha256-hash-2"

	// Baseline -> unchanged -> terms_changed.
	r1, err := db.store.SaveSourceState(db.ctx, ingest.SourceStateUpdate{
		AdapterKind: ingest.AdapterOfficialPage,
		SourceKey:   "yandex.ru/legal/promocode_eda",
		SourceName:  "Правила",
		SourceURL:   "https://yandex.ru/legal/promocode_eda",
		MerchantID:  &lavkaID,
		Status:      ingest.CollectStatusOK,
		ChangeHash:  &hash1,
		SeenAt:      t1,
	})
	require.NoError(t, err)
	require.False(t, r1.TermsChanged)

	st1, found, err := db.store.GetSourceState(db.ctx, ingest.AdapterOfficialPage, "yandex.ru/legal/promocode_eda")
	require.NoError(t, err)
	require.True(t, found)
	require.NotNil(t, st1.TermsUpdatedAt)

	r2, err := db.store.SaveSourceState(db.ctx, ingest.SourceStateUpdate{
		AdapterKind: ingest.AdapterOfficialPage,
		SourceKey:   "yandex.ru/legal/promocode_eda",
		SourceName:  "Правила",
		SourceURL:   "https://yandex.ru/legal/promocode_eda",
		MerchantID:  &lavkaID,
		Status:      ingest.CollectStatusUnchanged,
		ChangeHash:  &hash1,
		SeenAt:      t2,
	})
	require.NoError(t, err)
	require.False(t, r2.TermsChanged)

	st2, _, err := db.store.GetSourceState(db.ctx, ingest.AdapterOfficialPage, "yandex.ru/legal/promocode_eda")
	require.NoError(t, err)
	require.True(t, st2.TermsUpdatedAt.Equal(*st1.TermsUpdatedAt))

	r3, err := db.store.SaveSourceState(db.ctx, ingest.SourceStateUpdate{
		AdapterKind: ingest.AdapterOfficialPage,
		SourceKey:   "yandex.ru/legal/promocode_eda",
		SourceName:  "Правила",
		SourceURL:   "https://yandex.ru/legal/promocode_eda",
		MerchantID:  &lavkaID,
		Status:      ingest.CollectStatusOK,
		ChangeHash:  &hash2,
		SeenAt:      t3,
	})
	require.NoError(t, err)
	require.True(t, r3.TermsChanged)

	var changeCount int
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM ingest_source_changes WHERE ingest_source_id = $1`, r1.SourceID).Scan(&changeCount))
	require.Equal(t, 2, changeCount) // baseline + terms_changed (not unchanged!)

	// Ingest -> publish -> soft-end missing snapshot offer without DELETE.
	fixedKind := "fixed"
	val200 := "200"
	curRUB := "RUB"
	subRes, err := db.store.UpsertOffer(db.ctx, ingest.NormalizedOffer{
		SourceAdapter:     ingest.AdapterOfficialPage,
		SourceKind:        ingest.SourceKindOfficialPage,
		SourceKey:         "vkusvill.ru/offers",
		SourceName:        "Акции ВкусВилл",
		ExternalID:        "page:OLDVV",
		SourceSeenAt:      t1,
		MerchantID:        &lavkaID,
		OfferType:         "promo_code",
		Code:              "OLDVV",
		Benefit:           ingest.ExtractedBenefit{Kind: &fixedKind, Value: &val200, Currency: &curRUB},
		PublicationStatus: ingest.QuarantinePending,
	})
	require.NoError(t, err)

	_, err = db.store.PublishSubmission(db.ctx, subRes.OfferID, catalog.PublishSubmissionInput{
		OfferCoreInput: catalog.OfferCoreInput{
			OfferType: "promo_code",
			Code:      new("OLDVV"),
			Category:  "food",
			Benefit:   catalog.OfferBenefitInput{Kind: "fixed", Value: new("200"), Currency: new("RUB")},
		},
		Conditions: &catalog.OfferConditionsInput{CustomerType: "all", Platform: "both"},
	}, actor)
	require.NoError(t, err)

	ended, err := db.store.EndMissingSnapshotOffers(db.ctx, ingest.AdapterOfficialPage, "vkusvill.ru/offers", []string{"page:NEWVV"}, t3)
	require.NoError(t, err)
	require.Equal(t, int64(1), ended)

	var endedLifecycle string
	var endedAt *time.Time
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		SELECT lifecycle, ended_at FROM promo_codes
		WHERE source_adapter = 'official_page' AND source_key = 'vkusvill.ru/offers' AND external_id = 'page:OLDVV'`).
		Scan(&endedLifecycle, &endedAt))
	require.Equal(t, "ended", endedLifecycle)
	require.NotNil(t, endedAt)

	// Reappearing ended offer reactivates cleanly and records 'reactivated' history.
	_, err = db.store.UpsertOffer(db.ctx, ingest.NormalizedOffer{
		SourceAdapter:     ingest.AdapterOfficialPage,
		SourceKind:        ingest.SourceKindOfficialPage,
		SourceKey:         "vkusvill.ru/offers",
		SourceName:        "Акции ВкусВилл",
		ExternalID:        "page:OLDVV",
		SourceSeenAt:      t3.Add(time.Hour),
		MerchantID:        &lavkaID,
		OfferType:         "promo_code",
		Code:              "OLDVV",
		Benefit:           ingest.ExtractedBenefit{Kind: &fixedKind, Value: &val200, Currency: &curRUB},
		PublicationStatus: ingest.QuarantinePending,
	})
	require.NoError(t, err)
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		SELECT lifecycle, ended_at FROM promo_codes
		WHERE source_adapter = 'official_page' AND source_key = 'vkusvill.ru/offers' AND external_id = 'page:OLDVV'`).
		Scan(&endedLifecycle, &endedAt))
	require.Equal(t, "active", endedLifecycle)
	require.Nil(t, endedAt)

	// Expired offer in promo_codes whose valid_until is extended into the future reactivates cleanly.
	pastUntil := t1.Add(-time.Hour)
	futureUntil := t3.Add(48 * time.Hour)
	expOfferID := uuid.New()
	db.exec(t, `
		INSERT INTO promo_codes (
			id, merchant_id, offer_type, code, category, benefit_kind, benefit_value, currency,
			valid_until, customer_type, platform, source_kind, source_adapter, source_key,
			external_id, change_hash, source_seen_at, publication_status, lifecycle
		) VALUES (
			$1, $2, 'promo_code', 'EXPVV', 'food', 'fixed', 200, 'RUB',
			$3, 'unknown', 'unknown', 'official_page', 'official_page', 'vkusvill.ru/offers',
			'page:EXPVV', 'expired-hash', $4, 'published', 'expired'
		)`, expOfferID, lavkaID, pastUntil, t1)

	expUpd, err := db.store.UpsertOffer(db.ctx, ingest.NormalizedOffer{
		SourceAdapter:     ingest.AdapterOfficialPage,
		SourceKind:        ingest.SourceKindOfficialPage,
		SourceKey:         "vkusvill.ru/offers",
		SourceName:        "Акции ВкусВилл",
		ExternalID:        "page:EXPVV",
		SourceSeenAt:      t3,
		MerchantID:        &lavkaID,
		OfferType:         "promo_code",
		Code:              "EXPVV",
		Benefit:           ingest.ExtractedBenefit{Kind: &fixedKind, Value: &val200, Currency: &curRUB},
		ValidUntil:        &futureUntil,
		PublicationStatus: ingest.QuarantinePending,
	})
	require.NoError(t, err)
	require.Equal(t, ingest.UpsertTermsUpdated, expUpd.Action)

	var expLifecycle string
	var reactivatedEndedAt *time.Time
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT lifecycle, ended_at FROM promo_codes WHERE id = $1`, expOfferID).Scan(&expLifecycle, &reactivatedEndedAt))
	require.Equal(t, "active", expLifecycle)
	require.Nil(t, reactivatedEndedAt)

	var reactivatedHistCnt int
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM offer_history WHERE offer_id = $1 AND event_type = 'reactivated'`, expOfferID).Scan(&reactivatedHistCnt))
	require.Equal(t, 1, reactivatedHistCnt)
}

func TestIngestPipelineEndToEndPostgres(t *testing.T) {
	db := openCatalogTest(t)
	db.merchantWithMeta(t, "Яндекс Лавка", "food", true, "https://lavka.yandex.ru")
	vvID := db.merchantWithMeta(t, "ВкусВилл", "food", true, "https://vkusvill.ru")

	lavkaHTML, err := os.ReadFile(filepath.Join("..", "..", "ingest", "testdata", "telegram_yandex_lavka.html"))
	require.NoError(t, err)
	vvHTML, err := os.ReadFile(filepath.Join("..", "..", "ingest", "testdata", "official_vkusvill_offers.html"))
	require.NoError(t, err)

	vvRemoved := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/s/yandex_lavka_tg":
			_, _ = w.Write(lavkaHTML)
		case "/offers/":
			w.Header().Set("Content-Type", "text/html")
			if vvRemoved {
				_, _ = w.Write([]byte(`<html><body><main><h1>Акции ВкусВилл</h1><p>Новых промокодов сейчас нет.</p></main></body></html>`))
				return
			}
			_, _ = w.Write(vvHTML)
		}
	}))
	defer srv.Close()

	fetcher := ingest.NewHTTPFetcher(ingest.FetchOptions{RequestDelay: 0, Client: srv.Client()})
	pipeline := ingest.NewPipeline(
		db.store,
		slog.New(slog.DiscardHandler),
		ingest.NewTelegramWebAdapter(fetcher, srv.URL),
		ingest.NewOfficialPageAdapter(fetcher),
	)

	sources := []ingest.SourceConfig{
		{
			Key:         "yandex_lavka_tg",
			AdapterKind: ingest.AdapterTelegramChannel,
			SourceKind:  ingest.SourceKindOfficialPage,
			DisplayName: "@yandex_lavka_tg",
			URL:         "https://t.me/s/yandex_lavka_tg",
			Enabled:     true,
			Defaults: ingest.SourceDefaults{
				IsOfficial:          true,
				DefaultMerchantName: "Яндекс Лавка",
				DefaultCategory:     "food",
			},
		},
		{
			Key:         "vkusvill.ru/offers",
			AdapterKind: ingest.AdapterOfficialPage,
			SourceKind:  ingest.SourceKindOfficialPage,
			DisplayName: "Акции ВкусВилл",
			URL:         srv.URL + "/offers/",
			Enabled:     true,
			Defaults: ingest.SourceDefaults{
				IsOfficial:          true,
				DefaultMerchantName: "ВкусВилл",
				DefaultCategory:     "food",
			},
		},
	}

	// 1. Initial ingest queues both candidates into promo_submissions (telegram + site), 0 in promo_codes.
	first, err := pipeline.RunOnce(db.ctx, sources)
	require.NoError(t, err)
	require.Equal(t, 2, first.OffersInserted)

	subs, total, err := db.store.ListAdminSubmissions(db.ctx, catalog.AdminSubmissionFilter{
		Page:   catalog.Page{Limit: 10},
		Status: catalog.SubmissionStatusPending,
	})
	require.NoError(t, err)
	require.Equal(t, int64(2), total)
	require.Len(t, subs, 2)

	var vvSubID uuid.UUID
	sourceKinds := map[string]string{}
	for _, s := range subs {
		sourceKinds[s.Code] = s.SourceKind
		if s.Code == "VV200" {
			vvSubID = s.ID
		}
	}
	assert.Equal(t, "telegram", sourceKinds["LAVKA25"])
	assert.Equal(t, "site", sourceKinds["VV200"])
	require.NotEqual(t, uuid.Nil, vvSubID)

	// 2. Second run is strictly idempotent: 0 inserted, 2 unchanged.
	second, err := pipeline.RunOnce(db.ctx, sources)
	require.NoError(t, err)
	require.Equal(t, 0, second.OffersInserted)
	require.Equal(t, 2, second.OffersUnchanged)
	require.Equal(t, 2, second.SourcesUnchanged)

	// 3. Moderator publishes VV200 -> subsequent ingest updates promo_codes without duplicating submissions.
	_, err = db.store.PublishSubmission(db.ctx, vvSubID, catalog.PublishSubmissionInput{
		MerchantID: &vvID,
		OfferCoreInput: catalog.OfferCoreInput{
			OfferType: "promo_code",
			Code:      new("VV200"),
			Category:  "food",
			Benefit:   catalog.OfferBenefitInput{Kind: "fixed", Value: new("200"), Currency: new("RUB")},
		},
		Conditions: &catalog.OfferConditionsInput{CustomerType: "new", Platform: "both"},
	}, catalog.ModerationActor{Subject: "static-admin"})
	require.NoError(t, err)

	third, err := pipeline.RunOnce(db.ctx, sources)
	require.NoError(t, err)
	require.Equal(t, 0, third.OffersInserted)
	require.Equal(t, 2, third.OffersUnchanged)

	var totalSubs int
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM promo_submissions`).Scan(&totalSubs))
	assert.Equal(t, 2, totalSubs)

	// 4. Remove VV200 from official page -> pipeline soft-ends published offer without DELETE.
	vvRemoved = true
	fourth, err := pipeline.RunOnce(db.ctx, sources)
	require.NoError(t, err)
	require.Equal(t, 1, fourth.OffersEnded)

	var vvLifecycle string
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		SELECT lifecycle FROM promo_codes
		WHERE source_adapter = 'official_page' AND source_key = 'vkusvill.ru/offers' AND external_id = 'page:VV200'`).
		Scan(&vvLifecycle))
	require.Equal(t, "ended", vvLifecycle)
}
