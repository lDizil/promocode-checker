package database

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

const testMigrationDir = "../../migrations"

func TestGooseAppliesAndRollsBackCoreSchema(t *testing.T) {
	db, cfg := openTestSchema(t)
	provider := openTestMigrator(t, db)
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	assertReadiness(t, pool, false)

	got, err := provider.Up(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	assertAppliedVersions(t, got, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10)
	assertDomainRelations(t, db, 15)
	assertCatalogForeignKeys(t, db, 9)
	assertAdminMerchantsSchema(t, db, true)
	assertOffersAndSearchSchema(t, db, true)
	assertGuestSessionsSchema(t, db, true)
	assertOpenSourcesIngestSchema(t, db, true)
	assertSubmissionsSchema(t, db, true)
	assertOfferFeedbackSchema(t, db, true)
	assertIngestSubmissionsBridgeSchema(t, db, true)
	assertVerificationOrchestratorSchema(t, db, true)
	assertPublicChecksAndSchedulerSchema(t, db, true)
	assertReadiness(t, pool, true)

	got, err = provider.Up(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("second up applied %d migrations", len(got))
	}

	for _, view := range []string{"public_merchants", "public_promo_codes", "public_offers", "public_merchant_profiles"} {
		t.Run(view+" missing", func(t *testing.T) {
			name := pgx.Identifier{view}.Sanitize()
			if _, execErr := db.ExecContext(t.Context(), "ALTER VIEW "+name+" RENAME TO missing_view"); execErr != nil {
				t.Fatal(execErr)
			}
			assertReadiness(t, pool, false)
			if _, execErr := db.ExecContext(t.Context(), "ALTER VIEW missing_view RENAME TO "+name); execErr != nil {
				t.Fatal(execErr)
			}
		})
	}

	for _, table := range []string{"users", "offer_history", "guest_sessions", "ingest_sources", "ingest_source_changes", "promo_submissions", "promo_feedback"} {
		t.Run(table+" missing", func(t *testing.T) {
			name := pgx.Identifier{table}.Sanitize()
			if _, execErr := db.ExecContext(t.Context(), "ALTER TABLE "+name+" RENAME TO missing_table"); execErr != nil {
				t.Fatal(execErr)
			}
			assertReadiness(t, pool, false)
			if _, execErr := db.ExecContext(t.Context(), "ALTER TABLE missing_table RENAME TO "+name); execErr != nil {
				t.Fatal(execErr)
			}
		})
	}

	for _, col := range []struct {
		table  string
		column string
	}{
		{"users", "role"},
		{"guest_sessions", "token_hash"},
		{"guest_sessions", "prev_token_hash"},
		{"guest_sessions", "prev_token_expires_at"},
		{"guest_sessions", "expires_at"},
		{"merchants", "slug"},
		{"promo_codes", "submitted_by_guest_session_id"},
		{"promo_checks", "guest_session_id"},
		{"promo_checks", "farm_job_id"},
		{"promo_checks", "idempotency_key"},
		{"promo_checks", "merchant_slug"},
		{"promo_checks", "requested_platform"},
		{"promo_checks", "requested_customer_type"},
		{"promo_checks", "region"},
		{"promo_checks", "priority"},
		{"promo_checks", "expires_at"},
		{"promo_checks", "updated_at"},
		{"promo_submissions", "status"},
		{"promo_submissions", "is_personal_suspected"},
		{"promo_submissions", "promo_code_id"},
		{"promo_submissions", "source_adapter"},
		{"promo_submissions", "source_key"},
		{"promo_submissions", "external_id"},
		{"promo_submissions", "ingest_source_kind"},
		{"promo_submissions", "ingest_source_name"},
		{"promo_submissions", "change_hash"},
		{"promo_submissions", "raw_excerpt"},
		{"promo_submissions", "source_seen_at"},
		{"promo_feedback", "promo_code_id"},
		{"promo_feedback", "guest_session_id"},
		{"promo_feedback", "verdict"},
		{"promo_feedback", "reason"},
		{"promo_feedback", "updated_at"},
	} {
		t.Run(col.table+"."+col.column+" missing", func(t *testing.T) {
			tableIdent := pgx.Identifier{col.table}.Sanitize()
			colIdent := pgx.Identifier{col.column}.Sanitize()
			if _, execErr := db.ExecContext(t.Context(), "ALTER TABLE "+tableIdent+" RENAME COLUMN "+colIdent+" TO missing_col"); execErr != nil {
				t.Fatal(execErr)
			}
			assertReadiness(t, pool, false)
			if _, execErr := db.ExecContext(t.Context(), "ALTER TABLE "+tableIdent+" RENAME COLUMN missing_col TO "+colIdent); execErr != nil {
				t.Fatal(execErr)
			}
		})
	}

	if _, err = provider.DownTo(t.Context(), 9); err != nil {
		t.Fatal(err)
	}
	assertDomainRelations(t, db, 15)
	assertCatalogForeignKeys(t, db, 9)
	assertVerificationOrchestratorSchema(t, db, true)
	assertPublicChecksAndSchedulerSchema(t, db, false)
	assertReadiness(t, pool, true)

	if _, err = provider.DownTo(t.Context(), 8); err != nil {
		t.Fatal(err)
	}
	assertDomainRelations(t, db, 15)
	assertCatalogForeignKeys(t, db, 9)
	assertAdminMerchantsSchema(t, db, true)
	assertOffersAndSearchSchema(t, db, true)
	assertGuestSessionsSchema(t, db, true)
	assertOpenSourcesIngestSchema(t, db, true)
	assertSubmissionsSchema(t, db, true)
	assertOfferFeedbackSchema(t, db, true)
	assertIngestSubmissionsBridgeSchema(t, db, true)
	assertVerificationOrchestratorSchema(t, db, false)
	assertReadiness(t, pool, false)

	if _, err = provider.DownTo(t.Context(), 7); err != nil {
		t.Fatal(err)
	}
	assertDomainRelations(t, db, 15)
	assertCatalogForeignKeys(t, db, 9)
	assertAdminMerchantsSchema(t, db, true)
	assertOffersAndSearchSchema(t, db, true)
	assertGuestSessionsSchema(t, db, true)
	assertOpenSourcesIngestSchema(t, db, true)
	assertSubmissionsSchema(t, db, true)
	assertOfferFeedbackSchema(t, db, true)
	assertIngestSubmissionsBridgeSchema(t, db, false)
	assertReadiness(t, pool, false)

	if _, err = provider.DownTo(t.Context(), 6); err != nil {
		t.Fatal(err)
	}
	assertDomainRelations(t, db, 14)
	assertCatalogForeignKeys(t, db, 7)
	assertAdminMerchantsSchema(t, db, true)
	assertOffersAndSearchSchema(t, db, true)
	assertGuestSessionsSchema(t, db, true)
	assertOpenSourcesIngestSchema(t, db, true)
	assertSubmissionsSchema(t, db, true)
	assertOfferFeedbackSchema(t, db, false)
	assertIngestSubmissionsBridgeSchema(t, db, false)
	assertReadiness(t, pool, false)

	if _, err = provider.DownTo(t.Context(), 5); err != nil {
		t.Fatal(err)
	}
	assertDomainRelations(t, db, 13)
	assertCatalogForeignKeys(t, db, 7)
	assertAdminMerchantsSchema(t, db, true)
	assertOffersAndSearchSchema(t, db, true)
	assertGuestSessionsSchema(t, db, true)
	assertOpenSourcesIngestSchema(t, db, true)
	assertSubmissionsSchema(t, db, false)
	assertOfferFeedbackSchema(t, db, false)
	assertReadiness(t, pool, false)

	if _, err = provider.DownTo(t.Context(), 4); err != nil {
		t.Fatal(err)
	}
	assertDomainRelations(t, db, 11)
	assertCatalogForeignKeys(t, db, 5)
	assertAdminMerchantsSchema(t, db, true)
	assertOffersAndSearchSchema(t, db, true)
	assertGuestSessionsSchema(t, db, true)
	assertOpenSourcesIngestSchema(t, db, false)
	assertSubmissionsSchema(t, db, false)
	assertOfferFeedbackSchema(t, db, false)
	assertReadiness(t, pool, false)

	if _, err = provider.DownTo(t.Context(), 3); err != nil {
		t.Fatal(err)
	}
	assertDomainRelations(t, db, 10)
	assertCatalogForeignKeys(t, db, 3)
	assertAdminMerchantsSchema(t, db, true)
	assertOffersAndSearchSchema(t, db, true)
	assertGuestSessionsSchema(t, db, false)
	assertOpenSourcesIngestSchema(t, db, false)
	assertSubmissionsSchema(t, db, false)
	assertOfferFeedbackSchema(t, db, false)
	assertReadiness(t, pool, false)

	if _, err = provider.DownTo(t.Context(), 2); err != nil {
		t.Fatal(err)
	}
	assertDomainRelations(t, db, 7)
	assertCatalogForeignKeys(t, db, 2)
	assertAdminMerchantsSchema(t, db, true)
	assertOffersAndSearchSchema(t, db, false)
	assertGuestSessionsSchema(t, db, false)
	assertOpenSourcesIngestSchema(t, db, false)
	assertSubmissionsSchema(t, db, false)
	assertOfferFeedbackSchema(t, db, false)
	assertReadiness(t, pool, false)

	if _, err = provider.DownTo(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	assertDomainRelations(t, db, 7)
	assertCatalogForeignKeys(t, db, 2)
	assertAdminMerchantsSchema(t, db, false)
	assertOffersAndSearchSchema(t, db, false)
	assertGuestSessionsSchema(t, db, false)
	assertOpenSourcesIngestSchema(t, db, false)
	assertSubmissionsSchema(t, db, false)
	assertOfferFeedbackSchema(t, db, false)
	assertReadiness(t, pool, false)

	if _, err = provider.DownTo(t.Context(), 0); err != nil {
		t.Fatal(err)
	}
	assertDomainRelations(t, db, 0)
	assertCatalogForeignKeys(t, db, 0)
	assertGuestSessionsSchema(t, db, false)
	assertOpenSourcesIngestSchema(t, db, false)
	assertSubmissionsSchema(t, db, false)
	assertOfferFeedbackSchema(t, db, false)
	assertReadiness(t, pool, false)

	got, err = provider.Up(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	assertAppliedVersions(t, got, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10)
	assertDomainRelations(t, db, 15)
	assertCatalogForeignKeys(t, db, 9)
	assertAdminMerchantsSchema(t, db, true)
	assertOffersAndSearchSchema(t, db, true)
	assertGuestSessionsSchema(t, db, true)
	assertOpenSourcesIngestSchema(t, db, true)
	assertSubmissionsSchema(t, db, true)
	assertOfferFeedbackSchema(t, db, true)
	assertIngestSubmissionsBridgeSchema(t, db, true)
	assertVerificationOrchestratorSchema(t, db, true)
	assertPublicChecksAndSchedulerSchema(t, db, true)
	assertReadiness(t, pool, true)
}

func assertAppliedVersions(t *testing.T, got []*goose.MigrationResult, want ...int64) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("applied %d migrations (%v), want versions %v", len(got), got, want)
	}
	for i, version := range want {
		if got[i].Source.Version != version {
			t.Fatalf("migration[%d] version = %d, want %d", i, got[i].Source.Version, version)
		}
	}
}

func assertAdminMerchantsSchema(t *testing.T, db *sql.DB, wantPresent bool) {
	t.Helper()

	var (
		hasArchivedAtCol      bool
		hasArchivedAtIdx      bool
		publicMerchantCols    int
		hasPublicPromoVerif   bool
		promoCheckTriggers    int
		hasEnforceTriggerFunc bool
	)
	if err := db.QueryRowContext(t.Context(), `
		SELECT EXISTS (
			SELECT 1
			FROM information_schema.columns
			WHERE table_schema = current_schema() AND table_name = 'merchants' AND column_name = 'archived_at'
		),
		EXISTS (
			SELECT 1
			FROM pg_indexes
			WHERE schemaname = current_schema() AND tablename = 'merchants' AND indexname = 'merchants_archived_at_idx'
		),
		(
			SELECT count(*)
			FROM information_schema.columns
			WHERE table_schema = current_schema() AND table_name = 'public_merchants'
		),
		EXISTS (
			SELECT 1
			FROM information_schema.columns
			WHERE table_schema = current_schema() AND table_name = 'public_promo_codes' AND column_name = 'verification_enabled'
		),
		(
			SELECT count(*)
			FROM pg_trigger AS tr
			JOIN pg_class AS c ON c.oid = tr.tgrelid
			JOIN pg_namespace AS n ON n.oid = c.relnamespace
			WHERE n.nspname = current_schema()
			  AND c.relname = 'promo_checks'
			  AND NOT tr.tgisinternal
			  AND tr.tgname IN ('promo_checks_enforce_merchant_state_insert', 'promo_checks_enforce_merchant_state_start')
		),
		EXISTS (
			SELECT 1
			FROM pg_proc AS p
			JOIN pg_namespace AS n ON n.oid = p.pronamespace
			WHERE n.nspname = current_schema() AND p.proname = 'enforce_promo_check_merchant_state'
		)
	`).Scan(
		&hasArchivedAtCol,
		&hasArchivedAtIdx,
		&publicMerchantCols,
		&hasPublicPromoVerif,
		&promoCheckTriggers,
		&hasEnforceTriggerFunc,
	); err != nil {
		t.Fatal(err)
	}

	wantPublicMerchantCols := 4
	wantTriggers := 0
	if wantPresent {
		wantPublicMerchantCols = 5
		wantTriggers = 2
	}
	if hasArchivedAtCol != wantPresent ||
		hasArchivedAtIdx != wantPresent ||
		publicMerchantCols != wantPublicMerchantCols ||
		hasPublicPromoVerif != wantPresent ||
		promoCheckTriggers != wantTriggers ||
		hasEnforceTriggerFunc != wantPresent {
		t.Fatalf(
			"migration 000002 schema mismatch (wantPresent=%v): archived_at=%v idx=%v public_merchants_cols=%d public_promo_verif=%v triggers=%d func=%v",
			wantPresent, hasArchivedAtCol, hasArchivedAtIdx, publicMerchantCols, hasPublicPromoVerif, promoCheckTriggers, hasEnforceTriggerFunc,
		)
	}
}

func assertReadiness(t *testing.T, pool *pgxpool.Pool, wantReady bool) {
	t.Helper()
	err := Ready(t.Context(), pool)
	if wantReady {
		if err != nil {
			t.Fatalf("expected the catalog schema to be ready: %v", err)
		}
		return
	}
	if _, ok := errors.AsType[schemaUnavailableError](err); !ok {
		t.Fatalf("expected unavailable catalog schema, got %v", err)
	}
}

func openTestMigrator(t *testing.T, db *sql.DB) *goose.Provider {
	t.Helper()
	provider, err := NewMigrator(db, testMigrationDir, testLogger())
	if err != nil {
		t.Fatal(err)
	}
	return provider
}

func openTestSchema(t *testing.T) (*sql.DB, *pgxpool.Config) {
	t.Helper()
	dsn := os.Getenv("PROMOCODE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set PROMOCODE_TEST_DATABASE_URL to use a disposable PostgreSQL database")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal("invalid test PostgreSQL DSN")
	}
	cfg.ConnConfig.ConnectTimeout = 5 * time.Second

	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		t.Fatal(err)
	}
	name := "test_goose_" + hex.EncodeToString(suffix[:])
	ident := pgx.Identifier{name}.Sanitize()
	control := stdlib.OpenDB(*cfg.ConnConfig)
	t.Cleanup(func() { _ = control.Close() })
	if _, err := control.ExecContext(t.Context(), "CREATE SCHEMA "+ident); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := control.ExecContext(ctx, "DROP SCHEMA "+ident+" CASCADE"); err != nil {
			t.Errorf("remove test schema: %v", err)
		}
	})

	cfg.ConnConfig.RuntimeParams["search_path"] = name
	db := stdlib.OpenDB(*cfg.ConnConfig)
	db.SetMaxOpenConns(2)
	t.Cleanup(func() { _ = db.Close() })
	return db, cfg
}

