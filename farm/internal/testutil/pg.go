package testutil

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"

	"github.com/lDizil/promocode-checker/farm/internal/database"
)

// OpenMigratedPool creates an isolated PostgreSQL schema in FARM_TEST_DATABASE_URL,
// applies all Goose migrations, and drops the schema automatically on test cleanup.
func OpenMigratedPool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	dsn := strings.TrimSpace(os.Getenv("FARM_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("FARM_TEST_DATABASE_URL is not set; skipping PostgreSQL integration test")
	}

	schema := randomSchemaName(t)
	adminPool, err := pgxpool.New(t.Context(), dsn)
	require.NoError(t, err)

	ident := pgx.Identifier{schema}.Sanitize()
	_, err = adminPool.Exec(t.Context(), "CREATE SCHEMA "+ident)
	require.NoError(t, err)

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = adminPool.Exec(ctx, "DROP SCHEMA IF EXISTS "+ident+" CASCADE")
		adminPool.Close()
	})

	cfg, err := pgxpool.ParseConfig(dsn)
	require.NoError(t, err)
	cfg.ConnConfig.RuntimeParams["search_path"] = schema

	sqlDB := stdlib.OpenDB(*cfg.ConnConfig)
	t.Cleanup(func() { _ = sqlDB.Close() })

	migDir := migrationsDir(t)
	provider, err := database.NewMigrator(sqlDB, migDir, slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	_, err = provider.Up(t.Context())
	require.NoError(t, err)

	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	return pool
}

func migrationsDir(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	require.True(t, ok)
	return filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", "..", "migrations"))
}

func randomSchemaName(t *testing.T) string {
	t.Helper()
	var buf [8]byte
	_, err := rand.Read(buf[:])
	require.NoError(t, err)
	return "farm_test_" + hex.EncodeToString(buf[:])
}
