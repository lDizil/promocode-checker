package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/lDizil/promocode-checker/backend/internal/auth"
	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/httpapi/oas"
	"github.com/lDizil/promocode-checker/backend/internal/storage/postgres"
)

func TestOfferAndSearchHTTPRoutesAndCompatibility(t *testing.T) {
	merchantUUID := uuid.MustParse("aaaa1111-1111-1111-1111-111111111111")
	offerUUID := uuid.MustParse("bbbb2222-2222-2222-2222-222222222222")
	desc := "Выгода при оплате картой"
	rub := "RUB"
	availReason := "Требуется зарубежная карта"
	sourceName := "Официальный сайт"
	histDesc := "Первичная публикация"

	sampleOffer := catalog.Offer{
		ID:               offerUUID,
		Type:             "free_credit",
		MerchantID:       merchantUUID,
		Merchant:         catalog.OfferMerchant{ID: merchantUUID, Slug: merchantUUID.String(), Name: "Selectel", SiteURL: "https://selectel.ru"},
		Title:            "4 000 ₽ на серверы",
		DescriptionShort: &desc,
		Category:         "Облака и VPS",
		CategorySlug:     "free/cloud",
		Value:            catalog.OfferValue{Kind: "credit", Amount: 4000, Currency: &rub},
		Conditions:       catalog.OfferConditions{CustomerType: "new", Platform: "web", Requirements: []string{"phone"}},
		Availability:     &catalog.OfferAvailability{Status: "partial", Reason: &availReason},
		Source:           &catalog.OfferSource{Kind: "official_page", Name: &sourceName},
		ApplyURL:         "https://selectel.ru/grant",
		TargetURL:        "https://selectel.ru/grant",
		AdMarking:        &catalog.AdMarking{Advertiser: "ООО Селектел", INN: "7810000001", ERID: "2SDnjd1"},
		Lifecycle:        "active",
		History: []catalog.OfferHistoryItem{
			{ID: uuid.New(), Date: time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC), EventType: "created", Title: "Добавлен", Description: &histDesc, State: "current"},
		},
	}

	var capturedFilter catalog.OfferFilter
	var capturedPromoFilter catalog.PromoFilter
	var updatedPatch catalog.OfferPatch
	var hiddenID uuid.UUID

	offersSvc := offerServiceStub{
		listMerchantsFiltered: func(f catalog.MerchantFilter) (catalog.PageResult[catalog.Merchant], error) {
			if f.Category != "free/cloud" || f.Featured == nil || !*f.Featured || f.Query != "select" {
				t.Fatalf("unexpected merchant filter: %+v", f)
			}
			return catalog.PageResult[catalog.Merchant]{Items: []catalog.Merchant{{ID: merchantUUID, Name: "Selectel", SiteURL: "https://selectel.ru", VerificationEnabled: true}}, Limit: 20}, nil
		},
		listOffers: func(f catalog.OfferFilter) (catalog.OfferPageResult, error) {
			capturedFilter = f
			return catalog.OfferPageResult{Items: []catalog.Offer{sampleOffer}, Total: 1, Limit: 20}, nil
		},
		listMerchantOffers: func(id uuid.UUID, f catalog.OfferFilter) (catalog.MerchantOffersResult, error) {
			capturedFilter = f
			return catalog.MerchantOffersResult{
				Merchant: catalog.MerchantProfile{
					MerchantSummary: catalog.MerchantSummary{ID: id, Slug: id.String(), Name: "Selectel", SiteURL: "https://selectel.ru", Category: "Облака и VPS", CategorySlug: "free/cloud", OfferCount: 1, VerificationEnabled: true},
					HowToApply:      []string{"Зарегистрируйтесь"},
					FAQ:             []catalog.MerchantFAQItem{{Question: "Сколько дней?", Answer: "60"}},
				},
				Items: []catalog.Offer{sampleOffer},
				Total: 1,
				Limit: 20,
			}, nil
		},
		getOffer: func(id uuid.UUID) (catalog.Offer, error) {
			if id != offerUUID {
				return catalog.Offer{}, catalog.ErrNotFound
			}
			return sampleOffer, nil
		},
		getRecentOffers: func() (catalog.RecentOffersResult, error) {
			return catalog.RecentOffersResult{VerifiedToday: 4, MerchantsCount: 2, JustNow: []catalog.Offer{sampleOffer}, EarlierToday: []catalog.Offer{}}, nil
		},
		searchCatalog: func(f catalog.OfferFilter) (catalog.SearchResult, error) {
			capturedFilter = f
			return catalog.SearchResult{Query: f.Query, Offers: []catalog.Offer{sampleOffer}, OffersTotal: 1, Limit: 20}, nil
		},
		suggestSearch: func(q string, _ int) (catalog.SearchSuggestResult, error) {
			return catalog.SearchSuggestResult{
				Items:      []catalog.SearchSuggestItem{{Kind: "query", ID: "query:" + q, Title: q}},
				DidYouMean: &catalog.DidYouMean{MerchantID: merchantUUID, Name: "Selectel", Slug: merchantUUID.String()},
			}, nil
		},
	}

	catalogSvc := catalog.New(repositoryStub{
		listPromoCodes: func(f catalog.PromoFilter) ([]catalog.PromoCode, error) {
			capturedPromoFilter = f
			return nil, nil
		},
	})

	offerWriter := offerWriterStub{
		update: func(_ uuid.UUID, patch catalog.OfferPatch) error {
			updatedPatch = patch
			return nil
		},
		hide: func(id uuid.UUID) error {
			hiddenID = id
			return nil
		},
	}

	authenticator, err := auth.NewAuthenticator(auth.Config{StaticAdminToken: testAdminToken})
	if err != nil {
		t.Fatal(err)
	}
	h, err := New(Dependencies{
		Catalog:        catalogSvc,
		Offers:         offersSvc,
		Writer:         writerStub{},
		OfferWriter:    offerWriter,
		AdminMerchants: adminMerchantsStub{},
		Auth:           authenticator,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Filtered merchants endpoint forwards category, featured, search.
	wMerchants := performHTTPGet(t, h, "/api/v1/merchants?category=free%2Fcloud&featured=true&search=select")
	if wMerchants.Code != http.StatusOK {
		t.Fatalf("merchants status = %d: %s", wMerchants.Code, wMerchants.Body)
	}

	// 2. Promocodes server filters forwarded without breaking v1 DTO.
	wPromos := performHTTPGet(t, h, "/api/v1/promocodes?customer_type=new&min_order_max=100000&sort=fresh")
	if wPromos.Code != http.StatusOK {
		t.Fatalf("promocodes status = %d: %s", wPromos.Code, wPromos.Body)
	}
	if capturedPromoFilter.CustomerType != "new" || capturedPromoFilter.MinOrderMax == nil || *capturedPromoFilter.MinOrderMax != 100000 || capturedPromoFilter.Sort != "fresh" {
		t.Fatalf("unexpected promo filter forwarded: %+v", capturedPromoFilter)
	}

	// 3. /api/v1/offers parses multi-value enums, flags, and defaults include_ended=true.
	wOffers := performHTTPGet(t, h, "/api/v1/offers?kind=free&type=free_credit&type=free_tier&available_in_rf=true&no_card=true&no_kyc=true&forever=true&reliable_only=true&audience=business&lifecycle=active&sort=value")
	if wOffers.Code != http.StatusOK {
		t.Fatalf("offers status = %d: %s", wOffers.Code, wOffers.Body)
	}
	if !capturedFilter.IncludeEnded || !capturedFilter.NoCard || !capturedFilter.NoKYC || !capturedFilter.Forever || !capturedFilter.ReliableOnly || len(capturedFilter.OfferTypes) != 2 || capturedFilter.Sort != "value" {
		t.Fatalf("unexpected offer filter parsed: %+v", capturedFilter)
	}

	// 4. /api/v1/merchants/{id}/offers returns MerchantOffersPage.
	wMerchantOffers := performHTTPGet(t, h, "/api/v1/merchants/"+merchantUUID.String()+"/offers?include_ended=false")
	if wMerchantOffers.Code != http.StatusOK {
		t.Fatalf("merchant offers status = %d: %s", wMerchantOffers.Code, wMerchantOffers.Body)
	}
	if capturedFilter.IncludeEnded {
		t.Fatal("expected include_ended=false to be forwarded")
	}

	// 5. /api/v1/offers/recent, /api/v1/offers/{id}, /api/v1/search, /api/v1/search/suggest return valid OpenAPI JSON.
	for _, path := range []string{
		"/api/v1/offers/recent",
		"/api/v1/offers/" + offerUUID.String(),
		"/api/v1/search?q=облако",
		"/api/v1/search/suggest?q=select&limit=5",
	} {
		w := performHTTPGet(t, h, path)
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d: %s", path, w.Code, w.Body)
		}
	}

	// 6. Malformed query string and invalid UUID return clean 400.
	assertCatalogWriteError(t, performHTTPGet(t, h, "/api/v1/search?q=%ZZ"), http.StatusBadRequest, "invalid query string")
	assertCatalogWriteError(t, performHTTPGet(t, h, "/api/v1/offers/not-a-uuid"), http.StatusBadRequest, "offer ID must be a UUID")
	assertCatalogWriteError(t, performHTTPGet(t, h, "/api/v1/merchants/not-a-uuid/offers"), http.StatusBadRequest, "merchant ID must be a UUID")

	// 7. Write routes require bearer and forward PATCH / DELETE offer payloads.
	assertCatalogWriteError(t, performCatalogWrite(t, h, http.MethodPatch, "/api/v1/offers/"+offerUUID.String(), "", `{"title":"x"}`), http.StatusUnauthorized, "unauthorized")
	wPatch := performCatalogWrite(t, h, http.MethodPatch, "/api/v1/offers/"+offerUUID.String(), "Bearer "+testAdminToken, `{
		"lifecycle":"ended",
		"gotchas":["Только первый проект"],
		"availability":{"status":"no","reason":"Недоступно из РФ"},
		"ad_marking":{"advertiser":"ООО Тест","inn":"7701234567","erid":"2SDnj1"}
	}`)
	assertCatalogWriteNoContent(t, wPatch)
	if updatedPatch.Lifecycle == nil || *updatedPatch.Lifecycle != "ended" || !updatedPatch.Gotchas.Set || !updatedPatch.AdMarking.Set || updatedPatch.AdMarking.Value == nil {
		t.Fatalf("unexpected offer patch: %+v", updatedPatch)
	}

	wDelete := performCatalogWrite(t, h, http.MethodDelete, "/api/v1/offers/"+offerUUID.String(), "Bearer "+testAdminToken, "")
	assertCatalogWriteNoContent(t, wDelete)
	if hiddenID != offerUUID {
		t.Fatalf("hiddenID = %s, want %s", hiddenID, offerUUID)
	}

	var recentDTO oas.RecentOffersResponse
	wRecent := performHTTPGet(t, h, "/api/v1/offers/recent")
	if err := json.Unmarshal(wRecent.Body.Bytes(), &recentDTO); err != nil {
		t.Fatal(err)
	}
	if recentDTO.Stats.VerifiedToday != 4 || len(recentDTO.JustNow) != 1 {
		t.Fatalf("unexpected recent response: %+v", recentDTO)
	}
}

