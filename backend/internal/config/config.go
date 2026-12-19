package config

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	neturl "net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/spf13/viper"
)

type CoreService struct {
	HTTP              HTTP
	Database          Database
	Guest             GuestConfig
	RateLimit         RateLimitConfig
	Farm              FarmConfig
	TrustedProxies    []netip.Prefix
	CatalogWriteToken string
	AuthTokenSecret   string
}

type FarmConfig struct {
	BaseURL                string
	ServiceToken           string
	RequestTimeout         time.Duration
	CheckTimeout           time.Duration
	CacheTTL               time.Duration
	PollInterval           time.Duration
	RecheckEnabled         bool
	RecheckInterval        time.Duration
	RecheckFreshnessTTL    time.Duration
	RecheckBatchSize       int
	RecheckMaxActiveGlobal int
}

type HTTP struct {
	Addr            string
	ShutdownTimeout time.Duration
}

type Database struct {
	URL            string
	MaxConns       int32
	StartupTimeout time.Duration
}

type GuestConfig struct {
	CookieSecure  bool
	SessionTTL    time.Duration
	TouchInterval time.Duration
	RenewAfter    time.Duration
	RotateAfter   time.Duration
	RotateGrace   time.Duration
}

type RateLimitConfig struct {
	Enabled bool
	MaxKeys int
}

type Migrator struct {
	DatabaseURL   string
	MigrationsDir string
	Timeout       time.Duration
}

func LoadCoreService() (CoreService, error) {
	env, err := read()
	if err != nil {
		return CoreService{}, err
	}

	httpCfg, err := loadHTTPConfig(env)
	if err != nil {
		return CoreService{}, err
	}
	dbCfg, err := loadDatabaseConfig(env)
	if err != nil {
		return CoreService{}, err
	}
	guestCfg, err := loadGuestConfig(env)
	if err != nil {
		return CoreService{}, err
	}
	rateLimitCfg, err := loadRateLimitConfig(env)
	if err != nil {
		return CoreService{}, err
	}
	farmCfg, err := loadFarmConfig(env)
	if err != nil {
		return CoreService{}, err
	}
	trustedProxies, err := loadTrustedProxies(env)
	if err != nil {
		return CoreService{}, err
	}
	writeToken, err := catalogWriteToken()
	if err != nil {
		return CoreService{}, err
	}
	authSecret, err := authTokenSecret()
	if err != nil {
		return CoreService{}, err
	}

	return CoreService{
		HTTP:              httpCfg,
		Database:          dbCfg,
		Guest:             guestCfg,
		RateLimit:         rateLimitCfg,
		Farm:              farmCfg,
		TrustedProxies:    trustedProxies,
		CatalogWriteToken: writeToken,
		AuthTokenSecret:   authSecret,
	}, nil
}

func loadHTTPConfig(env *viper.Viper) (HTTP, error) {
	addr := env.GetString("http_addr")
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return HTTP{}, errors.New("PROMOCODE_HTTP_ADDR must be host:port")
	}
	if number, parseErr := strconv.Atoi(port); parseErr != nil || number < 1 || number > 65535 {
		return HTTP{}, errors.New("PROMOCODE_HTTP_ADDR port must be between 1 and 65535")
	}
	shutdown, err := duration(env, "shutdown_timeout", "PROMOCODE_SHUTDOWN_TIMEOUT")
	if err != nil {
		return HTTP{}, err
	}
	return HTTP{Addr: addr, ShutdownTimeout: shutdown}, nil
}

func loadDatabaseConfig(env *viper.Viper) (Database, error) {
	maxConns, err := strconv.ParseInt(env.GetString("db_max_conns"), 10, 32)
	if err != nil || maxConns < 1 || maxConns > 100 {
		return Database{}, errors.New("PROMOCODE_DB_MAX_CONNS must be between 1 and 100")
	}
	startup, err := duration(env, "startup_timeout", "PROMOCODE_STARTUP_TIMEOUT")
	if err != nil {
		return Database{}, err
	}
	dbURL, err := databaseURL()
	if err != nil {
		return Database{}, err
	}
	return Database{
		URL:            dbURL,
		MaxConns:       int32(maxConns),
		StartupTimeout: startup,
	}, nil
}

