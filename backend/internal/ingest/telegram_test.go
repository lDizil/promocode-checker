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

func TestTelegramWebAdapterParsesFixturesAndPaginates(t *testing.T) {
	lavkaHTML, err := os.ReadFile(filepath.Join("testdata", "telegram_yandex_lavka.html"))
	require.NoError(t, err)
	kuperHTML, err := os.ReadFile(filepath.Join("testdata", "telegram_kuper.html"))
	require.NoError(t, err)

	var reqCount atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqCount.Add(1)
		switch r.URL.Path {
		case "/s/yandex_lavka_tg":
			if r.URL.Query().Get("before") == "2320" {
				_, _ = w.Write([]byte(`<div class="tgme_channel_info"></div>`))
				return
			}
			_, _ = w.Write(lavkaHTML)
		case "/s/kuper_ru":
			_, _ = w.Write(kuperHTML)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	fetcher := NewHTTPFetcher(FetchOptions{RequestDelay: 0, Client: srv.Client()})
	adapter := NewTelegramWebAdapter(fetcher, srv.URL)
	adapter.now = func() time.Time { return time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC) }

	// Lavka: respects cursor stop and skips media-only message without text.
	res, err := adapter.Collect(t.Context(), SourceConfig{
		Key:        "yandex_lavka_tg",
		SourceKind: SourceKindOfficialPage,
		URL:        "https://t.me/s/yandex_lavka_tg",
		MaxPages:   2,
		MaxItems:   10,
		Defaults:   SourceDefaults{IsOfficial: true},
	}, SourceState{})
	require.NoError(t, err)
	require.Equal(t, CollectStatusOK, res.Status)
	require.Len(t, res.Items, 2)
	require.Equal(t, "msg_2320", res.Items[0].ExternalID)
	require.Equal(t, []string{"LAVKA25"}, res.Items[0].CodeHints)
	require.Equal(t, "https://t.me/yandex_lavka_tg/2320", res.Items[0].URL)
	require.NotNil(t, res.Items[0].PublishedAt)
	require.Equal(t, "msg_2321", res.Items[1].ExternalID)
	require.NotNil(t, res.Snapshot)
	require.Equal(t, "2321", res.Snapshot.MaxCursor)

	// Re-collecting with same LastChangeHash & LastCursor skips older pagination and returns CollectStatusUnchanged.
	beforeCount := reqCount.Load()
	resUnchanged, err := adapter.Collect(t.Context(), SourceConfig{
		Key:        "yandex_lavka_tg",
		SourceKind: SourceKindOfficialPage,
		URL:        "https://t.me/s/yandex_lavka_tg",
		MaxPages:   3,
		MaxItems:   10,
	}, SourceState{
		LastChangeHash: &res.Snapshot.ContentHash,
		LastCursor:     &res.Snapshot.MaxCursor,
	})
	require.NoError(t, err)
	require.Equal(t, CollectStatusUnchanged, resUnchanged.Status)
	require.Equal(t, int32(1), reqCount.Load()-beforeCount)

	// Multi-page run (run 1 fetches 2 pages, run 2 stops at page 0 due to LastCursor) keeps identical ContentHash.
	kuperPage1 := `<div class="tgme_channel_info"></div>
	<div class="tgme_widget_message_wrap"><div class="tgme_widget_message" data-post="kuper_ru/5080">
	<div class="tgme_widget_message_text">Старый пост со скидкой 10% по коду <code>OLD10</code></div>
	<a class="tgme_widget_message_date" href="https://t.me/kuper_ru/5080"><time datetime="2026-12-01T10:00:00+00:00"></time></a>
	</div></div>`
	kuperPage0 := strings.Replace(string(kuperHTML), `<meta property="og:title" content="Купер">`, `<meta property="og:title" content="Купер"><link rel="prev" href="/s/kuper_ru?before=5090">`, 1)

	multiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("before") == "5090" {
			_, _ = w.Write([]byte(kuperPage1))
			return
		}
		_, _ = w.Write([]byte(kuperPage0))
	}))
	defer multiSrv.Close()
	multiAdapter := NewTelegramWebAdapter(NewHTTPFetcher(FetchOptions{RequestDelay: 0, Client: multiSrv.Client()}), multiSrv.URL)

	run1, err := multiAdapter.Collect(t.Context(), SourceConfig{Key: "kuper_ru", MaxPages: 2, MaxItems: 20}, SourceState{})
	require.NoError(t, err)
	require.Len(t, run1.Items, 4)

	run2, err := multiAdapter.Collect(t.Context(), SourceConfig{Key: "kuper_ru", MaxPages: 2, MaxItems: 20}, SourceState{
		LastChangeHash: &run1.Snapshot.ContentHash,
		LastCursor:     &run1.Snapshot.MaxCursor,
	})
	require.NoError(t, err)
	require.Len(t, run2.Items, 3)
	require.Equal(t, CollectStatusUnchanged, run2.Status)

	// Kuper: parses 3 messages including code hints and links.
	kuperRes, err := adapter.Collect(t.Context(), SourceConfig{
		Key:        "@kuper_ru",
		SourceKind: SourceKindOfficialPage,
		URL:        "https://t.me/s/kuper_ru",
	}, SourceState{})
	require.NoError(t, err)
	require.Equal(t, CollectStatusOK, kuperRes.Status)
	require.Len(t, kuperRes.Items, 3)
	require.Equal(t, []string{"40вау"}, kuperRes.Items[0].CodeHints)
	require.Equal(t, []string{"MJUNES", "LENTASHIP"}, kuperRes.Items[1].CodeHints)
	require.Equal(t, []string{"MYPERS123"}, kuperRes.Items[2].CodeHints)

	// Reply snippet inside .tgme_widget_message_reply is excluded so quoted codes do not leak into the message.
	replyHTML := `<div class="tgme_channel_info"></div>
	<div class="tgme_widget_message_wrap"><div class="tgme_widget_message" data-post="deals_ru/77">
	<a class="tgme_widget_message_reply" href="https://t.me/deals_ru/10"><div class="tgme_widget_message_text">Старый код <code>QUOTED99</code> больше не работает</div></a>
	<div class="tgme_widget_message_text">Новый промокод <code>REAL25</code> даёт скидку 25%</div>
	<a class="tgme_widget_message_date" href="https://t.me/deals_ru/77"><time datetime="2026-12-13T10:00:00+00:00"></time></a>
	</div></div>`
	replyPage, err := ParseTelegramPreviewHTML([]byte(replyHTML), "deals_ru", time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	require.Len(t, replyPage.Messages, 1)
	require.Equal(t, []string{"REAL25"}, replyPage.Messages[0].CodeHints)
	require.NotContains(t, replyPage.Messages[0].Text, "QUOTED99")
}

