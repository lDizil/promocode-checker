package database

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMigrationsUpReadySeedAndDown(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("FARM_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("FARM_TEST_DATABASE_URL is not set; skipping PostgreSQL migration test")
	}

	var buf [8]byte
	_, err := rand.Read(buf[:])
	require.NoError(t, err)
	schema := "farm_mig_" + hex.EncodeToString(buf[:])
	ident := pgx.Identifier{schema}.Sanitize()

	adminPool, err := pgxpool.New(t.Context(), dsn)
	require.NoError(t, err)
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

	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	sqlDB := stdlib.OpenDB(*cfg.ConnConfig)
	t.Cleanup(func() { _ = sqlDB.Close() })

	provider, err := NewMigrator(sqlDB, "../../migrations", slog.New(slog.DiscardHandler))
	require.NoError(t, err)

	// Before migration: Ready must fail.
	require.Error(t, Ready(t.Context(), pool))

	// Apply migration Up.
	applied, err := provider.Up(t.Context())
	require.NoError(t, err)
	require.Len(t, applied, 1)
	assert.Equal(t, int64(1), applied[0].Source.Version)

	// Second Up is a no-op.
	again, err := provider.Up(t.Context())
	require.NoError(t, err)
	assert.Empty(t, again)

	// Ready succeeds now.
	require.NoError(t, Ready(t.Context(), pool))

	// Seeded pilot adapters exist.
	var slugs []string
	rows, err := pool.Query(t.Context(), `SELECT merchant_slug FROM adapters ORDER BY merchant_slug ASC`)
	require.NoError(t, err)
	for rows.Next() {
		var slug string
		require.NoError(t, rows.Scan(&slug))
		slugs = append(slugs, slug)
	}
	rows.Close()
	require.NoError(t, rows.Err())
	assert.Equal(t, []string{"kuper", "yandex-lavka"}, slugs)

	// Roll back Down cleanly.
	_, err = provider.Down(t.Context())
	require.NoError(t, err)
	require.Error(t, Ready(t.Context(), pool))

	// Re-apply Up cleanly after Down.
	reapplied, err := provider.Up(t.Context())
	require.NoError(t, err)
	require.Len(t, reapplied, 1)
	require.NoError(t, Ready(t.Context(), pool))
}
