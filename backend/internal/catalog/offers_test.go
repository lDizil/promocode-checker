package catalog

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestSearchPhoneticAndCategoryMatching(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "ежик и мед", NormalizeSearchText("  ЁЖИК и Мёд "))
	assert.Equal(t, "yandex", SearchPhonetic("Яндекс"))
	assert.Equal(t, "ozon", SearchPhonetic("Озон"))

	cloudCats := MatchedCategorySlugs("облако")
	assert.Contains(t, cloudCats, "free/cloud")

	aiCats := MatchedCategorySlugs("llm")
	assert.Contains(t, aiCats, "free/ai")

	assert.Equal(t, "Облака и VPS", CategoryTitle("free/cloud"))
	assert.Equal(t, "Другое", CategoryTitle("other"))

	names := []MerchantNameID{
		{ID: uuid.MustParse("11111111-1111-1111-1111-111111111111"), Name: "Yandex Market"},
		{ID: uuid.MustParse("22222222-2222-2222-2222-222222222222"), Name: "Selectel Cloud"},
	}
	suggestion := FindTypoSuggestion("yandx", names)
	require.NotNil(t, suggestion)
	assert.Equal(t, "Yandex Market", suggestion.Name)
	assert.Nil(t, FindTypoSuggestion("yo", names))
	assert.Nil(t, FindTypoSuggestion("completelyunrelated", names))
}

func TestOfferServiceListSearchAndSuggest(t *testing.T) {
	t.Parallel()

	merchantID := uuid.MustParse("33333333-3333-3333-3333-333333333333")
	offerID := uuid.MustParse("44444444-4444-4444-4444-444444444444")

	t.Run("list offers normalizes and calculates has_more", func(t *testing.T) {
		t.Parallel()
		repo := NewMockOfferRepository(t)
		svc := NewOfferService(repo)
		repo.EXPECT().ListOffers(t.Context(), mock.MatchedBy(func(f OfferFilter) bool {
			return f.Page.Limit == 2 && f.Page.Offset == 1 && f.Category == "free/cloud" && f.Query == "vps"
		})).Return([]Offer{{ID: offerID}, {ID: uuid.New()}}, int64(5), nil).Once()

		res, err := svc.ListOffers(t.Context(), OfferFilter{
			Page:     Page{Limit: 2, Offset: 1},
			Category: " free/cloud ",
			Query:    " vps ",
		})
		require.NoError(t, err)
		require.Len(t, res.Items, 2)
		assert.Equal(t, int64(5), res.Total)
		assert.True(t, res.HasMore)
	})

	t.Run("list merchant offers clears category filter", func(t *testing.T) {
		t.Parallel()
		repo := NewMockOfferRepository(t)
		svc := NewOfferService(repo)
		repo.EXPECT().GetMerchantProfile(t.Context(), merchantID).
			Return(MerchantProfile{MerchantSummary: MerchantSummary{ID: merchantID, Name: "Cloud"}}, nil).Once()
		repo.EXPECT().ListOffers(t.Context(), mock.MatchedBy(func(f OfferFilter) bool {
			return f.MerchantID != nil && *f.MerchantID == merchantID && f.Category == ""
		})).Return([]Offer{{ID: offerID}}, int64(1), nil).Once()

		res, err := svc.ListMerchantOffers(t.Context(), merchantID, OfferFilter{Category: "ignored"})
		require.NoError(t, err)
		assert.Equal(t, "Cloud", res.Merchant.Name)
		require.Len(t, res.Items, 1)
		assert.False(t, res.HasMore)
	})

	t.Run("recent offers initializes non-nil slices", func(t *testing.T) {
		t.Parallel()
		repo := NewMockOfferRepository(t)
		repo.EXPECT().GetRecentOffers(t.Context()).Return(RecentOffersResult{VerifiedToday: 3, MerchantsCount: 2}, nil).Once()

		res, err := NewOfferService(repo).GetRecentOffers(t.Context())
		require.NoError(t, err)
		assert.NotNil(t, res.JustNow)
		assert.NotNil(t, res.EarlierToday)
	})

	t.Run("suggest empty and typo fallback", func(t *testing.T) {
		t.Parallel()
		repo := NewMockOfferRepository(t)
		svc := NewOfferService(repo)

		emptyRes, err := svc.SuggestSearch(t.Context(), "   ", 0)
		require.NoError(t, err)
		assert.Empty(t, emptyRes.Items)

		repo.EXPECT().SuggestCatalog(t.Context(), "selectl", mock.Anything).Return(SuggestCatalogData{
			MerchantNames: []MerchantNameID{{ID: merchantID, Name: "Selectel"}},
		}, nil).Once()
		typoRes, err := svc.SuggestSearch(t.Context(), " selectl ", 0)
		require.NoError(t, err)
		assert.Empty(t, typoRes.Items)
		require.NotNil(t, typoRes.DidYouMean)
		assert.Equal(t, "Selectel", typoRes.DidYouMean.Name)
	})

	t.Run("suggest items and search catalog", func(t *testing.T) {
		t.Parallel()
		repo := NewMockOfferRepository(t)
		svc := NewOfferService(repo)

		repo.EXPECT().SuggestCatalog(t.Context(), "облако", mock.Anything).Return(SuggestCatalogData{
			Merchants:      []MerchantSummary{{ID: merchantID, Slug: merchantID.String(), Name: "Selectel", CategorySlug: "free/cloud", OfferCount: 2}},
			CategoryCounts: map[string]int64{"free/cloud": 2, "free/cloud/vps": 1},
			OffersTotal:    3,
		}, nil).Once()
		suggestRes, err := svc.SuggestSearch(t.Context(), "облако", 6)
		require.NoError(t, err)
		require.GreaterOrEqual(t, len(suggestRes.Items), 3)
		assert.Equal(t, "merchant", suggestRes.Items[0].Kind)
		assert.Equal(t, "query", suggestRes.Items[len(suggestRes.Items)-1].Kind)

		repo.EXPECT().SearchCatalog(t.Context(), mock.MatchedBy(func(f OfferFilter) bool {
			return f.Query == "облако" && len(f.MatchedCategories) > 0
		})).Return(nil, int64(0), []Offer{{ID: offerID}}, int64(1), nil).Once()
		searchRes, err := svc.SearchCatalog(t.Context(), OfferFilter{Query: "облако"})
		require.NoError(t, err)
		assert.NotNil(t, searchRes.Merchants)
		require.Len(t, searchRes.Offers, 1)
	})
}

