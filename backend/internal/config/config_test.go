package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadMigratorResolvesSQLDirectoryRelativeToConfig(t *testing.T) {
	path := useConfig(t, "migration_timeout: 2m\nmigrations_dir: versions/sql\n")
	t.Setenv("PROMOCODE_DATABASE_URL", "dbname=example")
	t.Setenv("PROMOCODE_MIGRATIONS_DIR", "")
	t.Setenv("PROMOCODE_MIGRATION_TIMEOUT", "")

	cfg, err := LoadMigrator()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(filepath.Dir(path), "versions", "sql"); cfg.MigrationsDir != want {
		t.Fatalf("migrations dir = %q, want %q", cfg.MigrationsDir, want)
	}
}

func TestReadKeepsFileError(t *testing.T) {
	t.Setenv("PROMOCODE_CONFIG_PATH", filepath.Join(t.TempDir(), "missing.yaml"))

	if _, err := read(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("want file-not-found error, got %v", err)
	}
}

func TestReadRedactsYAMLParseError(t *testing.T) {
	const secret = "example-sensitive-config-key"
	useConfig(t, secret+": first\n"+secret+": second\n")

	_, err := read()
	if err == nil {
		t.Fatal("duplicate YAML key was accepted")
	}
	if strings.Contains(err.Error(), secret) || !strings.Contains(err.Error(), "line 2") {
		t.Fatalf("want a parse error with a line number and no YAML contents, got %v", err)
	}
	if cause := errors.Unwrap(err); cause == nil || !strings.Contains(cause.Error(), secret) {
		t.Fatal("raw YAML error not preserved for unwrapping")
	}
}

func TestLoadRejectsImplicitDatabaseTarget(t *testing.T) {
	useConfig(t, `http_addr: ":8080"
db_max_conns: 8
startup_timeout: 5s
shutdown_timeout: 10s
migration_timeout: 2m
migrations_dir: migrations
database_url: "dbname=example"
`)
	for _, name := range []string{
		"PGHOST", "PGPORT", "PGDATABASE", "PGSERVICE",
		"PROMOCODE_HTTP_ADDR", "PROMOCODE_DB_MAX_CONNS", "PROMOCODE_STARTUP_TIMEOUT",
		"PROMOCODE_SHUTDOWN_TIMEOUT", "PROMOCODE_MIGRATION_TIMEOUT", "PROMOCODE_MIGRATIONS_DIR",
	} {
		t.Setenv(name, "")
	}
	t.Setenv("PROMOCODE_DATABASE_URL", " ")
	t.Setenv("PGUSER", "example")
	t.Setenv("PGSERVICEFILE", "example.conf")
	t.Setenv("PGHOSTADDR", "127.0.0.1")

	if _, err := LoadCoreService(); err == nil || !strings.Contains(err.Error(), "PROMOCODE_DATABASE_URL") {
		t.Fatalf("want an explicit database target error from LoadCoreService, got %v", err)
	}
	if _, err := LoadMigrator(); err == nil || !strings.Contains(err.Error(), "PROMOCODE_DATABASE_URL") {
		t.Fatalf("want an explicit database target error from LoadMigrator, got %v", err)
	}
}

func TestLoadCoreServiceRejectsInvalidEffectiveSettings(t *testing.T) {
	useConfig(t, `http_addr: ":8080"
db_max_conns: 8
startup_timeout: 5s
shutdown_timeout: 10s
`)
	t.Setenv("PROMOCODE_DATABASE_URL", "dbname=example")
	for _, name := range []string{
		"PROMOCODE_HTTP_ADDR", "PROMOCODE_DB_MAX_CONNS", "PROMOCODE_STARTUP_TIMEOUT", "PROMOCODE_SHUTDOWN_TIMEOUT",
		"PROMOCODE_CATALOG_WRITE_TOKEN", "PROMOCODE_AUTH_TOKEN_SECRET",
	} {
		t.Setenv(name, "")
	}

	for _, tc := range []struct {
		name  string
		env   string
		value string
	}{
		{name: "address without port", env: "PROMOCODE_HTTP_ADDR", value: "localhost"},
		{name: "port out of range", env: "PROMOCODE_HTTP_ADDR", value: ":65536"},
		{name: "no connections", env: "PROMOCODE_DB_MAX_CONNS", value: "0"},
		{name: "negative startup timeout", env: "PROMOCODE_STARTUP_TIMEOUT", value: "-1s"},
		{name: "invalid shutdown timeout", env: "PROMOCODE_SHUTDOWN_TIMEOUT", value: "later"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(tc.env, tc.value)
			if _, err := LoadCoreService(); err == nil || !strings.Contains(err.Error(), tc.env) {
				t.Fatalf("want validation error for %s, got %v", tc.env, err)
			}
		})
	}
}