func assertDomainRelations(t *testing.T, db *sql.DB, want int) {
	t.Helper()
	var got int
	if err := db.QueryRowContext(t.Context(), `
		SELECT count(*)
		FROM information_schema.tables
		WHERE table_schema = current_schema() AND table_name IN
			('merchants', 'promo_codes', 'promo_checks', 'feature_flags', 'users', 'offer_history', 'guest_sessions',
			 'ingest_sources', 'ingest_source_changes', 'promo_submissions', 'promo_feedback',
			 'public_merchants', 'public_promo_codes', 'public_offers', 'public_merchant_profiles')
	`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("domain tables and views = %d, want %d", got, want)
	}
}

func assertCatalogForeignKeys(t *testing.T, db *sql.DB, want int) {
	t.Helper()
	var got int
	if err := db.QueryRowContext(t.Context(), `
		SELECT count(*)
		FROM information_schema.table_constraints
		WHERE constraint_schema = current_schema() AND constraint_type = 'FOREIGN KEY'
		  AND table_name IN ('promo_codes', 'promo_checks', 'offer_history', 'ingest_sources', 'ingest_source_changes', 'promo_feedback')
	`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("catalog foreign keys = %d, want %d", got, want)
	}
}

func assertOffersAndSearchSchema(t *testing.T, db *sql.DB, wantPresent bool) {
	t.Helper()

	var (
		hasOfferTypeCol       bool
		hasLifecycleCol       bool
		hasOfferHistoryTbl    bool
		hasPublicOffersView   bool
		hasPublicProfilesView bool
		hasPhoneticFunc       bool
		hasNormalizeFunc      bool
	)
	if err := db.QueryRowContext(t.Context(), `
		SELECT EXISTS (
			SELECT 1 FROM information_schema.columns
			WHERE table_schema = current_schema() AND table_name = 'promo_codes' AND column_name = 'offer_type'
		),
		EXISTS (
			SELECT 1 FROM information_schema.columns
			WHERE table_schema = current_schema() AND table_name = 'promo_codes' AND column_name = 'lifecycle'
		),
		EXISTS (
			SELECT 1 FROM information_schema.tables
			WHERE table_schema = current_schema() AND table_name = 'offer_history'
		),
		EXISTS (
			SELECT 1 FROM information_schema.views
			WHERE table_schema = current_schema() AND table_name = 'public_offers'
		),
		EXISTS (
			SELECT 1 FROM information_schema.views
			WHERE table_schema = current_schema() AND table_name = 'public_merchant_profiles'
		),
		EXISTS (
			SELECT 1 FROM pg_proc AS p
			JOIN pg_namespace AS n ON n.oid = p.pronamespace
			WHERE n.nspname = current_schema() AND p.proname = 'search_phonetic_text'
		),
		EXISTS (
			SELECT 1 FROM pg_proc AS p
			JOIN pg_namespace AS n ON n.oid = p.pronamespace
			WHERE n.nspname = current_schema() AND p.proname = 'normalize_search_text'
		)
	`).Scan(&hasOfferTypeCol, &hasLifecycleCol, &hasOfferHistoryTbl, &hasPublicOffersView, &hasPublicProfilesView, &hasPhoneticFunc, &hasNormalizeFunc); err != nil {
		t.Fatal(err)
	}

	if hasOfferTypeCol != wantPresent ||
		hasLifecycleCol != wantPresent ||
		hasOfferHistoryTbl != wantPresent ||
		hasPublicOffersView != wantPresent ||
		hasPublicProfilesView != wantPresent ||
		hasPhoneticFunc != wantPresent ||
		hasNormalizeFunc != wantPresent {
		t.Fatalf(
			"migration 000003 schema mismatch (wantPresent=%v): offer_type=%v lifecycle=%v offer_history=%v public_offers=%v public_merchant_profiles=%v phonetic=%v normalize=%v",
			wantPresent, hasOfferTypeCol, hasLifecycleCol, hasOfferHistoryTbl, hasPublicOffersView, hasPublicProfilesView, hasPhoneticFunc, hasNormalizeFunc,
		)
	}
}

