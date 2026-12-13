package catalog

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestAdminCatalogServiceValidationGuards(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)

	t.Run("CreateAdminMerchant validates site_url and logo_url", func(t *testing.T) {
		t.Parallel()
		repo := NewMockAdminCatalogRepository(t)
		svc := NewAdminCatalogService(repo)
		badLogo := "//evil.example/logo.png"
		_, err := svc.CreateAdminMerchant(t.Context(), CreateMerchantInput{
			Name:    "Shop",
			SiteURL: "https://shop.example",
			LogoURL: &badLogo,
			Visible: true,
		})
		require.ErrorIs(t, err, ErrInvalidInput)

		_, err = svc.CreateAdminMerchant(t.Context(), CreateMerchantInput{
			Name:    "Shop",
			SiteURL: "ftp://shop.example",
			Visible: true,
		})
		require.ErrorIs(t, err, ErrInvalidInput)
		repo.AssertNumberOfCalls(t, "CreateAdminMerchant", 0)
	})

	t.Run("CreateAdminOffer enforces ADR-02 and promo_code code", func(t *testing.T) {
		t.Parallel()
		repo := NewMockAdminCatalogRepository(t)
		svc := NewAdminCatalogService(repo)
		val := "300"
		cur := "RUB"
		_, err := svc.CreateAdminOffer(t.Context(), CreateOfferInput{
			MerchantID: uuid.New(),
			OfferCoreInput: OfferCoreInput{
				OfferType: "promo_code",
				Category:  "food",
				Benefit:   OfferBenefitInput{Kind: "fixed", Value: &val, Currency: &cur},
			},
		})
		require.ErrorIs(t, err, ErrInvalidInput)

		code := "PERS1"
		_, err = svc.CreateAdminOffer(t.Context(), CreateOfferInput{
			MerchantID: uuid.New(),
			OfferCoreInput: OfferCoreInput{
				OfferType:  "promo_code",
				Code:       &code,
				Category:   "food",
				Benefit:    OfferBenefitInput{Kind: "fixed", Value: &val, Currency: &cur},
				IsPersonal: true,
			},
			PublicationStatus: PublicationStatusPublished,
		})
		require.ErrorIs(t, err, ErrInvalidInput)
		repo.AssertNumberOfCalls(t, "CreateAdminOffer", 0)
	})

	t.Run("RecordManualCheck rejects future date, bad status, or half min_order", func(t *testing.T) {
		t.Parallel()
		repo := NewMockAdminCatalogRepository(t)
		svc := NewAdminCatalogService(repo)
		svc.now = func() time.Time { return now }
		future := now.Add(time.Minute)
		_, err := svc.RecordManualCheck(t.Context(), uuid.New(), ManualCheckInput{
			Status:    CheckStatusApplied,
			CheckedAt: &future,
		})
		require.ErrorIs(t, err, ErrInvalidInput)

		_, err = svc.RecordManualCheck(t.Context(), uuid.New(), ManualCheckInput{
			Status: "queued",
		})
		require.ErrorIs(t, err, ErrInvalidInput)

		var minor int64 = 1000
		_, err = svc.RecordManualCheck(t.Context(), uuid.New(), ManualCheckInput{
			Status:        CheckStatusApplied,
			MinOrderMinor: &minor,
		})
		require.ErrorIs(t, err, ErrInvalidInput)
		repo.AssertNumberOfCalls(t, "RecordManualCheck", 0)
	})
}
