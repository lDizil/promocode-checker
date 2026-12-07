package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

var ErrLegacySchema = errors.New("found golang-migrate history; use a new local database for Goose")

func NewMigrator(ctx context.Context, db *sql.DB, dir string, logger *slog.Logger) (*goose.Provider, error) {
	var legacy bool
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('schema_migrations') IS NOT NULL`).Scan(&legacy); err != nil {
		return nil, fmt.Errorf("check migration history: %w", err)
	}
	if legacy {
		return nil, ErrLegacySchema
	}

	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return nil, fmt.Errorf("create migration lock: %w", err)
	}
	return goose.NewProvider(goose.DialectPostgres, db, os.DirFS(dir), goose.WithSessionLocker(locker), goose.WithSlog(logger))
}