func assertGuestSessionsSchema(t *testing.T, db *sql.DB, wantPresent bool) {
	t.Helper()

	var (
		hasTable      bool
		hasPrevIdx    bool
		hasExpiresIdx bool
		hasPromoGuest bool
		hasCheckGuest bool
	)
	if err := db.QueryRowContext(t.Context(), `
		SELECT EXISTS (
			SELECT 1 FROM information_schema.tables
			WHERE table_schema = current_schema() AND table_name = 'guest_sessions'
		),
		EXISTS (
			SELECT 1 FROM pg_indexes
			WHERE schemaname = current_schema() AND tablename = 'guest_sessions' AND indexname = 'guest_sessions_prev_token_hash_uidx'
		),
		EXISTS (
			SELECT 1 FROM pg_indexes
			WHERE schemaname = current_schema() AND tablename = 'guest_sessions' AND indexname = 'guest_sessions_expires_at_idx'
		),
		EXISTS (
			SELECT 1 FROM information_schema.columns
			WHERE table_schema = current_schema() AND table_name = 'promo_codes' AND column_name = 'submitted_by_guest_session_id'
		),
		EXISTS (
			SELECT 1 FROM information_schema.columns
			WHERE table_schema = current_schema() AND table_name = 'promo_checks' AND column_name = 'guest_session_id'
		)
	`).Scan(&hasTable, &hasPrevIdx, &hasExpiresIdx, &hasPromoGuest, &hasCheckGuest); err != nil {
		t.Fatal(err)
	}

	if hasTable != wantPresent ||
		hasPrevIdx != wantPresent ||
		hasExpiresIdx != wantPresent ||
		hasPromoGuest != wantPresent ||
		hasCheckGuest != wantPresent {
		t.Fatalf(
			"migration 000004 schema mismatch (wantPresent=%v): table=%v prev_idx=%v expires_idx=%v promo_col=%v check_col=%v",
			wantPresent, hasTable, hasPrevIdx, hasExpiresIdx, hasPromoGuest, hasCheckGuest,
		)
	}
}

