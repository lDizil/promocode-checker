package postgres

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
)

func TestSeedBaseMerchantsIdempotentAndPreservesAdminEditsPostgres(t *testing.T) {
	db := openCatalogTest(t)

	// 1. Fresh DB inserts all 8 priority BR-811 merchants with canonical slugs.
	first, err := db.store.SeedBaseMerchants(db.ctx)
	require.NoError(t, err)
	assert.Equal(t, 8, first.Total)
	assert.Equal(t, 8, first.Inserted)
	assert.Equal(t, 0, first.Existing)

	var totalMerchants int
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM merchants`).Scan(&totalMerchants))
	assert.Equal(t, 8, totalMerchants)

	for _, bm := range BaseMerchants() {
		var gotSlug *string
		require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT slug FROM merchants WHERE id = $1`, bm.ID).Scan(&gotSlug))
		require.NotNil(t, gotSlug, "seeded merchant %q must have slug", bm.Name)
		assert.Equal(t, bm.Slug, *gotSlug)
	}

	// Manually edited slug must NOT be overwritten on subsequent seed runs.
	customSlugID := BaseMerchants()[2].ID
	db.exec(t, `UPDATE merchants SET slug = 'custom-vkusvill' WHERE id = $1`, customSlugID)

	// 2. Second run is strictly a no-op.
	second, err := db.store.SeedBaseMerchants(db.ctx)
	require.NoError(t, err)
	assert.Equal(t, 8, second.Total)
	assert.Equal(t, 0, second.Inserted)
	assert.Equal(t, 8, second.Existing)

	// 3. Admin edits (name, site_url, description, visibility, auto_check, archive) are preserved across re-seeds.
	lavkaID := BaseMerchants()[0].ID
	kuperID := BaseMerchants()[1].ID

	customName := "Яндекс.Лавка (Редакция)"
	customURL := "https://custom-lavka.example"
	customDesc := "Отредактированное описание"
	err = db.store.UpdateMerchant(db.ctx, lavkaID, catalog.MerchantPatch{
		Name:        &customName,
		SiteURL:     &customURL,
		Description: catalog.Change[*string]{Set: true, Value: &customDesc},
	})
	require.NoError(t, err)
	_, err = db.store.SetMerchantVisibility(db.ctx, lavkaID, false)
	require.NoError(t, err)
	_, err = db.store.SetMerchantVerification(db.ctx, lavkaID, false)
	require.NoError(t, err)
	_, err = db.store.ArchiveMerchant(db.ctx, kuperID)
	require.NoError(t, err)

	third, err := db.store.SeedBaseMerchants(db.ctx)
	require.NoError(t, err)
	assert.Equal(t, 0, third.Inserted)
	assert.Equal(t, 8, third.Existing)

	lavkaAdmin, err := db.store.GetAdminMerchant(db.ctx, lavkaID)
	require.NoError(t, err)
	assert.Equal(t, customName, lavkaAdmin.Name)
	assert.Equal(t, customURL, lavkaAdmin.SiteURL)
	require.NotNil(t, lavkaAdmin.Description)
	assert.Equal(t, customDesc, *lavkaAdmin.Description)
	assert.False(t, lavkaAdmin.Visible)
	assert.False(t, lavkaAdmin.VerificationEnabled)

	kuperAdmin, err := db.store.GetAdminMerchant(db.ctx, kuperID)
	require.NoError(t, err)
	assert.NotNil(t, kuperAdmin.ArchivedAt)
	assert.False(t, kuperAdmin.Visible)
	assert.False(t, kuperAdmin.VerificationEnabled)

	var preservedSlug *string
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT slug FROM merchants WHERE id = $1`, customSlugID).Scan(&preservedSlug))
	require.NotNil(t, preservedSlug)
	assert.Equal(t, "custom-vkusvill", *preservedSlug)
}

func TestSeedBaseMerchantsDeduplicatesExistingManualAndDemoCatalogPostgres(t *testing.T) {
	db := openCatalogTest(t)

	// Pre-existing manually created merchants (random UUIDs) matching normalized name ("ё"->"е") or normalized host ("www.").
	manualPyatID := db.merchantWithMeta(t, "Пятерочка", "food", false, "https://custom-pyaterochka.example")
	manualOzonID := db.merchantWithMeta(t, "Ozon Маркетплейс", "marketplaces", false, "https://www.ozon.ru/promo")
	require.NotEqual(t, uuid.Nil, manualPyatID)
	require.NotEqual(t, uuid.Nil, manualOzonID)

	res, err := db.store.SeedBaseMerchants(db.ctx)
	require.NoError(t, err)
	assert.Equal(t, 8, res.Total)
	assert.Equal(t, 6, res.Inserted)
	assert.Equal(t, 2, res.Existing)

	var totalMerchants int
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM merchants`).Scan(&totalMerchants))
	assert.Equal(t, 8, totalMerchants)

	// Pre-existing merchants without slug receive canonical slugs via backfill without duplicating rows.
	var pyatSlug, ozonSlug *string
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT slug FROM merchants WHERE id = $1`, manualPyatID).Scan(&pyatSlug))
	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT slug FROM merchants WHERE id = $1`, manualOzonID).Scan(&ozonSlug))
	require.NotNil(t, pyatSlug)
	assert.Equal(t, "pyaterochka", *pyatSlug)
	require.NotNil(t, ozonSlug)
	assert.Equal(t, "ozon", *ozonSlug)

	// Applying demo_catalog.sql alongside base merchants has zero conflicts in either order.
	demoSQL, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "demo_catalog.sql"))
	require.NoError(t, err)
	body := strings.TrimSpace(string(demoSQL))
	body = strings.TrimPrefix(body, "BEGIN;")
	body = strings.TrimSuffix(body, "COMMIT;")
	_, err = db.tx.Exec(db.ctx, body)
	require.NoError(t, err)

	resAfterDemo, err := db.store.SeedBaseMerchants(db.ctx)
	require.NoError(t, err)
	assert.Equal(t, 0, resAfterDemo.Inserted)
	assert.Equal(t, 8, resAfterDemo.Existing)

	require.NoError(t, db.tx.QueryRow(db.ctx, `SELECT count(*) FROM merchants`).Scan(&totalMerchants))
	assert.Equal(t, 13, totalMerchants) // 8 priority real merchants + 5 demo merchants
}

func TestSeedBaseMerchantsConcurrencyPostgres(t *testing.T) {
	pool := openIsolatedAdminPool(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	store := NewCatalog(pool)
	start := make(chan struct{})
	var wg sync.WaitGroup
	results := make(chan SeedBaseMerchantsResult, 4)
	errs := make(chan error, 4)

	for range 4 {
		wg.Go(func() {
			<-start
			res, err := store.SeedBaseMerchants(ctx)
			if err != nil {
				errs <- err
				return
			}
			results <- res
		})
	}
	close(start)
	wg.Wait()
	close(results)
	close(errs)

	for err := range errs {
		require.NoError(t, err)
	}
	totalInserted := 0
	for res := range results {
		totalInserted += res.Inserted
	}
	assert.Equal(t, 8, totalInserted)

	var count int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM merchants`).Scan(&count))
	assert.Equal(t, 8, count)
}
