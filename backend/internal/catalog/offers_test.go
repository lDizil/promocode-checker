package catalog

import (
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

	t.Run("list merchant profiles returns total and has_more", func(t *testing.T) {
		t.Parallel()
		repo := NewMockOfferRepository(t)
		svc := NewOfferService(repo)
		repo.EXPECT().ListMerchantProfiles(t.Context(), mock.MatchedBy(func(f MerchantFilter) bool {
			return f.Page.Limit == 1 && f.Category == "free/cloud" && f.Query == "cloud"
		})).Return([]MerchantProfile{{MerchantSummary: MerchantSummary{ID: merchantID, Name: "Cloud"}}}, int64(3), nil).Once()

		res, err := svc.ListMerchantProfiles(t.Context(), MerchantFilter{
			Page:     Page{Limit: 1},
			Category: " free/cloud ",
			Query:    " cloud ",
		})
		require.NoError(t, err)
		require.Len(t, res.Items, 1)
		assert.Equal(t, int64(3), res.Total)
		assert.True(t, res.HasMore)
	})

	t.Run("list offers normalizes free_shipping and calculates has_more", func(t *testing.T) {
		t.Parallel()
		repo := NewMockOfferRepository(t)
		svc := NewOfferService(repo)
		repo.EXPECT().ListOffers(t.Context(), mock.MatchedBy(func(f OfferFilter) bool {
			return f.Page.Limit == 2 && f.Page.Offset == 1 && f.Category == "free/cloud" && f.Query == "vps"
		})).Return([]Offer{
			{ID: offerID, Value: OfferValue{Kind: "free_shipping"}},
			{ID: uuid.New(), Value: OfferValue{Kind: "percent", Amount: 15}},
		}, int64(5), nil).Once()

		res, err := svc.ListOffers(t.Context(), OfferFilter{
			Page:     Page{Limit: 2, Offset: 1},
			Category: " free/cloud ",
			Query:    " vps ",
		})
		require.NoError(t, err)
		require.Len(t, res.Items, 2)
		assert.Equal(t, "fixed", res.Items[0].Value.Kind)
		require.NotNil(t, res.Items[0].Value.Label)
		assert.Equal(t, "Бесплатная доставка", *res.Items[0].Value.Label)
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

	t.Run("recent offers splits 2h window and caps buckets in domain service", func(t *testing.T) {
		t.Parallel()
		repo := NewMockOfferRepository(t)
		now := time.Now().UTC()
		recentTS := now.Add(-30 * time.Minute)
		olderTS := now.Add(-4 * time.Hour)
		repo.EXPECT().GetRecentOffersData(t.Context()).Return(RecentOffersData{
			VerifiedToday:  3,
			MerchantsCount: 2,
			Candidates: []Offer{
				{ID: offerID, Value: OfferValue{Kind: "free_shipping"}, Verification: OfferVerification{LastCheckedAt: &recentTS}},
				{ID: uuid.New(), Verification: OfferVerification{LastCheckedAt: &olderTS}},
			},
		}, nil).Once()

		res, err := NewOfferService(repo).GetRecentOffers(t.Context())
		require.NoError(t, err)
		require.Len(t, res.JustNow, 1)
		assert.Equal(t, "fixed", res.JustNow[0].Value.Kind)
		require.Len(t, res.EarlierToday, 1)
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
		})).Return(SearchCatalogData{
			Offers:      []Offer{{ID: offerID}},
			OffersTotal: 1,
		}, nil).Once()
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
			_, err := svc.ListMerchantProfiles(t.Context(), MerchantFilter{Query: "a\x00b"})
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