func assertOpenSourcesIngestSchema(t *testing.T, db *sql.DB, wantPresent bool) {
	t.Helper()

	var (
		promoIngestCols int
		hasSourceIdx    bool
		hasSourcesTbl   bool
		hasChangesTbl   bool
	)
	if err := db.QueryRowContext(t.Context(), `
		SELECT (
			SELECT count(*) FROM information_schema.columns
			WHERE table_schema = current_schema() AND table_name = 'promo_codes'
			  AND column_name IN ('source_adapter', 'source_key', 'external_id', 'raw_excerpt')
		),
		EXISTS (
			SELECT 1 FROM pg_indexes
			WHERE schemaname = current_schema() AND tablename = 'promo_codes'
			  AND indexname = 'promo_codes_source_identity_idx'
		),
		EXISTS (
			SELECT 1 FROM information_schema.tables
			WHERE table_schema = current_schema() AND table_name = 'ingest_sources'
		),
		EXISTS (
			SELECT 1 FROM information_schema.tables
			WHERE table_schema = current_schema() AND table_name = 'ingest_source_changes'
		)
	`).Scan(&promoIngestCols, &hasSourceIdx, &hasSourcesTbl, &hasChangesTbl); err != nil {
		t.Fatal(err)
	}

	wantCols := 0
	if wantPresent {
		wantCols = 4
	}
	if promoIngestCols != wantCols || hasSourceIdx != wantPresent || hasSourcesTbl != wantPresent || hasChangesTbl != wantPresent {
		t.Fatalf(
			"migration 000005 schema mismatch (wantPresent=%v): promo_cols=%d idx=%v ingest_sources=%v ingest_source_changes=%v",
			wantPresent, promoIngestCols, hasSourceIdx, hasSourcesTbl, hasChangesTbl,
		)
	}
}

