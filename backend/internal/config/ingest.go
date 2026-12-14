package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/viper"

	"github.com/lDizil/promocode-checker/backend/internal/ingest"
)

const (
	defaultIngestRunTimeout     = 2 * time.Minute
	defaultIngestRequestTimeout = 15 * time.Second
	defaultIngestRequestDelay   = 1 * time.Second
	defaultIngestMaxPages       = 1
	defaultIngestMaxItems       = 30
	maxIngestMaxPages           = 10
	maxIngestMaxItems           = 200
)

type Ingestor struct {
	Database         Database
	Interval         time.Duration
	RunTimeout       time.Duration
	RequestTimeout   time.Duration
	RequestDelay     time.Duration
	MaxPages         int
	MaxItems         int
	QuarantineStatus ingest.QuarantineStatus
	UserAgent        string
	Sources          []ingest.SourceConfig
}

type rawIngestConfig struct {
	Sources []rawIngestSource `mapstructure:"sources"`
}

type rawIngestSource struct {
	Key        string   `mapstructure:"key"`
	Adapter    string   `mapstructure:"adapter"`
	SourceKind string   `mapstructure:"source_kind"`
	Name       string   `mapstructure:"name"`
	URL        string   `mapstructure:"url"`
	Merchant   string   `mapstructure:"merchant"`
	Aliases    []string `mapstructure:"aliases"`
	Category   string   `mapstructure:"category"`
	Enabled    *bool    `mapstructure:"enabled"`
	IsOfficial bool     `mapstructure:"is_official"`
	MaxPages   int      `mapstructure:"max_pages"`
	MaxItems   int      `mapstructure:"max_items"`
}

func LoadIngestor() (Ingestor, error) {
	env, err := read()
	if err != nil {
		return Ingestor{}, err
	}

	dbCfg, err := loadIngestDatabase(env)
	if err != nil {
		return Ingestor{}, err
	}

	var raw rawIngestConfig
	if env.IsSet("ingest") {
		if err = env.UnmarshalKey("ingest", &raw); err != nil {
			return Ingestor{}, fmt.Errorf("parse ingest config: %w", err)
		}
	}

	interval, err := ingestDurationSetting(env, "ingest.interval", "PROMOCODE_INGEST_INTERVAL", 0, true)
	if err != nil {
		return Ingestor{}, err
	}
	runTimeout, err := ingestDurationSetting(env, "ingest.run_timeout", "PROMOCODE_INGEST_RUN_TIMEOUT", defaultIngestRunTimeout, false)
	if err != nil {
		return Ingestor{}, err
	}
	reqTimeout, err := ingestDurationSetting(env, "ingest.request_timeout", "PROMOCODE_INGEST_REQUEST_TIMEOUT", defaultIngestRequestTimeout, false)
	if err != nil {
		return Ingestor{}, err
	}
	reqDelay, err := ingestDurationSetting(env, "ingest.request_delay", "PROMOCODE_INGEST_REQUEST_DELAY", defaultIngestRequestDelay, true)
	if err != nil {
		return Ingestor{}, err
	}
	maxPages, err := ingestIntSetting(env, "ingest.max_pages_per_channel", "PROMOCODE_INGEST_MAX_PAGES_PER_CHANNEL", defaultIngestMaxPages, 1, maxIngestMaxPages)
	if err != nil {
		return Ingestor{}, err
	}
	maxItems, err := ingestIntSetting(env, "ingest.max_items_per_source", "PROMOCODE_INGEST_MAX_ITEMS_PER_SOURCE", defaultIngestMaxItems, 1, maxIngestMaxItems)
	if err != nil {
		return Ingestor{}, err
	}
	qStatus, err := quarantineStatusSetting(env)
	if err != nil {
		return Ingestor{}, err
	}

	sources, err := buildIngestSources(raw.Sources, maxPages, maxItems, qStatus)
	if err != nil {
		return Ingestor{}, err
	}

	return Ingestor{
		Database:         dbCfg,
		Interval:         interval,
		RunTimeout:       runTimeout,
		RequestTimeout:   reqTimeout,
		RequestDelay:     reqDelay,
		MaxPages:         maxPages,
		MaxItems:         maxItems,
		QuarantineStatus: qStatus,
		UserAgent:        strings.TrimSpace(env.GetString("ingest.user_agent")),
		Sources:          sources,
	}, nil
}

func loadIngestDatabase(env *viper.Viper) (Database, error) {
	if strings.TrimSpace(env.GetString("db_max_conns")) == "" {
		env.SetDefault("db_max_conns", "8")
	}
	if strings.TrimSpace(env.GetString("startup_timeout")) == "" {
		env.SetDefault("startup_timeout", "5s")
	}
	return loadDatabaseConfig(env)
}

