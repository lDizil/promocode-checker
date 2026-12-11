package postgres

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/database"
)

func TestAdminMerchantsListFiltersAndCounts(t *testing.T) {
	db := openCatalogTest(t)

	alphaA := db.merchant(t, "Alpha")
	alphaB := db.merchant(t, "Alpha")
	betaHidden := db.merchant(t, "Beta%Shop_")
	gammaPaused := db.merchant(t, "Gamma Store")
	deltaArchived := db.merchant(t, "Delta Archive")

	db.exec(t, `UPDATE merchants SET site_url = 'https://alpha-market.example/home', description = 'Main shop' WHERE id = $1`, alphaA)
	db.exec(t, `UPDATE merchants SET site_url = 'https://user:pass@unsafe.example' WHERE id = $1`, alphaB)
	db.exec(t, `UPDATE merchants SET site_url = 'https://beta_site.example/deals' WHERE id = $1`, betaHidden)
	db.exec(t, `UPDATE merchants SET site_url = 'https://gamma.example' WHERE id = $1`, gammaPaused)

	// Seed promo codes across all publication statuses and check history for alphaA.
	p1 := db.promo(t, alphaA, "PUB1", "groceries", "published")
	p2 := db.promo(t, alphaA, "PEND1", "groceries", "pending")
	_ = db.promo(t, alphaA, "CHECK1", "groceries", "check_only")
	_ = db.promo(t, alphaA, "REJ1", "groceries", "rejected")
	db.exec(t, `
		INSERT INTO promo_checks (promo_code_id, method, status, result, started_at, finished_at)
		VALUES ($1, 'manual', 'applied', '{}', now() - interval '2 hours', now() - interval '1 hour'),
		       ($2, 'api', 'inconclusive', '{}', now() - interval '30 minutes', now() - interval '20 minutes')
	`, p1, p2)

	db.flag(t, "merchant", &alphaA, "check_button", false)
	db.flag(t, "merchant", &betaHidden, "visible", false)
	db.flag(t, "merchant", &gammaPaused, "auto_check", false)
	// Archive delta directly via ArchiveMerchant so flags + archived_at are set consistently.
	archivedRes, err := db.store.ArchiveMerchant(db.ctx, deltaArchived)
	require.NoError(t, err)
	require.NotNil(t, archivedRes.ArchivedAt)
	require.Equal(t, time.UTC, archivedRes.ArchivedAt.Location())

	ties := []uuid.UUID{alphaA, alphaB}
	slices.SortFunc(ties, compareUUID)
	wantOrder := []uuid.UUID{ties[0], ties[1], betaHidden, deltaArchived, gammaPaused}

	all, err := db.store.ListAdminMerchants(db.ctx, catalog.AdminMerchantFilter{Page: catalog.Page{Limit: 10}})
	require.NoError(t, err)
	require.Equal(t, wantOrder, adminMerchantIDs(all))

	// Pagination check.
	page1, err := db.store.ListAdminMerchants(db.ctx, catalog.AdminMerchantFilter{Page: catalog.Page{Limit: 2, Offset: 1}})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{ties[1], betaHidden}, adminMerchantIDs(page1))

	// Counts and URL sanitization on GetAdminMerchant.
	gotAlphaA, err := db.store.GetAdminMerchant(db.ctx, alphaA)
	require.NoError(t, err)
	require.Equal(t, catalog.AdminMerchant{
		ID:                           alphaA,
		Name:                         "Alpha",
		SiteURL:                      "https://alpha-market.example/home",
		Description:                  new("Main shop"),
		VisibilityStatus:             catalog.VisibilityVisible,
		Visible:                      true,
		EffectiveVisible:             true,
		VerificationEnabled:          true,
		EffectiveVerificationEnabled: true,
		PromoCodeCount:               4,
		PromoCheckCount:              2,
	}, gotAlphaA)

	gotAlphaB, err := db.store.GetAdminMerchant(db.ctx, alphaB)
	require.NoError(t, err)
	require.Empty(t, gotAlphaB.SiteURL, "unsafe site_url with credentials must be sanitized")

	_, err = db.store.GetAdminMerchant(db.ctx, uuid.Nil)
	require.ErrorIs(t, err, catalog.ErrNotFound)

	// Status filters (local status).
	visibleOnly, err := db.store.ListAdminMerchants(db.ctx, catalog.AdminMerchantFilter{
		Page:   catalog.Page{Limit: 10},
		Status: catalog.VisibilityVisible,
	})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{ties[0], ties[1], gammaPaused}, adminMerchantIDs(visibleOnly))

	hiddenOnly, err := db.store.ListAdminMerchants(db.ctx, catalog.AdminMerchantFilter{
		Page:   catalog.Page{Limit: 10},
		Status: catalog.VisibilityHidden,
	})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{betaHidden}, adminMerchantIDs(hiddenOnly))

	archivedOnly, err := db.store.ListAdminMerchants(db.ctx, catalog.AdminMerchantFilter{
		Page:   catalog.Page{Limit: 10},
		Status: catalog.VisibilityArchived,
	})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{deltaArchived}, adminMerchantIDs(archivedOnly))

	// Verification filter (local flag; archived is always false).
	verifOn, err := db.store.ListAdminMerchants(db.ctx, catalog.AdminMerchantFilter{
		Page:                catalog.Page{Limit: 10},
		VerificationEnabled: new(true),
	})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{ties[0], ties[1], betaHidden}, adminMerchantIDs(verifOn))

	verifOff, err := db.store.ListAdminMerchants(db.ctx, catalog.AdminMerchantFilter{
		Page:                catalog.Page{Limit: 10},
		VerificationEnabled: new(false),
	})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{deltaArchived, gammaPaused}, adminMerchantIDs(verifOff))

	// Literal search on name and site_url including % and _.
	byWildcardName, err := db.store.ListAdminMerchants(db.ctx, catalog.AdminMerchantFilter{
		Page:  catalog.Page{Limit: 10},
		Query: "beta%shop_",
	})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{betaHidden}, adminMerchantIDs(byWildcardName))

	bySiteURL, err := db.store.ListAdminMerchants(db.ctx, catalog.AdminMerchantFilter{
		Page:  catalog.Page{Limit: 10},
		Query: "ALPHA-MARKET.EXAMPLE",
	})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{alphaA}, adminMerchantIDs(bySiteURL))

	// Global check_button=false does NOT affect effective_verification_enabled; only auto_check does.
	db.flag(t, "global", nil, "check_button", false)
	gotWithGlobalBtnOff, err := db.store.GetAdminMerchant(db.ctx, alphaA)
	require.NoError(t, err)
	assert.True(t, gotWithGlobalBtnOff.VerificationEnabled)
	assert.True(t, gotWithGlobalBtnOff.EffectiveVerificationEnabled)

	// Global kill-switches affect effective_* but NOT local flags or status/verification_enabled filters.
	db.flag(t, "global", nil, "visible", false)
	db.flag(t, "global", nil, "auto_check", false)

	gotWithGlobalOff, err := db.store.GetAdminMerchant(db.ctx, alphaA)
	require.NoError(t, err)
	assert.Equal(t, catalog.VisibilityVisible, gotWithGlobalOff.VisibilityStatus)
	assert.True(t, gotWithGlobalOff.Visible)
	assert.False(t, gotWithGlobalOff.EffectiveVisible)
	assert.True(t, gotWithGlobalOff.VerificationEnabled)
	assert.False(t, gotWithGlobalOff.EffectiveVerificationEnabled)

	stillVisibleLocal, err := db.store.ListAdminMerchants(db.ctx, catalog.AdminMerchantFilter{
		Page:                catalog.Page{Limit: 10},
		Status:              catalog.VisibilityVisible,
		VerificationEnabled: new(true),
	})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{ties[0], ties[1]}, adminMerchantIDs(stillVisibleLocal))
}

