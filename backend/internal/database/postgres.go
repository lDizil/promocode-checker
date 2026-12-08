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
		return nil, &connectionError{message: "invalid PostgreSQL connection configuration", cause: err}
	}
	cfg.MaxConns = maxConns

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, &connectionError{message: "create PostgreSQL pool", cause: err}
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, &connectionError{message: "connect to PostgreSQL", cause: err}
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
			AND COALESCE(has_table_privilege(to_regclass('users'), 'SELECT'), false)
			AND COALESCE(has_table_privilege(to_regclass('public_merchants'), 'SELECT'), false)
			AND COALESCE(has_table_privilege(to_regclass('public_promo_codes'), 'SELECT'), false)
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
		return nil, &connectionError{message: "invalid PostgreSQL connection configuration", cause: err}
	}
	db := stdlib.OpenDB(*cfg)
	db.SetMaxOpenConns(2)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, &connectionError{message: "connect to PostgreSQL", cause: err}
	}
	return db, nil
}

type connectionError struct {
	message string
	cause   error
}

// Driver error text can include connection settings or backend-provided details.
func (e *connectionError) Error() string {
	switch {
	case errors.Is(e.cause, context.DeadlineExceeded):
		return e.message + ": deadline exceeded"
	case errors.Is(e.cause, context.Canceled):
		return e.message + ": canceled"
	default:
		return e.message
	}
}

func (e *connectionError) Unwrap() error { return e.cause }