func ingestDurationSetting(env *viper.Viper, yamlKey, envName string, def time.Duration, allowZero bool) (time.Duration, error) {
	valStr := strings.TrimSpace(env.GetString(yamlKey))
	if valStr == "" {
		return def, nil
	}
	d, err := time.ParseDuration(valStr)
	if err != nil || d < 0 || (!allowZero && d == 0) {
		if allowZero {
			return 0, fmt.Errorf("%s must be a non-negative duration", envName)
		}
		return 0, fmt.Errorf("%s must be a positive duration", envName)
	}
	return d, nil
}

func ingestIntSetting(env *viper.Viper, yamlKey, envName string, def, minVal, maxVal int) (int, error) {
	raw := strings.TrimSpace(env.GetString(yamlKey))
	if raw == "" {
		return def, nil
	}
	val, err := strconv.Atoi(raw)
	if err != nil || val < minVal || val > maxVal {
		return 0, fmt.Errorf("%s must be between %d and %d", envName, minVal, maxVal)
	}
	return val, nil
}

func quarantineStatusSetting(env *viper.Viper) (ingest.QuarantineStatus, error) {
	val := strings.TrimSpace(env.GetString("ingest.quarantine_status"))
	if val == "" {
		return ingest.QuarantinePending, nil
	}
	switch ingest.QuarantineStatus(val) {
	case ingest.QuarantinePending, ingest.QuarantineCheckOnly:
		return ingest.QuarantineStatus(val), nil
	default:
		return "", errors.New("PROMOCODE_INGEST_QUARANTINE_STATUS must be pending or check_only")
	}
}

func buildIngestSources(
	rawSources []rawIngestSource,
	defaultMaxPages, defaultMaxItems int,
	defaultQStatus ingest.QuarantineStatus,
) ([]ingest.SourceConfig, error) {
	out := make([]ingest.SourceConfig, 0, len(rawSources))
	for i := range rawSources {
		cfg, err := normalizeRawSource(&rawSources[i], defaultMaxPages, defaultMaxItems, defaultQStatus)
		if err != nil {
			return nil, err
		}
		out = append(out, cfg)
	}

	if envChannels := strings.TrimSpace(os.Getenv("PROMOCODE_INGEST_TELEGRAM_CHANNELS")); envChannels != "" {
		out = filterOutAdapter(out, ingest.AdapterTelegramChannel)
		for entry := range strings.SplitSeq(envChannels, ",") {
			channel, err := ingest.NormalizeTelegramChannel(entry, "")
			if err != nil {
				return nil, fmt.Errorf("PROMOCODE_INGEST_TELEGRAM_CHANNELS: %w", err)
			}
			out = append(out, ingest.SourceConfig{
				Key:         channel,
				AdapterKind: ingest.AdapterTelegramChannel,
				SourceKind:  ingest.SourceKindPartnerChannel,
				DisplayName: "@" + channel,
				URL:         "https://t.me/s/" + channel,
				Enabled:     true,
				MaxPages:    defaultMaxPages,
				MaxItems:    defaultMaxItems,
				Defaults: ingest.SourceDefaults{
					QuarantineStatus: defaultQStatus,
				},
			})
		}
	}

	if envPages := strings.TrimSpace(os.Getenv("PROMOCODE_INGEST_OFFICIAL_PAGES")); envPages != "" {
		out = filterOutAdapter(out, ingest.AdapterOfficialPage)
		for entry := range strings.SplitSeq(envPages, ",") {
			src, err := parseOfficialPageEnvEntry(entry, defaultQStatus)
			if err != nil {
				return nil, err
			}
			out = append(out, src)
		}
	}

	return out, nil
}