func TestAdminMerchantHideAndRestoreVisibility(t *testing.T) {
	db := openCatalogTest(t)

	merchant := db.merchant(t, "Visible Shop")
	published := db.promo(t, merchant, "SAVE20", "groceries", "published")
	individuallyHidden := db.promo(t, merchant, "SECRET", "groceries", "published")
	expired := db.promo(t, merchant, "OLD", "groceries", "published")
	pending := db.promo(t, merchant, "WAIT", "groceries", "pending")
	db.exec(t, `UPDATE promo_codes SET valid_until = now() - interval '1 day' WHERE id = $1`, expired)
	db.flag(t, "promo_code", &published, "visible", true)
	db.flag(t, "promo_code", &individuallyHidden, "visible", false)

	// Hide merchant.
	hidden, err := db.store.SetMerchantVisibility(db.ctx, merchant, false)
	require.NoError(t, err)
	assert.Equal(t, catalog.VisibilityHidden, hidden.VisibilityStatus)
	assert.False(t, hidden.Visible)
	assert.False(t, hidden.EffectiveVisible)
	assert.True(t, hidden.VerificationEnabled)
	assert.True(t, hidden.EffectiveVerificationEnabled)

	// Idempotent second hide.
	hiddenAgain, err := db.store.SetMerchantVisibility(db.ctx, merchant, false)
	require.NoError(t, err)
	assert.Equal(t, hidden, hiddenAgain)

	// Removed from public catalog and search even when promo_code.visible=true.
	publicMerchants, err := db.store.ListMerchants(db.ctx, catalog.Page{Limit: 10})
	require.NoError(t, err)
	assert.Empty(t, publicMerchants)
	_, err = db.store.GetMerchant(db.ctx, merchant)
	require.ErrorIs(t, err, catalog.ErrNotFound)
	db.promos(t, catalog.PromoFilter{Page: catalog.Page{Limit: 10}, Query: "SAVE20"})
	_, err = db.store.GetPromoCode(db.ctx, published)
	require.ErrorIs(t, err, catalog.ErrNotFound)

	// Background verification enqueue still works while hidden with verification enabled.
	job, err := db.store.EnqueuePromoCheck(db.ctx, published)
	require.NoError(t, err)
	assert.Equal(t, published, job.PromoCodeID)
	assert.Equal(t, "api", job.Method)
	assert.Equal(t, "queued", job.Status)
	assert.Equal(t, time.UTC, job.CreatedAt.Location())

	// Orthogonality: pause verification while hidden, then restore visibility — verification stays paused.
	paused, err := db.store.SetMerchantVerification(db.ctx, merchant, false)
	require.NoError(t, err)
	assert.Equal(t, catalog.VisibilityHidden, paused.VisibilityStatus)
	assert.False(t, paused.VerificationEnabled)

	restored, err := db.store.SetMerchantVisibility(db.ctx, merchant, true)
	require.NoError(t, err)
	assert.Equal(t, catalog.VisibilityVisible, restored.VisibilityStatus)
	assert.True(t, restored.Visible)
	assert.True(t, restored.EffectiveVisible)
	assert.False(t, restored.VerificationEnabled)
	assert.False(t, restored.EffectiveVerificationEnabled)

	// Idempotent restore.
	restoredAgain, err := db.store.SetMerchantVisibility(db.ctx, merchant, true)
	require.NoError(t, err)
	assert.Equal(t, restored, restoredAgain)

	// Only published, active, non-hidden promo returns to public catalog & search.
	pubMerchant, err := db.store.GetMerchant(db.ctx, merchant)
	require.NoError(t, err)
	assert.Equal(t, merchant, pubMerchant.ID)
	assert.False(t, pubMerchant.VerificationEnabled)

	db.promos(t, catalog.PromoFilter{Page: catalog.Page{Limit: 10}, Query: "Visible"}, published)
	for _, excluded := range []uuid.UUID{individuallyHidden, expired, pending} {
		_, err = db.store.GetPromoCode(db.ctx, excluded)
		require.ErrorIs(t, err, catalog.ErrNotFound)
	}

	// Missing UUID returns ErrNotFound without creating orphan feature_flags.
	var flagsBefore int
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM feature_flags`).Scan(&flagsBefore))
	_, err = db.store.SetMerchantVisibility(db.ctx, uuid.Nil, false)
	require.ErrorIs(t, err, catalog.ErrNotFound)
	var flagsAfter int
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM feature_flags`).Scan(&flagsAfter))
	assert.Equal(t, flagsBefore, flagsAfter)
}