func assertSubmissionsSchema(t *testing.T, db *sql.DB, wantPresent bool) {
	t.Helper()

	var (
		hasTable   bool
		indexCount int
		fkCount    int
	)
	if err := db.QueryRowContext(t.Context(), `
		SELECT EXISTS (
			SELECT 1 FROM information_schema.tables
			WHERE table_schema = current_schema() AND table_name = 'promo_submissions'
		),
		(
			SELECT count(*)
			FROM pg_indexes
			WHERE schemaname = current_schema()
			  AND tablename = 'promo_submissions'
			  AND indexname IN (
				'promo_submissions_guest_created_idx',
				'promo_submissions_pending_created_idx',
				'promo_submissions_status_created_idx',
				'promo_submissions_merchant_idx'
			  )
		),
		(
			SELECT count(*)
			FROM information_schema.table_constraints
			WHERE constraint_schema = current_schema()
			  AND table_name = 'promo_submissions'
			  AND constraint_type = 'FOREIGN KEY'
		)
	`).Scan(&hasTable, &indexCount, &fkCount); err != nil {
		t.Fatal(err)
	}

	wantIndexes, wantFKs := 0, 0
	if wantPresent {
		wantIndexes, wantFKs = 4, 4
	}
	if hasTable != wantPresent || indexCount != wantIndexes || fkCount != wantFKs {
		t.Fatalf(
			"migration 000006 schema mismatch (wantPresent=%v): table=%v indexes=%d fks=%d",
			wantPresent, hasTable, indexCount, fkCount,
		)
	}
}

