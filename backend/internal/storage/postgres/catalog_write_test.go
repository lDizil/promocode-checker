package postgres

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
)

func TestCatalogUpdateMerchant(t *testing.T) {
	db := openCatalogTest(t)
	id := db.merchant(t, "Alpha")
	name, description := "Edited shop", "Pickup available"
	require.NoError(t, db.store.UpdateMerchant(db.ctx, id, catalog.MerchantPatch{
		Name:        &name,
		Description: catalog.Change[*string]{Set: true, Value: &description},
	}))
	merchant, err := db.store.GetMerchant(db.ctx, id)
	require.NoError(t, err)
	require.Equal(t, catalog.Merchant{ID: id, Name: name, SiteURL: shopURL, Description: &description, VerificationEnabled: true}, merchant)

	site := "https://new-shop.example"
	require.NoError(t, db.store.UpdateMerchant(db.ctx, id, catalog.MerchantPatch{SiteURL: &site}))
	merchant, err = db.store.GetMerchant(db.ctx, id)
	require.NoError(t, err)
	require.Equal(t, catalog.Merchant{ID: id, Name: name, SiteURL: site, Description: &description, VerificationEnabled: true}, merchant)

	require.NoError(t, db.store.UpdateMerchant(db.ctx, id, catalog.MerchantPatch{Description: catalog.Change[*string]{Set: true}}))
	merchant, err = db.store.GetMerchant(db.ctx, id)
	require.NoError(t, err)
	require.Equal(t, catalog.Merchant{ID: id, Name: name, SiteURL: site, VerificationEnabled: true}, merchant)
}