func normalizeRawSource(
	item *rawIngestSource,
	defaultMaxPages, defaultMaxItems int,
	defaultQStatus ingest.QuarantineStatus,
) (ingest.SourceConfig, error) {
	adapter := ingest.AdapterKind(strings.TrimSpace(item.Adapter))
	switch adapter {
	case ingest.AdapterTelegramChannel, ingest.AdapterOfficialPage:
	default:
		return ingest.SourceConfig{}, fmt.Errorf("unsupported ingest adapter %q", item.Adapter)
	}

	key, rawURL, err := resolveSourceKeyAndURL(adapter, item.Key, item.URL)
	if err != nil {
		return ingest.SourceConfig{}, err
	}
	sourceKind, err := resolveRawSourceKind(adapter, key, item.SourceKind, item.IsOfficial)
	if err != nil {
		return ingest.SourceConfig{}, err
	}

	enabled := true
	if item.Enabled != nil {
		enabled = *item.Enabled
	}
	maxPages := item.MaxPages
	if maxPages <= 0 {
		maxPages = defaultMaxPages
	}
	maxItems := item.MaxItems
	if maxItems <= 0 {
		maxItems = defaultMaxItems
	}

	return ingest.SourceConfig{
		Key:         key,
		AdapterKind: adapter,
		SourceKind:  sourceKind,
		DisplayName: strings.TrimSpace(item.Name),
		URL:         rawURL,
		Enabled:     enabled,
		MaxPages:    maxPages,
		MaxItems:    maxItems,
		Defaults: ingest.SourceDefaults{
			IsOfficial:          item.IsOfficial,
			DefaultMerchantName: strings.TrimSpace(item.Merchant),
			MerchantAliases:     item.Aliases,
			DefaultCategory:     strings.TrimSpace(item.Category),
			QuarantineStatus:    defaultQStatus,
		},
	}, nil
}

func resolveSourceKeyAndURL(adapter ingest.AdapterKind, rawKey, rawURL string) (key, resolvedURL string, err error) {
	key = strings.TrimSpace(rawKey)
	resolvedURL = strings.TrimSpace(rawURL)
	if adapter == ingest.AdapterTelegramChannel {
		channel, chErr := ingest.NormalizeTelegramChannel(key, resolvedURL)
		if chErr != nil {
			return "", "", chErr
		}
		key = channel
		if resolvedURL == "" {
			resolvedURL = "https://t.me/s/" + channel
		}
	}
	if key == "" {
		return "", "", errors.New("ingest source key must not be empty")
	}
	if _, urlErr := ingest.ValidateHTTPURL(resolvedURL); urlErr != nil {
		return "", "", fmt.Errorf("ingest source %q has invalid URL: %w", key, urlErr)
	}
	return key, resolvedURL, nil
}

func resolveRawSourceKind(adapter ingest.AdapterKind, key, rawKind string, isOfficial bool) (ingest.SourceKind, error) {
	sourceKind := ingest.SourceKind(strings.TrimSpace(rawKind))
	if sourceKind == "" {
		if adapter == ingest.AdapterOfficialPage || isOfficial {
			return ingest.SourceKindOfficialPage, nil
		}
		return ingest.SourceKindPartnerChannel, nil
	}
	switch sourceKind {
	case ingest.SourceKindPartnerAPI, ingest.SourceKindOfficialPage, ingest.SourceKindPartnerChannel, ingest.SourceKindUserSubmission, ingest.SourceKindUserForward:
		return sourceKind, nil
	default:
		return "", fmt.Errorf("ingest source %q has unsupported source_kind %q", key, sourceKind)
	}
}

func parseOfficialPageEnvEntry(entry string, defaultQStatus ingest.QuarantineStatus) (ingest.SourceConfig, error) {
	trimmed := strings.TrimSpace(entry)
	if trimmed == "" {
		return ingest.SourceConfig{}, errors.New("PROMOCODE_INGEST_OFFICIAL_PAGES contains empty entry")
	}
	var key, rawURL string
	if left, right, hasSep := strings.Cut(trimmed, "="); hasSep &&
		!strings.HasPrefix(trimmed, "http://") && !strings.HasPrefix(trimmed, "https://") {
		key = strings.TrimSpace(left)
		rawURL = strings.TrimSpace(right)
	} else {
		rawURL = trimmed
	}
	parsed, err := ingest.ValidateHTTPURL(rawURL)
	if err != nil {
		return ingest.SourceConfig{}, fmt.Errorf("PROMOCODE_INGEST_OFFICIAL_PAGES invalid entry %q: %w", entry, err)
	}
	if key == "" {
		key = strings.Trim(parsed.Hostname()+parsed.Path, "/")
	}
	return ingest.SourceConfig{
		Key:         key,
		AdapterKind: ingest.AdapterOfficialPage,
		SourceKind:  ingest.SourceKindOfficialPage,
		DisplayName: key,
		URL:         parsed.String(),
		Enabled:     true,
		Defaults: ingest.SourceDefaults{
			IsOfficial:       true,
			QuarantineStatus: defaultQStatus,
		},
	}, nil
}

func filterOutAdapter(sources []ingest.SourceConfig, kind ingest.AdapterKind) []ingest.SourceConfig {
	kept := make([]ingest.SourceConfig, 0, len(sources))
	for i := range sources {
		if sources[i].AdapterKind != kind {
			kept = append(kept, sources[i])
		}
	}
	return kept
}