func TestAdminMerchantPauseAndResumeVerification(t *testing.T) {
	db := openCatalogTest(t)

	merchant := db.merchant(t, "Checkable Shop")
	promo := db.promo(t, merchant, "VERIF10", "groceries", "published")
	db.exec(t, `UPDATE promo_codes SET terms_updated_at = now() - interval '2 hours' WHERE id = $1`, promo)
	db.exec(t, `
		INSERT INTO promo_checks (promo_code_id, method, status, result, started_at, finished_at)
		VALUES ($1, 'manual', 'applied', '{}', now() - interval '1 hour', now() - interval '30 minutes')
	`, promo)

	// Pause verification without hiding merchant.
	paused, err := db.store.SetMerchantVerification(db.ctx, merchant, false)
	require.NoError(t, err)
	assert.Equal(t, catalog.VisibilityVisible, paused.VisibilityStatus)
	assert.True(t, paused.Visible)
	assert.False(t, paused.VerificationEnabled)
	assert.False(t, paused.EffectiveVerificationEnabled)

	// Idempotent pause.
	pausedAgain, err := db.store.SetMerchantVerification(db.ctx, merchant, false)
	require.NoError(t, err)
	assert.Equal(t, paused, pausedAgain)

	// Public catalog & search keep merchant, promo, and latest_check, reporting VerificationEnabled == false.
	pubMerchant, err := db.store.GetMerchant(db.ctx, merchant)
	require.NoError(t, err)
	assert.False(t, pubMerchant.VerificationEnabled)

	pubList, err := db.store.ListMerchants(db.ctx, catalog.Page{Limit: 10})
	require.NoError(t, err)
	require.Len(t, pubList, 1)
	assert.False(t, pubList[0].VerificationEnabled)

	pubPromo, err := db.store.GetPromoCode(db.ctx, promo)
	require.NoError(t, err)
	assert.False(t, pubPromo.VerificationEnabled)
	require.NotNil(t, pubPromo.Verification)
	assert.Equal(t, "applied", pubPromo.Verification.Status)

	pubPromos := db.promos(t, catalog.PromoFilter{Page: catalog.Page{Limit: 10}, Query: "VERIF10"}, promo)
	assert.False(t, pubPromos[0].VerificationEnabled)

	// EnqueuePromoCheck is blocked and does not add rows to promo_checks.
	var checksBefore int
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM promo_checks`).Scan(&checksBefore))
	withSavepoint(t, db, func(tx pgx.Tx) {
		_, enqueueErr := NewCatalog(tx).EnqueuePromoCheck(db.ctx, promo)
		require.ErrorIs(t, enqueueErr, catalog.ErrVerificationDisabled)
	})
	var checksAfter int
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM promo_checks`).Scan(&checksAfter))
	assert.Equal(t, checksBefore, checksAfter)

	// Resume verification.
	resumed, err := db.store.SetMerchantVerification(db.ctx, merchant, true)
	require.NoError(t, err)
	assert.True(t, resumed.VerificationEnabled)
	assert.True(t, resumed.EffectiveVerificationEnabled)

	pubMerchant, err = db.store.GetMerchant(db.ctx, merchant)
	require.NoError(t, err)
	assert.True(t, pubMerchant.VerificationEnabled)
	pubPromo, err = db.store.GetPromoCode(db.ctx, promo)
	require.NoError(t, err)
	assert.True(t, pubPromo.VerificationEnabled)

	job, err := db.store.EnqueuePromoCheck(db.ctx, promo)
	require.NoError(t, err)
	assert.Equal(t, "queued", job.Status)

	// Global check_button=false does NOT override effective verification or block EnqueuePromoCheck.
	db.flag(t, "global", nil, "check_button", false)
	withGlobalBtnOff, err := db.store.SetMerchantVerification(db.ctx, merchant, true)
	require.NoError(t, err)
	assert.True(t, withGlobalBtnOff.VerificationEnabled)
	assert.True(t, withGlobalBtnOff.EffectiveVerificationEnabled)
	pubMerchant, err = db.store.GetMerchant(db.ctx, merchant)
	require.NoError(t, err)
	assert.True(t, pubMerchant.VerificationEnabled)
	btnJob, err := db.store.EnqueuePromoCheck(db.ctx, promo)
	require.NoError(t, err)
	assert.Equal(t, "queued", btnJob.Status)

	// Global auto_check=false kill-switch overrides local enabled=true.
	db.flag(t, "global", nil, "auto_check", false)
	withGlobalOff, err := db.store.SetMerchantVerification(db.ctx, merchant, true)
	require.NoError(t, err)
	assert.True(t, withGlobalOff.VerificationEnabled)
	assert.False(t, withGlobalOff.EffectiveVerificationEnabled)

	pubMerchant, err = db.store.GetMerchant(db.ctx, merchant)
	require.NoError(t, err)
	assert.False(t, pubMerchant.VerificationEnabled)
	withSavepoint(t, db, func(tx pgx.Tx) {
		_, enqueueErr := NewCatalog(tx).EnqueuePromoCheck(db.ctx, promo)
		require.ErrorIs(t, enqueueErr, catalog.ErrVerificationDisabled)
	})

	// Missing UUID returns ErrNotFound without orphan flags.
	var flagsBefore int
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM feature_flags`).Scan(&flagsBefore))
	_, err = db.store.SetMerchantVerification(db.ctx, uuid.Nil, false)
	require.ErrorIs(t, err, catalog.ErrNotFound)
	var flagsAfter int
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM feature_flags`).Scan(&flagsAfter))
	assert.Equal(t, flagsBefore, flagsAfter)

	// EnqueuePromoCheck edge cases: missing promo -> ErrNotFound, promo without merchant -> ErrInvalidInput.
	_, err = db.store.EnqueuePromoCheck(db.ctx, uuid.Nil)
	require.ErrorIs(t, err, catalog.ErrNotFound)

	var orphanPromo uuid.UUID
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		INSERT INTO promo_codes (code, submitted_merchant_name)
		VALUES ('NO-MERCHANT', 'Pending') RETURNING id
	`).Scan(&orphanPromo))
	withSavepoint(t, db, func(tx pgx.Tx) {
		_, enqueueErr := NewCatalog(tx).EnqueuePromoCheck(db.ctx, orphanPromo)
		require.ErrorIs(t, enqueueErr, catalog.ErrInvalidInput)
	})
}

func TestAdminMerchantArchivePreservesHistoryAndBlocksMutations(t *testing.T) {
	db := openCatalogTest(t)

	merchant := db.merchant(t, "Legacy Shop")
	promo1 := db.promo(t, merchant, "ARCH1", "groceries", "published")
	promo2 := db.promo(t, merchant, "ARCH2", "groceries", "pending")
	db.exec(t, `
		INSERT INTO promo_checks (promo_code_id, method, status, result, started_at, finished_at)
		VALUES ($1, 'manual', 'applied', '{}', now() - interval '2 hours', now() - interval '1 hour'),
		       ($2, 'api', 'rejected', '{}', now() - interval '50 minutes', now() - interval '40 minutes')
	`, promo1, promo2)

	archived, err := db.store.ArchiveMerchant(db.ctx, merchant)
	require.NoError(t, err)
	assert.Equal(t, catalog.VisibilityArchived, archived.VisibilityStatus)
	assert.False(t, archived.Visible)
	assert.False(t, archived.EffectiveVisible)
	assert.False(t, archived.VerificationEnabled)
	assert.False(t, archived.EffectiveVerificationEnabled)
	require.NotNil(t, archived.ArchivedAt)
	assert.Equal(t, time.UTC, archived.ArchivedAt.Location())
	assert.Equal(t, int64(2), archived.PromoCodeCount)
	assert.Equal(t, int64(2), archived.PromoCheckCount)

	// Gone from public catalog and search.
	pubMerchants, err := db.store.ListMerchants(db.ctx, catalog.Page{Limit: 10})
	require.NoError(t, err)
	assert.Empty(t, pubMerchants)
	_, err = db.store.GetMerchant(db.ctx, merchant)
	require.ErrorIs(t, err, catalog.ErrNotFound)
	db.promos(t, catalog.PromoFilter{Page: catalog.Page{Limit: 10}, Query: "Legacy"})
	_, err = db.store.GetPromoCode(db.ctx, promo1)
	require.ErrorIs(t, err, catalog.ErrNotFound)

	// Still available in admin endpoints with intact history.
	gotAdmin, err := db.store.GetAdminMerchant(db.ctx, merchant)
	require.NoError(t, err)
	assert.Equal(t, archived, gotAdmin)

	listedAdmin, err := db.store.ListAdminMerchants(db.ctx, catalog.AdminMerchantFilter{
		Page:   catalog.Page{Limit: 10},
		Status: catalog.VisibilityArchived,
	})
	require.NoError(t, err)
	require.Len(t, listedAdmin, 1)
	assert.Equal(t, archived, listedAdmin[0])

	var dbChecks int
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM promo_checks`).Scan(&dbChecks))
	assert.Equal(t, 2, dbChecks)

	// All mutations and new checks are rejected with ErrMerchantArchived.
	withSavepoint(t, db, func(tx pgx.Tx) {
		_, enqueueErr := NewCatalog(tx).EnqueuePromoCheck(db.ctx, promo1)
		require.ErrorIs(t, enqueueErr, catalog.ErrMerchantArchived)
	})
	_, err = db.store.SetMerchantVisibility(db.ctx, merchant, true)
	require.ErrorIs(t, err, catalog.ErrMerchantArchived)
	_, err = db.store.SetMerchantVisibility(db.ctx, merchant, false)
	require.ErrorIs(t, err, catalog.ErrMerchantArchived)
	_, err = db.store.SetMerchantVerification(db.ctx, merchant, true)
	require.ErrorIs(t, err, catalog.ErrMerchantArchived)
	_, err = db.store.SetMerchantVerification(db.ctx, merchant, false)
	require.ErrorIs(t, err, catalog.ErrMerchantArchived)
	newName := "Renamed"
	require.ErrorIs(t, db.store.UpdateMerchant(db.ctx, merchant, catalog.MerchantPatch{Name: &newName}), catalog.ErrMerchantArchived)
	require.ErrorIs(t, db.store.HideMerchant(db.ctx, merchant), catalog.ErrMerchantArchived)

	// Repeat ArchiveMerchant is idempotent and preserves the original archived_at timestamp.
	archivedAgain, err := db.store.ArchiveMerchant(db.ctx, merchant)
	require.NoError(t, err)
	require.NotNil(t, archivedAgain.ArchivedAt)
	assert.True(t, archived.ArchivedAt.Equal(*archivedAgain.ArchivedAt), "archived_at changed from %s to %s", archived.ArchivedAt, archivedAgain.ArchivedAt)

	// Missing UUID returns ErrNotFound without orphan flags.
	var flagsBefore int
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM feature_flags`).Scan(&flagsBefore))
	_, err = db.store.ArchiveMerchant(db.ctx, uuid.Nil)
	require.ErrorIs(t, err, catalog.ErrNotFound)
	var flagsAfter int
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM feature_flags`).Scan(&flagsAfter))
	assert.Equal(t, flagsBefore, flagsAfter)
}

