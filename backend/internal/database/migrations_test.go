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
	if len(got) != 1 || got[0].Source.Version != 1 {
		t.Fatalf("applied %v, want only version 1", got)
	}
	assertDomainRelations(t, db, 7)
	assertCatalogForeignKeys(t, db, 2)
	assertReadiness(t, pool, true)

	got, err = provider.Up(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("second up applied %d migrations", len(got))
	}

	for _, view := range []string{"public_merchants", "public_promo_codes"} {
		t.Run(view+" missing", func(t *testing.T) {
			name := pgx.Identifier{view}.Sanitize()
			if _, err := db.ExecContext(t.Context(), "ALTER VIEW "+name+" RENAME TO missing_view"); err != nil {
				t.Fatal(err)
			}
			assertReadiness(t, pool, false)
			if _, err := db.ExecContext(t.Context(), "ALTER VIEW missing_view RENAME TO "+name); err != nil {
				t.Fatal(err)
			}
		})
	}

	if _, err := provider.DownTo(t.Context(), 0); err != nil {
		t.Fatal(err)
	}
	assertDomainRelations(t, db, 0)
	assertCatalogForeignKeys(t, db, 0)
	assertReadiness(t, pool, false)

	if _, err := provider.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	assertDomainRelations(t, db, 7)
	assertReadiness(t, pool, true)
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
	var unavailable schemaUnavailableError
	if !errors.As(err, &unavailable) {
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
			('merchants', 'promo_codes', 'promo_checks', 'feature_flags', 'users', 'public_merchants', 'public_promo_codes')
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