func assertOfferFeedbackSchema(t *testing.T, db *sql.DB, wantPresent bool) {
	t.Helper()

	var (
		hasTable     bool
		hasGuestUIDX bool
		hasRecentIdx bool
	)
	if err := db.QueryRowContext(t.Context(), `
		SELECT EXISTS (
			SELECT 1 FROM information_schema.tables
			WHERE table_schema = current_schema() AND table_name = 'promo_feedback'
		),
		EXISTS (
			SELECT 1 FROM pg_indexes
			WHERE schemaname = current_schema() AND tablename = 'promo_feedback' AND indexname = 'promo_feedback_promo_guest_uidx'
		),
		EXISTS (
			SELECT 1 FROM pg_indexes
			WHERE schemaname = current_schema() AND tablename = 'promo_feedback' AND indexname = 'promo_feedback_recent_idx'
		)
	`).Scan(&hasTable, &hasGuestUIDX, &hasRecentIdx); err != nil {
		t.Fatal(err)
	}

	if hasTable != wantPresent || hasGuestUIDX != wantPresent || hasRecentIdx != wantPresent {
		t.Fatalf(
			"migration 000007 schema mismatch (wantPresent=%v): table=%v guest_uidx=%v recent_idx=%v",
			wantPresent, hasTable, hasGuestUIDX, hasRecentIdx,
		)
	}
}