func TestAdminMerchantVerificationAndArchivePreserveCheckButton(t *testing.T) {
	db := openCatalogTest(t)

	noBtnMerchant := db.merchant(t, "No Button Row Shop")
	hiddenBtnMerchant := db.merchant(t, "Hidden Button Shop")
	shownBtnMerchant := db.merchant(t, "Shown Button Shop")

	hiddenBtnPromo := db.promo(t, hiddenBtnMerchant, "BTN-HIDE", "groceries", "published")
	shownBtnPromo := db.promo(t, shownBtnMerchant, "BTN-SHOW", "groceries", "published")
	db.exec(t, `
		INSERT INTO promo_checks (promo_code_id, method, status, result, started_at, finished_at)
		VALUES ($1, 'manual', 'applied', '{}', now() - interval '2 hours', now() - interval '1 hour'),
		       ($2, 'manual', 'applied', '{}', now() - interval '2 hours', now() - interval '1 hour')
	`, hiddenBtnPromo, shownBtnPromo)

	// Configure check_button=false at global, merchant, and promo_code scopes; shownBtnMerchant has check_button=true.
	db.flag(t, "global", nil, "check_button", false)
	db.flag(t, "merchant", &hiddenBtnMerchant, "check_button", false)
	db.flag(t, "promo_code", &hiddenBtnPromo, "check_button", false)
	db.flag(t, "merchant", &shownBtnMerchant, "check_button", true)

	checkButtonState := func(mID uuid.UUID) (exists, enabled bool) {
		t.Helper()
		err := db.tx.QueryRow(db.ctx, `
			SELECT enabled
			FROM feature_flags
			WHERE scope = 'merchant' AND scope_id = $1 AND flag = 'check_button'
		`, mID).Scan(&enabled)
		if errors.Is(err, pgx.ErrNoRows) {
			return false, false
		}
		require.NoError(t, err)
		return true, enabled
	}

	// 1. check_button=false at all scopes does not disable verification_enabled or block EnqueuePromoCheck.
	gotAdmin, err := db.store.GetAdminMerchant(db.ctx, hiddenBtnMerchant)
	require.NoError(t, err)
	assert.True(t, gotAdmin.VerificationEnabled)
	assert.True(t, gotAdmin.EffectiveVerificationEnabled)

	pubMerchant, err := db.store.GetMerchant(db.ctx, hiddenBtnMerchant)
	require.NoError(t, err)
	assert.True(t, pubMerchant.VerificationEnabled)

	pubPromo, err := db.store.GetPromoCode(db.ctx, hiddenBtnPromo)
	require.NoError(t, err)
	assert.True(t, pubPromo.VerificationEnabled)

	job, err := db.store.EnqueuePromoCheck(db.ctx, hiddenBtnPromo)
	require.NoError(t, err)
	assert.Equal(t, "queued", job.Status)

	// 2. Pausing and resuming merchant with no check_button row must NOT create one.
	_, err = db.store.SetMerchantVerification(db.ctx, noBtnMerchant, false)
	require.NoError(t, err)
	exists, _ := checkButtonState(noBtnMerchant)
	assert.False(t, exists, "pause must not create check_button flag")

	_, err = db.store.SetMerchantVerification(db.ctx, noBtnMerchant, true)
	require.NoError(t, err)
	exists, _ = checkButtonState(noBtnMerchant)
	assert.False(t, exists, "resume must not create check_button flag")

	// 3. Pausing and resuming merchant with existing check_button=false must keep check_button=false untouched.
	paused, err := db.store.SetMerchantVerification(db.ctx, hiddenBtnMerchant, false)
	require.NoError(t, err)
	assert.False(t, paused.VerificationEnabled)
	assert.False(t, paused.EffectiveVerificationEnabled)
	exists, enabled := checkButtonState(hiddenBtnMerchant)
	assert.True(t, exists)
	assert.False(t, enabled, "pause must keep existing check_button=false")

	withSavepoint(t, db, func(tx pgx.Tx) {
		_, enqueueErr := NewCatalog(tx).EnqueuePromoCheck(db.ctx, hiddenBtnPromo)
		require.ErrorIs(t, enqueueErr, catalog.ErrVerificationDisabled)
	})

	resumed, err := db.store.SetMerchantVerification(db.ctx, hiddenBtnMerchant, true)
	require.NoError(t, err)
	assert.True(t, resumed.VerificationEnabled)
	assert.True(t, resumed.EffectiveVerificationEnabled)
	exists, enabled = checkButtonState(hiddenBtnMerchant)
	assert.True(t, exists)
	assert.False(t, enabled, "resume must not overwrite existing check_button=false")

	resumedJob, err := db.store.EnqueuePromoCheck(db.ctx, hiddenBtnPromo)
	require.NoError(t, err)
	assert.Equal(t, "queued", resumedJob.Status)

	// 4. ArchiveMerchant preserves existing check_button (false, true, or absent) while disabling visible+auto_check
	//    and blocking all new api and manual checks without losing history.
	archivedHiddenBtn, err := db.store.ArchiveMerchant(db.ctx, hiddenBtnMerchant)
	require.NoError(t, err)
	assert.Equal(t, catalog.VisibilityArchived, archivedHiddenBtn.VisibilityStatus)
	assert.False(t, archivedHiddenBtn.Visible)
	assert.False(t, archivedHiddenBtn.VerificationEnabled)
	assert.Equal(t, int64(3), archivedHiddenBtn.PromoCheckCount)
	exists, enabled = checkButtonState(hiddenBtnMerchant)
	assert.True(t, exists)
	assert.False(t, enabled, "archive must preserve existing check_button=false")

	archivedShownBtn, err := db.store.ArchiveMerchant(db.ctx, shownBtnMerchant)
	require.NoError(t, err)
	assert.Equal(t, catalog.VisibilityArchived, archivedShownBtn.VisibilityStatus)
	assert.False(t, archivedShownBtn.Visible)
	assert.False(t, archivedShownBtn.VerificationEnabled)
	assert.Equal(t, int64(1), archivedShownBtn.PromoCheckCount)
	exists, enabled = checkButtonState(shownBtnMerchant)
	assert.True(t, exists)
	assert.True(t, enabled, "archive must preserve existing check_button=true")

	_, err = db.store.ArchiveMerchant(db.ctx, noBtnMerchant)
	require.NoError(t, err)
	exists, _ = checkButtonState(noBtnMerchant)
	assert.False(t, exists, "archive must not create missing check_button flag")

	for _, archivedID := range []uuid.UUID{hiddenBtnMerchant, shownBtnMerchant} {
		var visibleFlag, autoCheckFlag bool
		require.NoError(t, db.tx.QueryRow(db.ctx, `
			SELECT enabled FROM feature_flags WHERE scope = 'merchant' AND scope_id = $1 AND flag = 'visible'
		`, archivedID).Scan(&visibleFlag))
		require.NoError(t, db.tx.QueryRow(db.ctx, `
			SELECT enabled FROM feature_flags WHERE scope = 'merchant' AND scope_id = $1 AND flag = 'auto_check'
		`, archivedID).Scan(&autoCheckFlag))
		assert.False(t, visibleFlag)
		assert.False(t, autoCheckFlag)
	}

	for _, promoID := range []uuid.UUID{hiddenBtnPromo, shownBtnPromo} {
		withSavepoint(t, db, func(tx pgx.Tx) {
			_, enqueueErr := NewCatalog(tx).EnqueuePromoCheck(db.ctx, promoID)
			require.ErrorIs(t, enqueueErr, catalog.ErrMerchantArchived)
		})
		withSavepoint(t, db, func(tx pgx.Tx) {
			_, manualErr := tx.Exec(db.ctx, `
				INSERT INTO promo_checks (promo_code_id, method, status, result, started_at, finished_at)
				VALUES ($1, 'manual', 'applied', '{}', now(), now())
			`, promoID)
			assertPgConstraint(t, manualErr, "23514", "promo_checks_merchant_archived")
		})
	}
}

