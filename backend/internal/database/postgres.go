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
	SELECT COALESCE(has_table_privilege(to_regclass('merchants'), 'SELECT'), false)
		AND COALESCE(has_table_privilege(to_regclass('promo_codes'), 'SELECT'), false)
		AND COALESCE(has_table_privilege(to_regclass('promo_checks'), 'SELECT'), false)
		AND COALESCE(has_table_privilege(to_regclass('feature_flags'), 'SELECT'), false)
		AND COALESCE(has_table_privilege(to_regclass('users'), 'SELECT'), false)
		AND COALESCE(has_table_privilege(to_regclass('offer_history'), 'SELECT'), false)
		AND COALESCE(has_table_privilege(to_regclass('guest_sessions'), 'SELECT'), false)
		AND COALESCE(has_table_privilege(to_regclass('ingest_sources'), 'SELECT'), false)
		AND COALESCE(has_table_privilege(to_regclass('ingest_source_changes'), 'SELECT'), false)
		AND COALESCE(has_table_privilege(to_regclass('promo_submissions'), 'SELECT'), false)
		AND COALESCE(has_table_privilege(to_regclass('promo_feedback'), 'SELECT'), false)
		AND COALESCE(has_table_privilege(to_regclass('public_merchants'), 'SELECT'), false)
		AND COALESCE(has_table_privilege(to_regclass('public_promo_codes'), 'SELECT'), false)
		AND COALESCE(has_table_privilege(to_regclass('public_offers'), 'SELECT'), false)
		AND COALESCE(has_table_privilege(to_regclass('public_merchant_profiles'), 'SELECT'), false)
		AND NOT EXISTS (
			SELECT 1
			FROM (VALUES
				('merchants', 'archived_at'),
				('merchants', 'featured'),
				('merchants', 'slug'),
				('promo_codes', 'offer_type'),
				('promo_codes', 'lifecycle'),
				('promo_codes', 'available_in_rf'),
				('promo_codes', 'requirements'),
				('promo_codes', 'ad_erid'),
				('promo_codes', 'eligibility'),
				('promo_codes', 'how_to_get'),
				('promo_codes', 'submitted_by_guest_session_id'),
				('promo_codes', 'source_adapter'),
				('promo_codes', 'source_key'),
				('promo_codes', 'external_id'),
				('promo_codes', 'raw_excerpt'),
				('promo_checks', 'guest_session_id'),
				('promo_checks', 'farm_job_id'),
				('promo_checks', 'idempotency_key'),
				('promo_checks', 'merchant_slug'),
				('promo_checks', 'requested_platform'),
				('promo_checks', 'requested_customer_type'),
				('promo_checks', 'region'),
				('promo_checks', 'priority'),
				('promo_checks', 'expires_at'),
				('promo_checks', 'updated_at'),
				('offer_history', 'id'),
				('offer_history', 'offer_id'),
				('offer_history', 'event_type'),
				('guest_sessions', 'id'),
				('guest_sessions', 'token_hash'),
				('guest_sessions', 'prev_token_hash'),
				('guest_sessions', 'prev_token_expires_at'),
				('guest_sessions', 'created_at'),
				('guest_sessions', 'last_seen_at'),
				('guest_sessions', 'token_rotated_at'),
				('guest_sessions', 'expires_at'),
				('ingest_sources', 'id'),
				('ingest_sources', 'adapter_kind'),
				('ingest_sources', 'source_key'),
				('ingest_source_changes', 'id'),
				('ingest_source_changes', 'ingest_source_id'),
				('promo_submissions', 'id'),
				('promo_submissions', 'guest_session_id'),
				('promo_submissions', 'merchant_id'),
				('promo_submissions', 'submitted_merchant_name'),
				('promo_submissions', 'code'),
				('promo_submissions', 'benefit_note'),
				('promo_submissions', 'status'),
				('promo_submissions', 'is_personal_suspected'),
				('promo_submissions', 'promo_code_id'),
				('promo_submissions', 'rejection_reason'),
				('promo_submissions', 'moderated_at'),
				('promo_submissions', 'created_at'),
				('promo_submissions', 'source_adapter'),
				('promo_submissions', 'source_key'),
				('promo_submissions', 'external_id'),
				('promo_submissions', 'ingest_source_kind'),
				('promo_submissions', 'ingest_source_name'),
				('promo_submissions', 'change_hash'),
				('promo_submissions', 'raw_excerpt'),
				('promo_submissions', 'source_seen_at'),
				('promo_feedback', 'id'),
				('promo_feedback', 'promo_code_id'),
				('promo_feedback', 'guest_session_id'),
				('promo_feedback', 'verdict'),
				('promo_feedback', 'reason'),
				('promo_feedback', 'comment'),
				('promo_feedback', 'created_at'),
				('promo_feedback', 'updated_at'),
				('public_merchants', 'verification_enabled'),
				('public_promo_codes', 'verification_enabled'),
				('public_offers', 'id'),
				('public_offers', 'offer_type'),
				('public_offers', 'effective_lifecycle'),
				('public_merchant_profiles', 'category_slug'),
				('public_merchant_profiles', 'offer_count'),
				('users', 'id'),
				('users', 'auth_subject'),
				('users', 'role')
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
