package database

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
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