func TestGetUserByAuthSubjectQuery(t *testing.T) {
	db := openCatalogTest(t)

	var adminID, editorID uuid.UUID
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		INSERT INTO users (auth_subject, role) VALUES ('sub-admin', 'admin') RETURNING id
	`).Scan(&adminID))
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		INSERT INTO users (auth_subject, role) VALUES ('sub-editor', 'editor') RETURNING id
	`).Scan(&editorID))

	adminUser, err := db.store.queries.GetUserByAuthSubject(db.ctx, "sub-admin")
	require.NoError(t, err)
	assert.Equal(t, adminID, adminUser.ID)
	assert.Equal(t, "sub-admin", adminUser.AuthSubject)
	assert.Equal(t, "admin", adminUser.Role)

	editorUser, err := db.store.queries.GetUserByAuthSubject(db.ctx, "sub-editor")
	require.NoError(t, err)
	assert.Equal(t, editorID, editorUser.ID)
	assert.Equal(t, "editor", editorUser.Role)

	_, err = db.store.queries.GetUserByAuthSubject(db.ctx, "sub-missing")
	require.ErrorIs(t, err, pgx.ErrNoRows)

	// Updating role in DB takes effect immediately on the next read.
	db.exec(t, `UPDATE users SET role = 'admin' WHERE id = $1`, editorID)
	promoted, err := db.store.queries.GetUserByAuthSubject(db.ctx, "sub-editor")
	require.NoError(t, err)
	assert.Equal(t, "admin", promoted.Role)
}

