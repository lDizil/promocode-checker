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

const readinessQuery = `
	SELECT COALESCE(has_table_privilege(to_regclass('nodes'), 'SELECT'), false)
		AND COALESCE(has_table_privilege(to_regclass('devices'), 'SELECT'), false)
		AND COALESCE(has_table_privilege(to_regclass('proxies'), 'SELECT'), false)
		AND COALESCE(has_table_privilege(to_regclass('adapters'), 'SELECT'), false)
		AND COALESCE(has_table_privilege(to_regclass('sessions'), 'SELECT'), false)
		AND COALESCE(has_table_privilege(to_regclass('farm_jobs'), 'SELECT'), false)
		AND COALESCE(has_table_privilege(to_regclass('farm_job_artifacts'), 'SELECT'), false)
		AND NOT EXISTS (
			SELECT 1
			FROM (VALUES
				('nodes', 'id'),
				('nodes', 'name'),
				('nodes', 'node_type'),
				('nodes', 'status'),
				('nodes', 'last_heartbeat_at'),
				('devices', 'id'),
				('devices', 'node_id'),
				('devices', 'external_id'),
				('devices', 'platform'),
				('devices', 'slot_status'),
				('devices', 'rotation_status'),
				('proxies', 'id'),
				('proxies', 'label'),
				('proxies', 'scheme'),
				('proxies', 'endpoint'),
				('proxies', 'auth_encrypted'),
				('proxies', 'health_status'),
				('adapters', 'merchant_slug'),
				('adapters', 'platforms'),
				('adapters', 'enabled'),
				('adapters', 'max_rps'),
				('adapters', 'circuit_state'),
				('adapters', 'circuit_failures'),
				('sessions', 'id'),
				('sessions', 'merchant_slug'),
				('sessions', 'auth_state_encrypted'),
				('sessions', 'status'),
				('farm_jobs', 'id'),
				('farm_jobs', 'idempotency_key'),
				('farm_jobs', 'merchant_slug'),
				('farm_jobs', 'status'),
				('farm_jobs', 'outcome'),
				('farm_jobs', 'lease_expires_at'),
				('farm_job_artifacts', 'id'),
				('farm_job_artifacts', 'job_id'),
				('farm_job_artifacts', 'kind'),
				('farm_job_artifacts', 'data')
			) AS required(relation_name, column_name)
			WHERE NOT EXISTS (
				SELECT 1
				FROM pg_attribute AS a
				WHERE a.attrelid = to_regclass(required.relation_name)
					AND a.attname = required.column_name
					AND a.attnum > 0
					AND NOT a.attisdropped
					AND COALESCE(has_column_privilege(a.attrelid, a.attnum, 'SELECT'), false)
			)
		)
`

func Ready(ctx context.Context, pool *pgxpool.Pool) error {
	var ready bool
	if err := pool.QueryRow(ctx, readinessQuery).Scan(&ready); err != nil {
		return fmt.Errorf("check PostgreSQL readiness: %w", err)
	}
	if !ready {
		return schemaUnavailableError{}
	}
	return nil
}

type schemaUnavailableError struct{}

func (schemaUnavailableError) Error() string { return "Farm DB schema is not available for reading" }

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
