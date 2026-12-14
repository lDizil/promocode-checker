package postgres

import (
	"bytes"
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
)

const shopURL = "https://shop.example"

func TestCatalogMerchants(t *testing.T) {
	db := openCatalogTest(t)
	first := db.merchant(t, "Alpha")
	second := db.merchant(t, "Alpha")
	last := db.merchant(t, "Zulu")
	hidden := db.merchant(t, "Aardvark")
	db.flag(t, "merchant", &hidden, "visible", false)
	db.exec(t, `UPDATE merchants SET description = 'Delivery and pickup' WHERE id = $1`, first)

	want := []uuid.UUID{first, second}
	slices.SortFunc(want, compareUUID)

	merchants, err := db.store.ListMerchants(db.ctx, catalog.Page{Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(merchants) != 2 || merchants[0].ID != want[0] || merchants[1].ID != want[1] {
		t.Fatalf("first page = %+v, want IDs %v", merchants, want)
	}

	merchants, err = db.store.ListMerchants(db.ctx, catalog.Page{Limit: 2, Offset: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(merchants) != 1 || merchants[0].ID != last {
		t.Fatalf("second page = %+v, want only %s", merchants, last)
	}

	merchant, err := db.store.GetMerchant(db.ctx, first)
	if err != nil {
		t.Fatal(err)
	}
	if merchant.ID != first || merchant.Name != "Alpha" || merchant.SiteURL != shopURL ||
		merchant.Description == nil || *merchant.Description != "Delivery and pickup" ||
		!merchant.VerificationEnabled {
		t.Fatalf("unexpected merchant: %+v", merchant)
	}

	if _, err := db.store.GetMerchant(db.ctx, hidden); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("hidden merchant: got %v, want ErrNotFound", err)
	}
}

func TestCatalogPromoVisibility(t *testing.T) {
	db := openCatalogTest(t)
	public := db.merchant(t, "Open shop")
	hidden := db.merchant(t, "Hidden shop")

	details := db.promo(t, public, "A-TARGET", "groceries", "published")
	noDates := db.promo(t, public, "B-NO-DATES", "groceries", "published")
	onlyEnd := db.promo(t, public, "C-ONLY-END", "groceries", "published")
	onlyStart := db.promo(t, public, "D-ONLY-START", "groceries", "published")
	pending := db.promo(t, public, "PENDING", "groceries", "pending")
	checkOnly := db.promo(t, public, "CHECK-ONLY", "groceries", "check_only")
	rejected := db.promo(t, public, "REJECTED", "groceries", "rejected")
	expired := db.promo(t, public, "EXPIRED", "groceries", "published")
	notStarted := db.promo(t, public, "FUTURE", "groceries", "published")
	hiddenPromo := db.promo(t, public, "HIDDEN-PROMO", "groceries", "published")
	hiddenMerchantPromo := db.promo(t, hidden, "HIDDEN-SHOP", "groceries", "published")

	var pendingWithoutMerchant uuid.UUID
	if err := db.tx.QueryRow(db.ctx, `
		INSERT INTO promo_codes (code, submitted_merchant_name)
		VALUES ('PENDING-WITHOUT-MERCHANT', 'Unknown shop') RETURNING id
	`).Scan(&pendingWithoutMerchant); err != nil {
		t.Fatalf("insert pending promo code without a merchant: %v", err)
	}

	db.exec(t, `
        UPDATE promo_codes
        SET benefit_kind = 'fixed', benefit_value = 125.50, currency = 'RUB',
            valid_from = now() - interval '1 day', valid_until = now() + interval '1 day',
            customer_type = 'new', platform = 'web', min_order_minor = 120000, min_order_currency = 'RUB',
            include_products = ARRAY['coffee'], exclude_products = ARRAY['sale'],
            target_url = 'https://shop.example/offer', source_url = 'https://offers.example/code'
        WHERE id = $1`, details)
	db.exec(t, `UPDATE promo_codes SET valid_until = now() + interval '1 day' WHERE id = $1`, onlyEnd)
	db.exec(t, `UPDATE promo_codes SET valid_from = now() - interval '1 day' WHERE id = $1`, onlyStart)
	db.exec(t, `UPDATE promo_codes SET valid_until = now() - interval '1 day' WHERE id = $1`, expired)
	db.exec(t, `UPDATE promo_codes SET valid_from = now() + interval '1 day' WHERE id = $1`, notStarted)
	db.flag(t, "merchant", &hidden, "visible", false)
	db.flag(t, "promo_code", &hiddenMerchantPromo, "visible", true)
	db.flag(t, "promo_code", &hiddenPromo, "visible", false)
	db.flag(t, "global", nil, "check_button", false)
	db.flag(t, "merchant", &public, "auto_check", false)
	db.flag(t, "promo_code", &details, "check_button", false)

	codes := db.promos(t, catalog.PromoFilter{Page: catalog.Page{Limit: 20}}, details, noDates, onlyEnd, onlyStart)
	code := codes[0]
	if code.MerchantID != public || code.Code != "A-TARGET" || code.Category != "groceries" ||
		code.ApplyURL != "https://shop.example/offer" ||
		code.SourceURL == nil || *code.SourceURL != "https://offers.example/code" ||
		code.ValidFrom == nil || code.ValidUntil == nil ||
		code.VerificationEnabled {
		t.Fatalf("unexpected promo details: %+v", code)
	}
	if code.Benefit.Kind != "fixed" || code.Benefit.Value == nil || *code.Benefit.Value != "125.50" ||
		code.Benefit.Currency == nil || *code.Benefit.Currency != "RUB" {
		t.Fatalf("unexpected benefit: %+v", code.Benefit)
	}
	if c := code.Conditions; c.CustomerType != "new" || c.Platform != "web" ||
		c.MinOrderMinor == nil || *c.MinOrderMinor != 120000 ||
		c.MinOrderCurrency == nil || *c.MinOrderCurrency != "RUB" ||
		!slices.Equal(c.IncludeProducts, []string{"coffee"}) || !slices.Equal(c.ExcludeProducts, []string{"sale"}) {
		t.Fatalf("unexpected conditions: %+v", c)
	}

	found, err := db.store.GetPromoCode(db.ctx, noDates)
	if err != nil {
		t.Fatal(err)
	}
	if found.ID != noDates || found.ApplyURL != shopURL || found.ValidFrom != nil || found.ValidUntil != nil || found.VerificationEnabled {
		t.Fatalf("unexpected promo without dates or target URL: %+v", found)
	}

	for _, id := range []uuid.UUID{pending, checkOnly, rejected, expired, notStarted, hiddenPromo, hiddenMerchantPromo, pendingWithoutMerchant, uuid.Nil} {
		if _, err := db.store.GetPromoCode(db.ctx, id); !errors.Is(err, catalog.ErrNotFound) {
			t.Errorf("non-public promo %s: got %v, want ErrNotFound", id, err)
		}
	}
}

func TestCatalogVerificationEnabledIgnoresCheckButton(t *testing.T) {
	db := openCatalogTest(t)
	merchant := db.merchant(t, "Button Shop")
	first := db.promo(t, merchant, "BTN1", "groceries", "published")
	second := db.promo(t, merchant, "BTN2", "groceries", "published")

	// check_button=false at every scope controls UI button display only and does not disable verification_enabled.
	db.flag(t, "global", nil, "check_button", false)
	db.flag(t, "merchant", &merchant, "check_button", false)
	db.flag(t, "promo_code", &first, "check_button", false)

	gotMerchant, err := db.store.GetMerchant(db.ctx, merchant)
	if err != nil || !gotMerchant.VerificationEnabled {
		t.Fatalf("merchant verification_enabled with check_button=false: %+v, err=%v", gotMerchant, err)
	}
	gotPromos := db.promos(t, catalog.PromoFilter{Page: catalog.Page{Limit: 10}}, first, second)
	if !gotPromos[0].VerificationEnabled || !gotPromos[1].VerificationEnabled {
		t.Fatalf("promo verification_enabled with check_button=false: %+v", gotPromos)
	}

	// promo_code auto_check=false disables only that promo code.
	db.flag(t, "promo_code", &first, "auto_check", false)
	gotFirst, err := db.store.GetPromoCode(db.ctx, first)
	if err != nil || gotFirst.VerificationEnabled {
		t.Fatalf("promo with promo_code auto_check=false: %+v, err=%v", gotFirst, err)
	}
	gotSecond, err := db.store.GetPromoCode(db.ctx, second)
	if err != nil || !gotSecond.VerificationEnabled {
		t.Fatalf("sibling promo should remain verification_enabled=true: %+v, err=%v", gotSecond, err)
	}

	// merchant auto_check=false disables merchant and all its promo codes.
	db.flag(t, "merchant", &merchant, "auto_check", false)
	gotMerchant, err = db.store.GetMerchant(db.ctx, merchant)
	if err != nil || gotMerchant.VerificationEnabled {
		t.Fatalf("merchant with merchant auto_check=false: %+v, err=%v", gotMerchant, err)
	}
	gotSecond, err = db.store.GetPromoCode(db.ctx, second)
	if err != nil || gotSecond.VerificationEnabled {
		t.Fatalf("promo with merchant auto_check=false: %+v, err=%v", gotSecond, err)
	}

	// global auto_check=false overrides local auto_check=true.
	db.exec(t, `UPDATE feature_flags SET enabled = true WHERE scope = 'merchant' AND scope_id = $1 AND flag = 'auto_check'`, merchant)
	db.flag(t, "global", nil, "auto_check", false)
	gotMerchant, err = db.store.GetMerchant(db.ctx, merchant)
	if err != nil || gotMerchant.VerificationEnabled {
		t.Fatalf("merchant with global auto_check=false: %+v, err=%v", gotMerchant, err)
	}
}

func TestCatalogGlobalVisibility(t *testing.T) {
	db := openCatalogTest(t)
	merchant := db.merchant(t, "Alpha")
	code := db.promo(t, merchant, "WELCOME", "groceries", "published")
	db.flag(t, "merchant", &merchant, "visible", true)
	db.flag(t, "promo_code", &code, "visible", true)
	db.flag(t, "global", nil, "visible", false)

	merchants, err := db.store.ListMerchants(db.ctx, catalog.Page{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(merchants) != 0 {
		t.Fatalf("got merchants while globally hidden: %+v", merchants)
	}

	db.promos(t, catalog.PromoFilter{Page: catalog.Page{Limit: 10}})
	if _, err := db.store.GetMerchant(db.ctx, merchant); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("globally hidden merchant: got %v, want ErrNotFound", err)
	}
	if _, err := db.store.GetPromoCode(db.ctx, code); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("globally hidden promo: got %v, want ErrNotFound", err)
	}
}

func TestCatalogPromoFiltersAndPagination(t *testing.T) {
	db := openCatalogTest(t)
	firstMerchant := db.merchant(t, "Alpha Farmer's Market")
	secondMerchant := db.merchant(t, "Zulu Market")
	first := db.promo(t, firstMerchant, "A-OFFER%_", "groceries", "published")
	second := db.promo(t, firstMerchant, "A-OFFER%_", "groceries", "published")
	third := db.promo(t, firstMerchant, "Z-OFFERXY", "delivery", "published")
	fourth := db.promo(t, secondMerchant, "SAVE", "groceries", "published")

	ties := []uuid.UUID{first, second}
	slices.SortFunc(ties, compareUUID)
	page := catalog.Page{Limit: 10}
	db.promos(t, catalog.PromoFilter{Page: catalog.Page{Limit: 1}}, ties[0])
	db.promos(t, catalog.PromoFilter{Page: catalog.Page{Limit: 2, Offset: 1}}, ties[1], third)
	db.promos(t, catalog.PromoFilter{Page: catalog.Page{Limit: 2, Offset: 3}}, fourth)
	db.promos(t, catalog.PromoFilter{Page: page, MerchantID: &secondMerchant}, fourth)
	db.promos(t, catalog.PromoFilter{Page: page, MerchantID: &uuid.Nil})
	db.promos(t, catalog.PromoFilter{Page: page, Category: "delivery"}, third)
	db.promos(t, catalog.PromoFilter{Page: page, Query: "offer%_"}, ties...)
	db.promos(t, catalog.PromoFilter{Page: page, Query: "FARMER'S"}, ties[0], ties[1], third)
	db.promos(t, catalog.PromoFilter{Page: page, MerchantID: &firstMerchant, Category: "groceries", Query: "market"}, ties...)
	db.promos(t, catalog.PromoFilter{Page: page, MerchantID: &secondMerchant, Category: "groceries", Query: "%_"})
}

func TestCatalogLatestCheck(t *testing.T) {
	db := openCatalogTest(t)
	merchant := db.merchant(t, "Alpha")
	recent := db.promo(t, merchant, "RECENT", "groceries", "published")
	stale := db.promo(t, merchant, "STALE", "groceries", "published")
	unknown := db.promo(t, merchant, "UNKNOWN-CONTEXT", "groceries", "published")
	db.exec(t, `UPDATE promo_codes SET terms_updated_at = now() - interval '2 hours'`)
	db.exec(t, `
        INSERT INTO promo_checks (promo_code_id, method, status, result, started_at, finished_at)
        VALUES
            ($1, 'api', 'inconclusive', '{}',
             now() - interval '110 minutes', now() - interval '95 minutes'),
            ($1, 'manual', 'applied',
             '{"context":{"customer_type":"new","platform":"web","order":"private-test-order"},"payload":"private-test-payload"}',
             now() - interval '90 minutes', now() - interval '60 minutes'),
            ($1, 'manual', 'rejected', '{}',
             now() - interval '150 minutes', now() - interval '20 minutes'),
            ($1, 'api', 'running', NULL, now() - interval '10 minutes', NULL),
            ($1, 'api', 'rejected', '{}',
             now() - interval '20 minutes', now() - interval '5 minutes'),
            ($1, 'manual', 'rejected', '{}',
             now() - interval '20 minutes', 'infinity'),
            ($2, 'manual', 'applied', '{}',
             now() - interval '150 minutes', now() - interval '30 minutes'),
            ($2, 'manual', 'inconclusive', '{}', NULL, now() - interval '15 minutes'),
            ($3, 'manual', 'applied',
             '{"context":{"customer_type":"private-test-customer","platform":{"region":"private-test-region"}}}',
             now() - interval '20 minutes', now() - interval '10 minutes')`, recent, stale, unknown)

	codes := db.promos(t, catalog.PromoFilter{Page: catalog.Page{Limit: 10}}, recent, stale, unknown)
	got := codes[0].Verification
	if got == nil || got.Method != "manual" || got.Status != "applied" ||
		got.Context.CustomerType == nil || *got.Context.CustomerType != "new" ||
		got.Context.Platform == nil || *got.Context.Platform != "web" {
		t.Fatalf("unexpected latest check: %+v", got)
	}
	var wantFinishedAt time.Time
	if err := db.tx.QueryRow(db.ctx, `SELECT now() - interval '60 minutes'`).Scan(&wantFinishedAt); err != nil {
		t.Fatal(err)
	}
	if !got.FinishedAt.Equal(wantFinishedAt) {
		t.Errorf("finished_at = %s, want %s", got.FinishedAt, wantFinishedAt)
	}
	if codes[1].Verification != nil {
		t.Errorf("got latest check without a known start on current terms: %+v", codes[1].Verification)
	}
	got = codes[2].Verification
	if got == nil || got.Status != "applied" || got.Context.CustomerType != nil || got.Context.Platform != nil {
		t.Errorf("unexpected result with unknown context: %+v", got)
	}
}

func TestCatalogShowsLatestAttemptWithoutReplacingPriorSuccess(t *testing.T) {
	db := openCatalogTest(t)
	merchant := db.merchant(t, "Alpha")
	id := db.promo(t, merchant, "WELCOME", "groceries", "published")
	db.exec(t, `
		UPDATE promo_codes SET terms_updated_at = now() - interval '1 hour' WHERE id = $1`, id)
	db.exec(t, `
		INSERT INTO promo_checks (promo_code_id, method, status, result, started_at, finished_at)
		VALUES
			($1, 'manual', 'applied', '{}',
			 now() - interval '25 minutes', now() - interval '20 minutes'),
			($1, 'manual', 'inconclusive', '{"reason_code":"timeout"}',
			 now() - interval '15 minutes', now() - interval '10 minutes'),
			($1, 'api', 'inconclusive', '{"reason_code":"shop_unavailable"}',
			 now() - interval '5 minutes', now())`, id)

	code, err := db.store.GetPromoCode(db.ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if check := code.Verification; check == nil || check.Method != "manual" || check.Status != "inconclusive" {
		t.Fatalf("latest_check = %+v, want the latest manual attempt", check)
	}

	var previousSuccess bool
	var reason string
	if err := db.tx.QueryRow(db.ctx, `
		SELECT EXISTS (
			SELECT 1 FROM promo_checks WHERE promo_code_id = $1 AND status = 'applied'
		), (SELECT result ->> 'reason_code' FROM promo_checks
		    WHERE promo_code_id = $1 AND method = 'manual' AND status = 'inconclusive')`, id).
		Scan(&previousSuccess, &reason); err != nil {
		t.Fatal(err)
	}
	if !previousSuccess || reason != "timeout" {
		t.Fatalf("history changed: applied=%v, reason=%q", previousSuccess, reason)
	}
}

func TestCatalogDropsUnrepresentableDates(t *testing.T) {
	db := openCatalogTest(t)
	merchant := db.merchant(t, "Alpha")
	unbounded := db.promo(t, merchant, "A-UNBOUNDED", "groceries", "published")
	future := db.promo(t, merchant, "Z-FUTURE", "groceries", "published")
	db.exec(t, `
		UPDATE promo_codes SET valid_from = '-infinity', valid_until = 'infinity' WHERE id = $1
	`, unbounded)
	db.exec(t, `UPDATE promo_codes SET valid_from = '0001-01-01 01:00:00+02', valid_until = '11000-01-01' WHERE id = $1`, future)

	for _, code := range db.promos(t, catalog.PromoFilter{Page: catalog.Page{Limit: 10}}, unbounded, future) {
		if code.ValidFrom != nil || code.ValidUntil != nil {
			t.Errorf("unrepresentable dates for %s: %v – %v", code.Code, code.ValidFrom, code.ValidUntil)
		}
	}
}

func TestCatalogDoesNotExposeUnsafeLinks(t *testing.T) {
	db := openCatalogTest(t)
	goodMerchant := db.merchant(t, "Alpha")
	badMerchant := db.merchant(t, "Broken")
	fallback := db.promo(t, goodMerchant, "FALLBACK", "groceries", "published")
	noLink := db.promo(t, badMerchant, "NO-LINK", "groceries", "published")

	db.exec(t, `UPDATE merchants SET site_url = 'https://user:pass@shop.example' WHERE id = $1`, badMerchant)
	db.exec(t, `
		UPDATE promo_codes SET target_url = 'https://user:pass@shop.example/offer', source_url = 'https://offers.example/%zz'
		WHERE id IN ($1, $2)
	`, fallback, noLink)

	merchants, err := db.store.ListMerchants(db.ctx, catalog.Page{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(merchants) != 2 || merchants[0].SiteURL != shopURL || merchants[1].SiteURL != "" {
		t.Fatalf("unexpected merchant links: %+v", merchants)
	}
	merchant, err := db.store.GetMerchant(db.ctx, badMerchant)
	if err != nil || merchant.SiteURL != "" {
		t.Fatalf("unsafe merchant detail link: %+v, %v", merchant, err)
	}

	got := db.promos(t, catalog.PromoFilter{Page: catalog.Page{Limit: 10}}, fallback, noLink)
	if got[0].ApplyURL != shopURL || got[0].SourceURL != nil || got[1].ApplyURL != "" || got[1].SourceURL != nil {
		t.Fatalf("unexpected promo links: %+v", got)
	}
	details, err := db.store.GetPromoCode(db.ctx, fallback)
	if err != nil || details.ApplyURL != shopURL || details.SourceURL != nil {
		t.Fatalf("unexpected promo detail links: %+v, %v", details, err)
	}
}

type catalogTestDB struct {
	ctx   context.Context //nolint:containedctx // test fixture shares one timeout context across helper methods
	tx    pgx.Tx
	store *CatalogStore
}

func openCatalogTest(t *testing.T) catalogTestDB {
	t.Helper()

	url := os.Getenv("PROMOCODE_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set PROMOCODE_TEST_DATABASE_URL to an empty, migrated PostgreSQL test database")
	}
	config, err := pgx.ParseConfig(url)
	if err != nil {
		t.Fatal("invalid PROMOCODE_TEST_DATABASE_URL")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)
	conn, err := pgx.ConnectConfig(ctx, config)
	if err != nil {
		t.Fatalf("connect to PostgreSQL test database: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if closeErr := conn.Close(cleanupCtx); closeErr != nil {
			t.Errorf("close test database connection: %v", closeErr)
		}
	})

	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatalf("begin test transaction: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := tx.Rollback(cleanupCtx); err != nil {
			t.Errorf("roll back test transaction: %v", err)
		}
	})

	var empty bool
	if err := tx.QueryRow(ctx, `
        SELECT NOT EXISTS (SELECT 1 FROM merchants)
           AND NOT EXISTS (SELECT 1 FROM promo_codes)
           AND NOT EXISTS (SELECT 1 FROM offer_history)
           AND NOT EXISTS (SELECT 1 FROM promo_checks)
           AND NOT EXISTS (SELECT 1 FROM feature_flags)
           AND NOT EXISTS (SELECT 1 FROM users)
           AND NOT EXISTS (SELECT 1 FROM guest_sessions)
           AND NOT EXISTS (SELECT 1 FROM ingest_sources)
           AND NOT EXISTS (SELECT 1 FROM ingest_source_changes)
           AND NOT EXISTS (SELECT 1 FROM promo_submissions)
           AND NOT EXISTS (SELECT 1 FROM promo_feedback)`).Scan(&empty); err != nil {
		t.Fatalf("expected a migrated PostgreSQL test database: %v", err)
	}
	if !empty {
		t.Fatal("PROMOCODE_TEST_DATABASE_URL must point to a dedicated empty test database")
	}
	return catalogTestDB{ctx: ctx, tx: tx, store: NewCatalog(tx)}
}

func (db catalogTestDB) merchant(t *testing.T, name string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := db.tx.QueryRow(db.ctx, `
        INSERT INTO merchants (name, site_url)
        VALUES ($1, $2) RETURNING id`, name, shopURL).Scan(&id); err != nil {
		t.Fatalf("insert merchant: %v", err)
	}
	return id
}

func (db catalogTestDB) promo(t *testing.T, merchantID uuid.UUID, code, category, status string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := db.tx.QueryRow(db.ctx, `
        INSERT INTO promo_codes (merchant_id, code, category, publication_status, benefit_kind)
        VALUES ($1, $2, $3, $4, 'free_shipping') RETURNING id`,
		merchantID, code, category, status).Scan(&id); err != nil {
		t.Fatalf("insert promo code: %v", err)
	}
	return id
}

func (db catalogTestDB) flag(t *testing.T, scope string, id *uuid.UUID, key string, enabled bool) {
	t.Helper()
	db.exec(t, `
        INSERT INTO feature_flags (scope, scope_id, flag, enabled)
        VALUES ($1, $2, $3, $4)`, scope, id, key, enabled)
}

func (db catalogTestDB) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := db.tx.Exec(db.ctx, query, args...); err != nil {
		t.Fatalf("seed catalog fixture: %v", err)
	}
}

func (db catalogTestDB) promos(t *testing.T, filter catalog.PromoFilter, want ...uuid.UUID) []catalog.PromoCode {
	t.Helper()
	codes, err := db.store.ListPromoCodes(db.ctx, filter)
	if err != nil {
		t.Fatal(err)
	}

	ids := make([]uuid.UUID, 0, len(codes))
	for i := range codes {
		ids = append(ids, codes[i].ID)
	}
	if !slices.Equal(ids, want) {
		t.Fatalf("filter %+v returned IDs %v, want %v", filter, ids, want)
	}
	return codes
}

func compareUUID(a, b uuid.UUID) int {
	return bytes.Compare(a[:], b[:])
}