func TestAdminMerchantLockSerializationWithPool(t *testing.T) {
	pool := openIsolatedAdminPool(t)
	store := NewCatalog(pool)

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	seedMerchantPromo := func(name string) (uuid.UUID, uuid.UUID) {
		t.Helper()
		var merchantID, promoID uuid.UUID
		require.NoError(t, pool.QueryRow(ctx, `
			INSERT INTO merchants (name, site_url) VALUES ($1, $2) RETURNING id
		`, name, shopURL).Scan(&merchantID))
		require.NoError(t, pool.QueryRow(ctx, `
			INSERT INTO promo_codes (merchant_id, code, category, publication_status, benefit_kind)
			VALUES ($1, 'CONC', 'groceries', 'published', 'free_shipping') RETURNING id
		`, merchantID).Scan(&promoID))
		return merchantID, promoID
	}

	t.Run("FOR UPDATE archive serializes concurrent EnqueuePromoCheck via FOR KEY SHARE", func(t *testing.T) {
		merchantID, promoID := seedMerchantPromo("Lock Archive Shop")

		tx, err := pool.Begin(ctx)
		require.NoError(t, err)
		defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

		var lockedID uuid.UUID
		require.NoError(t, tx.QueryRow(ctx, `SELECT id FROM merchants WHERE id = $1 FOR UPDATE`, merchantID).Scan(&lockedID))

		done := make(chan error, 1)
		go func() {
			_, enqueueErr := store.EnqueuePromoCheck(ctx, promoID)
			done <- enqueueErr
		}()

		// Trigger's FOR KEY SHARE must wait until the FOR UPDATE transaction commits.
		select {
		case earlyErr := <-done:
			t.Fatalf("EnqueuePromoCheck returned before FOR UPDATE commit: %v", earlyErr)
		case <-time.After(120 * time.Millisecond):
		}

		_, err = tx.Exec(ctx, `UPDATE merchants SET archived_at = clock_timestamp() WHERE id = $1`, merchantID)
		require.NoError(t, err)
		_, err = tx.Exec(ctx, `
			INSERT INTO feature_flags (scope, scope_id, flag, enabled)
			VALUES ('merchant', $1, 'visible', false),
			       ('merchant', $1, 'auto_check', false)
			ON CONFLICT (scope, scope_id, flag) DO UPDATE SET enabled = EXCLUDED.enabled
		`, merchantID)
		require.NoError(t, err)
		require.NoError(t, tx.Commit(ctx))

		select {
		case enqueueErr := <-done:
			require.ErrorIs(t, enqueueErr, catalog.ErrMerchantArchived)
		case <-time.After(5 * time.Second):
			t.Fatal("EnqueuePromoCheck did not unblock after FOR UPDATE commit")
		}

		var count int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM promo_checks WHERE promo_code_id = $1`, promoID).Scan(&count))
		assert.Zero(t, count)
	})

	t.Run("FOR UPDATE verification pause serializes concurrent EnqueuePromoCheck via FOR KEY SHARE", func(t *testing.T) {
		merchantID, promoID := seedMerchantPromo("Lock Pause Shop")

		tx, err := pool.Begin(ctx)
		require.NoError(t, err)
		defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

		var lockedID uuid.UUID
		require.NoError(t, tx.QueryRow(ctx, `SELECT id FROM merchants WHERE id = $1 FOR UPDATE`, merchantID).Scan(&lockedID))

		done := make(chan error, 1)
		go func() {
			_, enqueueErr := store.EnqueuePromoCheck(ctx, promoID)
			done <- enqueueErr
		}()

		select {
		case earlyErr := <-done:
			t.Fatalf("EnqueuePromoCheck returned before FOR UPDATE commit: %v", earlyErr)
		case <-time.After(120 * time.Millisecond):
		}

		_, err = tx.Exec(ctx, `
			INSERT INTO feature_flags (scope, scope_id, flag, enabled)
			VALUES ('merchant', $1, 'auto_check', false)
			ON CONFLICT (scope, scope_id, flag) DO UPDATE SET enabled = EXCLUDED.enabled
		`, merchantID)
		require.NoError(t, err)
		require.NoError(t, tx.Commit(ctx))

		select {
		case enqueueErr := <-done:
			require.ErrorIs(t, enqueueErr, catalog.ErrVerificationDisabled)
		case <-time.After(5 * time.Second):
			t.Fatal("EnqueuePromoCheck did not unblock after FOR UPDATE commit")
		}

		var count int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM promo_checks WHERE promo_code_id = $1`, promoID).Scan(&count))
		assert.Zero(t, count)
	})

	t.Run("parallel SetMerchantVerification and ArchiveMerchant race cleanly against EnqueuePromoCheck", func(t *testing.T) {
		merchantID, promoID := seedMerchantPromo("Concurrent Stress Shop")

		start := make(chan struct{})
		const workers = 4
		errs := make(chan error, workers+2)
		var wg sync.WaitGroup

		for range workers {
			wg.Go(func() {
				<-start
				_, enqueueErr := store.EnqueuePromoCheck(ctx, promoID)
				if enqueueErr != nil && !errors.Is(enqueueErr, catalog.ErrVerificationDisabled) && !errors.Is(enqueueErr, catalog.ErrMerchantArchived) {
					errs <- enqueueErr
				}
			})
		}

		wg.Go(func() {
			<-start
			_, pauseErr := store.SetMerchantVerification(ctx, merchantID, false)
			if pauseErr != nil && !errors.Is(pauseErr, catalog.ErrMerchantArchived) {
				errs <- pauseErr
			}
		})

		wg.Go(func() {
			<-start
			_, archiveErr := store.ArchiveMerchant(ctx, merchantID)
			if archiveErr != nil {
				errs <- archiveErr
			}
		})

		close(start)
		wg.Wait()
		close(errs)

		for err := range errs {
			t.Fatalf("unexpected concurrent error: %v", err)
		}

		// After ArchiveMerchant completes, every subsequent enqueue is rejected.
		_, err := store.EnqueuePromoCheck(ctx, promoID)
		require.ErrorIs(t, err, catalog.ErrMerchantArchived)
	})
}

