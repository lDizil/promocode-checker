package catalog

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAdminListMerchantsPaginationAndFilters(t *testing.T) {
	t.Parallel()

	t.Run("paginates with has_more", func(t *testing.T) {
		t.Parallel()

		repo := NewMockAdminMerchantRepository(t)
		enabled := true
		first := AdminMerchant{ID: uuid.MustParse("11111111-1111-1111-1111-111111111111"), Name: "Alpha"}
		second := AdminMerchant{ID: uuid.MustParse("22222222-2222-2222-2222-222222222222"), Name: "Beta"}
		third := AdminMerchant{ID: uuid.MustParse("33333333-3333-3333-3333-333333333333"), Name: "Gamma"}

		repo.EXPECT().ListAdminMerchants(t.Context(), AdminMerchantFilter{
			Page:                Page{Limit: 3, Offset: 2},
			Status:              VisibilityVisible,
			VerificationEnabled: &enabled,
			Query:               "shop",
		}).Return([]AdminMerchant{first, second, third}, nil).Once()

		got, err := NewAdminService(repo).ListMerchants(t.Context(), AdminMerchantFilter{
			Page:                Page{Limit: 2, Offset: 2},
			Status:              VisibilityVisible,
			VerificationEnabled: &enabled,
			Query:               "  shop \t",
		})
		require.NoError(t, err)
		assert.Equal(t, PageResult[AdminMerchant]{
			Items:   []AdminMerchant{first, second},
			Limit:   2,
			Offset:  2,
			HasMore: true,
		}, got)
	})

	t.Run("returns empty slice instead of nil and accepts all valid statuses", func(t *testing.T) {
		t.Parallel()

		for _, status := range []VisibilityStatus{"", VisibilityVisible, VisibilityHidden, VisibilityArchived} {
			for _, verif := range []*bool{nil, new(true), new(false)} {
				repo := NewMockAdminMerchantRepository(t)
				repo.EXPECT().ListAdminMerchants(t.Context(), AdminMerchantFilter{
					Page:                Page{Limit: defaultLimit + 1},
					Status:              status,
					VerificationEnabled: verif,
				}).Return(nil, nil).Once()

				got, err := NewAdminService(repo).ListMerchants(t.Context(), AdminMerchantFilter{
					Status:              status,
					VerificationEnabled: verif,
				})
				require.NoError(t, err)
				assert.Equal(t, PageResult[AdminMerchant]{Items: []AdminMerchant{}, Limit: defaultLimit}, got)
				assert.NotNil(t, got.Items)
			}
		}
	})
}

func TestAdminListMerchantsRejectsInvalidInputBeforeRepo(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		filter  AdminMerchantFilter
		message string
	}{
		{name: "unknown status", filter: AdminMerchantFilter{Status: VisibilityStatus("deleted")}, message: "status must be visible, hidden, or archived"},
		{name: "padded status", filter: AdminMerchantFilter{Status: VisibilityStatus(" visible ")}, message: "status must be visible, hidden, or archived"},
		{name: "negative limit", filter: AdminMerchantFilter{Page: Page{Limit: -1}}, message: "limit must be between"},
		{name: "limit over max", filter: AdminMerchantFilter{Page: Page{Limit: maxLimit + 1}}, message: "limit must be between"},
		{name: "negative offset", filter: AdminMerchantFilter{Page: Page{Offset: -1}}, message: "offset must be between"},
		{name: "offset over max", filter: AdminMerchantFilter{Page: Page{Offset: maxOffset + 1}}, message: "offset must be between"},
		{name: "query over 100 runes", filter: AdminMerchantFilter{Query: strings.Repeat("я", maxQueryLen+1)}, message: "search must be valid UTF-8"},
		{name: "query with NUL byte", filter: AdminMerchantFilter{Query: "shop\x00name"}, message: "search must be valid UTF-8"},
		{name: "query invalid UTF-8", filter: AdminMerchantFilter{Query: string([]byte{0xff})}, message: "search must be valid UTF-8"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			repo := NewMockAdminMerchantRepository(t)
			_, err := NewAdminService(repo).ListMerchants(t.Context(), tc.filter)
			require.ErrorIs(t, err, ErrInvalidInput)
			assert.Contains(t, ValidationMessage(err), tc.message)
			repo.AssertNumberOfCalls(t, "ListAdminMerchants", 0)
		})
	}
}