func TestOfferServiceRejectsInvalidFilters(t *testing.T) {
	t.Parallel()

	neg := int64(-1)
	svc := NewOfferService(NewMockOfferRepository(t))

	cases := []struct {
		name string
		run  func() error
	}{
		{name: "invalid type", run: func() error {
			_, err := svc.ListOffers(t.Context(), OfferFilter{OfferTypes: []string{"bogus"}})
			return err
		}},
		{name: "invalid kind", run: func() error { _, err := svc.ListOffers(t.Context(), OfferFilter{Kind: "bogus"}); return err }},
		{name: "invalid customer_type", run: func() error { _, err := svc.ListOffers(t.Context(), OfferFilter{CustomerType: "vip"}); return err }},
		{name: "negative min_order_max", run: func() error { _, err := svc.ListOffers(t.Context(), OfferFilter{MinOrderMax: &neg}); return err }},
		{name: "invalid audience", run: func() error {
			_, err := svc.ListOffers(t.Context(), OfferFilter{Audiences: []string{"pets"}})
			return err
		}},
		{name: "invalid lifecycle", run: func() error {
			_, err := svc.ListOffers(t.Context(), OfferFilter{Lifecycles: []string{"deleted"}})
			return err
		}},
		{name: "invalid sort", run: func() error { _, err := svc.ListOffers(t.Context(), OfferFilter{Sort: "random"}); return err }},
		{name: "long query", run: func() error {
			_, err := svc.SearchCatalog(t.Context(), OfferFilter{Query: strings.Repeat("a", maxQueryLen+1)})
			return err
		}},
		{name: "invalid suggest limit", run: func() error { _, err := svc.SuggestSearch(t.Context(), "ok", maxSuggestLimit+1); return err }},
		{name: "null merchant search", run: func() error {
			_, err := svc.ListMerchantsFiltered(t.Context(), MerchantFilter{Query: "a\x00b"})
			return err
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.run()
			require.ErrorIs(t, err, ErrInvalidInput)
		})
	}
}