func openIsolatedAdminPool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	dsn := os.Getenv("PROMOCODE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set PROMOCODE_TEST_DATABASE_URL to test concurrent PostgreSQL locking")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal("invalid PROMOCODE_TEST_DATABASE_URL")
	}
	cfg.ConnConfig.ConnectTimeout = 5 * time.Second
	cfg.MaxConns = 8

	var suffix [8]byte
	if _, err = rand.Read(suffix[:]); err != nil {
		t.Fatal(err)
	}
	schema := "test_admin_concurrent_" + hex.EncodeToString(suffix[:])
	ident := pgx.Identifier{schema}.Sanitize()

	control := stdlib.OpenDB(*cfg.ConnConfig)
	t.Cleanup(func() { _ = control.Close() })
	if _, err = control.ExecContext(t.Context(), "CREATE SCHEMA "+ident); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, dropErr := control.ExecContext(cleanupCtx, "DROP SCHEMA "+ident+" CASCADE"); dropErr != nil {
			t.Errorf("drop isolated test schema: %v", dropErr)
		}
	})

	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	migrateDB := stdlib.OpenDB(*cfg.ConnConfig)
	migrateDB.SetMaxOpenConns(2)
	t.Cleanup(func() { _ = migrateDB.Close() })

	provider, err := database.NewMigrator(migrateDB, "../../../migrations", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = provider.Up(t.Context()); err != nil {
		t.Fatal(err)
	}

	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func adminMerchantIDs(items []catalog.AdminMerchant) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(items))
	for i := range items {
		ids = append(ids, items[i].ID)
	}
	return ids
}
