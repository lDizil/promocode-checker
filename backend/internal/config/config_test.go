package config

import (
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

func TestLoadCoreServiceGuestAndRateLimitDefaultsAndValidation(t *testing.T) {
	clearGuestRateLimitEnv := func(t *testing.T) {
		t.Helper()
		for _, name := range []string{
			"PROMOCODE_HTTP_ADDR", "PROMOCODE_DB_MAX_CONNS", "PROMOCODE_STARTUP_TIMEOUT", "PROMOCODE_SHUTDOWN_TIMEOUT",
			"PROMOCODE_CATALOG_WRITE_TOKEN", "PROMOCODE_AUTH_TOKEN_SECRET",
			"PROMOCODE_GUEST_COOKIE_SECURE", "PROMOCODE_GUEST_SESSION_TTL", "PROMOCODE_GUEST_TOUCH_INTERVAL",
			"PROMOCODE_GUEST_RENEW_AFTER", "PROMOCODE_GUEST_ROTATE_AFTER", "PROMOCODE_GUEST_ROTATE_GRACE",
			"PROMOCODE_RATELIMIT_ENABLED", "PROMOCODE_RATELIMIT_MAX_KEYS",
		} {
			t.Setenv(name, "")
		}
		// Ensure PROMOCODE_TRUSTED_PROXIES is unset so SetDefault / YAML applies.
		t.Setenv("PROMOCODE_TRUSTED_PROXIES", "")
		if err := os.Unsetenv("PROMOCODE_TRUSTED_PROXIES"); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("minimal yaml preserves defaults", func(t *testing.T) {
		useConfig(t, "http_addr: \":8080\"\ndb_max_conns: 8\nstartup_timeout: 5s\nshutdown_timeout: 10s\n")
		t.Setenv("PROMOCODE_DATABASE_URL", "dbname=example")
		clearGuestRateLimitEnv(t)

		cfg, err := LoadCoreService()
		if err != nil {
			t.Fatal(err)
		}
		if !cfg.Guest.CookieSecure ||
			cfg.Guest.SessionTTL != 2160*time.Hour ||
			cfg.Guest.TouchInterval != time.Hour ||
			cfg.Guest.RenewAfter != 360*time.Hour ||
			cfg.Guest.RotateAfter != 720*time.Hour ||
			cfg.Guest.RotateGrace != 60*time.Second {
			t.Fatalf("unexpected guest defaults: %+v", cfg.Guest)
		}
		if !cfg.RateLimit.Enabled || cfg.RateLimit.MaxKeys != 100_000 {
			t.Fatalf("unexpected rate limit defaults: %+v", cfg.RateLimit)
		}
		wantProxies := []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32"), netip.MustParsePrefix("::1/128")}
		if len(cfg.TrustedProxies) != len(wantProxies) || cfg.TrustedProxies[0] != wantProxies[0] || cfg.TrustedProxies[1] != wantProxies[1] {
			t.Fatalf("unexpected trusted proxies defaults: %+v", cfg.TrustedProxies)
		}
	})

	t.Run("explicit empty PROMOCODE_TRUSTED_PROXIES trusts nobody", func(t *testing.T) {
		useConfig(t, "http_addr: \":8080\"\ndb_max_conns: 8\nstartup_timeout: 5s\nshutdown_timeout: 10s\ntrusted_proxies: \"127.0.0.1/32\"\n")
		t.Setenv("PROMOCODE_DATABASE_URL", "dbname=example")
		clearGuestRateLimitEnv(t)
		t.Setenv("PROMOCODE_TRUSTED_PROXIES", "")

		cfg, err := LoadCoreService()
		if err != nil {
			t.Fatal(err)
		}
		if len(cfg.TrustedProxies) != 0 {
			t.Fatalf("expected empty trusted proxies when PROMOCODE_TRUSTED_PROXIES=\"\", got %v", cfg.TrustedProxies)
		}
	})

	t.Run("trusted proxies parses multiple CIDRs", func(t *testing.T) {
		useConfig(t, "http_addr: \":8080\"\ndb_max_conns: 8\nstartup_timeout: 5s\nshutdown_timeout: 10s\n")
		t.Setenv("PROMOCODE_DATABASE_URL", "dbname=example")
		clearGuestRateLimitEnv(t)
		t.Setenv("PROMOCODE_TRUSTED_PROXIES", "127.0.0.1/32, 172.28.0.5/24, ::1/128")

		cfg, err := LoadCoreService()
		if err != nil {
			t.Fatal(err)
		}
		want := []netip.Prefix{
			netip.MustParsePrefix("127.0.0.1/32"),
			netip.MustParsePrefix("172.28.0.0/24"),
			netip.MustParsePrefix("::1/128"),
		}
		if len(cfg.TrustedProxies) != len(want) {
			t.Fatalf("got %v, want %v", cfg.TrustedProxies, want)
		}
		for i := range want {
			if cfg.TrustedProxies[i] != want[i] {
				t.Fatalf("proxy[%d] = %v, want %v", i, cfg.TrustedProxies[i], want[i])
			}
		}
	})

	t.Run("rejects invalid booleans, CIDR, max_keys, and guest threshold invariants", func(t *testing.T) {
		useConfig(t, "http_addr: \":8080\"\ndb_max_conns: 8\nstartup_timeout: 5s\nshutdown_timeout: 10s\n")
		t.Setenv("PROMOCODE_DATABASE_URL", "dbname=example")

		cases := []struct {
			name string
			env  map[string]string
			want string
		}{
			{name: "cookie secure typo", env: map[string]string{"PROMOCODE_GUEST_COOKIE_SECURE": "treu"}, want: "PROMOCODE_GUEST_COOKIE_SECURE"},
			{name: "ratelimit enabled typo", env: map[string]string{"PROMOCODE_RATELIMIT_ENABLED": "yes"}, want: "PROMOCODE_RATELIMIT_ENABLED"},
			{name: "ratelimit max_keys zero", env: map[string]string{"PROMOCODE_RATELIMIT_MAX_KEYS": "0"}, want: "PROMOCODE_RATELIMIT_MAX_KEYS"},
			{name: "ratelimit max_keys too high", env: map[string]string{"PROMOCODE_RATELIMIT_MAX_KEYS": "1000001"}, want: "PROMOCODE_RATELIMIT_MAX_KEYS"},
			{name: "ratelimit max_keys non-int", env: map[string]string{"PROMOCODE_RATELIMIT_MAX_KEYS": "abc"}, want: "PROMOCODE_RATELIMIT_MAX_KEYS"},
			{name: "invalid trusted proxy CIDR", env: map[string]string{"PROMOCODE_TRUSTED_PROXIES": "127.0.0.1"}, want: "PROMOCODE_TRUSTED_PROXIES"},
			{name: "ttl below 1m", env: map[string]string{"PROMOCODE_GUEST_SESSION_TTL": "30s"}, want: "PROMOCODE_GUEST_SESSION_TTL"},
			{name: "touch > renew", env: map[string]string{"PROMOCODE_GUEST_TOUCH_INTERVAL": "400h"}, want: "PROMOCODE_GUEST_TOUCH_INTERVAL"},
			{name: "renew >= rotate", env: map[string]string{"PROMOCODE_GUEST_RENEW_AFTER": "720h"}, want: "PROMOCODE_GUEST_RENEW_AFTER"},
			{name: "rotate >= ttl", env: map[string]string{"PROMOCODE_GUEST_ROTATE_AFTER": "2160h"}, want: "PROMOCODE_GUEST_ROTATE_AFTER"},
			{name: "grace >= rotate", env: map[string]string{"PROMOCODE_GUEST_ROTATE_GRACE": "800h"}, want: "PROMOCODE_GUEST_ROTATE_GRACE"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				clearGuestRateLimitEnv(t)
				for k, v := range tc.env {
					t.Setenv(k, v)
				}
				_, err := LoadCoreService()
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("expected error containing %q, got %v", tc.want, err)
				}
			})
		}
	})

	t.Run("default repository config.yaml loads cleanly", func(t *testing.T) {
		clearGuestRateLimitEnv(t)
		t.Setenv("PROMOCODE_DATABASE_URL", "dbname=example")
		t.Setenv("PROMOCODE_CONFIG_PATH", filepath.Join("..", "..", "config.yaml"))

		cfg, err := LoadCoreService()
		if err != nil {
			t.Fatal(err)
		}
		if !cfg.Guest.CookieSecure || cfg.RateLimit.MaxKeys != 100_000 || len(cfg.TrustedProxies) != 2 {
			t.Fatalf("unexpected repo config.yaml values: %+v", cfg)
		}
	})
}

