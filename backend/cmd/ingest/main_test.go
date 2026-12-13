package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lDizil/promocode-checker/backend/internal/ingest"
)

func TestParseFlagsAndSelectSources(t *testing.T) {
	opts, err := parseFlags([]string{"-once", "-interval", "10m", "-source", "kuper_ru"})
	require.NoError(t, err)
	require.True(t, opts.once)
	require.Equal(t, 10*time.Minute, opts.interval)
	require.Equal(t, "kuper_ru", opts.sourceKey)

	_, err = parseFlags([]string{"-interval", "-5s"})
	require.Error(t, err)

	_, err = parseFlags([]string{"extra-arg"})
	require.Error(t, err)

	sources := []ingest.SourceConfig{
		{Key: "yandex_lavka_tg", Enabled: true},
		{Key: "kuper_ru", Enabled: false},
	}
	selected, err := selectSources(sources, "kuper_ru")
	require.NoError(t, err)
	require.Len(t, selected, 1)
	require.True(t, selected[0].Enabled)

	_, err = selectSources(sources, "unknown")
	require.Error(t, err)
}
