package postgres

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
)

func TestCatalogOffersAllTypesFiltersSortingAndHistory(t *testing.T) {
	db := openCatalogTest(t)

	mFood := db.merchantWithMeta(t, "Yandex Market", "marketplaces", true, "https://market.example.ru")
	mCloud := db.merchantWithMeta(t, "Selectel Cloud", "free/cloud", true, "https://selectel.example.ru")
	db.exec(t, `
		UPDATE merchants
		SET how_to_apply = ARRAY['Зарегистрируйтесь по корпоративной почте', 'Привяжите проект'],
		    faq = '[{"question":"Сколько действует грант?","answer":"60 дней после активации"}]'::jsonb
		WHERE id = $1`, mCloud)

	// 1. promo_code (high score, existing customers, min order 50000 = 500 RUB, stackable_with = NULL)
	oPromo := db.offer(t, offerSeed{
		merchantID: mFood, offerType: "promo_code", title: "Скидка 20% на Яндекс Маркет",
		code: new("YM20"), category: "marketplaces", benefitKind: "percent", benefitValue: new("20"),
		customerType: "existing", minOrderMinor: new(int64(50000)), minOrderCur: new("RUB"),
		availableInRF: new("yes"), score: new(int32(92)), lifecycle: "active",
		lastCheckedAgo: 30 * time.Minute, audience: []string{"individual"},
	})
	// 2. free_credit available in RF, no card, with eligibility, how_to_get, explicit empty stackable_with
	oFreeCreditRF := db.offer(t, offerSeed{
		merchantID: mCloud, offerType: "free_credit", title: "4 000 ₽ на облачные серверы",
		category: "free/cloud", benefitKind: "credit", benefitValue: new("4000"), currency: new("RUB"),
		durationDays: new(int32(60)), customerType: "new", availableInRF: new("yes"),
		requirements: []string{"phone"}, clockStart: new("activation"),
		afterEnd: new("Переход на тариф pay-as-you-go"), gotchas: []string{"Только новые юрлица и ИП"},
		stackableWith: []string{},
		eligibility:   `{"region":"РФ","account_type":"Физлица и юрлица","account_rule":"Новый аккаунт","duration":"60 дней","requirements_note":"Нужен телефон"}`,
		howToGet:      `[{"title":"Шаг 1","description":"Создайте аккаунт"}]`,
		sourceKind:    new("official_page"), sourceName: new("Selectel Cloud"),
		sourceURL: new("https://selectel.example.ru/grant"), advertiser: new("ООО Селектел"),
		inn: new("7810000001"), erid: new("2SDnje8811"),
		score: new(int32(85)), lifecycle: "active", lastCheckedAgo: 4 * time.Hour,
		audience: []string{"individual", "business"},
	})
	// 3. free_tier unavailable in RF with foreign_card & kyc, low score (<40) + applied check
	oFreeTierForeign := db.offer(t, offerSeed{
		merchantID: mCloud, offerType: "free_tier", title: "Always Free VPS за рубежом",
		category: "free/cloud", benefitKind: "quota", benefitLabel: new("2 vCPU / 4 GB бессрочно"),
		customerType: "all", availableInRF: new("no"), availReason: new("Нужна иностранная карта и паспорт ЕС"),
		requirements: []string{"foreign_card", "kyc"}, score: new(int32(25)), lifecycle: "active",
		audience: []string{"individual"},
	})
	// 4. ended offer preserved in offer_history and visible in public_offers, hidden from public_promo_codes
	oEnded := db.offer(t, offerSeed{
		merchantID: mFood, offerType: "sale", title: "Завершённая распродажа",
		category: "marketplaces", benefitKind: "fixed", benefitValue: new("1500"), currency: new("RUB"),
		customerType: "all", availableInRF: new("yes"), lifecycle: "ended",
		endedAt: new(time.Now().UTC().Add(-24 * time.Hour)), score: new(int32(20)),
		audience: []string{"individual"},
	})

	// Seed manual applied check + newer inconclusive manual & cart_test checks on oPromo,
	// plus manual applied + newer decisive api check on oFreeTierForeign.
	// public_offers must ignore inconclusive checks and pick up decisive manual, api, and cart_test checks.
	db.exec(t, `UPDATE promo_codes SET terms_updated_at = now() - interval '2 hours' WHERE id IN ($1, $2)`, oPromo, oFreeTierForeign)
	db.exec(t, `
		INSERT INTO promo_checks (promo_code_id, method, status, result, started_at, finished_at)
		VALUES ($1, 'manual', 'applied', '{"context":{"customer_type":"existing"}}'::jsonb, now() - interval '45 minutes', now() - interval '40 minutes'),
		       ($1, 'manual', 'inconclusive', '{}'::jsonb, now() - interval '20 minutes', now() - interval '15 minutes'),
		       ($1, 'cart_test', 'inconclusive', '{}'::jsonb, now() - interval '10 minutes', now() - interval '5 minutes'),
		       ($2, 'manual', 'applied', '{}'::jsonb, now() - interval '30 minutes', now() - interval '25 minutes'),
		       ($2, 'api', 'applied', '{"context":{"platform":"app"}}'::jsonb, now() - interval '10 minutes', now() - interval '5 minutes')`, oPromo, oFreeTierForeign)

	db.exec(t, `
		INSERT INTO offer_history (offer_id, event_type, occurred_at, title, description)
		VALUES ($1, 'created', now() - interval '2 days', 'Оффер опубликован', 'Первичная публикация'),
		       ($1, 'verified', now() - interval '30 minutes', 'Проверка успешна', 'Код применён')`, oPromo)

	// Verify GetOffer hydrates free fields, eligibility, how_to_get, stackable_with ([] vs nil), ad marking, source.
	freeOffer, err := db.store.GetOffer(db.ctx, oFreeCreditRF)
	require.NoError(t, err)
	require.Equal(t, "free_credit", freeOffer.Type)
	require.Nil(t, freeOffer.Code)
	require.NotNil(t, freeOffer.Conditions.StackableWith)
	require.Empty(t, freeOffer.Conditions.StackableWith)
	require.NotNil(t, freeOffer.Eligibility)
	require.Equal(t, "РФ", freeOffer.Eligibility.Region)
	require.Len(t, freeOffer.HowToGet, 1)
	require.NotNil(t, freeOffer.Availability)
	require.Equal(t, "yes", freeOffer.Availability.Status)
	require.NotNil(t, freeOffer.AdMarking)
	require.Equal(t, "2SDnje8811", freeOffer.AdMarking.ERID)

	// Verify promo check filtering (manual applied preserved, inconclusive ignored) + stackable_with=nil.
	promoOffer, err := db.store.GetOffer(db.ctx, oPromo)
	require.NoError(t, err)
	require.Nil(t, promoOffer.Conditions.StackableWith)
	require.NotNil(t, promoOffer.Verification.CheckStatus)
	require.Equal(t, "applied", *promoOffer.Verification.CheckStatus)
	require.NotNil(t, promoOffer.Verification.CheckContext)
	require.NotNil(t, promoOffer.Verification.CheckContext.CustomerType)
	require.Equal(t, "existing", *promoOffer.Verification.CheckContext.CustomerType)
	require.Nil(t, promoOffer.Verification.CheckContext.Platform)
	require.Len(t, promoOffer.History, 2)
	require.Equal(t, "done", promoOffer.History[0].State)
	require.Equal(t, "current", promoOffer.History[1].State)

	// Verify decisive 'api' check is picked up by public_offers alongside 'manual' and 'cart_test'.
	apiCheckedOffer, err := db.store.GetOffer(db.ctx, oFreeTierForeign)
	require.NoError(t, err)
	require.NotNil(t, apiCheckedOffer.Verification.Method)
	require.Equal(t, "api", *apiCheckedOffer.Verification.Method)
	require.NotNil(t, apiCheckedOffer.Verification.CheckStatus)
	require.Equal(t, "applied", *apiCheckedOffer.Verification.CheckStatus)
	require.NotNil(t, apiCheckedOffer.Verification.CheckContext)
	require.NotNil(t, apiCheckedOffer.Verification.CheckContext.Platform)
	require.Equal(t, "app", *apiCheckedOffer.Verification.CheckContext.Platform)

	// reliable_only must exclude oFreeTierForeign (score=25 < 40) despite having an applied check.
	reliableItems, reliableTotal, err := db.store.ListOffers(db.ctx, catalog.OfferFilter{
		Page:         catalog.Page{Limit: 20},
		ReliableOnly: true,
		IncludeEnded: false,
	})
	require.NoError(t, err)
	require.Equal(t, int64(2), reliableTotal)
	for _, it := range reliableItems {
		require.NotEqual(t, oFreeTierForeign, it.ID)
	}

	// Verify ended offer stays reachable in public_offers and is hidden from public_promo_codes.
	endedOffer, err := db.store.GetOffer(db.ctx, oEnded)
	require.NoError(t, err)
	require.Equal(t, "ended", endedOffer.Lifecycle)
	_, err = db.store.GetPromoCode(db.ctx, oEnded)
	require.ErrorIs(t, err, catalog.ErrNotFound)

	// Filter by kind=free, available_in_rf=true, no_card=true, no_kyc=true, category=free.
	rfTrue := true
	items, total, err := db.store.ListOffers(db.ctx, catalog.OfferFilter{
		Page:          catalog.Page{Limit: 20},
		Kind:          "free",
		Category:      "free",
		AvailableInRF: &rfTrue,
		NoCard:        true,
		NoKYC:         true,
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), total)
	require.Equal(t, oFreeCreditRF, items[0].ID)

	// SearchCatalog filters BOTH merchants and offers by category and phonetic query.
	searchData, err := db.store.SearchCatalog(db.ctx, catalog.OfferFilter{
		Page:         catalog.Page{Limit: 20},
		Query:        "яндекс",
		IncludeEnded: true,
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), searchData.MerchantsTotal)
	require.Equal(t, mFood, searchData.Merchants[0].ID)
	require.GreaterOrEqual(t, searchData.OffersTotal, int64(1))
	require.Equal(t, oPromo, searchData.Offers[0].ID)

	catFilteredSearch, err := db.store.SearchCatalog(db.ctx, catalog.OfferFilter{
		Page:         catalog.Page{Limit: 20},
		Category:     "free/cloud",
		IncludeEnded: true,
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), catFilteredSearch.MerchantsTotal)
	require.Equal(t, mCloud, catFilteredSearch.Merchants[0].ID)

	// SuggestCatalog uses include_ended=true consistent with SearchCatalog.
	suggestData, err := db.store.SuggestCatalog(db.ctx, "распродажа", nil)
	require.NoError(t, err)
	require.Equal(t, int64(1), suggestData.OffersTotal)

	// ListMerchantProfiles returns enriched profiles and total.
	profiles, pTotal, err := db.store.ListMerchantProfiles(db.ctx, catalog.MerchantFilter{
		Page:     catalog.Page{Limit: 10},
		Category: "free/cloud",
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), pTotal)
	require.Len(t, profiles, 1)
	require.Equal(t, "Облака и VPS", profiles[0].Category)
	require.Len(t, profiles[0].HowToApply, 2)
	require.Len(t, profiles[0].FAQ, 1)

	// UpdatePromoCode rejects non-promo_code offers (protects free_credit from v1 write leak)
	// and records offer_history on promo_code updates.
	err = db.store.UpdatePromoCode(db.ctx, oFreeCreditRF, catalog.PromoCodePatch{
		Benefit: &catalog.Benefit{Kind: "percent", Value: new("15")},
	})
	require.ErrorIs(t, err, catalog.ErrNotFound)

	err = db.store.UpdatePromoCode(db.ctx, oPromo, catalog.PromoCodePatch{
		Benefit: &catalog.Benefit{Kind: "percent", Value: new("25")},
	})
	require.NoError(t, err)
	afterPromo, err := db.store.GetOffer(db.ctx, oPromo)
	require.NoError(t, err)
	require.Len(t, afterPromo.History, 3)
	require.Equal(t, "terms_changed", afterPromo.History[2].EventType)
}