func TestCatalogUpdatePromoCodeTerms(t *testing.T) {
	db := openCatalogTest(t)
	merchant := db.merchant(t, "Alpha")
	id := db.promo(t, merchant, "WELCOME", "groceries", "published")
	db.exec(t, `
		UPDATE promo_codes SET benefit_kind = 'percent', benefit_value = 10,
			include_products = ARRAY['coffee'], terms_updated_at = now() - interval '2 hours'
		WHERE id = $1`, id)
	db.exec(t, `
		INSERT INTO promo_checks (promo_code_id, method, status, result, started_at, finished_at)
		VALUES ($1, 'manual', 'applied', '{}', now() - interval '1 hour', now() - interval '30 minutes')`, id)

	target, samePercent, newValue, currency := "https://shop.example/deals", "10.00", "9007199254740993.1250", "RUB"
	var minOrder int64 = 10_000
	from := time.Date(2020, 5, 1, 0, 0, 0, 0, time.UTC)
	until := time.Date(9999, 5, 1, 0, 0, 0, 0, time.UTC)
	newBenefit := catalog.Benefit{Kind: "fixed", Value: &newValue, Currency: &currency}
	newConditions := catalog.Conditions{
		CustomerType: "new", Platform: "web", MinOrderMinor: &minOrder, MinOrderCurrency: &currency,
		IncludeProducts: []string{"bread"}, ExcludeProducts: []string{"sale"},
	}

	previous := db.termsUpdatedAt(t, id)
	for _, tc := range []struct {
		name         string
		patch        catalog.PromoCodePatch
		changesTerms bool
	}{
		{"url only", catalog.PromoCodePatch{TargetURL: catalog.Change[*string]{Set: true, Value: &target}}, false},
		{"identical terms", catalog.PromoCodePatch{
			Benefit: &catalog.Benefit{Kind: "percent", Value: &samePercent},
			Conditions: &catalog.Conditions{
				CustomerType: "unknown", Platform: "unknown", IncludeProducts: []string{"coffee"}, ExcludeProducts: []string{},
			},
			ValidFrom: catalog.Change[*time.Time]{Set: true}, ValidUntil: catalog.Change[*time.Time]{Set: true},
		}, false},
		{"benefit", catalog.PromoCodePatch{Benefit: &newBenefit}, true},
		{"conditions", catalog.PromoCodePatch{Conditions: &newConditions}, true},
		{"valid from", catalog.PromoCodePatch{ValidFrom: catalog.Change[*time.Time]{Set: true, Value: &from}}, true},
		{"valid until", catalog.PromoCodePatch{ValidUntil: catalog.Change[*time.Time]{Set: true, Value: &until}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.NoError(t, db.store.UpdatePromoCode(db.ctx, id, tc.patch))
			stamp := db.termsUpdatedAt(t, id)
			promo, err := db.store.GetPromoCode(db.ctx, id)
			require.NoError(t, err)
			if tc.changesTerms {
				require.True(t, stamp.After(previous), "terms_updated_at = %s did not advance from %s", stamp, previous)
				require.Nil(t, promo.Verification)
			} else {
				require.True(t, stamp.Equal(previous), "terms_updated_at = %s, want unchanged %s", stamp, previous)
				require.NotNil(t, promo.Verification)
				require.Equal(t, "applied", promo.Verification.Status)
			}
			previous = stamp
		})
	}

	db.exec(t, `
		INSERT INTO promo_checks (promo_code_id, method, status, result, started_at, finished_at)
		SELECT id, 'manual', 'rejected', '{}', terms_updated_at, GREATEST(clock_timestamp(), terms_updated_at)
		FROM promo_codes WHERE id = $1`, id)
	promo, err := db.store.GetPromoCode(db.ctx, id)
	require.NoError(t, err)
	require.NotNil(t, promo.Verification)
	require.Equal(t, "rejected", promo.Verification.Status)
	promo.Verification = nil
	require.Equal(t, catalog.PromoCode{
		ID: id, MerchantID: merchant, Code: "WELCOME", Category: "groceries",
		Benefit: newBenefit, Conditions: newConditions, ValidFrom: &from, ValidUntil: &until, ApplyURL: target,
		VerificationEnabled: true,
	}, promo)

	var count int
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM promo_checks WHERE promo_code_id = $1`, id).Scan(&count))
	require.Equal(t, 2, count)
}

func TestCatalogClearPromoCodeFields(t *testing.T) {
	db := openCatalogTest(t)
	merchant := db.merchant(t, "Alpha")
	id := db.promo(t, merchant, "WELCOME", "groceries", "published")
	from := time.Date(2020, 5, 1, 0, 0, 0, 0, time.UTC)
	until := time.Date(9999, 5, 1, 0, 0, 0, 0, time.UTC)
	target, source := "https://shop.example/deals", "https://offers.example/code"
	db.exec(t, `
		UPDATE promo_codes SET valid_from = $2, valid_until = $3, target_url = $4, source_url = $5
		WHERE id = $1`, id, from, until, target, source)

	require.NoError(t, db.store.UpdatePromoCode(db.ctx, id, catalog.PromoCodePatch{ValidFrom: catalog.Change[*time.Time]{Set: true}}))
	promo, err := db.store.GetPromoCode(db.ctx, id)
	require.NoError(t, err)
	require.Nil(t, promo.ValidFrom)
	require.Equal(t, &until, promo.ValidUntil)
	require.Equal(t, target, promo.ApplyURL)

	require.NoError(t, db.store.UpdatePromoCode(db.ctx, id, catalog.PromoCodePatch{
		ValidUntil: catalog.Change[*time.Time]{Set: true},
		TargetURL:  catalog.Change[*string]{Set: true},
	}))
	promo, err = db.store.GetPromoCode(db.ctx, id)
	require.NoError(t, err)
	require.Nil(t, promo.ValidUntil)
	require.Equal(t, shopURL, promo.ApplyURL)
	require.Equal(t, &source, promo.SourceURL)
	require.Equal(t, "free_shipping", promo.Benefit.Kind)
}

func TestCatalogHideEntities(t *testing.T) {
	db := openCatalogTest(t)
	merchant := db.merchant(t, "Alpha")
	hidden := db.promo(t, merchant, "WELCOME", "groceries", "published")
	linked := db.promo(t, merchant, "LINKED", "groceries", "published")
	db.flag(t, "promo_code", &hidden, "visible", true)
	db.flag(t, "promo_code", &linked, "visible", true)
	db.exec(t, `
		INSERT INTO promo_checks (promo_code_id, method, status, result, started_at, finished_at)
		VALUES ($1, 'manual', 'applied', '{}', now(), now())`, hidden)

	require.NoError(t, db.store.HidePromoCode(db.ctx, hidden))
	require.NoError(t, db.store.HidePromoCode(db.ctx, hidden))
	_, err := db.store.GetPromoCode(db.ctx, hidden)
	require.ErrorIs(t, err, catalog.ErrNotFound)
	db.promos(t, catalog.PromoFilter{Page: catalog.Page{Limit: 10}}, linked)

	require.NoError(t, db.store.HideMerchant(db.ctx, merchant))
	require.NoError(t, db.store.HideMerchant(db.ctx, merchant))
	_, err = db.store.GetMerchant(db.ctx, merchant)
	require.ErrorIs(t, err, catalog.ErrNotFound)
	db.promos(t, catalog.PromoFilter{Page: catalog.Page{Limit: 10}})

	var merchants, promos, checks, disabledFlags int
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		SELECT (SELECT count(*) FROM merchants), (SELECT count(*) FROM promo_codes),
		       (SELECT count(*) FROM promo_checks), (SELECT count(*) FROM feature_flags WHERE flag = 'visible' AND NOT enabled)
	`).Scan(&merchants, &promos, &checks, &disabledFlags))
	require.Equal(t, []int{1, 2, 1, 2}, []int{merchants, promos, checks, disabledFlags})
}