func TestAdminServiceDelegatesAndPropagatesErrors(t *testing.T) {
	t.Parallel()

	id := uuid.MustParse("8a19ca35-3c08-4601-8c31-139a2253a9aa")
	archivedAt := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	want := AdminMerchant{
		ID:               id,
		Name:             "Alpha",
		SiteURL:          "https://alpha.example",
		VisibilityStatus: VisibilityArchived,
		ArchivedAt:       &archivedAt,
		PromoCodeCount:   3,
		PromoCheckCount:  7,
	}
	repoErr := errors.New("database failure")

	t.Run("ListMerchants propagates error", func(t *testing.T) {
		t.Parallel()

		repo := NewMockAdminMerchantRepository(t)
		repo.EXPECT().ListAdminMerchants(t.Context(), AdminMerchantFilter{Page: Page{Limit: defaultLimit + 1}}).
			Return(nil, repoErr).Once()
		_, err := NewAdminService(repo).ListMerchants(t.Context(), AdminMerchantFilter{})
		require.ErrorIs(t, err, repoErr)
	})

	t.Run("GetMerchant success and ErrNotFound", func(t *testing.T) {
		t.Parallel()

		repo := NewMockAdminMerchantRepository(t)
		repo.EXPECT().GetAdminMerchant(t.Context(), id).Return(want, nil).Once()
		got, err := NewAdminService(repo).GetMerchant(t.Context(), id)
		require.NoError(t, err)
		assert.Equal(t, want, got)

		repo.EXPECT().GetAdminMerchant(t.Context(), uuid.Nil).Return(AdminMerchant{}, ErrNotFound).Once()
		_, err = NewAdminService(repo).GetMerchant(t.Context(), uuid.Nil)
		require.ErrorIs(t, err, ErrNotFound)
	})

	t.Run("SetMerchantVisibility success and sentinel errors", func(t *testing.T) {
		t.Parallel()

		repo := NewMockAdminMerchantRepository(t)
		repo.EXPECT().SetMerchantVisibility(t.Context(), id, false).Return(want, nil).Once()
		got, err := NewAdminService(repo).SetMerchantVisibility(t.Context(), id, false)
		require.NoError(t, err)
		assert.Equal(t, want, got)

		repo.EXPECT().SetMerchantVisibility(t.Context(), id, true).Return(AdminMerchant{}, ErrMerchantArchived).Once()
		_, err = NewAdminService(repo).SetMerchantVisibility(t.Context(), id, true)
		require.ErrorIs(t, err, ErrMerchantArchived)

		repo.EXPECT().SetMerchantVisibility(t.Context(), uuid.Nil, false).Return(AdminMerchant{}, ErrNotFound).Once()
		_, err = NewAdminService(repo).SetMerchantVisibility(t.Context(), uuid.Nil, false)
		require.ErrorIs(t, err, ErrNotFound)
	})

	t.Run("SetMerchantVerification success and sentinel errors", func(t *testing.T) {
		t.Parallel()

		repo := NewMockAdminMerchantRepository(t)
		repo.EXPECT().SetMerchantVerification(t.Context(), id, false).Return(want, nil).Once()
		got, err := NewAdminService(repo).SetMerchantVerification(t.Context(), id, false)
		require.NoError(t, err)
		assert.Equal(t, want, got)

		repo.EXPECT().SetMerchantVerification(t.Context(), id, true).Return(AdminMerchant{}, ErrMerchantArchived).Once()
		_, err = NewAdminService(repo).SetMerchantVerification(t.Context(), id, true)
		require.ErrorIs(t, err, ErrMerchantArchived)

		repo.EXPECT().SetMerchantVerification(t.Context(), uuid.Nil, false).Return(AdminMerchant{}, ErrNotFound).Once()
		_, err = NewAdminService(repo).SetMerchantVerification(t.Context(), uuid.Nil, false)
		require.ErrorIs(t, err, ErrNotFound)
	})

	t.Run("ArchiveMerchant success and ErrNotFound", func(t *testing.T) {
		t.Parallel()

		repo := NewMockAdminMerchantRepository(t)
		repo.EXPECT().ArchiveMerchant(t.Context(), id).Return(want, nil).Once()
		got, err := NewAdminService(repo).ArchiveMerchant(t.Context(), id)
		require.NoError(t, err)
		assert.Equal(t, want, got)

		repo.EXPECT().ArchiveMerchant(t.Context(), uuid.Nil).Return(AdminMerchant{}, ErrNotFound).Once()
		_, err = NewAdminService(repo).ArchiveMerchant(t.Context(), uuid.Nil)
		require.ErrorIs(t, err, ErrNotFound)
	})
}
