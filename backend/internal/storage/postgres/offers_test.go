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

	// Featured food merchant (Yandex Market) for phonetic search + customer_type/min_order filters.
	mFood := db.merchantWithMeta(t, "Yandex Market", "marketplaces", true, "https://market.example.ru")
	// Cloud merchant (Selectel Cloud) with FAQ, how_to_apply, free_credit & free_tier offers.
	mCloud := db.merchantWithMeta(t, "Selectel Cloud", "free/cloud", true, "https://selectel.example.ru")
	db.exec(t, `
		UPDATE merchants
		SET how_to_apply = ARRAY['Зарегистрируйтесь по корпоративной почте', 'Привяжите проект'],
		    faq = '[{"question":"Сколько действует грант?","answer":"60 дней после активации"}]'::jsonb
		WHERE id = $1`, mCloud)

	// 1. promo_code (high score, existing customers, min order 50000 = 500 RUB)
	oPromo := db.offer(t, offerSeed{
		merchantID: mFood, offerType: "promo_code", title: "Скидка 20% на Яндекс Маркет",
		code: new("YM20"), category: "marketplaces", benefitKind: "percent", benefitValue: new("20"),
		customerType: "existing", minOrderMinor: new(int64(50000)), minOrderCur: new("RUB"),
		availableInRF: new("yes"), score: new(int32(92)), lifecycle: "active",
		lastCheckedAgo: 30 * time.Minute, audience: []string{"individual"},
	})
	// 2. free_credit available in RF, no card, startup & individual
	oFreeCreditRF := db.offer(t, offerSeed{
		merchantID: mCloud, offerType: "free_credit", title: "4 000 ₽ на облачные серверы",
		category: "free/cloud", benefitKind: "credit", benefitValue: new("4000"), currency: new("RUB"),
		durationDays: new(int32(60)), customerType: "new", availableInRF: new("yes"),
		requirements: []string{"phone"}, clockStart: new("activation"),
		afterEnd: new("Переход на тариф pay-as-you-go"), gotchas: []string{"Только новые юрлица и ИП"},
		sourceKind: new("official_page"), sourceName: new("Selectel Cloud"),
		sourceURL: new("https://selectel.example.ru/grant"), advertiser: new("ООО Селектел"),
		inn: new("7810000001"), erid: new("2SDnje8811"),
		score: new(int32(85)), lifecycle: "active", lastCheckedAgo: 4 * time.Hour,
		audience: []string{"individual", "business"},
	})
	// 3. free_tier unavailable in RF with foreign_card & kyc
	oFreeTierForeign := db.offer(t, offerSeed{
		merchantID: mCloud, offerType: "free_tier", title: "Always Free VPS за рубежом",
		category: "free/cloud", benefitKind: "quota", benefitLabel: new("2 vCPU / 4 GB бессрочно"),
		customerType: "all", availableInRF: new("no"), availReason: new("Нужна иностранная карта и паспорт ЕС"),
		requirements: []string{"foreign_card", "kyc"}, score: new(int32(50)), lifecycle: "active",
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

	db.exec(t, `
		INSERT INTO offer_history (offer_id, event_type, occurred_at, title, description)
		VALUES ($1, 'created', now() - interval '2 days', 'Оффер опубликован', 'Первичная публикация'),
		       ($1, 'verified', now() - interval '30 minutes', 'Проверка успешна', 'Код применён')`, oPromo)

	// Verify GetOffer hydrates free fields, ad marking, source, and chronological history state.
	freeOffer, err := db.store.GetOffer(db.ctx, oFreeCreditRF)
	require.NoError(t, err)
	require.Equal(t, "free_credit", freeOffer.Type)
	require.Nil(t, freeOffer.Code)
	require.NotNil(t, freeOffer.Availability)
	require.Equal(t, "yes", freeOffer.Availability.Status)
	require.Equal(t, []string{"phone"}, freeOffer.Conditions.Requirements)
	require.NotNil(t, freeOffer.ClockStart)
	require.Equal(t, "activation", *freeOffer.ClockStart)
	require.NotNil(t, freeOffer.AfterEnd)
	require.Equal(t, []string{"Только новые юрлица и ИП"}, freeOffer.Gotchas)
	require.NotNil(t, freeOffer.Source)
	require.Equal(t, "official_page", freeOffer.Source.Kind)
	require.NotNil(t, freeOffer.AdMarking)
	require.Equal(t, "2SDnje8811", freeOffer.AdMarking.ERID)

	promoOffer, err := db.store.GetOffer(db.ctx, oPromo)
	require.NoError(t, err)
	require.Len(t, promoOffer.History, 2)
	require.Equal(t, "done", promoOffer.History[0].State)
	require.Equal(t, "current", promoOffer.History[1].State)

	// Verify ended offer stays reachable in public_offers and is omitted when include_ended=false or in ListPromoCodes.
	endedOffer, err := db.store.GetOffer(db.ctx, oEnded)
	require.NoError(t, err)
	require.Equal(t, "ended", endedOffer.Lifecycle)
	require.NotNil(t, endedOffer.EndedAt)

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

	// Filter by forever=true returns oFreeTierForeign and excludes time-limited oFreeCreditRF.
	foreverItems, _, err := db.store.ListOffers(db.ctx, catalog.OfferFilter{
		Page:         catalog.Page{Limit: 20},
		Category:     "free/cloud",
		Forever:      true,
		IncludeEnded: false,
	})
	require.NoError(t, err)
	require.Len(t, foreverItems, 1)
	require.Equal(t, oFreeTierForeign, foreverItems[0].ID)

	// Filter by include_ended=false hides oEnded.
	activeItems, activeTotal, err := db.store.ListOffers(db.ctx, catalog.OfferFilter{
		Page:         catalog.Page{Limit: 20},
		IncludeEnded: false,
		Sort:         "reliable",
	})
	require.NoError(t, err)
	require.Equal(t, int64(3), activeTotal)
	require.Equal(t, oPromo, activeItems[0].ID)

	// Phonetic search matches Cyrillic query "яндекс" to "Yandex Market".
	matchedMerchants, mTotal, matchedOffers, oTotal, err := db.store.SearchCatalog(db.ctx, catalog.OfferFilter{
		Page:         catalog.Page{Limit: 20},
		Query:        "яндекс",
		IncludeEnded: true,
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), mTotal)
	require.Equal(t, mFood, matchedMerchants[0].ID)
	require.GreaterOrEqual(t, oTotal, int64(1))
	require.Equal(t, oPromo, matchedOffers[0].ID)

	// Recent offers splits verified within 2h (just_now) vs earlier today.
	recent, err := db.store.GetRecentOffers(db.ctx)
	require.NoError(t, err)
	require.Equal(t, int64(2), recent.VerifiedToday)
	require.Equal(t, int64(2), recent.MerchantsCount)
	require.Len(t, recent.JustNow, 1)
	require.Equal(t, oPromo, recent.JustNow[0].ID)
	require.GreaterOrEqual(t, len(recent.EarlierToday), 1)
	require.Equal(t, oFreeCreditRF, recent.EarlierToday[0].ID)

	// Merchant profile includes FAQ, how_to_apply, category label.
	profile, err := db.store.GetMerchantProfile(db.ctx, mCloud)
	require.NoError(t, err)
	require.Equal(t, "Облака и VPS", profile.Category)
	require.Len(t, profile.HowToApply, 2)
	require.Len(t, profile.FAQ, 1)

	// UpdateOffer updates lifecycle to ended and records offer_history without deleting card.
	endedLifecycle := "ended"
	histDesc := "Грантовая программа закрыта"
	err = db.store.UpdateOffer(db.ctx, oFreeCreditRF, catalog.OfferPatch{
		Lifecycle:          &endedLifecycle,
		HistoryDescription: catalog.Change[*string]{Set: true, Value: &histDesc},
	})
	require.NoError(t, err)
	updated, err := db.store.GetOffer(db.ctx, oFreeCreditRF)
	require.NoError(t, err)
	require.Equal(t, "ended", updated.Lifecycle)
	require.NotNil(t, updated.EndedAt)
	require.NotEmpty(t, updated.History)
	require.Equal(t, "ended", updated.History[len(updated.History)-1].EventType)
}

func TestCatalogOffersConstraintsAndSearchEscaping(t *testing.T) {
	db := openCatalogTest(t)
	m := db.merchantWithMeta(t, "Literal%Shop_1", "other", false, "https://lit.example")
	db.offer(t, offerSeed{
		merchantID: m, offerType: "promo_code", title: "100% скидка_тест",
		code: new("PCT100"), category: "other", benefitKind: "free_shipping",
		customerType: "all", lifecycle: "active",
	})

	// Literal % and _ must not match unrelated titles.
	_, total, err := db.store.ListOffers(db.ctx, catalog.OfferFilter{
		Page:         catalog.Page{Limit: 10},
		Query:        "nope%",
		IncludeEnded: true,
	})
	require.NoError(t, err)
	require.Zero(t, total)

	_, mTotal, _, _, err := db.store.SearchCatalog(db.ctx, catalog.OfferFilter{
		Page:         catalog.Page{Limit: 10},
		Query:        "%",
		IncludeEnded: true,
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), mTotal)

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
	availableInRF  *string
	availReason    *string
	requirements   []string
	audience       []string
	clockStart     *string
	afterEnd       *string
	gotchas        []string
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
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		INSERT INTO promo_codes (
			merchant_id, offer_type, title, code, category, publication_status,
			benefit_kind, benefit_value, currency, benefit_duration_days, benefit_label,
			customer_type, min_order_minor, min_order_currency,
			available_in_rf, availability_reason, requirements, audience,
			clock_start, after_end, gotchas,
			source_kind, source_name, source_url,
			ad_advertiser, ad_inn, ad_erid,
			lifecycle, ended_at, verification_score, last_checked_at
		) VALUES (
			$1, $2, $3, $4, $5, 'published',
			$6, $7::numeric, $8, $9, $10,
			$11, $12, $13,
			$14, $15, $16, $17,
			$18, $19, $20,
			$21, $22, $23,
			$24, $25, $26,
			$27, $28, $29, $30
		) RETURNING id`,
		s.merchantID, s.offerType, s.title, s.code, s.category,
		s.benefitKind, s.benefitValue, s.currency, s.durationDays, s.benefitLabel,
		custType, s.minOrderMinor, s.minOrderCur,
		s.availableInRF, s.availReason, reqs, aud,
		s.clockStart, s.afterEnd, s.gotchas,
		s.sourceKind, s.sourceName, s.sourceURL,
		s.advertiser, s.inn, s.erid,
		lifecycle, s.endedAt, s.score, lastChecked,
	).Scan(&id))
	return id
}