func performHTTPGet(t *testing.T, h http.Handler, target string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

type offerServiceStub struct {
	listMerchantsFiltered func(catalog.MerchantFilter) (catalog.PageResult[catalog.Merchant], error)
	listOffers            func(catalog.OfferFilter) (catalog.OfferPageResult, error)
	listMerchantOffers    func(uuid.UUID, catalog.OfferFilter) (catalog.MerchantOffersResult, error)
	getOffer              func(uuid.UUID) (catalog.Offer, error)
	getRecentOffers       func() (catalog.RecentOffersResult, error)
	searchCatalog         func(catalog.OfferFilter) (catalog.SearchResult, error)
	suggestSearch         func(string, int) (catalog.SearchSuggestResult, error)
}

func (s offerServiceStub) ListMerchantsFiltered(_ context.Context, filter catalog.MerchantFilter) (catalog.PageResult[catalog.Merchant], error) {
	return s.listMerchantsFiltered(filter)
}

func (s offerServiceStub) ListOffers(_ context.Context, filter catalog.OfferFilter) (catalog.OfferPageResult, error) {
	return s.listOffers(filter)
}

func (s offerServiceStub) ListMerchantOffers(_ context.Context, id uuid.UUID, filter catalog.OfferFilter) (catalog.MerchantOffersResult, error) {
	return s.listMerchantOffers(id, filter)
}

func (s offerServiceStub) GetOffer(_ context.Context, id uuid.UUID) (catalog.Offer, error) {
	return s.getOffer(id)
}

func (s offerServiceStub) GetRecentOffers(_ context.Context) (catalog.RecentOffersResult, error) {
	return s.getRecentOffers()
}

func (s offerServiceStub) SearchCatalog(_ context.Context, filter catalog.OfferFilter) (catalog.SearchResult, error) {
	return s.searchCatalog(filter)
}

func (s offerServiceStub) SuggestSearch(_ context.Context, query string, limit int) (catalog.SearchSuggestResult, error) {
	return s.suggestSearch(query, limit)
}

type offerWriterStub struct {
	update func(uuid.UUID, catalog.OfferPatch) error
	hide   func(uuid.UUID) error
}

func (s offerWriterStub) UpdateOffer(_ context.Context, id uuid.UUID, patch catalog.OfferPatch) error {
	return s.update(id, patch)
}

func (s offerWriterStub) HideOffer(_ context.Context, id uuid.UUID) error {
	return s.hide(id)
}

func TestOffersSearchAndHistoryIntegrationWithPostgres(t *testing.T) {
	dsn := os.Getenv("PROMOCODE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set PROMOCODE_TEST_DATABASE_URL to an empty, migrated PostgreSQL test database")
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

	var mID, oID uuid.UUID
	require.NoError(t, tx.QueryRow(ctx, `
		INSERT INTO merchants (name, site_url, category, featured)
		VALUES ('Yandex Cloud', 'https://yandex.cloud', 'free/cloud', true)
		RETURNING id
	`).Scan(&mID))
	require.NoError(t, tx.QueryRow(ctx, `
		INSERT INTO promo_codes (
			merchant_id, offer_type, title, category, publication_status,
			benefit_kind, benefit_value, currency, benefit_duration_days,
			customer_type, available_in_rf, requirements, clock_start,
			ad_advertiser, ad_inn, ad_erid, verification_score, last_checked_at
		) VALUES (
			$1, 'free_credit', '4 000 ₽ на запуск облачных сервисов', 'free/cloud', 'published',
			'credit', 4000, 'RUB', 60,
			'new', 'yes', ARRAY['phone'], 'activation',
			'ООО Яндекс.Облако', '7704458262', '2SDnjy99', 88, now() - interval '15 minutes'
		) RETURNING id
	`, mID).Scan(&oID))

	store := postgres.NewCatalog(tx)
	authenticator, err := auth.NewAuthenticator(auth.Config{StaticAdminToken: testAdminToken})
	require.NoError(t, err)

	h, err := New(Dependencies{
		Catalog:        catalog.New(store),
		Offers:         catalog.NewOfferService(store),
		Writer:         catalog.NewEditor(store),
		OfferWriter:    catalog.NewOfferEditor(store),
		AdminMerchants: catalog.NewAdminService(store),
		Auth:           authenticator,
	})
	require.NoError(t, err)

	// Search by Cyrillic "яндекс" finds Yandex Cloud offer and merchant.
	searchRes := getJSON[oas.SearchResponse](t, h, "/api/v1/search?q=%D1%8F%D0%BD%D0%B4%D0%B5%D0%BA%D1%81&kind=free", http.StatusOK)
	require.Equal(t, int64(1), searchRes.MerchantsTotal)
	require.Equal(t, int64(1), searchRes.OffersTotal)
	require.Equal(t, oID, searchRes.Offers[0].ID)
	require.False(t, searchRes.Offers[0].AdMarking.Null)

	// Suggest returns did_you_mean on minor typo.
	suggestTypo := getJSON[oas.SearchSuggestResponse](t, h, "/api/v1/search/suggest?q=yandx%20clod", http.StatusOK)
	require.Empty(t, suggestTypo.Items)

	suggestTypoName := getJSON[oas.SearchSuggestResponse](t, h, "/api/v1/search/suggest?q=Yandx%20Clod", http.StatusOK)
	require.False(t, suggestTypoName.DidYouMean.Null)
	require.Equal(t, mID, suggestTypoName.DidYouMean.Value.MerchantID)

	// Merchant profile + offers endpoint.
	merchantOffers := getJSON[oas.MerchantOffersPage](t, h, "/api/v1/merchants/"+mID.String()+"/offers", http.StatusOK)
	require.Equal(t, "Облака и VPS", merchantOffers.Merchant.Category)
	require.Len(t, merchantOffers.Items, 1)

	// Recent endpoint includes offer in just_now.
	recent := getJSON[oas.RecentOffersResponse](t, h, "/api/v1/offers/recent", http.StatusOK)
	require.Equal(t, int64(1), recent.Stats.VerifiedToday)
	require.Len(t, recent.JustNow, 1)

	// Patch lifecycle to ended -> card stays readable and accumulates history.
	wPatch := performCatalogWrite(t, h, http.MethodPatch, "/api/v1/offers/"+oID.String(), "Bearer "+testAdminToken, `{
		"lifecycle":"ended",
		"history_description":"Акция завершена досрочно"
	}`)
	assertCatalogWriteNoContent(t, wPatch)

	after := getJSON[oas.Offer](t, h, "/api/v1/offers/"+oID.String(), http.StatusOK)
	require.Equal(t, oas.OfferLifecycleEnded, after.Lifecycle)
	require.False(t, after.EndedAt.Null)
	require.NotEmpty(t, after.History)
	require.Equal(t, oas.OfferHistoryEventTypeEnded, after.History[len(after.History)-1].EventType)
}