func TestLoadCoreServiceCatalogWriteToken(t *testing.T) {
	useConfig(t, `http_addr: ":8080"
db_max_conns: 8
startup_timeout: 5s
shutdown_timeout: 10s
catalog_write_token: ignored-from-file
`)
	t.Setenv("PROMOCODE_DATABASE_URL", "dbname=example")
	for _, name := range []string{
		"PROMOCODE_HTTP_ADDR", "PROMOCODE_DB_MAX_CONNS", "PROMOCODE_STARTUP_TIMEOUT", "PROMOCODE_SHUTDOWN_TIMEOUT",
		"PROMOCODE_CATALOG_WRITE_TOKEN", "PROMOCODE_AUTH_TOKEN_SECRET",
	} {
		t.Setenv(name, "")
	}

	const (
		envName = "PROMOCODE_CATALOG_WRITE_TOKEN"
		token   = "Synthetic-only_Admin.Credential~+/012=="
	)
	for _, tc := range []struct {
		name      string
		value     string
		wantError string
	}{
		{name: "disabled"},
		{name: "preserved exactly", value: token},
		{name: "too short", value: "short-token", wantError: "at least 32 bytes"},
		{name: "leading whitespace", value: " " + token, wantError: "Bearer token alphabet"},
		{name: "trailing whitespace", value: token + "\t", wantError: "Bearer token alphabet"},
		{name: "internal whitespace", value: "A " + token, wantError: "Bearer token alphabet"},
		{name: "invalid character", value: "!" + token, wantError: "Bearer token alphabet"},
		{name: "internal equals", value: "A=" + token, wantError: "Bearer token alphabet"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(envName, tc.value)
			cfg, err := LoadCoreService()
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), envName) || !strings.Contains(err.Error(), tc.wantError) ||
					strings.Contains(err.Error(), tc.value) || strings.Contains(err.Error(), token) {
					t.Fatal("expected a safe token validation error")
				}
				return
			}
			if err != nil || cfg.CatalogWriteToken != tc.value {
				t.Fatal("expected the configured token to be preserved exactly")
			}
		})
	}
}

func TestLoadCoreServiceAuthTokenSecret(t *testing.T) {
	useConfig(t, `http_addr: ":8080"
db_max_conns: 8
startup_timeout: 5s
shutdown_timeout: 10s
auth_token_secret: ignored-from-file-even-when-at-least-32-bytes
`)
	t.Setenv("PROMOCODE_DATABASE_URL", "dbname=example")
	for _, name := range []string{
		"PROMOCODE_HTTP_ADDR", "PROMOCODE_DB_MAX_CONNS", "PROMOCODE_STARTUP_TIMEOUT", "PROMOCODE_SHUTDOWN_TIMEOUT",
		"PROMOCODE_CATALOG_WRITE_TOKEN", "PROMOCODE_AUTH_TOKEN_SECRET",
	} {
		t.Setenv(name, "")
	}

	const (
		envName = "PROMOCODE_AUTH_TOKEN_SECRET"
		secret  = "Synthetic-only_JWT!Signing#Key$0123456789"
	)
	for _, tc := range []struct {
		name      string
		value     string
		wantError string
	}{
		{name: "disabled and ignores yaml"},
		{name: "valid secret preserved exactly", value: secret},
		{name: "valid secret with internal space", value: "Synthetic passphrase with spaces 0123456789"},
		{name: "too short", value: "short-secret", wantError: "at least 32 bytes"},
		{name: "leading space", value: " " + secret, wantError: "leading or trailing whitespace"},
		{name: "trailing space", value: secret + " ", wantError: "leading or trailing whitespace"},
		{name: "trailing tab", value: secret + "\t", wantError: "leading or trailing whitespace"},
		{name: "internal newline control char", value: secret[:16] + "\n" + secret[16:], wantError: "control characters"},
		{name: "internal carriage return control char", value: secret[:16] + "\r" + secret[16:], wantError: "control characters"},
		{name: "internal tab control char", value: secret[:16] + "\t" + secret[16:], wantError: "control characters"},
		{name: "internal del control char", value: secret[:16] + "\x7f" + secret[16:], wantError: "control characters"},
		{name: "invalid utf-8", value: secret + string([]byte{0xff}), wantError: "valid UTF-8"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(envName, tc.value)
			cfg, err := LoadCoreService()
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), envName) || !strings.Contains(err.Error(), tc.wantError) ||
					strings.Contains(err.Error(), tc.value) || strings.Contains(err.Error(), secret) {
					t.Fatalf("expected safe auth secret validation error containing %q, got %v", tc.wantError, err)
				}
				return
			}
			if err != nil || cfg.AuthTokenSecret != tc.value {
				t.Fatalf("expected configured auth secret to be preserved exactly, got err=%v", err)
			}
		})
	}
}

func TestDatabaseURLAcceptsExplicitTargets(t *testing.T) {
	for _, name := range []string{"PROMOCODE_DATABASE_URL", "PGHOST", "PGPORT", "PGDATABASE", "PGSERVICE"} {
		t.Setenv(name, "")
	}
	for _, tc := range []struct {
		env   string
		value string
		want  string
	}{
		{env: "PROMOCODE_DATABASE_URL", value: "dbname=example", want: "dbname=example"},
		{env: "PGHOST", value: "127.0.0.1"},
		{env: "PGPORT", value: "5433"},
		{env: "PGDATABASE", value: "example"},
		{env: "PGSERVICE", value: "example"},
	} {
		t.Run(tc.env, func(t *testing.T) {
			t.Setenv(tc.env, tc.value)
			got, err := databaseURL()
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("database URL = %q, want %q", got, tc.want)
			}
		})
	}
}

func useConfig(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PROMOCODE_CONFIG_PATH", path)
	return path
}