func TestTelegramWebAdapterHandlesBlockedResponses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/s/blocked_429":
			w.WriteHeader(http.StatusTooManyRequests)
		case "/s/no_preview":
			_, _ = w.Write([]byte(`<html><body><div class="tgme_page_title">Private Channel</div></body></html>`))
		}
	}))
	defer srv.Close()

	fetcher := NewHTTPFetcher(FetchOptions{RequestDelay: 0, Client: srv.Client()})
	adapter := NewTelegramWebAdapter(fetcher, srv.URL)

	res429, err := adapter.Collect(t.Context(), SourceConfig{Key: "blocked_429"}, SourceState{})
	require.NoError(t, err)
	require.Equal(t, CollectStatusBlocked, res429.Status)
	require.Equal(t, "http_429", res429.BlockReason)

	resNoPrev, err := adapter.Collect(t.Context(), SourceConfig{Key: "no_preview"}, SourceState{})
	require.NoError(t, err)
	require.Equal(t, CollectStatusBlocked, resNoPrev.Status)
	require.Equal(t, "telegram_preview_unavailable", resNoPrev.BlockReason)
}

func TestNormalizeTelegramChannel(t *testing.T) {
	for _, tc := range []struct {
		key     string
		url     string
		want    string
		wantErr bool
	}{
		{key: "@yandex_lavka_tg", want: "yandex_lavka_tg"},
		{url: "https://t.me/s/kuper_ru", want: "kuper_ru"},
		{url: "https://t.me/we_are_vkusvill/", want: "we_are_vkusvill"},
		{key: "bad/handle!", wantErr: true},
	} {
		got, err := NormalizeTelegramChannel(tc.key, tc.url)
		if tc.wantErr {
			require.Error(t, err)
			continue
		}
		require.NoError(t, err)
		require.Equal(t, tc.want, got)
	}
}