func loadGuestConfig(env *viper.Viper) (GuestConfig, error) {
	cookieSecure, err := strictBool(env, "guest_cookie_secure", "PROMOCODE_GUEST_COOKIE_SECURE")
	if err != nil {
		return GuestConfig{}, err
	}
	sessionTTL, err := duration(env, "guest_session_ttl", "PROMOCODE_GUEST_SESSION_TTL")
	if err != nil {
		return GuestConfig{}, err
	}
	if sessionTTL < time.Minute {
		return GuestConfig{}, errors.New("PROMOCODE_GUEST_SESSION_TTL must be at least 1m")
	}
	touchInterval, err := duration(env, "guest_touch_interval", "PROMOCODE_GUEST_TOUCH_INTERVAL")
	if err != nil {
		return GuestConfig{}, err
	}
	renewAfter, err := duration(env, "guest_renew_after", "PROMOCODE_GUEST_RENEW_AFTER")
	if err != nil {
		return GuestConfig{}, err
	}
	rotateAfter, err := duration(env, "guest_rotate_after", "PROMOCODE_GUEST_ROTATE_AFTER")
	if err != nil {
		return GuestConfig{}, err
	}
	rotateGrace, err := duration(env, "guest_rotate_grace", "PROMOCODE_GUEST_ROTATE_GRACE")
	if err != nil {
		return GuestConfig{}, err
	}

	if touchInterval > renewAfter {
		return GuestConfig{}, errors.New("PROMOCODE_GUEST_TOUCH_INTERVAL must be less than or equal to PROMOCODE_GUEST_RENEW_AFTER")
	}
	if renewAfter >= rotateAfter {
		return GuestConfig{}, errors.New("PROMOCODE_GUEST_RENEW_AFTER must be less than PROMOCODE_GUEST_ROTATE_AFTER")
	}
	if rotateAfter >= sessionTTL {
		return GuestConfig{}, errors.New("PROMOCODE_GUEST_ROTATE_AFTER must be less than PROMOCODE_GUEST_SESSION_TTL")
	}
	if rotateGrace >= rotateAfter {
		return GuestConfig{}, errors.New("PROMOCODE_GUEST_ROTATE_GRACE must be less than PROMOCODE_GUEST_ROTATE_AFTER")
	}

	return GuestConfig{
		CookieSecure:  cookieSecure,
		SessionTTL:    sessionTTL,
		TouchInterval: touchInterval,
		RenewAfter:    renewAfter,
		RotateAfter:   rotateAfter,
		RotateGrace:   rotateGrace,
	}, nil
}

func loadRateLimitConfig(env *viper.Viper) (RateLimitConfig, error) {
	enabled, err := strictBool(env, "ratelimit_enabled", "PROMOCODE_RATELIMIT_ENABLED")
	if err != nil {
		return RateLimitConfig{}, err
	}
	maxKeys, err := strconv.ParseInt(strings.TrimSpace(env.GetString("ratelimit_max_keys")), 10, 64)
	if err != nil || maxKeys < 1 || maxKeys > 1_000_000 {
		return RateLimitConfig{}, errors.New("PROMOCODE_RATELIMIT_MAX_KEYS must be between 1 and 1000000")
	}
	return RateLimitConfig{
		Enabled: enabled,
		MaxKeys: int(maxKeys),
	}, nil
}

func loadTrustedProxies(env *viper.Viper) ([]netip.Prefix, error) {
	raw, hasEnv := os.LookupEnv("PROMOCODE_TRUSTED_PROXIES")
	if !hasEnv {
		raw = env.GetString("trusted_proxies")
	}

	var prefixes []netip.Prefix
	for part := range strings.SplitSeq(raw, ",") {
		trimmed := strings.TrimSpace(part)
		if trimmed == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(trimmed)
		if err != nil {
			return nil, errors.New("PROMOCODE_TRUSTED_PROXIES must contain valid CIDR prefixes")
		}
		if prefix.Addr().Is4In6() && prefix.Bits() >= 96 {
			prefix = netip.PrefixFrom(prefix.Addr().Unmap(), prefix.Bits()-96)
		}
		prefixes = append(prefixes, prefix.Masked())
	}
	return prefixes, nil
}

func strictBool(env *viper.Viper, key, name string) (bool, error) {
	value, err := strconv.ParseBool(env.GetString(key))
	if err != nil {
		return false, fmt.Errorf("%s must be a boolean (true or false)", name)
	}
	return value, nil
}

var bearerTokenPattern = regexp.MustCompile(`^[A-Za-z0-9._~+/-]+=*$`)

func catalogWriteToken() (string, error) {
	return bearerEnvToken("PROMOCODE_CATALOG_WRITE_TOKEN")
}

func farmServiceToken() (string, error) {
	return bearerEnvToken("PROMOCODE_FARM_SERVICE_TOKEN")
}

func bearerEnvToken(name string) (string, error) {
	value := os.Getenv(name)
	if value == "" {
		return "", nil
	}
	if len(value) < 32 {
		return "", errors.New(name + " must be at least 32 bytes")
	}
	if !bearerTokenPattern.MatchString(value) {
		return "", errors.New(name + " must use the Bearer token alphabet without whitespace")
	}
	return value, nil
}

