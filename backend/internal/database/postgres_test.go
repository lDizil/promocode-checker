package database

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestPostgresConnectionErrors(t *testing.T) {
	openers := []struct {
		name string
		open func(context.Context, string) error
	}{
		{
			name: "pool",
			open: func(ctx context.Context, dsn string) error {
				_, err := OpenPool(ctx, dsn, 1)
				return err
			},
		},
		{
			name: "migration",
			open: func(ctx context.Context, dsn string) error {
				_, err := OpenMigrationDB(ctx, dsn)
				return err
			},
		},
	}
	for _, opener := range openers {
		t.Run(opener.name+"/parse", func(t *testing.T) {
			const secret = "example-sensitive-port-value"
			err := opener.open(t.Context(), "postgres://demo@localhost:"+secret+"/demo")

			var cause *pgconn.ParseConfigError
			if !errors.As(err, &cause) {
				t.Fatalf("want a PostgreSQL config error as the cause, got %v", err)
			}
			if strings.Contains(err.Error(), secret) || !strings.Contains(err.Error(), "PostgreSQL connection configuration") {
				t.Fatalf("want a safe diagnostic without connection details, got %v", err)
			}
		})
		t.Run(opener.name+"/connect", func(t *testing.T) {
			const secret = "example-sensitive-db-name"
			dsn := "postgres://demo@localhost:5432/" + secret + "?sslmode=disable&host=" + url.QueryEscape(t.TempDir())
			err := opener.open(t.Context(), dsn)

			var cause *pgconn.ConnectError
			if !errors.As(err, &cause) {
				t.Fatalf("want a PostgreSQL connection error as the cause, got %v", err)
			}
			if strings.Contains(err.Error(), secret) || !strings.Contains(err.Error(), "connect to PostgreSQL") {
				t.Fatalf("want a safe diagnostic without connection details, got %v", err)
			}
		})
	}
}
