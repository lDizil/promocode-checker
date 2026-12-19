package config

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeTempConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func setValidControlPlaneEnv(t *testing.T, cfgPath string) {
	t.Helper()
	t.Setenv("FARM_CONFIG_PATH", cfgPath)
	t.Setenv("FARM_DATABASE_URL", "postgres://user:pass@127.0.0.1:5432/farm?sslmode=disable")
	t.Setenv("FARM_SESSION_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32))))
	t.Setenv("FARM_CONSUMER_TOKEN", strings.Repeat("c", 40))
	t.Setenv("FARM_ADMIN_TOKEN", strings.Repeat("a", 40))
	t.Setenv("FARM_NODE_TOKEN", strings.Repeat("n", 40))
	t.Setenv("FARM_GRPC_TLS_CERT_FILE", "")
	t.Setenv("FARM_GRPC_TLS_KEY_FILE", "")
	t.Setenv("FARM_GRPC_TLS_CLIENT_CA_FILE", "")
}

func TestLoadControlPlaneSuccess(t *testing.T) {
	cfgPath := writeTempConfig(t, `
http_addr: "127.0.0.1:18090"
grpc_addr: "127.0.0.1:19090"
db_max_conns: 6
startup_timeout: 5s
shutdown_timeout: 8s
reaper_interval: 5s
node_heartbeat_ttl: 30s
lease_grace_period: 15s
expired_session_cooldown: 60s
heartbeat_interval_sec: 10
`)
	setValidControlPlaneEnv(t, cfgPath)

	cfg, err := LoadControlPlane()
	require.NoError(t, err)
	assert.Equal(t, "127.0.0.1:18090", cfg.HTTP.Addr)
	assert.Equal(t, "127.0.0.1:19090", cfg.GRPC.Addr)
	assert.Equal(t, int32(6), cfg.Database.MaxConns)
	assert.Len(t, cfg.SessionEncryptionKey, 32)
	assert.Equal(t, int32(10), cfg.HeartbeatIntervalSec)
}

func TestLoadControlPlaneFailsFastOnMissingSecrets(t *testing.T) {
	cfgPath := writeTempConfig(t, "http_addr: 127.0.0.1:8090\ngrpc_addr: 127.0.0.1:9090\n")

	cases := []struct {
		name    string
		envName string
		value   string
	}{
		{name: "missing encryption key", envName: "FARM_SESSION_ENCRYPTION_KEY", value: ""},
		{name: "invalid encryption key", envName: "FARM_SESSION_ENCRYPTION_KEY", value: "too-short"},
		{name: "missing consumer token", envName: "FARM_CONSUMER_TOKEN", value: ""},
		{name: "short admin token", envName: "FARM_ADMIN_TOKEN", value: "short"},
		{name: "missing node token", envName: "FARM_NODE_TOKEN", value: ""},
		{name: "partial tls config", envName: "FARM_GRPC_TLS_CERT_FILE", value: "/tmp/cert.pem"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setValidControlPlaneEnv(t, cfgPath)
			t.Setenv(tc.envName, tc.value)
			_, err := LoadControlPlane()
			require.Error(t, err)
		})
	}
}

func TestLoadMigrator(t *testing.T) {
	cfgPath := writeTempConfig(t, "migration_timeout: 30s\nmigrations_dir: migrations\n")
	t.Setenv("FARM_CONFIG_PATH", cfgPath)
	t.Setenv("FARM_DATABASE_URL", "postgres://u:p@127.0.0.1:5432/farm?sslmode=disable")

	cfg, err := LoadMigrator()
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(filepath.Dir(cfgPath), "migrations"), cfg.MigrationsDir)
}