func loadFarmConfig(env *viper.Viper) (FarmConfig, error) {
	baseURL, err := parseFarmBaseURL(env)
	if err != nil {
		return FarmConfig{}, err
	}
	serviceToken, err := farmServiceToken()
	if err != nil {
		return FarmConfig{}, err
	}
	if baseURL != "" && serviceToken == "" {
		return FarmConfig{}, errors.New("PROMOCODE_FARM_SERVICE_TOKEN is required when PROMOCODE_FARM_BASE_URL is set")
	}

	reqTimeout, err := duration(env, "farm_request_timeout", "PROMOCODE_FARM_REQUEST_TIMEOUT")
	if err != nil {
		return FarmConfig{}, err
	}
	checkTimeout, err := duration(env, "farm_check_timeout", "PROMOCODE_FARM_CHECK_TIMEOUT")
	if err != nil {
		return FarmConfig{}, err
	}
	cacheTTL, err := duration(env, "verification_cache_ttl", "PROMOCODE_VERIFICATION_CACHE_TTL")
	if err != nil {
		return FarmConfig{}, err
	}
	pollInterval, err := duration(env, "verification_poll_interval", "PROMOCODE_VERIFICATION_POLL_INTERVAL")
	if err != nil {
		return FarmConfig{}, err
	}
	recheckCfg, err := loadRecheckConfig(env)
	if err != nil {
		return FarmConfig{}, err
	}

	return FarmConfig{
		BaseURL:                baseURL,
		ServiceToken:           serviceToken,
		RequestTimeout:         reqTimeout,
		CheckTimeout:           checkTimeout,
		CacheTTL:               cacheTTL,
		PollInterval:           pollInterval,
		RecheckEnabled:         recheckCfg.enabled,
		RecheckInterval:        recheckCfg.interval,
		RecheckFreshnessTTL:    recheckCfg.freshnessTTL,
		RecheckBatchSize:       recheckCfg.batchSize,
		RecheckMaxActiveGlobal: recheckCfg.maxActiveGlobal,
	}, nil
}

type recheckConfig struct {
	enabled         bool
	interval        time.Duration
	freshnessTTL    time.Duration
	batchSize       int
	maxActiveGlobal int
}

func loadRecheckConfig(env *viper.Viper) (recheckConfig, error) {
	enabled, err := strictBool(env, "recheck_enabled", "PROMOCODE_RECHECK_ENABLED")
	if err != nil {
		return recheckConfig{}, err
	}
	interval, err := duration(env, "recheck_interval", "PROMOCODE_RECHECK_INTERVAL")
	if err != nil {
		return recheckConfig{}, err
	}
	freshnessTTL, err := duration(env, "recheck_freshness_ttl", "PROMOCODE_RECHECK_FRESHNESS_TTL")
	if err != nil {
		return recheckConfig{}, err
	}
	batchSize, err := strconv.ParseInt(strings.TrimSpace(env.GetString("recheck_batch_size")), 10, 64)
	if err != nil || batchSize < 1 || batchSize > 50 {
		return recheckConfig{}, errors.New("PROMOCODE_RECHECK_BATCH_SIZE must be between 1 and 50")
	}
	maxActiveGlobal, err := strconv.ParseInt(strings.TrimSpace(env.GetString("recheck_max_active_global")), 10, 64)
	if err != nil || maxActiveGlobal < 1 || maxActiveGlobal > 100 {
		return recheckConfig{}, errors.New("PROMOCODE_RECHECK_MAX_ACTIVE_GLOBAL must be between 1 and 100")
	}
	return recheckConfig{
		enabled:         enabled,
		interval:        interval,
		freshnessTTL:    freshnessTTL,
		batchSize:       int(batchSize),
		maxActiveGlobal: int(maxActiveGlobal),
	}, nil
}

func parseFarmBaseURL(env *viper.Viper) (string, error) {
	rawBaseURL, hasEnv := os.LookupEnv("PROMOCODE_FARM_BASE_URL")
	if !hasEnv {
		rawBaseURL = env.GetString("farm_base_url")
	}
	baseURL := strings.TrimSpace(rawBaseURL)
	if baseURL == "" {
		return "", nil
	}
	parsed, err := neturl.Parse(baseURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
		parsed.Hostname() == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errors.New("PROMOCODE_FARM_BASE_URL must be a valid HTTP(S) URL without credentials, query, or fragment")
	}
	return strings.TrimRight(baseURL, "/"), nil
}

