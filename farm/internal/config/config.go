package config

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/viper"

	farmcrypto "github.com/lDizil/promocode-checker/farm/internal/crypto"
)

type ControlPlane struct {
	HTTP                 HTTPConfig
	GRPC                 GRPCConfig
	Database             DatabaseConfig
	Reaper               ReaperConfig
	SessionEncryptionKey []byte
	ConsumerToken        string
	AdminToken           string
	NodeToken            string
	HeartbeatIntervalSec int32
}

type HTTPConfig struct {
	Addr            string
	ShutdownTimeout time.Duration
}

type GRPCConfig struct {
	Addr         string
	TLSCertFile  string
	TLSKeyFile   string
	ClientCAFile string
}

type DatabaseConfig struct {
	URL            string
	MaxConns       int32
	StartupTimeout time.Duration
}

type ReaperConfig struct {
	Interval               time.Duration
	NodeHeartbeatTTL       time.Duration
	LeaseGracePeriod       time.Duration
	ExpiredSessionCooldown time.Duration
}

type Migrator struct {
	DatabaseURL   string
	MigrationsDir string
	Timeout       time.Duration
}

var bearerTokenPattern = regexp.MustCompile(`^[A-Za-z0-9._~+/-]+=*$`)

func LoadControlPlane() (ControlPlane, error) {
	env, err := read()
	if err != nil {
		return ControlPlane{}, err
	}

	httpCfg, err := loadHTTPConfig(env)
	if err != nil {
		return ControlPlane{}, err
	}
	grpcCfg, err := loadGRPCConfig(env)
	if err != nil {
		return ControlPlane{}, err
	}
	dbCfg, err := loadDatabaseConfig(env)
	if err != nil {
		return ControlPlane{}, err
	}
	reaperCfg, err := loadReaperConfig(env)
	if err != nil {
		return ControlPlane{}, err
	}
	encKey, err := loadEncryptionKey()
	if err != nil {
		return ControlPlane{}, err
	}
	consumerToken, err := requiredToken("FARM_CONSUMER_TOKEN")
	if err != nil {
		return ControlPlane{}, err
	}
	adminToken, err := requiredToken("FARM_ADMIN_TOKEN")
	if err != nil {
		return ControlPlane{}, err
	}
	nodeToken, err := requiredToken("FARM_NODE_TOKEN")
	if err != nil {
		return ControlPlane{}, err
	}
	hbSec, err := strconv.ParseInt(strings.TrimSpace(env.GetString("heartbeat_interval_sec")), 10, 32)
	if err != nil || hbSec < 5 || hbSec > 300 {
		return ControlPlane{}, errors.New("FARM_HEARTBEAT_INTERVAL_SEC must be between 5 and 300")
	}

	return ControlPlane{
		HTTP:                 httpCfg,
		GRPC:                 grpcCfg,
		Database:             dbCfg,
		Reaper:               reaperCfg,
		SessionEncryptionKey: encKey,
		ConsumerToken:        consumerToken,
		AdminToken:           adminToken,
		NodeToken:            nodeToken,
		HeartbeatIntervalSec: int32(hbSec),
	}, nil
}

func LoadMigrator() (Migrator, error) {
	env, err := read()
	if err != nil {
		return Migrator{}, err
	}

	timeout, err := positiveDuration(env, "migration_timeout", "FARM_MIGRATION_TIMEOUT")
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

	dbURL, err := databaseURL()
	if err != nil {
		return Migrator{}, err
	}

	return Migrator{
		DatabaseURL:   dbURL,
		MigrationsDir: dir,
		Timeout:       timeout,
	}, nil
}

func loadHTTPConfig(env *viper.Viper) (HTTPConfig, error) {
	addr := strings.TrimSpace(env.GetString("http_addr"))
	if err := validateHostPort(addr, "FARM_HTTP_ADDR"); err != nil {
		return HTTPConfig{}, err
	}
	shutdown, err := positiveDuration(env, "shutdown_timeout", "FARM_SHUTDOWN_TIMEOUT")
	if err != nil {
		return HTTPConfig{}, err
	}
	return HTTPConfig{Addr: addr, ShutdownTimeout: shutdown}, nil
}

func loadGRPCConfig(env *viper.Viper) (GRPCConfig, error) {
	addr := strings.TrimSpace(env.GetString("grpc_addr"))
	if err := validateHostPort(addr, "FARM_GRPC_ADDR"); err != nil {
		return GRPCConfig{}, err
	}
	certFile := strings.TrimSpace(os.Getenv("FARM_GRPC_TLS_CERT_FILE"))
	keyFile := strings.TrimSpace(os.Getenv("FARM_GRPC_TLS_KEY_FILE"))
	caFile := strings.TrimSpace(os.Getenv("FARM_GRPC_TLS_CLIENT_CA_FILE"))

	if (certFile == "") != (keyFile == "") {
		return GRPCConfig{}, errors.New("FARM_GRPC_TLS_CERT_FILE and FARM_GRPC_TLS_KEY_FILE must both be set")
	}
	if caFile != "" && certFile == "" {
		return GRPCConfig{}, errors.New("FARM_GRPC_TLS_CLIENT_CA_FILE requires FARM_GRPC_TLS_CERT_FILE and FARM_GRPC_TLS_KEY_FILE")
	}

	return GRPCConfig{
		Addr:         addr,
		TLSCertFile:  certFile,
		TLSKeyFile:   keyFile,
		ClientCAFile: caFile,
	}, nil
}

