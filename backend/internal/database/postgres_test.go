package database

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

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

			if _, ok := errors.AsType[*pgconn.ParseConfigError](err); !ok {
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

			if _, ok := errors.AsType[*pgconn.ConnectError](err); !ok {
				t.Fatalf("want a PostgreSQL connection error as the cause, got %v", err)
			}
			if strings.Contains(err.Error(), secret) || !strings.Contains(err.Error(), "connect to PostgreSQL") {
				t.Fatalf("want a safe diagnostic without connection details, got %v", err)
			}
		})
	}
}

func TestOpenPoolAndMigrationDBConnectToPostgreSQL(t *testing.T) {
	dsn := os.Getenv("PROMOCODE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set PROMOCODE_TEST_DATABASE_URL to test live PostgreSQL connectivity")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	pool, err := OpenPool(ctx, dsn, 2)
	if err != nil {
		t.Fatalf("OpenPool failed: %v", err)
	}
	t.Cleanup(pool.Close)

	if err = pool.Ping(ctx); err != nil {
		t.Fatalf("pool.Ping failed: %v", err)
	}
	if err = Ready(ctx, pool); err != nil {
		t.Fatalf("Ready failed on migrated PostgreSQL database: %v", err)
	}

	db, err := OpenMigrationDB(ctx, dsn)
	if err != nil {
		t.Fatalf("OpenMigrationDB failed: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	if err = db.PingContext(ctx); err != nil {
		t.Fatalf("db.PingContext failed: %v", err)
	}
}
