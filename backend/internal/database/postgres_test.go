package database

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestOpenPoolRedactsInvalidConnectionConfiguration(t *testing.T) {
	const secret = "example-sensitive-port-value"
	_, err := OpenPool(context.Background(), "postgres://demo@localhost:"+secret+"/demo", 1)

	var cause *pgconn.ParseConfigError
	if !errors.As(err, &cause) {
		t.Fatalf("want a PostgreSQL config error as the cause, got %v", err)
	}
	if strings.Contains(err.Error(), secret) || !strings.Contains(err.Error(), "PostgreSQL connection configuration") {
		t.Fatalf("want a safe diagnostic without connection details, got %v", err)
	}
}
