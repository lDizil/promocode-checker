package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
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
	custNew := "new"
	stepDesc := "Создайте аккаунт"

	sampleProfile := catalog.MerchantProfile{
		MerchantSummary: catalog.MerchantSummary{
			ID: merchantUUID, Slug: merchantUUID.String(), Name: "Selectel",
			SiteURL: "https://selectel.ru", Category: "Облака и VPS",
			CategorySlug: "free/cloud", OfferCount: 1, Featured: true, VerificationEnabled: true,
		},
		HowToApply: []string{"Зарегистрируйтесь"},
		FAQ:        []catalog.MerchantFAQItem{{Question: "Сколько дней?", Answer: "60"}},
	}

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
		Conditions:       catalog.OfferConditions{CustomerType: "new", Platform: "web", Requirements: []string{"phone"}, StackableWith: nil},
		Availability:     &catalog.OfferAvailability{Status: "partial", Reason: &availReason},
		Eligibility:      &catalog.OfferEligibility{Region: "РФ", AccountType: "Новый", AccountRule: "Только новые", Duration: "60 дней"},
		HowToGet:         []catalog.OfferHowToGetStep{{Title: "Регистрация", Description: &stepDesc}},
		FailReasons:      []catalog.FailReasonStat{{Reason: "min_order", Count: 2}},
		Source:           &catalog.OfferSource{Kind: "official_page", Name: &sourceName},
		ApplyURL:         "https://selectel.ru/grant",
		TargetURL:        "https://selectel.ru/grant",
		AdMarking:        &catalog.AdMarking{Advertiser: "ООО Селектел", INN: "7810000001", ERID: "2SDnjd1"},
		Verification: catalog.OfferVerification{
			CheckContext: &catalog.CheckContext{CustomerType: &custNew},
		},
		Lifecycle: "active",
		History: []catalog.OfferHistoryItem{
			{ID: uuid.New(), Date: time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC), EventType: "created", Title: "Добавлен", Description: &histDesc, State: "current"},
		},
	}

	var capturedFilter catalog.OfferFilter
	var capturedPromoFilter catalog.PromoFilter

	offersSvc := offerServiceStub{
		listMerchantProfiles: func(f catalog.MerchantFilter) (catalog.MerchantProfilePageResult, error) {
			if f.Category != "free/cloud" || f.Featured == nil || !*f.Featured || f.Query != "select" {
				t.Fatalf("unexpected merchant filter: %+v", f)
			}
			return catalog.MerchantProfilePageResult{Items: []catalog.MerchantProfile{sampleProfile}, Total: 1, Limit: 20}, nil
		},
		getMerchantProfile: func(id uuid.UUID) (catalog.MerchantProfile, error) {
			if id != merchantUUID {
				return catalog.MerchantProfile{}, catalog.ErrNotFound
			}
			return sampleProfile, nil
		},
		listOffers: func(f catalog.OfferFilter) (catalog.OfferPageResult, error) {
			capturedFilter = f
			return catalog.OfferPageResult{Items: []catalog.Offer{sampleOffer}, Total: 1, Limit: 20}, nil
		},
		listMerchantOffers: func(_ uuid.UUID, f catalog.OfferFilter) (catalog.MerchantOffersResult, error) {
			capturedFilter = f
			return catalog.MerchantOffersResult{
				Merchant: sampleProfile,
				Items:    []catalog.Offer{sampleOffer},
				Total:    1,
				Limit:    20,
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

	authenticator, err := auth.NewAuthenticator(auth.Config{StaticAdminToken: testAdminToken})
	if err != nil {
		t.Fatal(err)
	}
	h, err := New(Dependencies{
		Catalog:        catalogSvc,
		Offers:         offersSvc,
		Writer:         writerStub{},
		AdminMerchants: adminMerchantsStub{},
		Auth:           authenticator,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Filtered merchants endpoint returns enriched MerchantSummary/MerchantDto fields + total.
	wMerchants := performHTTPGet(t, h, "/api/v1/merchants?category=free%2Fcloud&featured=true&search=select")
	if wMerchants.Code != http.StatusOK {
		t.Fatalf("merchants status = %d: %s", wMerchants.Code, wMerchants.Body)
	}
	var mPage oas.MerchantPage
	if err := json.Unmarshal(wMerchants.Body.Bytes(), &mPage); err != nil {
		t.Fatal(err)
	}
	if !mPage.Total.Set || mPage.Total.Value != 1 || len(mPage.Items) != 1 || mPage.Items[0].CategorySlug.Value != "free/cloud" {
		t.Fatalf("unexpected enriched merchant page: %+v", mPage)
	}

	// 2. Single merchant endpoint returns full MerchantDto fields (how_to_apply, faq, category).
	wMerchant := performHTTPGet(t, h, "/api/v1/merchants/"+merchantUUID.String())
	if wMerchant.Code != http.StatusOK {
		t.Fatalf("merchant status = %d: %s", wMerchant.Code, wMerchant.Body)
	}
	var mDetail oas.Merchant
	if err := json.Unmarshal(wMerchant.Body.Bytes(), &mDetail); err != nil {
		t.Fatal(err)
	}
	if len(mDetail.HowToApply) != 1 || len(mDetail.Faq) != 1 || mDetail.Category.Value != "Облака и VPS" {
		t.Fatalf("unexpected enriched merchant detail: %+v", mDetail)
	}

	// 3. Promocodes server filters forwarded without breaking v1 DTO.
	wPromos := performHTTPGet(t, h, "/api/v1/promocodes?customer_type=new&min_order_max=100000&sort=fresh")
	if wPromos.Code != http.StatusOK {
		t.Fatalf("promocodes status = %d: %s", wPromos.Code, wPromos.Body)
	}
	if capturedPromoFilter.CustomerType != "new" || capturedPromoFilter.MinOrderMax == nil || *capturedPromoFilter.MinOrderMax != 100000 || capturedPromoFilter.Sort != "fresh" {
		t.Fatalf("unexpected promo filter forwarded: %+v", capturedPromoFilter)
	}

	// 4. /api/v1/offers parses multi-value enums, flags, and defaults include_ended=true.
	wOffers := performHTTPGet(t, h, "/api/v1/offers?kind=free&type=free_credit&type=free_tier&available_in_rf=true&no_card=true&no_kyc=true&forever=true&reliable_only=true&audience=business&lifecycle=active&sort=value")
	if wOffers.Code != http.StatusOK {
		t.Fatalf("offers status = %d: %s", wOffers.Code, wOffers.Body)
	}
	if !capturedFilter.IncludeEnded || !capturedFilter.NoCard || !capturedFilter.NoKYC || !capturedFilter.Forever || !capturedFilter.ReliableOnly || len(capturedFilter.OfferTypes) != 2 || capturedFilter.Sort != "value" {
		t.Fatalf("unexpected offer filter parsed: %+v", capturedFilter)
	}

	// 5. /api/v1/offers/{id} preserves stackable_with=null, top-level fail_reasons, eligibility, how_to_get, and nullable check_context fields.
	wOffer := performHTTPGet(t, h, "/api/v1/offers/"+offerUUID.String())
	if wOffer.Code != http.StatusOK {
		t.Fatalf("offer status = %d: %s", wOffer.Code, wOffer.Body)
	}
	rawBody := wOffer.Body.String()
	for _, wantSubstr := range []string{
		`"stackable_with":null`,
		`"fail_reasons":[{"reason":"min_order","count":2}]`,
		`"eligibility":{"region":"РФ"`,
		`"how_to_get":[{"title":"Регистрация","description":"Создайте аккаунт"}]`,
		`"check_context":{"customer_type":"new","platform":null}`,
	} {
		if !strings.Contains(rawBody, wantSubstr) {
			t.Fatalf("offer JSON missing %q: %s", wantSubstr, rawBody)
		}
	}

	// 6. /api/v1/merchants/{id}/offers, /offers/recent, /search, /search/suggest return 200.
	wMerchantOffers := performHTTPGet(t, h, "/api/v1/merchants/"+merchantUUID.String()+"/offers?include_ended=false")
	if wMerchantOffers.Code != http.StatusOK || capturedFilter.IncludeEnded {
		t.Fatalf("merchant offers status = %d, includeEnded=%v", wMerchantOffers.Code, capturedFilter.IncludeEnded)
	}
	for _, path := range []string{
		"/api/v1/offers/recent",
		"/api/v1/search?q=облако",
		"/api/v1/search/suggest?q=select&limit=5",
	} {
		w := performHTTPGet(t, h, path)
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d: %s", path, w.Code, w.Body)
		}
	}

	// 7. Malformed query string and invalid UUID return clean 400.
	assertCatalogWriteError(t, performHTTPGet(t, h, "/api/v1/search?q=%ZZ"), http.StatusBadRequest, "invalid query string")
	assertCatalogWriteError(t, performHTTPGet(t, h, "/api/v1/offers/not-a-uuid"), http.StatusBadRequest, "offer ID must be a UUID")
	assertCatalogWriteError(t, performHTTPGet(t, h, "/api/v1/merchants/not-a-uuid/offers"), http.StatusBadRequest, "merchant ID must be a UUID")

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
	listMerchantProfiles func(catalog.MerchantFilter) (catalog.MerchantProfilePageResult, error)
	getMerchantProfile   func(uuid.UUID) (catalog.MerchantProfile, error)
	listOffers           func(catalog.OfferFilter) (catalog.OfferPageResult, error)
	listMerchantOffers   func(uuid.UUID, catalog.OfferFilter) (catalog.MerchantOffersResult, error)
	getOffer             func(uuid.UUID) (catalog.Offer, error)
	getRecentOffers      func() (catalog.RecentOffersResult, error)
	searchCatalog        func(catalog.OfferFilter) (catalog.SearchResult, error)
	suggestSearch        func(string, int) (catalog.SearchSuggestResult, error)
}

func (s offerServiceStub) ListMerchantProfiles(_ context.Context, filter catalog.MerchantFilter) (catalog.MerchantProfilePageResult, error) {
	return s.listMerchantProfiles(filter)
}

func (s offerServiceStub) GetMerchantProfile(_ context.Context, id uuid.UUID) (catalog.MerchantProfile, error) {
	return s.getMerchantProfile(id)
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

	var mID, freeOfferID, promoOfferID uuid.UUID
	require.NoError(t, tx.QueryRow(ctx, `
		INSERT INTO merchants (name, site_url, category, featured, how_to_apply)
		VALUES ('Yandex Cloud', 'https://yandex.cloud', 'free/cloud', true, ARRAY['Создайте биллинг-аккаунт'])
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
	`, mID).Scan(&freeOfferID))
	require.NoError(t, tx.QueryRow(ctx, `
		INSERT INTO promo_codes (
			merchant_id, offer_type, title, code, category, publication_status,
			benefit_kind, benefit_value, customer_type, terms_updated_at
		) VALUES (
			$1, 'promo_code', 'Скидка 10% по коду', 'CLOUD10', 'free/cloud', 'published',
			'percent', 10, 'new', now() - interval '2 hours'
		) RETURNING id
	`, mID).Scan(&promoOfferID))

	store := postgres.NewCatalog(tx)
	authenticator, err := auth.NewAuthenticator(auth.Config{StaticAdminToken: testAdminToken})
	require.NoError(t, err)

	h, err := New(Dependencies{
		Catalog:        catalog.New(store),
		Offers:         catalog.NewOfferService(store),
		Writer:         catalog.NewEditor(store),
		AdminMerchants: catalog.NewAdminService(store),
		Auth:           authenticator,
	})
	require.NoError(t, err)

	// Enriched GET /api/v1/merchants/{id} returns full profile fields.
	merchantDetail := getJSON[oas.Merchant](t, h, "/api/v1/merchants/"+mID.String(), http.StatusOK)
	require.Equal(t, "Облака и VPS", merchantDetail.Category.Value)
	require.Equal(t, int64(2), merchantDetail.OfferCount.Value)
	require.Len(t, merchantDetail.HowToApply, 1)

	// Search by Cyrillic "яндекс" finds Yandex Cloud merchant & free offer.
	searchRes := getJSON[oas.SearchResponse](t, h, "/api/v1/search?q=%D1%8F%D0%BD%D0%B4%D0%B5%D0%BA%D1%81&kind=free", http.StatusOK)
	require.Equal(t, int64(1), searchRes.MerchantsTotal)
	require.Equal(t, int64(1), searchRes.OffersTotal)
	require.Equal(t, freeOfferID, searchRes.Offers[0].ID)
	require.False(t, searchRes.Offers[0].AdMarking.Null)

	// Suggest returns did_you_mean on minor typo.
	suggestTypo := getJSON[oas.SearchSuggestResponse](t, h, "/api/v1/search/suggest?q=Yandx%20Clod", http.StatusOK)
	require.Empty(t, suggestTypo.Items)
	require.False(t, suggestTypo.DidYouMean.Null)
	require.Equal(t, mID, suggestTypo.DidYouMean.Value.MerchantID)

	// Recent endpoint includes offer in just_now.
	recent := getJSON[oas.RecentOffersResponse](t, h, "/api/v1/offers/recent", http.StatusOK)
	require.Equal(t, int64(1), recent.Stats.VerifiedToday)
	require.Len(t, recent.JustNow, 1)

	// PATCH /api/v1/promocodes/{id} rejects non-promo_code offers with 404 and records offer_history on promo_code updates.
	assertCatalogWriteError(t, performCatalogWrite(t, h, http.MethodPatch, "/api/v1/promocodes/"+freeOfferID.String(), "Bearer "+testAdminToken, `{"benefit":{"kind":"percent","value":"15"}}`), http.StatusNotFound, "not found")

	wPatch := performCatalogWrite(t, h, http.MethodPatch, "/api/v1/promocodes/"+promoOfferID.String(), "Bearer "+testAdminToken, `{"benefit":{"kind":"percent","value":"15"}}`)
	assertCatalogWriteNoContent(t, wPatch)

	after := getJSON[oas.Offer](t, h, "/api/v1/offers/"+promoOfferID.String(), http.StatusOK)
	require.Len(t, after.History, 1)
	require.Equal(t, oas.OfferHistoryEventTypeTermsChanged, after.History[0].EventType)
}