func loadDatabaseConfig(env *viper.Viper) (DatabaseConfig, error) {
	maxConns, err := strconv.ParseInt(strings.TrimSpace(env.GetString("db_max_conns")), 10, 32)
	if err != nil || maxConns < 1 || maxConns > 100 {
		return DatabaseConfig{}, errors.New("FARM_DB_MAX_CONNS must be between 1 and 100")
	}
	startup, err := positiveDuration(env, "startup_timeout", "FARM_STARTUP_TIMEOUT")
	if err != nil {
		return DatabaseConfig{}, err
	}
	dbURL, err := databaseURL()
	if err != nil {
		return DatabaseConfig{}, err
	}
	return DatabaseConfig{
		URL:            dbURL,
		MaxConns:       int32(maxConns),
		StartupTimeout: startup,
	}, nil
}

func loadReaperConfig(env *viper.Viper) (ReaperConfig, error) {
	interval, err := positiveDuration(env, "reaper_interval", "FARM_REAPER_INTERVAL")
	if err != nil {
		return ReaperConfig{}, err
	}
	hbTTL, err := positiveDuration(env, "node_heartbeat_ttl", "FARM_NODE_HEARTBEAT_TTL")
	if err != nil {
		return ReaperConfig{}, err
	}
	leaseGrace, err := positiveDuration(env, "lease_grace_period", "FARM_LEASE_GRACE_PERIOD")
	if err != nil {
		return ReaperConfig{}, err
	}
	sessionCooldown, err := positiveDuration(env, "expired_session_cooldown", "FARM_EXPIRED_SESSION_COOLDOWN")
	if err != nil {
		return ReaperConfig{}, err
	}
	return ReaperConfig{
		Interval:               interval,
		NodeHeartbeatTTL:       hbTTL,
		LeaseGracePeriod:       leaseGrace,
		ExpiredSessionCooldown: sessionCooldown,
	}, nil
}

func loadEncryptionKey() ([]byte, error) {
	raw := os.Getenv("FARM_SESSION_ENCRYPTION_KEY")
	if strings.TrimSpace(raw) == "" {
		return nil, errors.New("FARM_SESSION_ENCRYPTION_KEY is required (32-byte base64 or 64-char hex)")
	}
	key, err := farmcrypto.ParseKey(raw)
	if err != nil {
		return nil, errors.New("FARM_SESSION_ENCRYPTION_KEY must decode to exactly 32 bytes (base64 or 64-char hex)")
	}
	return key, nil
}

func requiredToken(name string) (string, error) {
	value := os.Getenv(name)
	if value == "" {
		return "", fmt.Errorf("%s is required", name)
	}
	if len(value) < 32 {
		return "", fmt.Errorf("%s must be at least 32 bytes", name)
	}
	if !bearerTokenPattern.MatchString(value) {
		return "", fmt.Errorf("%s must use the Bearer token alphabet without whitespace", name)
	}
	return value, nil
}

func validateHostPort(addr, envName string) error {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("%s must be host:port", envName)
	}
	number, parseErr := strconv.Atoi(port)
	if parseErr != nil || number < 1 || number > 65535 {
		return fmt.Errorf("%s port must be between 1 and 65535", envName)
	}
	return nil
}

func databaseURL() (string, error) {
	if url := os.Getenv("FARM_DATABASE_URL"); strings.TrimSpace(url) != "" {
		return url, nil
	}
	for _, name := range []string{"PGHOST", "PGPORT", "PGDATABASE", "PGSERVICE"} {
		if strings.TrimSpace(os.Getenv(name)) != "" {
			return "", nil
		}
	}
	return "", errors.New("set FARM_DATABASE_URL or one of PGHOST, PGPORT, PGDATABASE, PGSERVICE to select a PostgreSQL target")
}

func read() (*viper.Viper, error) {
	path := os.Getenv("FARM_CONFIG_PATH")
	if path == "" {
		path = "config.yaml"
	}

	env := viper.New()
	env.SetDefault("http_addr", "127.0.0.1:8090")
	env.SetDefault("grpc_addr", "127.0.0.1:9090")
	env.SetDefault("db_max_conns", "10")
	env.SetDefault("startup_timeout", "5s")
	env.SetDefault("shutdown_timeout", "10s")
	env.SetDefault("migration_timeout", "2m")
	env.SetDefault("migrations_dir", "migrations")
	env.SetDefault("reaper_interval", "10s")
	env.SetDefault("node_heartbeat_ttl", "45s")
	env.SetDefault("lease_grace_period", "15s")
	env.SetDefault("expired_session_cooldown", "60s")
	env.SetDefault("heartbeat_interval_sec", "15")

	env.SetConfigFile(path)
	env.SetConfigType("yaml")
	env.SetEnvPrefix("FARM")
	env.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	env.AutomaticEnv()

	if err := env.ReadInConfig(); err != nil {
		if parseErr, ok := errors.AsType[viper.ConfigParseError](err); ok {
			message := fmt.Sprintf("cannot parse farm YAML config %q", path)
			if match := yamlErrorLine.FindStringSubmatch(parseErr.Unwrap().Error()); match != nil {
				message += " at line " + match[1]
			}
			return nil, &yamlConfigError{message: message, cause: err}
		}
		return nil, fmt.Errorf("cannot read farm YAML config %q: %w", path, err)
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

func positiveDuration(env *viper.Viper, key, name string) (time.Duration, error) {
	value, err := time.ParseDuration(strings.TrimSpace(env.GetString(key)))
	if err != nil || value <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration", name)
	}
	return value, nil
}
