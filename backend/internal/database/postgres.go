package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
)

func OpenPool(ctx context.Context, dsn string, maxConns int32) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, errors.New("invalid PostgreSQL connection configuration")
	}
	cfg.MaxConns = maxConns

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create PostgreSQL pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connect to PostgreSQL: %w", err)
	}
	return pool, nil
}

func Ready(ctx context.Context, pool *pgxpool.Pool) error {
	var ready bool
	if err := pool.QueryRow(ctx, `
		SELECT COALESCE(has_table_privilege(to_regclass('merchants'), 'SELECT'), false)
			AND COALESCE(has_table_privilege(to_regclass('promo_codes'), 'SELECT'), false)
			AND COALESCE(has_table_privilege(to_regclass('promo_checks'), 'SELECT'), false)
			AND COALESCE(has_table_privilege(to_regclass('feature_flags'), 'SELECT'), false)
	`).Scan(&ready); err != nil {
		return fmt.Errorf("check PostgreSQL readiness: %w", err)
	}
	if !ready {
		return schemaUnavailableError{}
	}
	return nil
}

type schemaUnavailableError struct{}

func (schemaUnavailableError) Error() string { return "Core DB schema is not available for reading" }

func OpenMigrationDB(ctx context.Context, dsn string) (*sql.DB, error) {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, errors.New("invalid PostgreSQL connection configuration")
	}
	db := stdlib.OpenDB(*cfg)
	db.SetMaxOpenConns(2)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("connect to PostgreSQL: %w", err)
	}
	return db, nil
}
