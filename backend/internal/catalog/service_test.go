package catalog

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestListMerchantsReturnsOnePageAndHasMore(t *testing.T) {
	t.Parallel()

	repo := NewMockRepository(t)
	repo.EXPECT().ListMerchants(t.Context(), Page{Limit: 3, Offset: 3}).
		Return([]Merchant{{Name: "first"}, {Name: "second"}, {Name: "next page"}}, nil).Once()
	result, err := New(repo).ListMerchants(t.Context(), Page{Limit: 2, Offset: 3})
	require.NoError(t, err)

	assert.Equal(t, PageResult[Merchant]{
		Items:   []Merchant{{Name: "first"}, {Name: "second"}},
		Limit:   2,
		Offset:  3,
		HasMore: true,
	}, result)
}

func TestListPromoCodesNormalizesFiltersAndReturnsEmptySlice(t *testing.T) {
	t.Parallel()

	repo := NewMockRepository(t)
	const merchantID = "8a19ca35-3c08-4601-8c31-139a2253a9aa"
	repo.EXPECT().ListPromoCodes(t.Context(), PromoFilter{
		Page: Page{Limit: defaultLimit + 1}, MerchantID: merchantID, Category: "food", Query: "SAVE",
	}).Return(nil, nil).Once()

	filter := PromoFilter{MerchantID: merchantID, Category: " food ", Query: " SAVE "}
	result, err := New(repo).ListPromoCodes(t.Context(), filter)
	require.NoError(t, err)

	assert.Equal(t, PageResult[PromoCode]{Items: []PromoCode{}, Limit: defaultLimit}, result)
}

func TestListPromoCodesRejectsInvalidInputBeforeQuery(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name   string
		filter PromoFilter
	}{
		{name: "negative limit", filter: PromoFilter{Page: Page{Limit: -1}}},
		{name: "too many items", filter: PromoFilter{Page: Page{Limit: maxLimit + 1}}},
		{name: "large offset", filter: PromoFilter{Page: Page{Offset: maxOffset + 1}}},
		{name: "merchant ID", filter: PromoFilter{MerchantID: "not-an-id"}},
		{name: "long query", filter: PromoFilter{Query: strings.Repeat("я", maxQueryLen+1)}},
		{name: "long category", filter: PromoFilter{Category: strings.Repeat("a", maxCategoryLen+1)}},
		{name: "null byte", filter: PromoFilter{Query: "promo\x00code"}},
		{name: "invalid UTF-8", filter: PromoFilter{Category: string([]byte{0xff})}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			repo := NewMockRepository(t)
			_, err := New(repo).ListPromoCodes(t.Context(), tt.filter)
			require.ErrorIs(t, err, ErrInvalidInput)
			repo.AssertNumberOfCalls(t, "ListPromoCodes", 0)
		})
	}
}

func TestGetMerchantDistinguishesInvalidAndMissingID(t *testing.T) {
	t.Parallel()

	repo := NewMockRepository(t)
	service := New(repo)

	_, err := service.GetMerchant(t.Context(), "not-an-id")
	require.ErrorIs(t, err, ErrInvalidInput)

	repo.AssertNumberOfCalls(t, "GetMerchant", 0)

	const missingID = "65d80d78-e867-4ea6-9d6c-031286aec22f"
	repo.EXPECT().GetMerchant(t.Context(), missingID).Return(Merchant{}, ErrNotFound).Once()
	_, err = service.GetMerchant(t.Context(), missingID)
	require.ErrorIs(t, err, ErrNotFound)
}