func TestLoadCoreServiceFarmConfig(t *testing.T) {
	useConfig(t, `http_addr: ":8080"
db_max_conns: 8
startup_timeout: 5s
shutdown_timeout: 10s
farm_service_token: ignored-from-file-even-when-32-bytes-long
`)
	t.Setenv("PROMOCODE_DATABASE_URL", "dbname=example")
	clearFarmEnv := func(t *testing.T) {
		t.Helper()
		for _, name := range []string{
			"PROMOCODE_HTTP_ADDR", "PROMOCODE_DB_MAX_CONNS", "PROMOCODE_STARTUP_TIMEOUT", "PROMOCODE_SHUTDOWN_TIMEOUT",
			"PROMOCODE_CATALOG_WRITE_TOKEN", "PROMOCODE_AUTH_TOKEN_SECRET",
			"PROMOCODE_FARM_BASE_URL", "PROMOCODE_FARM_SERVICE_TOKEN",
			"PROMOCODE_FARM_REQUEST_TIMEOUT", "PROMOCODE_FARM_CHECK_TIMEOUT",
			"PROMOCODE_VERIFICATION_CACHE_TTL", "PROMOCODE_VERIFICATION_POLL_INTERVAL",
			"PROMOCODE_RECHECK_ENABLED", "PROMOCODE_RECHECK_INTERVAL",
			"PROMOCODE_RECHECK_FRESHNESS_TTL", "PROMOCODE_RECHECK_BATCH_SIZE",
			"PROMOCODE_RECHECK_MAX_ACTIVE_GLOBAL",
		} {
			t.Setenv(name, "")
		}
	}

	t.Run("defaults disabled with safe durations", func(t *testing.T) {
		clearFarmEnv(t)
		cfg, err := LoadCoreService()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Farm.BaseURL != "" || cfg.Farm.ServiceToken != "" ||
			cfg.Farm.RequestTimeout != 10*time.Second ||
			cfg.Farm.CheckTimeout != 90*time.Second ||
			cfg.Farm.CacheTTL != 6*time.Hour ||
			cfg.Farm.PollInterval != 5*time.Second ||
			cfg.Farm.RecheckEnabled ||
			cfg.Farm.RecheckInterval != 15*time.Minute ||
			cfg.Farm.RecheckFreshnessTTL != 24*time.Hour ||
			cfg.Farm.RecheckBatchSize != 5 ||
			cfg.Farm.RecheckMaxActiveGlobal != 20 {
			t.Fatalf("unexpected farm defaults: %+v", cfg.Farm)
		}
	})

	const token = "Synthetic-only_Farm.ServiceToken~+/012=="

	t.Run("enabled requires env service token and ignores yaml secret", func(t *testing.T) {
		clearFarmEnv(t)
		t.Setenv("PROMOCODE_FARM_BASE_URL", "http://127.0.0.1:8090/")
		if _, err := LoadCoreService(); err == nil || !strings.Contains(err.Error(), "PROMOCODE_FARM_SERVICE_TOKEN") {
			t.Fatalf("expected missing token error, got %v", err)
		}

		t.Setenv("PROMOCODE_FARM_SERVICE_TOKEN", token)
		t.Setenv("PROMOCODE_FARM_REQUEST_TIMEOUT", "12s")
		t.Setenv("PROMOCODE_FARM_CHECK_TIMEOUT", "120s")
		t.Setenv("PROMOCODE_VERIFICATION_CACHE_TTL", "4h")
		t.Setenv("PROMOCODE_VERIFICATION_POLL_INTERVAL", "3s")
		t.Setenv("PROMOCODE_RECHECK_ENABLED", "true")
		t.Setenv("PROMOCODE_RECHECK_INTERVAL", "10m")
		t.Setenv("PROMOCODE_RECHECK_FRESHNESS_TTL", "12h")
		t.Setenv("PROMOCODE_RECHECK_BATCH_SIZE", "12")
		t.Setenv("PROMOCODE_RECHECK_MAX_ACTIVE_GLOBAL", "40")
		cfg, err := LoadCoreService()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Farm.BaseURL != "http://127.0.0.1:8090" || cfg.Farm.ServiceToken != token ||
			cfg.Farm.RequestTimeout != 12*time.Second || cfg.Farm.CheckTimeout != 120*time.Second ||
			cfg.Farm.CacheTTL != 4*time.Hour || cfg.Farm.PollInterval != 3*time.Second ||
			!cfg.Farm.RecheckEnabled || cfg.Farm.RecheckInterval != 10*time.Minute ||
			cfg.Farm.RecheckFreshnessTTL != 12*time.Hour || cfg.Farm.RecheckBatchSize != 12 ||
			cfg.Farm.RecheckMaxActiveGlobal != 40 {
			t.Fatalf("unexpected configured farm settings: %+v", cfg.Farm)
		}
	})

	t.Run("rejects invalid base URL, short token, and non-positive durations", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			env  map[string]string
			want string
		}{
			{name: "bad scheme", env: map[string]string{"PROMOCODE_FARM_BASE_URL": "ftp://farm.local", "PROMOCODE_FARM_SERVICE_TOKEN": token}, want: "PROMOCODE_FARM_BASE_URL"},
			{name: "short token", env: map[string]string{"PROMOCODE_FARM_BASE_URL": "http://127.0.0.1:8090", "PROMOCODE_FARM_SERVICE_TOKEN": "short"}, want: "PROMOCODE_FARM_SERVICE_TOKEN"},
			{name: "bad request timeout", env: map[string]string{"PROMOCODE_FARM_REQUEST_TIMEOUT": "0s"}, want: "PROMOCODE_FARM_REQUEST_TIMEOUT"},
			{name: "bad check timeout", env: map[string]string{"PROMOCODE_FARM_CHECK_TIMEOUT": "-5s"}, want: "PROMOCODE_FARM_CHECK_TIMEOUT"},
			{name: "bad cache ttl", env: map[string]string{"PROMOCODE_VERIFICATION_CACHE_TTL": "0s"}, want: "PROMOCODE_VERIFICATION_CACHE_TTL"},
			{name: "bad poll interval", env: map[string]string{"PROMOCODE_VERIFICATION_POLL_INTERVAL": "invalid"}, want: "PROMOCODE_VERIFICATION_POLL_INTERVAL"},
			{name: "bad recheck enabled", env: map[string]string{"PROMOCODE_RECHECK_ENABLED": "yep"}, want: "PROMOCODE_RECHECK_ENABLED"},
			{name: "bad recheck interval", env: map[string]string{"PROMOCODE_RECHECK_INTERVAL": "0s"}, want: "PROMOCODE_RECHECK_INTERVAL"},
			{name: "bad recheck freshness ttl", env: map[string]string{"PROMOCODE_RECHECK_FRESHNESS_TTL": "-1h"}, want: "PROMOCODE_RECHECK_FRESHNESS_TTL"},
			{name: "recheck batch size zero", env: map[string]string{"PROMOCODE_RECHECK_BATCH_SIZE": "0"}, want: "PROMOCODE_RECHECK_BATCH_SIZE"},
			{name: "recheck batch size above 50", env: map[string]string{"PROMOCODE_RECHECK_BATCH_SIZE": "51"}, want: "PROMOCODE_RECHECK_BATCH_SIZE"},
			{name: "recheck max active zero", env: map[string]string{"PROMOCODE_RECHECK_MAX_ACTIVE_GLOBAL": "0"}, want: "PROMOCODE_RECHECK_MAX_ACTIVE_GLOBAL"},
			{name: "recheck max active above 100", env: map[string]string{"PROMOCODE_RECHECK_MAX_ACTIVE_GLOBAL": "101"}, want: "PROMOCODE_RECHECK_MAX_ACTIVE_GLOBAL"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				clearFarmEnv(t)
				for k, v := range tc.env {
					t.Setenv(k, v)
				}
				_, err := LoadCoreService()
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("expected error containing %q, got %v", tc.want, err)
				}
			})
		}
	})
}

func TestLoadSeeder(t *testing.T) {
	useConfig(t, "db_max_conns: 6\nstartup_timeout: 7s\n")
	t.Setenv("PROMOCODE_DATABASE_URL", "dbname=example")
	t.Setenv("PROMOCODE_DB_MAX_CONNS", "")
	t.Setenv("PROMOCODE_STARTUP_TIMEOUT", "")

	cfg, err := LoadSeeder()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.URL != "dbname=example" || cfg.MaxConns != 6 || cfg.StartupTimeout != 7*time.Second {
		t.Fatalf("unexpected seeder config: %+v", cfg)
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