func TestCatalogWritesMissingEntities(t *testing.T) {
	db := openCatalogTest(t)
	name, target := "Unknown", "https://shop.example"
	require.ErrorIs(t, db.store.UpdateMerchant(db.ctx, uuid.Nil, catalog.MerchantPatch{Name: &name}), catalog.ErrNotFound)
	require.ErrorIs(t, db.store.UpdatePromoCode(db.ctx, uuid.Nil, catalog.PromoCodePatch{
		TargetURL: catalog.Change[*string]{Set: true, Value: &target},
	}), catalog.ErrNotFound)
	require.ErrorIs(t, db.store.HideMerchant(db.ctx, uuid.Nil), catalog.ErrNotFound)
	require.ErrorIs(t, db.store.HidePromoCode(db.ctx, uuid.Nil), catalog.ErrNotFound)

	var count int
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM feature_flags`).Scan(&count))
	require.Zero(t, count)
}

func TestCatalogWritesRejectArchivedMerchant(t *testing.T) {
	db := openCatalogTest(t)
	id := db.merchant(t, "Archived shop")
	_, err := db.store.ArchiveMerchant(db.ctx, id)
	require.NoError(t, err)

	newName := "Should Not Update"
	require.ErrorIs(t, db.store.UpdateMerchant(db.ctx, id, catalog.MerchantPatch{Name: &newName}), catalog.ErrMerchantArchived)
	require.ErrorIs(t, db.store.HideMerchant(db.ctx, id), catalog.ErrMerchantArchived)

	got, err := db.store.GetAdminMerchant(db.ctx, id)
	require.NoError(t, err)
	require.Equal(t, "Archived shop", got.Name)
	require.Equal(t, catalog.VisibilityArchived, got.VisibilityStatus)
}

func TestCatalogInvalidResultingValidityPeriod(t *testing.T) {
	db := openCatalogTest(t)
	id := db.promo(t, db.merchant(t, "Alpha"), "WELCOME", "groceries", "published")
	from := time.Date(2020, 5, 1, 0, 0, 0, 0, time.UTC)
	db.exec(t, `UPDATE promo_codes SET valid_from = $2 WHERE id = $1`, id, from)

	until := from.Add(-time.Hour)
	err := db.store.UpdatePromoCode(db.ctx, id, catalog.PromoCodePatch{ValidUntil: catalog.Change[*time.Time]{Set: true, Value: &until}})
	require.ErrorIs(t, err, catalog.ErrInvalidInput)
	require.ErrorIs(t, err, catalog.ErrInvalidValidityPeriod)
	require.Equal(t, "valid_until must not be before valid_from", catalog.ValidationMessage(err))
}

func (db catalogTestDB) termsUpdatedAt(t *testing.T, id uuid.UUID) time.Time {
	t.Helper()
	var updated time.Time
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT terms_updated_at FROM promo_codes WHERE id = $1`, id).Scan(&updated))
	return updated
}