func TestCatalogOffersConstraintsAndSearchEscaping(t *testing.T) {
	db := openCatalogTest(t)
	m := db.merchantWithMeta(t, "Literal%Shop_1", "other", false, "https://lit.example")
	db.offer(t, offerSeed{
		merchantID: m, offerType: "promo_code", title: "100% скидка_тест",
		code: new("PCT100"), category: "other", benefitKind: "free_shipping",
		customerType: "all", lifecycle: "active",
	})

	_, total, err := db.store.ListOffers(db.ctx, catalog.OfferFilter{
		Page:         catalog.Page{Limit: 10},
		Query:        "nope%",
		IncludeEnded: true,
	})
	require.NoError(t, err)
	require.Zero(t, total)

	searchData, err := db.store.SearchCatalog(db.ctx, catalog.OfferFilter{
		Page:         catalog.Page{Limit: 10},
		Query:        "%",
		IncludeEnded: true,
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), searchData.MerchantsTotal)

	for _, tc := range []struct {
		name       string
		sql        string
		constraint string
	}{
		{
			name:       "promo_code requires non-null code",
			sql:        `INSERT INTO promo_codes (merchant_id, offer_type, code, category, benefit_kind) VALUES ($1, 'promo_code', NULL, 'other', 'free_shipping')`,
			constraint: "promo_codes_code_required_for_promo",
		},
		{
			name:       "ad_marking must be all or none",
			sql:        `INSERT INTO promo_codes (merchant_id, offer_type, category, benefit_kind, ad_advertiser) VALUES ($1, 'sale', 'other', 'free_shipping', 'ООО Тест')`,
			constraint: "promo_codes_ad_marking_complete",
		},
		{
			name:       "availability_reason requires available_in_rf",
			sql:        `INSERT INTO promo_codes (merchant_id, offer_type, category, benefit_kind, availability_reason) VALUES ($1, 'free_tier', 'free', 'quota', 'Нет в РФ')`,
			constraint: "promo_codes_availability_reason_requires_status",
		},
		{
			name:       "ended lifecycle requires ended_at",
			sql:        `INSERT INTO promo_codes (merchant_id, offer_type, category, benefit_kind, lifecycle) VALUES ($1, 'sale', 'other', 'free_shipping', 'ended')`,
			constraint: "promo_codes_ended_at_matches_lifecycle",
		},
		{
			name:       "published forbids personal codes",
			sql:        `INSERT INTO promo_codes (merchant_id, offer_type, code, category, benefit_kind, publication_status, is_personal) VALUES ($1, 'promo_code', 'PERS1', 'other', 'free_shipping', 'published', true)`,
			constraint: "promo_codes_publishable",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sp, beginErr := db.tx.Begin(db.ctx)
			require.NoError(t, beginErr)
			defer func() { _ = sp.Rollback(db.ctx) }()

			_, execErr := sp.Exec(db.ctx, tc.sql, m)
			require.Error(t, execErr)
			pgErr, ok := errors.AsType[*pgconn.PgError](execErr)
			require.True(t, ok)
			require.Equal(t, tc.constraint, pgErr.ConstraintName)
		})
	}
}