func authTokenSecret() (string, error) {
	const name = "PROMOCODE_AUTH_TOKEN_SECRET"
	value := os.Getenv(name)
	if value == "" {
		return "", nil
	}
	if len(value) < 32 {
		return "", errors.New(name + " must be at least 32 bytes")
	}
	if !utf8.ValidString(value) {
		return "", errors.New(name + " must be valid UTF-8")
	}
	if strings.TrimSpace(value) != value {
		return "", errors.New(name + " must not have leading or trailing whitespace")
	}
	if strings.ContainsFunc(value, unicode.IsControl) {
		return "", errors.New(name + " must not contain control characters")
	}
	return value, nil
}

func LoadSeeder() (Database, error) {
	env, err := read()
	if err != nil {
		return Database{}, err
	}
	if strings.TrimSpace(env.GetString("db_max_conns")) == "" {
		env.SetDefault("db_max_conns", "4")
	}
	if strings.TrimSpace(env.GetString("startup_timeout")) == "" {
		env.SetDefault("startup_timeout", "5s")
	}
	return loadDatabaseConfig(env)
}

func LoadMigrator() (Migrator, error) {
	env, err := read()
	if err != nil {
		return Migrator{}, err
	}

	timeout, err := duration(env, "migration_timeout", "PROMOCODE_MIGRATION_TIMEOUT")
	if err != nil {
		return Migrator{}, err
	}

	dir := strings.TrimSpace(env.GetString("migrations_dir"))
	if dir == "" {
		return Migrator{}, errors.New("migrations_dir must not be empty")
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(filepath.Dir(env.ConfigFileUsed()), dir)
	}
	url, err := databaseURL()
	if err != nil {
		return Migrator{}, err
	}

	return Migrator{
		DatabaseURL:   url,
		MigrationsDir: dir,
		Timeout:       timeout,
	}, nil
}

func databaseURL() (string, error) {
	if url := os.Getenv("PROMOCODE_DATABASE_URL"); strings.TrimSpace(url) != "" {
		return url, nil
	}

	for _, name := range []string{"PGHOST", "PGPORT", "PGDATABASE", "PGSERVICE"} {
		if strings.TrimSpace(os.Getenv(name)) != "" {
			return "", nil
		}
	}
	return "", errors.New("set PROMOCODE_DATABASE_URL or one of PGHOST, PGPORT, PGDATABASE, PGSERVICE to select a PostgreSQL target")
}

func read() (*viper.Viper, error) {
	path := os.Getenv("PROMOCODE_CONFIG_PATH")
	if path == "" {
		path = "config.yaml"
	}

	env := viper.New()
	env.SetDefault("guest_cookie_secure", "true")
	env.SetDefault("guest_session_ttl", "2160h")
	env.SetDefault("guest_touch_interval", "1h")
	env.SetDefault("guest_renew_after", "360h")
	env.SetDefault("guest_rotate_after", "720h")
	env.SetDefault("guest_rotate_grace", "60s")
	env.SetDefault("trusted_proxies", "127.0.0.1/32,::1/128")
	env.SetDefault("ratelimit_enabled", "true")
	env.SetDefault("ratelimit_max_keys", "100000")
	env.SetDefault("farm_base_url", "")
	env.SetDefault("farm_request_timeout", "10s")
	env.SetDefault("farm_check_timeout", "90s")
	env.SetDefault("verification_cache_ttl", "6h")
	env.SetDefault("verification_poll_interval", "5s")
	env.SetDefault("recheck_enabled", "false")
	env.SetDefault("recheck_interval", "15m")
	env.SetDefault("recheck_freshness_ttl", "24h")
	env.SetDefault("recheck_batch_size", "5")
	env.SetDefault("recheck_max_active_global", "20")
	env.SetConfigFile(path)
	env.SetConfigType("yaml")
	env.SetEnvPrefix("PROMOCODE")
	env.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	env.AutomaticEnv()
	if err := env.ReadInConfig(); err != nil {
		if parseErr, ok := errors.AsType[viper.ConfigParseError](err); ok {
			message := fmt.Sprintf("cannot parse backend YAML config %q", path)
			if match := yamlErrorLine.FindStringSubmatch(parseErr.Unwrap().Error()); match != nil {
				message += " at line " + match[1]
			}
			return nil, &yamlConfigError{message: message, cause: err}
		}
		return nil, fmt.Errorf("cannot read backend YAML config %q: %w", path, err)
	}
	return env, nil
}

var yamlErrorLine = regexp.MustCompile(`^yaml: (?:unmarshal errors:\n {2})?line (\d+):`)

type yamlConfigError struct {
	message string
	cause   error
}

func (e *yamlConfigError) Error() string { return e.message }

func (e *yamlConfigError) Unwrap() error { return e.cause }

func duration(env *viper.Viper, key, name string) (time.Duration, error) {
	value, err := time.ParseDuration(env.GetString(key))
	if err != nil || value <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration", name)
	}
	return value, nil
}