func assertIngestSubmissionsBridgeSchema(t *testing.T, db *sql.DB, wantPresent bool) {
	t.Helper()

	var (
		colCount       int
		hasIdentityIdx bool
		hasSourceKeyIx bool
		hasIdentityChk bool
	)
	if err := db.QueryRowContext(t.Context(), `
		SELECT (
			SELECT count(*)
			FROM information_schema.columns
			WHERE table_schema = current_schema()
			  AND table_name = 'promo_submissions'
			  AND column_name IN (
				'source_adapter', 'source_key', 'external_id',
				'ingest_source_kind', 'ingest_source_name',
				'change_hash', 'raw_excerpt', 'source_seen_at'
			  )
		),
		EXISTS (
			SELECT 1
			FROM pg_indexes
			WHERE schemaname = current_schema()
			  AND tablename = 'promo_submissions'
			  AND indexname = 'promo_submissions_source_identity_uidx'
		),
		EXISTS (
			SELECT 1
			FROM pg_indexes
			WHERE schemaname = current_schema()
			  AND tablename = 'promo_submissions'
			  AND indexname = 'promo_submissions_source_key_idx'
		),
		EXISTS (
			SELECT 1
			FROM information_schema.table_constraints
			WHERE constraint_schema = current_schema()
			  AND table_name = 'promo_submissions'
			  AND constraint_name = 'promo_submissions_source_identity_complete'
		)
	`).Scan(&colCount, &hasIdentityIdx, &hasSourceKeyIx, &hasIdentityChk); err != nil {
		t.Fatal(err)
	}

	wantCols := 0
	if wantPresent {
		wantCols = 8
	}
	if colCount != wantCols || hasIdentityIdx != wantPresent || hasSourceKeyIx != wantPresent || hasIdentityChk != wantPresent {
		t.Fatalf(
			"migration 000008 schema mismatch (wantPresent=%v): cols=%d uidx=%v key_idx=%v chk=%v",
			wantPresent, colCount, hasIdentityIdx, hasSourceKeyIx, hasIdentityChk,
		)
	}
}

func assertVerificationOrchestratorSchema(t *testing.T, db *sql.DB, wantPresent bool) {
	t.Helper()

	var (
		hasMerchantSlug bool
		hasSlugUIDX     bool
		checkColCount   int
		checkIdxCount   int
	)
	if err := db.QueryRowContext(t.Context(), `
		SELECT EXISTS (
			SELECT 1
			FROM information_schema.columns
			WHERE table_schema = current_schema()
			  AND table_name = 'merchants'
			  AND column_name = 'slug'
		),
		EXISTS (
			SELECT 1
			FROM pg_indexes
			WHERE schemaname = current_schema()
			  AND tablename = 'merchants'
			  AND indexname = 'merchants_slug_uidx'
		),
		(
			SELECT count(*)
			FROM information_schema.columns
			WHERE table_schema = current_schema()
			  AND table_name = 'promo_checks'
			  AND column_name IN (
				'farm_job_id', 'idempotency_key', 'merchant_slug',
				'requested_platform', 'requested_customer_type',
				'region', 'priority', 'expires_at', 'updated_at'
			  )
		),
		(
			SELECT count(*)
			FROM pg_indexes
			WHERE schemaname = current_schema()
			  AND tablename = 'promo_checks'
			  AND indexname IN (
				'promo_checks_farm_job_id_uidx',
				'promo_checks_idempotency_key_uidx',
				'promo_checks_active_coalesce_idx',
				'promo_checks_active_farm_poll_idx'
			  )
		)
	`).Scan(&hasMerchantSlug, &hasSlugUIDX, &checkColCount, &checkIdxCount); err != nil {
		t.Fatal(err)
	}

	wantCols, wantIdxs := 0, 0
	if wantPresent {
		wantCols, wantIdxs = 9, 4
	}
	if hasMerchantSlug != wantPresent || hasSlugUIDX != wantPresent || checkColCount != wantCols || checkIdxCount != wantIdxs {
		t.Fatalf(
			"migration 000009 schema mismatch (wantPresent=%v): merchant_slug=%v slug_uidx=%v check_cols=%d check_idxs=%d",
			wantPresent, hasMerchantSlug, hasSlugUIDX, checkColCount, checkIdxCount,
		)
	}
}

