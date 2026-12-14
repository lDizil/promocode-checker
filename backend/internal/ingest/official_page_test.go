package ingest

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestOfficialPageAdapterDetectsHashChangesAndIgnoresDynamicNonces(t *testing.T) {
	legalHTML, err := os.ReadFile(filepath.Join("testdata", "official_yandex_legal.html"))
	require.NoError(t, err)
	offersHTML, err := os.ReadFile(filepath.Join("testdata", "official_vkusvill_offers.html"))
	require.NoError(t, err)

	var phase atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/legal/promocode_eda":
			body := string(legalHTML)
			switch phase.Load() {
			case 1:
				// Only dynamic nonce changed -> change_hash must stay identical!
				body = strings.ReplaceAll(body, "AAA111", "BBB222")
			case 2:
				// Actual rule text changed -> change_hash must change!
				body = strings.ReplaceAll(body, "Аптеки", "Аптеки, Цветы")
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(body))
		case "/offers/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(offersHTML)
		case "/waf":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<html><head><meta http-equiv="refresh" content="0; url=/exhkqyad"></head></html>`))
		case "/forbidden":
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer srv.Close()

	fetcher := NewHTTPFetcher(FetchOptions{RequestDelay: 0, Client: srv.Client()})
	adapter := NewOfficialPageAdapter(fetcher)
	adapter.now = func() time.Time { return time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC) }

	legalSrc := SourceConfig{
		Key:        "yandex.ru/legal/promocode_eda",
		SourceKind: SourceKindOfficialPage,
		URL:        srv.URL + "/legal/promocode_eda",
	}

	// 1. Initial fetch.
	res1, err := adapter.Collect(t.Context(), legalSrc, SourceState{})
	require.NoError(t, err)
	require.Equal(t, CollectStatusOK, res1.Status)
	require.NotNil(t, res1.Snapshot)
	require.NotEmpty(t, res1.Snapshot.ContentHash)
	require.Contains(t, res1.Snapshot.Excerpt, "Магазин Яндекса")

	// 2. Nonce rotation only -> hash matches -> CollectStatusUnchanged.
	phase.Store(1)
	res2, err := adapter.Collect(t.Context(), legalSrc, SourceState{LastChangeHash: &res1.Snapshot.ContentHash})
	require.NoError(t, err)
	require.Equal(t, CollectStatusUnchanged, res2.Status)
	require.Equal(t, res1.Snapshot.ContentHash, res2.Snapshot.ContentHash)

	// 3. Real rules edit -> hash differs -> CollectStatusOK.
	phase.Store(2)
	res3, err := adapter.Collect(t.Context(), legalSrc, SourceState{LastChangeHash: &res1.Snapshot.ContentHash})
	require.NoError(t, err)
	require.Equal(t, CollectStatusOK, res3.Status)
	require.NotEqual(t, res1.Snapshot.ContentHash, res3.Snapshot.ContentHash)

	// 4. Official offers page yields promo code RawItem.
	vvRes, err := adapter.Collect(t.Context(), SourceConfig{
		Key:        "vkusvill.ru/offers",
		SourceKind: SourceKindOfficialPage,
		URL:        srv.URL + "/offers/",
	}, SourceState{})
	require.NoError(t, err)
	require.Len(t, vvRes.Items, 1)
	require.Equal(t, []string{"VV200"}, vvRes.Items[0].CodeHints)

	// 5. Passive WAF / 403 detection without bypass.
	wafRes, err := adapter.Collect(t.Context(), SourceConfig{Key: "waf", URL: srv.URL + "/waf"}, SourceState{})
	require.NoError(t, err)
	require.Equal(t, CollectStatusBlocked, wafRes.Status)
	require.Equal(t, "servicepipe_js_challenge", wafRes.BlockReason)

	forbRes, err := adapter.Collect(t.Context(), SourceConfig{Key: "forbidden", URL: srv.URL + "/forbidden"}, SourceState{})
	require.NoError(t, err)
	require.Equal(t, CollectStatusBlocked, forbRes.Status)
	require.Equal(t, "http_403", forbRes.BlockReason)
}
