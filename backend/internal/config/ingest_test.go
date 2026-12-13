package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lDizil/promocode-checker/backend/internal/ingest"
)

func TestLoadIngestorYAMLAndEnvOverrides(t *testing.T) {
	useConfig(t, `db_max_conns: 4
startup_timeout: 5s
ingest:
  interval: "15m"
  run_timeout: "3m"
  request_timeout: "10s"
  request_delay: "500ms"
  max_pages_per_channel: 2
  max_items_per_source: 40
  quarantine_status: "pending"
  sources:
    - key: "yandex_lavka_tg"
      adapter: "telegram_channel"
      merchant: "Яндекс Лавка"
      is_official: true
`)
	t.Setenv("PROMOCODE_DATABASE_URL", "dbname=example")
	for _, name := range []string{
		"PROMOCODE_INGEST_INTERVAL", "PROMOCODE_INGEST_RUN_TIMEOUT", "PROMOCODE_INGEST_REQUEST_TIMEOUT",
		"PROMOCODE_INGEST_REQUEST_DELAY", "PROMOCODE_INGEST_MAX_PAGES_PER_CHANNEL", "PROMOCODE_INGEST_MAX_ITEMS_PER_SOURCE",
		"PROMOCODE_INGEST_QUARANTINE_STATUS", "PROMOCODE_INGEST_TELEGRAM_CHANNELS", "PROMOCODE_INGEST_OFFICIAL_PAGES",
	} {
		t.Setenv(name, "")
	}

	cfg, err := LoadIngestor()
	require.NoError(t, err)
	require.Equal(t, 15*time.Minute, cfg.Interval)
	require.Equal(t, 3*time.Minute, cfg.RunTimeout)
	require.Equal(t, 10*time.Second, cfg.RequestTimeout)
	require.Equal(t, 500*time.Millisecond, cfg.RequestDelay)
	require.Equal(t, 2, cfg.MaxPages)
	require.Equal(t, 40, cfg.MaxItems)
	require.Equal(t, ingest.QuarantinePending, cfg.QuarantineStatus)
	require.Len(t, cfg.Sources, 1)
	require.Equal(t, "https://t.me/s/yandex_lavka_tg", cfg.Sources[0].URL)
	require.Equal(t, ingest.SourceKindOfficialPage, cfg.Sources[0].SourceKind)

	t.Setenv("PROMOCODE_INGEST_INTERVAL", "0s")
	t.Setenv("PROMOCODE_INGEST_QUARANTINE_STATUS", "check_only")
	t.Setenv("PROMOCODE_INGEST_USER_AGENT", "CustomAgent/1.0")
	t.Setenv("PROMOCODE_INGEST_TELEGRAM_CHANNELS", "@kuper_ru, deals_ru")
	t.Setenv("PROMOCODE_INGEST_OFFICIAL_PAGES", "vkusvill=https://vkusvill.ru/offers/, http_shop=https://example.com/offers")

	overridden, err := LoadIngestor()
	require.NoError(t, err)
	require.Equal(t, time.Duration(0), overridden.Interval)
	require.Equal(t, ingest.QuarantineCheckOnly, overridden.QuarantineStatus)
	require.Equal(t, "CustomAgent/1.0", overridden.UserAgent)
	require.Len(t, overridden.Sources, 4)
	require.Equal(t, "kuper_ru", overridden.Sources[0].Key)
	require.Equal(t, ingest.QuarantineCheckOnly, overridden.Sources[0].Defaults.QuarantineStatus)
	require.Equal(t, "deals_ru", overridden.Sources[1].Key)
	require.Equal(t, "vkusvill", overridden.Sources[2].Key)
	require.Equal(t, "https://vkusvill.ru/offers/", overridden.Sources[2].URL)
	require.True(t, overridden.Sources[2].Defaults.IsOfficial)
	require.Equal(t, ingest.QuarantineCheckOnly, overridden.Sources[2].Defaults.QuarantineStatus)
	require.Equal(t, "http_shop", overridden.Sources[3].Key)
	require.Equal(t, "https://example.com/offers", overridden.Sources[3].URL)
}

func TestLoadIngestorRejectsInvalidValues(t *testing.T) {
	useConfig(t, "db_max_conns: 4\nstartup_timeout: 5s\n")
	t.Setenv("PROMOCODE_DATABASE_URL", "dbname=example")

	t.Setenv("PROMOCODE_INGEST_QUARANTINE_STATUS", "published")
	_, err := LoadIngestor()
	require.ErrorContains(t, err, "PROMOCODE_INGEST_QUARANTINE_STATUS")
}

func TestLoadIngestorAcceptsRepositoryConfigYAML(t *testing.T) {
	t.Setenv("PROMOCODE_CONFIG_PATH", "../../config.yaml")
	t.Setenv("PROMOCODE_DATABASE_URL", "dbname=example")
	for _, name := range []string{
		"PROMOCODE_INGEST_INTERVAL", "PROMOCODE_INGEST_RUN_TIMEOUT", "PROMOCODE_INGEST_REQUEST_TIMEOUT",
		"PROMOCODE_INGEST_REQUEST_DELAY", "PROMOCODE_INGEST_MAX_PAGES_PER_CHANNEL", "PROMOCODE_INGEST_MAX_ITEMS_PER_SOURCE",
		"PROMOCODE_INGEST_QUARANTINE_STATUS", "PROMOCODE_INGEST_USER_AGENT",
		"PROMOCODE_INGEST_TELEGRAM_CHANNELS", "PROMOCODE_INGEST_OFFICIAL_PAGES",
	} {
		t.Setenv(name, "")
	}

	cfg, err := LoadIngestor()
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(cfg.Sources), 8)
}
