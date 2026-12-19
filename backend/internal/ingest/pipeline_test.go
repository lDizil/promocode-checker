package ingest

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type memoryIngestRepo struct {
	mu          sync.Mutex
	merchants   []MerchantRef
	sources     map[string]SourceState
	offers      map[string]NormalizedOffer
	stateSaves  []SourceStateUpdate
	endedCalled int
	queueFull   bool
}

func newMemoryRepo(merchants ...MerchantRef) *memoryIngestRepo {
	return &memoryIngestRepo{
		merchants: merchants,
		sources:   make(map[string]SourceState),
		offers:    make(map[string]NormalizedOffer),
	}
}

func (r *memoryIngestRepo) ListMerchantsForIngest(context.Context) ([]MerchantRef, error) {
	return r.merchants, nil
}

func (r *memoryIngestRepo) GetSourceState(_ context.Context, adapter AdapterKind, sourceKey string) (SourceState, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	st, ok := r.sources[string(adapter)+":"+sourceKey]
	return st, ok, nil
}

func (r *memoryIngestRepo) SaveSourceState(_ context.Context, update SourceStateUpdate) (SourceStateResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stateSaves = append(r.stateSaves, update)
	k := string(update.AdapterKind) + ":" + update.SourceKey
	prev, ok := r.sources[k]
	changed := ok && prev.LastChangeHash != nil && update.ChangeHash != nil && *prev.LastChangeHash != *update.ChangeHash
	id := prev.ID
	if !ok {
		id = uuid.New()
	}
	r.sources[k] = SourceState{
		ID:             id,
		AdapterKind:    update.AdapterKind,
		SourceKey:      update.SourceKey,
		LastChangeHash: update.ChangeHash,
		LastCursor:     update.Cursor,
		LastStatus:     update.Status,
		LastSeenAt:     &update.SeenAt,
	}
	return SourceStateResult{SourceID: id, TermsChanged: changed}, nil
}

func (r *memoryIngestRepo) UpsertOffer(_ context.Context, offer NormalizedOffer) (UpsertOutcome, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	k := string(offer.SourceAdapter) + ":" + offer.SourceKey + ":" + offer.ExternalID
	prev, exists := r.offers[k]
	if !exists {
		if r.queueFull {
			return UpsertOutcome{Action: UpsertSkippedQueueFull}, nil
		}
		r.offers[k] = offer
		return UpsertOutcome{OfferID: uuid.New(), Action: UpsertInserted}, nil
	}
	r.offers[k] = offer
	if prev.ChangeHash == offer.ChangeHash {
		return UpsertOutcome{OfferID: uuid.New(), Action: UpsertSeenUnchanged}, nil
	}
	return UpsertOutcome{OfferID: uuid.New(), Action: UpsertTermsUpdated}, nil
}

func (r *memoryIngestRepo) EndMissingSnapshotOffers(context.Context, AdapterKind, string, []string, time.Time) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.endedCalled++
	return 0, nil
}

func TestPipelineRunOnceHandlesMixedSourcesAndIdempotency(t *testing.T) {
	kuperHTML, err := os.ReadFile(filepath.Join("testdata", "telegram_kuper.html"))
	require.NoError(t, err)
	legalHTML, err := os.ReadFile(filepath.Join("testdata", "official_yandex_legal.html"))
	require.NoError(t, err)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/s/kuper_ru":
			_, _ = w.Write(kuperHTML)
		case "/legal":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write(legalHTML)
		case "/blocked":
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer srv.Close()

	kuperID := uuid.New()
	lavkaID := uuid.New()
	repo := newMemoryRepo(
		MerchantRef{ID: kuperID, Name: "Купер", SiteURL: "https://kuper.ru"},
		MerchantRef{ID: lavkaID, Name: "Яндекс Лавка", SiteURL: "https://lavka.yandex.ru"},
	)

	fetcher := NewHTTPFetcher(FetchOptions{RequestDelay: 0, Client: srv.Client()})
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))
	pipeline := NewPipeline(repo, logger, NewTelegramWebAdapter(fetcher, srv.URL), NewOfficialPageAdapter(fetcher))

	sources := []SourceConfig{
		{
			Key:         "kuper_ru",
			AdapterKind: AdapterTelegramChannel,
			SourceKind:  SourceKindOfficialPage,
			DisplayName: "@kuper_ru",
			URL:         "https://t.me/s/kuper_ru",
			Enabled:     true,
			Defaults:    SourceDefaults{DefaultMerchantName: "Купер"},
		},
		{
			Key:         "legal_eda",
			AdapterKind: AdapterOfficialPage,
			SourceKind:  SourceKindOfficialPage,
			DisplayName: "Правила",
			URL:         srv.URL + "/legal",
			Enabled:     true,
			Defaults:    SourceDefaults{DefaultMerchantName: "Яндекс Лавка"},
		},
		{
			Key:         "blocked_shop",
			AdapterKind: AdapterOfficialPage,
			SourceKind:  SourceKindOfficialPage,
			DisplayName: "Заблокировано",
			URL:         srv.URL + "/blocked",
			Enabled:     true,
		},
	}

	first, err := pipeline.RunOnce(t.Context(), sources)
	require.NoError(t, err)
	require.Equal(t, 3, first.SourcesTotal)
	require.Equal(t, 2, first.SourcesOK)
	require.Equal(t, 1, first.SourcesBlocked)
	require.Equal(t, 0, first.SourcesFailed)
	require.Equal(t, 3, first.OffersInserted)
	require.Equal(t, 1, first.FilteredPersonal)
	require.Contains(t, logBuf.String(), "ingest run finished")

	// Second run is idempotent: 0 inserted, 3 unchanged, legal page unchanged.
	second, err := pipeline.RunOnce(t.Context(), sources)
	require.NoError(t, err)
	require.Equal(t, 2, second.SourcesUnchanged)
	require.Equal(t, 0, second.OffersInserted)
	require.Equal(t, 3, second.OffersUnchanged)
}

func TestPipelineRunOnceHandlesQueueFullGracefully(t *testing.T) {
	kuperHTML, err := os.ReadFile(filepath.Join("testdata", "telegram_kuper.html"))
	require.NoError(t, err)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(kuperHTML)
	}))
	defer srv.Close()

	kuperID := uuid.New()
	repo := newMemoryRepo(MerchantRef{ID: kuperID, Name: "Купер", SiteURL: "https://kuper.ru"})
	repo.queueFull = true

	fetcher := NewHTTPFetcher(FetchOptions{RequestDelay: 0, Client: srv.Client()})
	pipeline := NewPipeline(repo, slog.New(slog.DiscardHandler), NewTelegramWebAdapter(fetcher, srv.URL))

	summary, err := pipeline.RunOnce(t.Context(), []SourceConfig{{
		Key:         "kuper_ru",
		AdapterKind: AdapterTelegramChannel,
		SourceKind:  SourceKindOfficialPage,
		DisplayName: "@kuper_ru",
		URL:         "https://t.me/s/kuper_ru",
		Enabled:     true,
		Defaults:    SourceDefaults{DefaultMerchantName: "Купер"},
	}})
	require.NoError(t, err)
	require.Equal(t, 1, summary.SourcesOK)
	require.Equal(t, 0, summary.SourcesFailed)
	require.Equal(t, 0, summary.OffersInserted)
	require.Equal(t, 3, summary.SkippedQueueFull)
	require.Equal(t, 0, summary.SkippedInvalid)
}
