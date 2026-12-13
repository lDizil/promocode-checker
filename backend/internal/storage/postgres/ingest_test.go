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
	"github.com/stretchr/testify/require"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/ingest"
)

func TestIngestIdempotencyQuarantineAndCheckIsolation(t *testing.T) {
	db := openCatalogTest(t)

	lavkaID := db.merchantWithMeta(t, "Яндекс Лавка", "food", true, "https://lavka.yandex.ru")
	hiddenID := db.merchantWithMeta(t, "Скрытый магазин", "food", false, "https://hidden.example")
	archivedID := db.merchantWithMeta(t, "Архивный магазин", "food", false, "https://archived.example")
	db.flag(t, "merchant", &hiddenID, "visible", false)
	db.exec(t, `UPDATE merchants SET archived_at = clock_timestamp() WHERE id = $1`, archivedID)

	t1 := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(2 * time.Hour)
	t3 := t1.Add(4 * time.Hour)
	pct := "percent"
	val20 := "20"
	val25 := "25"
	catFood := "food"
	srcURL := "https://t.me/yandex_lavka_tg/2320"
	targetURL := "https://lavka.yandex.ru"

	baseOffer := ingest.NormalizedOffer{
		SourceAdapter:     ingest.AdapterTelegramChannel,
		SourceKind:        ingest.SourceKindOfficialPage,
		SourceKey:         "yandex_lavka_tg",
		SourceName:        "@yandex_lavka_tg",
		ExternalID:        "msg_2320:LAVKA20",
		SourceURL:         &srcURL,
		SourceSeenAt:      t1,
		MerchantID:        &lavkaID,
		OfferType:         "promo_code",
		Code:              "LAVKA20",
		Category:          &catFood,
		Benefit:           ingest.ExtractedBenefit{Kind: &pct, Value: &val20},
		CustomerType:      "new",
		Platform:          "app",
		TargetURL:         &targetURL,
		PublicationStatus: ingest.QuarantinePending,
	}

	// 1. Initial insert -> pending quarantine, created history, no promo_checks, NULL last_checked_at.
	res1, err := db.store.UpsertOffer(db.ctx, baseOffer)
	require.NoError(t, err)
	require.Equal(t, ingest.UpsertInserted, res1.Action)

	var (
		pubStatus      string
		seenAt         time.Time
		termsUpdated1  time.Time
		lastCheckedAt  *time.Time
		historyCount   int
		promoCheckCnt  int
		publicOfferCnt int
	)
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		SELECT publication_status, source_seen_at, terms_updated_at, last_checked_at
		FROM promo_codes WHERE id = $1`, res1.OfferID).Scan(&pubStatus, &seenAt, &termsUpdated1, &lastCheckedAt))
	require.Equal(t, "pending", pubStatus)
	require.True(t, seenAt.Equal(t1))
	require.Nil(t, lastCheckedAt)

	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM offer_history WHERE offer_id = $1`, res1.OfferID).Scan(&historyCount))
	require.Equal(t, 1, historyCount)
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM promo_checks WHERE promo_code_id = $1`, res1.OfferID).Scan(&promoCheckCnt))
	require.Equal(t, 0, promoCheckCnt)
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM public_offers WHERE id = $1`, res1.OfferID).Scan(&publicOfferCnt))
	require.Equal(t, 0, publicOfferCnt)

	// Simulate manual verification + publication by a moderator before re-ingest.
	checkedAt := t1.Add(30 * time.Minute)
	db.exec(t, `
		UPDATE promo_codes
		SET publication_status = 'published', last_checked_at = $2, verification_method = 'manual'
		WHERE id = $1`, res1.OfferID, checkedAt)

	// 2. Re-run with identical terms (same change_hash) -> updates source_seen_at ONLY!
	sameOffer := baseOffer
	sameOffer.SourceSeenAt = t2
	res2, err := db.store.UpsertOffer(db.ctx, sameOffer)
	require.NoError(t, err)
	require.Equal(t, ingest.UpsertSeenUnchanged, res2.Action)
	require.Equal(t, res1.OfferID, res2.OfferID)

	var termsUpdated2 time.Time
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		SELECT publication_status, source_seen_at, terms_updated_at, last_checked_at
		FROM promo_codes WHERE id = $1`, res1.OfferID).Scan(&pubStatus, &seenAt, &termsUpdated2, &lastCheckedAt))
	require.Equal(t, "published", pubStatus)
	require.True(t, seenAt.Equal(t2))
	require.True(t, termsUpdated2.Equal(termsUpdated1))
	require.NotNil(t, lastCheckedAt)
	require.True(t, lastCheckedAt.Equal(checkedAt))
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM offer_history WHERE offer_id = $1`, res1.OfferID).Scan(&historyCount))
	require.Equal(t, 1, historyCount)

	// 3. Re-run with changed benefit (new change_hash) -> updates terms_updated_at & offer_history, preserves last_checked_at & publication_status!
	changedOffer := baseOffer
	changedOffer.SourceSeenAt = t3
	changedOffer.Benefit.Value = &val25
	res3, err := db.store.UpsertOffer(db.ctx, changedOffer)
	require.NoError(t, err)
	require.Equal(t, ingest.UpsertTermsUpdated, res3.Action)

	var (
		termsUpdated3 time.Time
		lifecycle     string
		benefitVal    string
	)
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		SELECT publication_status, lifecycle, benefit_value::text, source_seen_at, terms_updated_at, last_checked_at
		FROM promo_codes WHERE id = $1`, res1.OfferID).Scan(&pubStatus, &lifecycle, &benefitVal, &seenAt, &termsUpdated3, &lastCheckedAt))
	require.Equal(t, "published", pubStatus)
	require.Equal(t, "changed", lifecycle)
	require.Equal(t, "25", benefitVal)
	require.True(t, seenAt.Equal(t3))
	require.True(t, termsUpdated3.After(termsUpdated2))
	require.NotNil(t, lastCheckedAt)
	require.True(t, lastCheckedAt.Equal(checkedAt))
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM promo_checks WHERE promo_code_id = $1`, res1.OfferID).Scan(&promoCheckCnt))
	require.Equal(t, 0, promoCheckCnt)
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM offer_history WHERE offer_id = $1`, res1.OfferID).Scan(&historyCount))
	require.Equal(t, 2, historyCount)

	// 3b. Re-ingest published offer when benefit becomes unformalisable -> demotes back to pending instead of violating CHECK.
	unformalOffer := baseOffer
	unformalOffer.SourceSeenAt = t3.Add(time.Hour)
	unformalOffer.Benefit = ingest.ExtractedBenefit{}
	_, err = db.store.UpsertOffer(db.ctx, unformalOffer)
	require.NoError(t, err)
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT publication_status FROM promo_codes WHERE id = $1`, res1.OfferID).Scan(&pubStatus))
	require.Equal(t, "pending", pubStatus)

	// 4. Hidden, archived, and unresolved merchants never auto-publish.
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

		var status string
		require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT publication_status FROM promo_codes WHERE id = $1`, out.OfferID).Scan(&status))
		require.Equal(t, "pending", status)
		_, getErr := db.store.GetOffer(db.ctx, out.OfferID)
		require.ErrorIs(t, getErr, catalog.ErrNotFound)
	}
}

func TestIngestSourceStateChangeHashAndSnapshotSoftEnd(t *testing.T) {
	db := openCatalogTest(t)
	lavkaID := db.merchantWithMeta(t, "Яндекс Лавка", "food", true, "https://lavka.yandex.ru")

	t1 := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Hour)
	t3 := t1.Add(2 * time.Hour)
	hash1 := "sha256-hash-1"
	hash2 := "sha256-hash-2"

	// Baseline -> unchanged -> terms_changed -> blocked.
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

	// Soft-end missing snapshot offer without DELETE.
	_, err = db.store.UpsertOffer(db.ctx, ingest.NormalizedOffer{
		SourceAdapter:     ingest.AdapterOfficialPage,
		SourceKind:        ingest.SourceKindOfficialPage,
		SourceKey:         "vkusvill.ru/offers",
		SourceName:        "Акции ВкусВилл",
		ExternalID:        "page:OLDVV",
		SourceSeenAt:      t1,
		MerchantID:        &lavkaID,
		OfferType:         "promo_code",
		Code:              "OLDVV",
		PublicationStatus: ingest.QuarantinePending,
	})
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
		PublicationStatus: ingest.QuarantinePending,
	})
	require.NoError(t, err)
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		SELECT lifecycle, ended_at FROM promo_codes
		WHERE source_adapter = 'official_page' AND source_key = 'vkusvill.ru/offers' AND external_id = 'page:OLDVV'`).
		Scan(&endedLifecycle, &endedAt))
	require.Equal(t, "active", endedLifecycle)
	require.Nil(t, endedAt)

	// Expired offer whose valid_until is extended into the future reactivates cleanly and records 'reactivated' history.
	pastUntil := t1.Add(-time.Hour)
	futureUntil := t3.Add(48 * time.Hour)
	expiredOffer := ingest.NormalizedOffer{
		SourceAdapter:     ingest.AdapterOfficialPage,
		SourceKind:        ingest.SourceKindOfficialPage,
		SourceKey:         "vkusvill.ru/offers",
		SourceName:        "Акции ВкусВилл",
		ExternalID:        "page:EXPVV",
		SourceSeenAt:      t1,
		MerchantID:        &lavkaID,
		OfferType:         "promo_code",
		Code:              "EXPVV",
		ValidUntil:        &pastUntil,
		PublicationStatus: ingest.QuarantinePending,
	}
	expIns, err := db.store.UpsertOffer(db.ctx, expiredOffer)
	require.NoError(t, err)

	var expLifecycle string
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT lifecycle FROM promo_codes WHERE id = $1`, expIns.OfferID).Scan(&expLifecycle))
	require.Equal(t, "expired", expLifecycle)

	expiredOffer.SourceSeenAt = t3
	expiredOffer.ValidUntil = &futureUntil
	expUpd, err := db.store.UpsertOffer(db.ctx, expiredOffer)
	require.NoError(t, err)
	require.Equal(t, ingest.UpsertTermsUpdated, expUpd.Action)

	var reactivatedEndedAt *time.Time
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT lifecycle, ended_at FROM promo_codes WHERE id = $1`, expIns.OfferID).Scan(&expLifecycle, &reactivatedEndedAt))
	require.Equal(t, "active", expLifecycle)
	require.Nil(t, reactivatedEndedAt)

	var reactivatedHistCnt int
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM offer_history WHERE offer_id = $1 AND event_type = 'reactivated'`, expIns.OfferID).Scan(&reactivatedHistCnt))
	require.Equal(t, 1, reactivatedHistCnt)
}

func TestIngestPipelineEndToEndPostgres(t *testing.T) {
	db := openCatalogTest(t)
	db.merchantWithMeta(t, "Яндекс Лавка", "food", true, "https://lavka.yandex.ru")
	db.merchantWithMeta(t, "ВкусВилл", "food", true, "https://vkusvill.ru")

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

	first, err := pipeline.RunOnce(db.ctx, sources)
	require.NoError(t, err)
	require.Equal(t, 2, first.OffersInserted)

	second, err := pipeline.RunOnce(db.ctx, sources)
	require.NoError(t, err)
	require.Equal(t, 0, second.OffersInserted)
	require.Equal(t, 2, second.OffersUnchanged)
	require.Equal(t, 2, second.SourcesUnchanged)

	// Remove last code from official page -> pipeline soft-ends it without DELETE.
	vvRemoved = true
	third, err := pipeline.RunOnce(db.ctx, sources)
	require.NoError(t, err)
	require.Equal(t, 1, third.OffersEnded)

	var vvLifecycle string
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		SELECT lifecycle FROM promo_codes
		WHERE source_adapter = 'official_page' AND source_key = 'vkusvill.ru/offers' AND external_id = 'page:VV200'`).
		Scan(&vvLifecycle))
	require.Equal(t, "ended", vvLifecycle)
}
