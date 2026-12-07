package database

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

const testMigrationDir = "../../migrations"

func TestGooseAppliesAndRollsBackCoreSchema(t *testing.T) {
	db := openTestSchema(t)
	provider := openTestMigrator(t, db)

	got, err := provider.Up(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("applied %d migrations, want 2", len(got))
	}
	assertDomainTables(t, db, 5)

	got, err = provider.Up(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("second up applied %d migrations", len(got))
	}

	if _, err := provider.DownTo(t.Context(), 0); err != nil {
		t.Fatal(err)
	}
	assertDomainTables(t, db, 0)
	if _, err := provider.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	assertDomainTables(t, db, 5)
}

func TestGooseUpgradesExistingCatalog(t *testing.T) {
	db := openTestSchema(t)
	provider := openTestMigrator(t, db)
	if _, err := provider.UpTo(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), `
		WITH merchant AS (
			INSERT INTO merchants (name, site_url)
			VALUES ('Existing shop', 'https://shop.example') RETURNING id
		), promo AS (
			INSERT INTO promo_codes (merchant_id, code)
			SELECT id, 'EXISTING' FROM merchant RETURNING id
		)
		INSERT INTO promo_checks (promo_code_id, method, status, result, started_at, finished_at)
		SELECT id, 'manual', 'applied', '{}', now(), now() FROM promo
	`); err != nil {
		t.Fatal(err)
	}

	applied, err := provider.UpTo(t.Context(), 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(applied) != 1 || applied[0].Source.Version != 2 {
		t.Fatalf("applied %v, want only version 2", applied)
	}
	assertCatalogForeignKeys(t, db, 2)

	reverted, err := provider.Down(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if reverted.Source.Version != 2 {
		t.Fatalf("reverted version %d, want 2", reverted.Source.Version)
	}
	assertCatalogForeignKeys(t, db, 0)

	var preserved bool
	if err := db.QueryRowContext(t.Context(), `
		SELECT EXISTS (
			SELECT 1
			FROM merchants AS m
			JOIN promo_codes AS p ON p.merchant_id = m.id
			JOIN promo_checks AS c ON c.promo_code_id = p.id
			WHERE m.name = 'Existing shop' AND p.code = 'EXISTING' AND c.status = 'applied'
		)
	`).Scan(&preserved); err != nil {
		t.Fatal(err)
	}
	if !preserved {
		t.Fatal("existing catalog and its check history were not preserved")
	}
}

func TestGooseRejectsOrphanedCatalogRows(t *testing.T) {
	for _, tc := range []struct {
		name       string
		insert     string
		constraint string
	}{
		{
			name: "missing merchant",
			insert: `INSERT INTO promo_codes (merchant_id, code)
				VALUES ('00000000-0000-0000-0000-000000000000', 'NO-SHOP')`,
			constraint: "promo_codes_merchant_id_fkey",
		},
		{
			name: "missing promo code",
			insert: `INSERT INTO promo_checks (promo_code_id, method)
				VALUES ('00000000-0000-0000-0000-000000000000', 'api')`,
			constraint: "promo_checks_promo_code_id_fkey",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := openTestSchema(t)
			provider := openTestMigrator(t, db)
			if _, err := provider.UpTo(t.Context(), 1); err != nil {
				t.Fatal(err)
			}
			if _, err := db.ExecContext(t.Context(), tc.insert); err != nil {
				t.Fatal(err)
			}

			_, err := provider.UpTo(t.Context(), 2)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != "23503" || pgErr.ConstraintName != tc.constraint {
				t.Fatalf("upgrade error = %v, want foreign key violation for %s", err, tc.constraint)
			}

			version, err := provider.GetDBVersion(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if version != 1 {
				t.Fatalf("database version = %d after failed upgrade, want 1", version)
			}
			assertCatalogForeignKeys(t, db, 0)

			var rows int
			if err := db.QueryRowContext(t.Context(), `
				SELECT (SELECT count(*) FROM promo_codes) + (SELECT count(*) FROM promo_checks)
			`).Scan(&rows); err != nil {
				t.Fatal(err)
			}
			if rows != 1 {
				t.Fatalf("got %d rows after failed upgrade, want 1", rows)
			}
		})
	}
}

func TestGooseRejectsLegacyMigrationHistoryWithoutChangingIt(t *testing.T) {
	db := openTestSchema(t)
	if _, err := db.ExecContext(t.Context(), `
		CREATE TABLE schema_migrations (version bigint NOT NULL, dirty boolean NOT NULL);
		INSERT INTO schema_migrations VALUES (1, false);
	`); err != nil {
		t.Fatal(err)
	}

	if _, err := NewMigrator(t.Context(), db, testMigrationDir, testLogger()); !errors.Is(err, ErrLegacySchema) {
		t.Fatalf("want legacy schema error, got %v", err)
	}

	var (
		version int64
		dirty   bool
		adopted bool
	)
	if err := db.QueryRowContext(t.Context(), `
		SELECT version, dirty, to_regclass('goose_db_version') IS NOT NULL
		FROM schema_migrations
	`).Scan(&version, &dirty, &adopted); err != nil {
		t.Fatal(err)
	}
	if version != 1 || dirty || adopted {
		t.Fatalf("migration history unexpectedly changed: version=%d, dirty=%t, adopted=%t", version, dirty, adopted)
	}
}

func openTestMigrator(t *testing.T, db *sql.DB) *goose.Provider {
	t.Helper()
	provider, err := NewMigrator(t.Context(), db, testMigrationDir, testLogger())
	if err != nil {
		t.Fatal(err)
	}
	return provider
}

func openTestSchema(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("PROMOCODE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set PROMOCODE_TEST_DATABASE_URL to use a disposable PostgreSQL database")
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal("invalid test PostgreSQL DSN")
	}
	cfg.ConnectTimeout = 5 * time.Second

	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		t.Fatal(err)
	}
	name := "test_goose_" + hex.EncodeToString(suffix[:])
	ident := pgx.Identifier{name}.Sanitize()
	control := stdlib.OpenDB(*cfg)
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

	cfg.RuntimeParams["search_path"] = name
	db := stdlib.OpenDB(*cfg)
	db.SetMaxOpenConns(2)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func assertDomainTables(t *testing.T, db *sql.DB, want int) {
	t.Helper()
	var got int
	if err := db.QueryRowContext(t.Context(), `
		SELECT count(*)
		FROM information_schema.tables
		WHERE table_schema = current_schema() AND table_name IN
			('merchants', 'promo_codes', 'promo_checks', 'feature_flags', 'users')
	`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("domain tables = %d, want %d", got, want)
	}
}

func assertCatalogForeignKeys(t *testing.T, db *sql.DB, want int) {
	t.Helper()
	var got int
	if err := db.QueryRowContext(t.Context(), `
		SELECT count(*)
		FROM information_schema.table_constraints
		WHERE constraint_schema = current_schema() AND constraint_type = 'FOREIGN KEY'
		  AND table_name IN ('promo_codes', 'promo_checks')
	`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("catalog foreign keys = %d, want %d", got, want)
	}
}

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}