func TestMigration000009BackfillsCanonicalSlugsSafely(t *testing.T) {
	db, _ := openTestSchema(t)
	provider := openTestMigrator(t, db)

	if _, err := provider.UpTo(t.Context(), 8); err != nil {
		t.Fatal(err)
	}

	// Seed matching merchants including a duplicate row (one archived, one active) and host-only match.
	if _, err := db.ExecContext(t.Context(), `
		INSERT INTO merchants (id, name, site_url, archived_at) VALUES
			('7b6f2b10-0001-4000-8000-000000000001', 'Яндекс Лавка', 'https://lavka.yandex.ru', NULL),
			('7b6f2b10-0001-4000-8000-000000000099', 'Яндекс Лавка', 'https://lavka.yandex.ru', now()),
			('7b6f2b10-0002-4000-8000-000000000002', 'Купер Доставка', 'https://www.kuper.ru/promo', NULL),
			('7b6f2b10-0006-4000-8000-000000000006', 'Пятерочка', 'https://custom-5ka.example', NULL),
			('7b6f2b10-0099-4000-8000-000000000099', 'Custom Shop', 'https://custom.example', NULL)
	`); err != nil {
		t.Fatal(err)
	}

	if _, err := provider.Up(t.Context()); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		id       string
		wantSlug sql.NullString
	}{
		{"7b6f2b10-0001-4000-8000-000000000001", sql.NullString{String: "yandex-lavka", Valid: true}},
		{"7b6f2b10-0001-4000-8000-000000000099", sql.NullString{Valid: false}},
		{"7b6f2b10-0002-4000-8000-000000000002", sql.NullString{String: "kuper", Valid: true}},
		{"7b6f2b10-0006-4000-8000-000000000006", sql.NullString{String: "pyaterochka", Valid: true}},
		{"7b6f2b10-0099-4000-8000-000000000099", sql.NullString{Valid: false}},
	} {
		var got sql.NullString
		if err := db.QueryRowContext(t.Context(), `SELECT slug FROM merchants WHERE id = $1`, tc.id).Scan(&got); err != nil {
			t.Fatalf("query slug for %s: %v", tc.id, err)
		}
		if got != tc.wantSlug {
			t.Fatalf("merchant %s slug = %+v, want %+v", tc.id, got, tc.wantSlug)
		}
	}
}

func assertPublicChecksAndSchedulerSchema(t *testing.T, db *sql.DB, wantPresent bool) {
	t.Helper()

	var idxCount int
	if err := db.QueryRowContext(t.Context(), `
		SELECT count(*)
		FROM pg_indexes
		WHERE schemaname = current_schema()
		  AND indexname IN (
			'promo_checks_guest_active_idx',
			'promo_checks_guest_daily_idx',
			'promo_codes_merchant_upper_code_idx',
			'promo_codes_recheck_due_idx'
		  )
	`).Scan(&idxCount); err != nil {
		t.Fatal(err)
	}

	wantIdxs := 0
	if wantPresent {
		wantIdxs = 4
	}
	if idxCount != wantIdxs {
		t.Fatalf("migration 000010 schema mismatch (wantPresent=%v): indexes=%d, want %d", wantPresent, idxCount, wantIdxs)
	}
}

func testLogger() *slog.Logger {
	return slog.New(slog.DiscardHandler)
}