type offerSeed struct {
	merchantID     uuid.UUID
	offerType      string
	title          string
	code           *string
	category       string
	benefitKind    string
	benefitValue   *string
	currency       *string
	durationDays   *int32
	benefitLabel   *string
	customerType   string
	minOrderMinor  *int64
	minOrderCur    *string
	stackableWith  []string
	availableInRF  *string
	availReason    *string
	requirements   []string
	audience       []string
	clockStart     *string
	afterEnd       *string
	gotchas        []string
	eligibility    string
	howToGet       string
	sourceKind     *string
	sourceName     *string
	sourceURL      *string
	advertiser     *string
	inn            *string
	erid           *string
	lifecycle      string
	endedAt        *time.Time
	score          *int32
	lastCheckedAgo time.Duration
}

func (db catalogTestDB) merchantWithMeta(t *testing.T, name, category string, featured bool, siteURL string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		INSERT INTO merchants (name, site_url, category, featured)
		VALUES ($1, $2, $3, $4) RETURNING id`, name, siteURL, category, featured).Scan(&id))
	return id
}

func (db catalogTestDB) offer(t *testing.T, s offerSeed) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	var lastChecked *time.Time
	if s.lastCheckedAgo > 0 {
		ts := time.Now().UTC().Add(-s.lastCheckedAgo)
		lastChecked = &ts
	}
	reqs := s.requirements
	if reqs == nil {
		reqs = []string{}
	}
	aud := s.audience
	if len(aud) == 0 {
		aud = []string{"individual"}
	}
	custType := s.customerType
	if custType == "" {
		custType = "unknown"
	}
	lifecycle := s.lifecycle
	if lifecycle == "" {
		lifecycle = "active"
	}
	var elig *string
	if s.eligibility != "" {
		elig = &s.eligibility
	}
	howToGet := s.howToGet
	if howToGet == "" {
		howToGet = "[]"
	}
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		INSERT INTO promo_codes (
			merchant_id, offer_type, title, code, category, publication_status,
			benefit_kind, benefit_value, currency, benefit_duration_days, benefit_label,
			customer_type, min_order_minor, min_order_currency, stackable_with,
			available_in_rf, availability_reason, requirements, audience,
			clock_start, after_end, gotchas, eligibility, how_to_get,
			source_kind, source_name, source_url,
			ad_advertiser, ad_inn, ad_erid,
			lifecycle, ended_at, verification_score, last_checked_at
		) VALUES (
			$1, $2, $3, $4, $5, 'published',
			$6, $7::numeric, $8, $9, $10,
			$11, $12, $13, $14,
			$15, $16, $17, $18,
			$19, $20, $21, $22::jsonb, $23::jsonb,
			$24, $25, $26,
			$27, $28, $29,
			$30, $31, $32, $33
		) RETURNING id`,
		s.merchantID, s.offerType, s.title, s.code, s.category,
		s.benefitKind, s.benefitValue, s.currency, s.durationDays, s.benefitLabel,
		custType, s.minOrderMinor, s.minOrderCur, s.stackableWith,
		s.availableInRF, s.availReason, reqs, aud,
		s.clockStart, s.afterEnd, s.gotchas, elig, howToGet,
		s.sourceKind, s.sourceName, s.sourceURL,
		s.advertiser, s.inn, s.erid,
		lifecycle, s.endedAt, s.score, lastChecked,
	).Scan(&id))
	return id
}
