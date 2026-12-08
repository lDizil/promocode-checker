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
	"unicode"
	"unicode/utf8"

	"github.com/spf13/viper"
)

type CoreService struct {
	HTTP              HTTP
	Database          Database
	CatalogWriteToken string
	AuthTokenSecret   string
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

	addr := env.GetString("http_addr")
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return CoreService{}, errors.New("PROMOCODE_HTTP_ADDR must be host:port")
	}
	if number, parseErr := strconv.Atoi(port); parseErr != nil || number < 1 || number > 65535 {
		return CoreService{}, errors.New("PROMOCODE_HTTP_ADDR port must be between 1 and 65535")
	}

	maxConns, err := strconv.ParseInt(env.GetString("db_max_conns"), 10, 32)
	if err != nil || maxConns < 1 || maxConns > 100 {
		return CoreService{}, errors.New("PROMOCODE_DB_MAX_CONNS must be between 1 and 100")
	}
	startup, err := duration(env, "startup_timeout", "PROMOCODE_STARTUP_TIMEOUT")
	if err != nil {
		return CoreService{}, err
	}
	shutdown, err := duration(env, "shutdown_timeout", "PROMOCODE_SHUTDOWN_TIMEOUT")
	if err != nil {
		return CoreService{}, err
	}

	url, err := databaseURL()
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
		HTTP: HTTP{
			Addr:            addr,
			ShutdownTimeout: shutdown,
		},
		Database: Database{
			URL:            url,
			MaxConns:       int32(maxConns),
			StartupTimeout: startup,
		},
		CatalogWriteToken: writeToken,
		AuthTokenSecret:   authSecret,
	}, nil
}

var bearerTokenPattern = regexp.MustCompile(`^[A-Za-z0-9._~+/-]+=*$`)

func catalogWriteToken() (string, error) {
	const name = "PROMOCODE_CATALOG_WRITE_TOKEN"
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
	env.SetConfigFile(path)
	env.SetConfigType("yaml")
	env.SetEnvPrefix("PROMOCODE")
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