func TestOfferEditorValidation(t *testing.T) {
	t.Parallel()

	offerID := uuid.MustParse("55555555-5555-5555-5555-555555555555")
	invalidURL := "ftp://bad.example"
	badClock := "signup"
	badLifecycle := "archived"
	pctAmount := "101"
	rub := "RUB"
	creditAmount := "5000"
	quotaLabel := "50 GB / месяц"
	reason := "Требуется зарубежная карта"
	goodSourceURL := "  https://cloud.example/free?a=1  "
	seenAt := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)

	t.Run("rejects invalid patches", func(t *testing.T) {
		t.Parallel()
		editor := NewOfferEditor(offerWriteStub{})
		badTitle := "   "
		badCases := []struct {
			name  string
			patch OfferPatch
		}{
			{name: "empty", patch: OfferPatch{}},
			{name: "blank title", patch: OfferPatch{Title: Change[*string]{Set: true, Value: &badTitle}}},
			{name: "bad clock_start", patch: OfferPatch{ClockStart: Change[*string]{Set: true, Value: &badClock}}},
			{name: "bad lifecycle", patch: OfferPatch{Lifecycle: &badLifecycle}},
			{name: "bad target url", patch: OfferPatch{TargetURL: Change[*string]{Set: true, Value: &invalidURL}}},
			{name: "percent over 100", patch: OfferPatch{Value: &OfferValuePatch{Kind: "percent", Value: Change[*string]{Set: true, Value: &pctAmount}}}},
			{name: "credit without currency", patch: OfferPatch{Value: &OfferValuePatch{Kind: "credit", Value: Change[*string]{Set: true, Value: &creditAmount}}}},
			{name: "invalid availability status", patch: OfferPatch{Availability: Change[*OfferAvailabilityPatch]{Set: true, Value: &OfferAvailabilityPatch{Status: "maybe"}}}},
			{name: "invalid ad_marking inn", patch: OfferPatch{AdMarking: Change[*AdMarking]{Set: true, Value: &AdMarking{Advertiser: "ООО Тест", INN: "123", ERID: "Latn123"}}}},
			{name: "bad source url", patch: OfferPatch{Source: Change[*OfferSourcePatch]{Set: true, Value: &OfferSourcePatch{Kind: "official_page", URL: Change[*string]{Set: true, Value: &invalidURL}}}}},
		}
		for _, tc := range badCases {
			t.Run(tc.name, func(t *testing.T) {
				err := editor.UpdateOffer(t.Context(), offerID, tc.patch)
				require.ErrorIs(t, err, ErrInvalidInput)
			})
		}
	})

	t.Run("accepts and normalizes valid offer patch", func(t *testing.T) {
		t.Parallel()
		var got OfferPatch
		editor := NewOfferEditor(offerWriteStub{
			update: func(patch OfferPatch) error {
				got = patch
				return nil
			},
		})
		title := "  Бесплатный тариф  "
		err := editor.UpdateOffer(t.Context(), offerID, OfferPatch{
			Title:        Change[*string]{Set: true, Value: &title},
			Value:        &OfferValuePatch{Kind: "quota", Label: Change[*string]{Set: true, Value: &quotaLabel}},
			Availability: Change[*OfferAvailabilityPatch]{Set: true, Value: &OfferAvailabilityPatch{Status: "partial", Reason: Change[*string]{Set: true, Value: &reason}}},
			Gotchas:      Change[[]string]{Set: true, Value: []string{"Нужна верификация"}},
			Audience:     Change[[]string]{Set: true, Value: []string{"individual", "student"}},
			Source:       Change[*OfferSourcePatch]{Set: true, Value: &OfferSourcePatch{Kind: "official_page", URL: Change[*string]{Set: true, Value: &goodSourceURL}, SeenAt: Change[*time.Time]{Set: true, Value: &seenAt}}},
			AdMarking:    Change[*AdMarking]{Set: true, Value: &AdMarking{Advertiser: "ООО Облако", INN: "7701234567", ERID: "2SDnjd789"}},
		})
		require.NoError(t, err)
		require.NotNil(t, got.Title.Value)
		assert.Equal(t, "Бесплатный тариф", *got.Title.Value)
		require.NotNil(t, got.Source.Value)
		require.NotNil(t, got.Source.Value.URL.Value)
		assert.Equal(t, "https://cloud.example/free?a=1", *got.Source.Value.URL.Value)

		// Also accept credit patch with currency.
		require.NoError(t, editor.UpdateOffer(t.Context(), offerID, OfferPatch{
			Value: &OfferValuePatch{Kind: "credit", Value: Change[*string]{Set: true, Value: &creditAmount}, Currency: Change[*string]{Set: true, Value: &rub}},
		}))
	})
}

type offerWriteStub struct {
	update func(OfferPatch) error
}

func (s offerWriteStub) UpdateOffer(_ context.Context, _ uuid.UUID, patch OfferPatch) error {
	return s.update(patch)
}

func (s offerWriteStub) HideOffer(_ context.Context, _ uuid.UUID) error {
	return nil
}
