package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/database"
	"github.com/lDizil/promocode-checker/backend/internal/guest"
	"github.com/lDizil/promocode-checker/backend/internal/ratelimit"
	"github.com/lDizil/promocode-checker/backend/internal/storage/postgres"
)

type memoryFeedbackRepo struct {
	guestRepo *memoryGuestRepo
	offers    map[uuid.UUID]string // offerID -> effective_lifecycle ("active", "changed", "ended", "expired")
	votes     map[uuid.UUID]map[uuid.UUID]catalog.FeedbackInput
}

func newMemoryFeedbackRepo(guestRepo *memoryGuestRepo) *memoryFeedbackRepo {
	return &memoryFeedbackRepo{
		guestRepo: guestRepo,
		offers:    make(map[uuid.UUID]string),
		votes:     make(map[uuid.UUID]map[uuid.UUID]catalog.FeedbackInput),
	}
}

func (r *memoryFeedbackRepo) CheckOfferForFeedback(_ context.Context, offerID uuid.UUID) error {
	lifecycle, ok := r.offers[offerID]
	if !ok {
		return catalog.ErrNotFound
	}
	if lifecycle == "ended" || lifecycle == "expired" {
		return catalog.ErrOfferEnded
	}
	return nil
}

func (r *memoryFeedbackRepo) UpsertOfferFeedback(ctx context.Context, params catalog.SubmitFeedbackParams) (catalog.FeedbackResult, error) {
	if err := r.CheckOfferForFeedback(ctx, params.OfferID); err != nil {
		return catalog.FeedbackResult{}, err
	}

	var guestID uuid.UUID
	if params.NewGuest != nil {
		sess, err := r.guestRepo.CreateGuestSession(ctx, params.NewGuest.TokenHash, params.NewGuest.Now, params.NewGuest.ExpiresAt)
		if err != nil {
			return catalog.FeedbackResult{}, err
		}
		guestID = sess.ID
	} else {
		guestID = *params.GuestSessionID
	}

	if r.votes[params.OfferID] == nil {
		r.votes[params.OfferID] = make(map[uuid.UUID]catalog.FeedbackInput)
	}
	r.votes[params.OfferID][guestID] = params.Input

	now := time.Now().UTC()
	votes := make([]catalog.ScoreVote, 0, len(r.votes[params.OfferID]))
	var s7, f7 int32
	for _, v := range r.votes[params.OfferID] {
		worked := v.Verdict == catalog.FeedbackVerdictWorked
		votes = append(votes, catalog.ScoreVote{Worked: worked, UpdatedAt: now})
		if worked {
			s7++
		} else {
			f7++
		}
	}

	score := catalog.ComputeOfferScore(catalog.ScoreInput{
		Now:           now,
		Method:        "crowd",
		LastCheckedAt: &now,
		Votes:         votes,
	})
	return catalog.FeedbackResult{
		OfferID:        params.OfferID,
		GuestSessionID: guestID,
		Verdict:        params.Input.Verdict,
		Reason:         params.Input.Reason,
		Score:          score,
	}, nil
}

func newTestFeedbackHandler(t *testing.T, nowFn func() time.Time) (http.Handler, *memoryGuestRepo, *memoryFeedbackRepo) {
	t.Helper()
	guestRepo := newMemoryGuestRepo()
	guestSvc, err := guest.NewService(guestRepo, guest.Config{
		SessionTTL:    90 * 24 * time.Hour,
		TouchInterval: time.Hour,
		RenewAfter:    15 * 24 * time.Hour,
		RotateAfter:   30 * 24 * time.Hour,
		RotateGrace:   60 * time.Second,
		Now:           nowFn,
	})
	require.NoError(t, err)

	fbRepo := newMemoryFeedbackRepo(guestRepo)
	fbSvc := catalog.NewFeedbackService(fbRepo)

	limiter, err := ratelimit.NewMemoryLimiter(10000, time.Minute, nowFn)
	require.NoError(t, err)
	t.Cleanup(limiter.Close)

	h, err := New(Dependencies{
		Feedback:       fbSvc,
		Guest:          guestSvc,
		RateLimiter:    limiter,
		TrustedProxies: []netip.Prefix{netip.MustParsePrefix("172.28.0.0/24")},
		GuestCookie:    GuestCookieConfig{Secure: true, MaxAge: 7776000},
	})
	require.NoError(t, err)
	return h, guestRepo, fbRepo
}

func doFeedbackPost(t *testing.T, h http.Handler, offerPath, ip, body string, cookieVal ...string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "https://example.com/api/v1/offers/"+offerPath+"/feedback", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if ip != "" {
		req.RemoteAddr = ip
	}
	for _, c := range cookieVal {
		addTestGuestCookie(req, c)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestSubmitOfferFeedbackLazySessionUpsertAndJSONShape(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	h, guestRepo, fbRepo := newTestFeedbackHandler(t, func() time.Time { return now })

	offerID := uuid.New()
	fbRepo.offers[offerID] = "active"

	// 1. First vote without cookie -> lazy guest session created, Set-Cookie issued, reason explicitly null.
	w1 := doFeedbackPost(t, h, offerID.String(), "198.51.100.10:1234", `{"verdict":"worked"}`)
	require.Equal(t, http.StatusOK, w1.Code)
	assert.Equal(t, "no-store", w1.Header().Get("Cache-Control"))

	cookies := w1.Result().Cookies()
	require.Len(t, cookies, 1)
	c := cookies[0]
	assert.Equal(t, guest.CookieName, c.Name)
	assert.True(t, guest.ValidateRawToken(c.Value))
	assert.True(t, c.HttpOnly)
	assert.True(t, c.Secure)
	assert.Equal(t, http.SameSiteLaxMode, c.SameSite)
	assert.Equal(t, "/", c.Path)
	assert.Equal(t, 7776000, c.MaxAge)
	assert.Len(t, guestRepo.sessions, 1)

	var raw map[string]any
	require.NoError(t, json.Unmarshal(w1.Body.Bytes(), &raw))
	assert.Len(t, raw, 4)
	assert.Equal(t, offerID.String(), raw["offer_id"])
	assert.Equal(t, "worked", raw["verdict"])
	val, hasReason := raw["reason"]
	assert.True(t, hasReason, "reason must be serialized explicitly as null when verdict=worked")
	assert.Nil(t, val)
	assert.IsType(t, float64(0), raw["score"])

	// 2. Change vote ("Изменить") with same cookie -> reuses session (no new Set-Cookie, no duplicate vote).
	w2 := doFeedbackPost(t, h, offerID.String(), "198.51.100.10:1234", `{"verdict":"failed","reason":"other","comment":"  не применился  "}`, c.Value)
	require.Equal(t, http.StatusOK, w2.Code)
	assert.Empty(t, w2.Header().Values("Set-Cookie"))
	assert.Len(t, guestRepo.sessions, 1)
	assert.Len(t, fbRepo.votes[offerID], 1)

	var raw2 map[string]any
	require.NoError(t, json.Unmarshal(w2.Body.Bytes(), &raw2))
	assert.Equal(t, "failed", raw2["verdict"])
	assert.Equal(t, "other", raw2["reason"])

	// 3. Advance 16 days -> sliding renew reissues Set-Cookie with same token.
	now = now.Add(16 * 24 * time.Hour)
	w3 := doFeedbackPost(t, h, offerID.String(), "198.51.100.10:1234", `{"verdict":"worked"}`, c.Value)
	require.Equal(t, http.StatusOK, w3.Code)
	require.Len(t, w3.Result().Cookies(), 1)
	assert.Equal(t, c.Value, w3.Result().Cookies()[0].Value)
}

func TestSubmitOfferFeedbackErrorsDoNotCreateOrphanSessions(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	h, guestRepo, fbRepo := newTestFeedbackHandler(t, func() time.Time { return now })

	activeOffer := uuid.New()
	endedOffer := uuid.New()
	expiredOffer := uuid.New()
	missingOffer := uuid.New()
	fbRepo.offers[activeOffer] = "active"
	fbRepo.offers[endedOffer] = "ended"
	fbRepo.offers[expiredOffer] = "expired"

	t.Run("cross-origin rejected 403 without burning rate limit", func(t *testing.T) {
		const ip = "203.0.113.10:1000"
		for _, tc := range []struct{ origin, fetchSite string }{
			{origin: "https://evil.example"},
			{fetchSite: "cross-site"},
			{fetchSite: "same-site"},
		} {
			for range 8 {
				req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "https://example.com/api/v1/offers/"+activeOffer.String()+"/feedback", strings.NewReader(`{"verdict":"worked"}`))
				req.RemoteAddr = ip
				req.Header.Set("Content-Type", "application/json")
				if tc.origin != "" {
					req.Header.Set("Origin", tc.origin)
				}
				if tc.fetchSite != "" {
					req.Header.Set("Sec-Fetch-Site", tc.fetchSite)
				}
				w := httptest.NewRecorder()
				h.ServeHTTP(w, req)
				require.Equal(t, http.StatusForbidden, w.Code)
				assert.Empty(t, w.Header().Values("Set-Cookie"))
			}
		}
		// Same-origin still succeeds (quotas not burned by cross-origin requests).
		reqOK := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "https://example.com/api/v1/offers/"+activeOffer.String()+"/feedback", strings.NewReader(`{"verdict":"worked"}`))
		reqOK.RemoteAddr = ip
		reqOK.Header.Set("Content-Type", "application/json")
		reqOK.Header.Set("Origin", "https://example.com")
		reqOK.Header.Set("Sec-Fetch-Site", "same-origin")
		wOK := httptest.NewRecorder()
		h.ServeHTTP(wOK, reqOK)
		require.Equal(t, http.StatusOK, wOK.Code)
	})

	t.Run("validation, media type, body size, method, 404, and 409 errors leave zero orphan sessions", func(t *testing.T) {
		beforeSessions := len(guestRepo.sessions)

		// 405 on GET/HEAD/PATCH/DELETE.
		for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodPatch, http.MethodDelete} {
			req := httptest.NewRequestWithContext(t.Context(), method, "/api/v1/offers/"+activeOffer.String()+"/feedback", http.NoBody)
			req.RemoteAddr = "198.51.100.51:1"
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			assert.Equal(t, http.StatusMethodNotAllowed, w.Code)
			assert.Equal(t, "POST", w.Header().Get("Allow"))
		}

		// 404 trailing slash.
		reqSlash := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/offers/"+activeOffer.String()+"/feedback/", strings.NewReader(`{"verdict":"worked"}`))
		reqSlash.RemoteAddr = "198.51.100.52:1"
		wSlash := httptest.NewRecorder()
		h.ServeHTTP(wSlash, reqSlash)
		assert.Equal(t, http.StatusNotFound, wSlash.Code)

		// 415 missing or non-JSON content-type.
		for _, ct := range []string{"", "text/plain"} {
			reqCT := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/offers/"+activeOffer.String()+"/feedback", strings.NewReader(`{"verdict":"worked"}`))
			reqCT.RemoteAddr = "198.51.100.53:1"
			if ct != "" {
				reqCT.Header.Set("Content-Type", ct)
			}
			wCT := httptest.NewRecorder()
			h.ServeHTTP(wCT, reqCT)
			assert.Equal(t, http.StatusUnsupportedMediaType, wCT.Code)
		}

		// 413 > 64 KiB payload.
		oversized := `{"verdict":"worked"}` + strings.Repeat(" ", (64<<10)+1)
		wLarge := doFeedbackPost(t, h, activeOffer.String(), "198.51.100.54:1", oversized)
		assert.Equal(t, http.StatusRequestEntityTooLarge, wLarge.Code)

		// 400 invalid UUID, schema violations, and semantic violations.
		badCases := []struct {
			path string
			body string
			ip   string
		}{
			{"not-a-uuid", `{"verdict":"worked"}`, "198.51.100.60:1"},
			{activeOffer.String(), `{}`, "198.51.100.61:1"},
			{activeOffer.String(), `{"verdict":"worked","extra":1}`, "198.51.100.62:1"},
			{activeOffer.String(), `{"verdict":"worked","reason":"expired"}`, "198.51.100.63:1"},
			{activeOffer.String(), `{"verdict":"failed"}`, "198.51.100.64:1"},
			{activeOffer.String(), `{"verdict":"failed","reason":"expired","comment":"extra"}`, "198.51.100.65:1"},
			{activeOffer.String(), `{"verdict":"failed","reason":"other","comment":"` + strings.Repeat("a", 201) + `"}`, "198.51.100.66:1"},
		}
		for _, bc := range badCases {
			wBad := doFeedbackPost(t, h, bc.path, bc.ip, bc.body)
			assert.Equal(t, http.StatusBadRequest, wBad.Code, "body=%s", bc.body)
			assert.Empty(t, wBad.Header().Values("Set-Cookie"))
		}

		// 404 missing offer & 409 ended/expired offer.
		wMissing := doFeedbackPost(t, h, missingOffer.String(), "198.51.100.70:1", `{"verdict":"worked"}`)
		assert.Equal(t, http.StatusNotFound, wMissing.Code)
		assert.Empty(t, wMissing.Header().Values("Set-Cookie"))

		for _, closedID := range []uuid.UUID{endedOffer, expiredOffer} {
			wClosed := doFeedbackPost(t, h, closedID.String(), "198.51.100.71:1", `{"verdict":"worked"}`)
			assert.Equal(t, http.StatusConflict, wClosed.Code)
			assert.Empty(t, wClosed.Header().Values("Set-Cookie"))
		}

		assert.Len(t, guestRepo.sessions, beforeSessions)
	})
}

func TestSubmitOfferFeedbackRateLimitingAllTiers(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)

	t.Run("stops clear-cookies repeat votes via (IP, offer) 3/day while allowing another offer with existing session", func(t *testing.T) {
		h, _, fbRepo := newTestFeedbackHandler(t, func() time.Time { return now })
		offerA := uuid.New()
		offerB := uuid.New()
		fbRepo.offers[offerA] = "active"
		fbRepo.offers[offerB] = "active"

		const ip = "198.51.100.20:1000"
		// 3 votes with cleared cookies (no cookie sent each time) -> 200 OK.
		var tok1 string
		for i := range 3 {
			w := doFeedbackPost(t, h, offerA.String(), ip, `{"verdict":"worked"}`)
			require.Equal(t, http.StatusOK, w.Code)
			if i == 0 {
				tok1 = w.Result().Cookies()[0].Value
			}
		}
		// 4th attempt on same offer from same IP (even after clearing cookies) -> 429 (3;w=86400).
		w4 := doFeedbackPost(t, h, offerA.String(), ip, `{"verdict":"worked"}`)
		assertTooManyRequests(t, w4, "3;w=86400", 3)

		// Voting on a different offer from same IP with existing session still works (per-offer limit didn't burn IP burst!).
		wOtherOffer := doFeedbackPost(t, h, offerB.String(), ip, `{"verdict":"worked"}`, tok1)
		require.Equal(t, http.StatusOK, wOtherOffer.Code)
	})

	t.Run("enforces per-session 3/day per offer across IP changes and 10/h burst 5 across offers", func(t *testing.T) {
		h, _, fbRepo := newTestFeedbackHandler(t, func() time.Time { return now })
		offerMain := uuid.New()
		fbRepo.offers[offerMain] = "active"

		// Bootstrap a guest session via first vote.
		w0 := doFeedbackPost(t, h, offerMain.String(), "198.51.100.30:1", `{"verdict":"worked"}`)
		require.Equal(t, http.StatusOK, w0.Code)
		tok := w0.Result().Cookies()[0].Value

		// Change vote twice from different IPs -> 2nd and 3rd succeed.
		w1 := doFeedbackPost(t, h, offerMain.String(), "203.0.113.31:1", `{"verdict":"failed","reason":"expired"}`, tok)
		require.Equal(t, http.StatusOK, w1.Code)
		w2 := doFeedbackPost(t, h, offerMain.String(), "203.0.113.32:1", `{"verdict":"worked"}`, tok)
		require.Equal(t, http.StatusOK, w2.Code)

		// 4th vote on same offer with same session (from a brand new IP) -> 429 on session+offer!
		w3 := doFeedbackPost(t, h, offerMain.String(), "203.0.113.33:1", `{"verdict":"failed","reason":"min_order"}`, tok)
		assertTooManyRequests(t, w3, "3;w=86400", 3)

		// Same session across other distinct offers/IPs hits session 10/h burst 5 after 2 more votes (3 consumed + 2 = 5).
		for i := range 2 {
			id := uuid.New()
			fbRepo.offers[id] = "active"
			w := doFeedbackPost(t, h, id.String(), "203.0.113."+strconv.Itoa(40+i)+":1", `{"verdict":"worked"}`, tok)
			require.Equal(t, http.StatusOK, w.Code)
		}
		extraOffer := uuid.New()
		fbRepo.offers[extraOffer] = "active"
		wBurst := doFeedbackPost(t, h, extraOffer.String(), "203.0.113.99:1", `{"verdict":"worked"}`, tok)
		assertTooManyRequests(t, wBurst, "10;w=3600", 10)
	})

	t.Run("enforces per-IP 15/h burst 5 across distinct offers and per-subnet 15/day per offer", func(t *testing.T) {
		h, _, fbRepo := newTestFeedbackHandler(t, func() time.Time { return now })

		const ip = "198.51.100.80:1"
		var tok string
		for i := range 5 {
			id := uuid.New()
			fbRepo.offers[id] = "active"
			var w *httptest.ResponseRecorder
			if i == 0 {
				w = doFeedbackPost(t, h, id.String(), ip, `{"verdict":"worked"}`)
				require.Equal(t, http.StatusOK, w.Code)
				tok = w.Result().Cookies()[0].Value
			} else {
				w = doFeedbackPost(t, h, id.String(), ip, `{"verdict":"worked"}`, tok)
				require.Equal(t, http.StatusOK, w.Code)
			}
		}
		sixth := uuid.New()
		fbRepo.offers[sixth] = "active"
		w6 := doFeedbackPost(t, h, sixth.String(), ip, `{"verdict":"worked"}`, tok)
		assertTooManyRequests(t, w6, "15;w=3600", 15)

		// Subnet /24 limit of 15/day on a single offer across distinct IPs in 203.0.113.0/24.
		sharedOffer := uuid.New()
		fbRepo.offers[sharedOffer] = "active"
		for i := range 15 {
			w := doFeedbackPost(t, h, sharedOffer.String(), "203.0.113."+strconv.Itoa(100+i)+":1", `{"verdict":"worked"}`)
			require.Equal(t, http.StatusOK, w.Code)
		}
		w16 := doFeedbackPost(t, h, sharedOffer.String(), "203.0.113.200:1", `{"verdict":"worked"}`)
		assertTooManyRequests(t, w16, "15;w=86400", 15)
	})
}

func TestSubmitOfferFeedbackErrorLoggingHidesSensitiveDetails(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	guestRepo := newMemoryGuestRepo()
	guestSvc, err := guest.NewService(guestRepo, guest.Config{
		SessionTTL:    90 * 24 * time.Hour,
		TouchInterval: time.Hour,
		RenewAfter:    15 * 24 * time.Hour,
		RotateAfter:   30 * 24 * time.Hour,
		RotateGrace:   60 * time.Second,
		Now:           func() time.Time { return now },
	})
	require.NoError(t, err)

	var logs bytes.Buffer
	h, err := New(Dependencies{
		Feedback: failingFeedbackStub{err: errors.New("sensitive-db-secret")},
		Guest:    guestSvc,
		Logger:   slog.New(slog.NewTextHandler(&logs, nil)),
	})
	require.NoError(t, err)

	offerID := uuid.New()
	w := doFeedbackPost(t, h, offerID.String(), "198.51.100.90:1", `{"verdict":"failed","reason":"other","comment":"sensitive-comment"}`)
	require.Equal(t, http.StatusInternalServerError, w.Code)
	assert.Empty(t, w.Header().Values("Set-Cookie"))
	assert.NotContains(t, logs.String(), "sensitive-")
	assert.NotContains(t, logs.String(), offerID.String())
}

type failingFeedbackStub struct {
	err error
}

func (f failingFeedbackStub) CheckOfferForFeedback(context.Context, uuid.UUID) error {
	return f.err
}

func (f failingFeedbackStub) SubmitFeedback(context.Context, catalog.SubmitFeedbackParams) (catalog.FeedbackResult, error) {
	return catalog.FeedbackResult{}, f.err
}

func TestOfferFeedbackEndToEndWithPostgres(t *testing.T) {
	dsn := os.Getenv("PROMOCODE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set PROMOCODE_TEST_DATABASE_URL to run full feedback HTTP + PostgreSQL integration test")
	}

	cfg, err := pgxpool.ParseConfig(dsn)
	require.NoError(t, err)
	cfg.ConnConfig.ConnectTimeout = 5 * time.Second

	var suffix [8]byte
	_, err = rand.Read(suffix[:])
	require.NoError(t, err)
	schema := "test_http_feedback_" + hex.EncodeToString(suffix[:])
	ident := pgx.Identifier{schema}.Sanitize()

	control := stdlib.OpenDB(*cfg.ConnConfig)
	t.Cleanup(func() { _ = control.Close() })
	_, err = control.ExecContext(t.Context(), "CREATE SCHEMA "+ident)
	require.NoError(t, err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = control.ExecContext(ctx, "DROP SCHEMA "+ident+" CASCADE")
	})

	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	migrateDB := stdlib.OpenDB(*cfg.ConnConfig)
	migrateDB.SetMaxOpenConns(2)
	t.Cleanup(func() { _ = migrateDB.Close() })

	provider, err := database.NewMigrator(migrateDB, "../../migrations", slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	_, err = provider.Up(t.Context())
	require.NoError(t, err)

	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	store := postgres.NewCatalog(pool)
	guestSvc, err := guest.NewService(store, guest.Config{
		SessionTTL:    90 * 24 * time.Hour,
		TouchInterval: time.Hour,
		RenewAfter:    15 * 24 * time.Hour,
		RotateAfter:   30 * 24 * time.Hour,
		RotateGrace:   60 * time.Second,
	})
	require.NoError(t, err)

	limiter, err := ratelimit.NewMemoryLimiter(10000, time.Minute, time.Now)
	require.NoError(t, err)
	defer limiter.Close()

	h, err := New(Dependencies{
		Catalog:     catalog.New(store),
		Offers:      catalog.NewOfferService(store),
		Feedback:    catalog.NewFeedbackService(store),
		Guest:       guestSvc,
		RateLimiter: limiter,
		GuestCookie: GuestCookieConfig{Secure: false, MaxAge: 7776000},
	})
	require.NoError(t, err)

	var fbMerchantID, offerID, endedID uuid.UUID
	require.NoError(t, pool.QueryRow(t.Context(), `
		INSERT INTO merchants (name, site_url, category) VALUES ('E2E Shop', 'https://e2e.example', 'food') RETURNING id
	`).Scan(&fbMerchantID))
	require.NoError(t, pool.QueryRow(t.Context(), `
		INSERT INTO promo_codes (merchant_id, offer_type, title, code, category, publication_status, benefit_kind, benefit_value, lifecycle, source_kind)
		VALUES ($1, 'promo_code', 'Скидка 15%', 'E2E15', 'food', 'published', 'percent', 15, 'active', 'user_submission')
		RETURNING id
	`, fbMerchantID).Scan(&offerID))
	require.NoError(t, pool.QueryRow(t.Context(), `
		INSERT INTO promo_codes (merchant_id, offer_type, title, code, category, publication_status, benefit_kind, lifecycle, ended_at)
		VALUES ($1, 'promo_code', 'Архив', 'OLD15', 'food', 'published', 'free_shipping', 'ended', now() - interval '1 day')
		RETURNING id
	`, fbMerchantID).Scan(&endedID))

	// 1. Ended offer returns 409 and creates zero guest_sessions.
	wEnded := doFeedbackPost(t, h, endedID.String(), "198.51.100.1:1000", `{"verdict":"worked"}`)
	require.Equal(t, http.StatusConflict, wEnded.Code)
	var sessionCount int
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT count(*) FROM guest_sessions`).Scan(&sessionCount))
	assert.Zero(t, sessionCount)

	// 2. First vote without cookie creates 1 guest_session and updates GET /api/v1/offers/{id}.
	w1 := doFeedbackPost(t, h, offerID.String(), "198.51.100.1:1000", `{"verdict":"worked"}`)
	require.Equal(t, http.StatusOK, w1.Code)
	require.Len(t, w1.Result().Cookies(), 1)
	guestTok := w1.Result().Cookies()[0].Value

	type offerSnapshot struct {
		Verification struct {
			Method        *string `json:"method"`
			Score         *int32  `json:"score"`
			LastCheckedAt *string `json:"last_checked_at"`
			Success7d     int32   `json:"success_7d"`
			Fail7d        int32   `json:"fail_7d"`
		} `json:"verification"`
		FailReasons []struct {
			Reason string `json:"reason"`
			Count  int32  `json:"count"`
		} `json:"fail_reasons"`
	}

	offerAfter1 := getJSON[offerSnapshot](t, h, "/api/v1/offers/"+offerID.String(), http.StatusOK)
	assert.Equal(t, int32(1), offerAfter1.Verification.Success7d)
	assert.Equal(t, int32(0), offerAfter1.Verification.Fail7d)
	require.NotNil(t, offerAfter1.Verification.Method)
	assert.Equal(t, "crowd", *offerAfter1.Verification.Method)
	assert.NotNil(t, offerAfter1.Verification.LastCheckedAt)
	require.NotNil(t, offerAfter1.Verification.Score)
	assert.GreaterOrEqual(t, *offerAfter1.Verification.Score, int32(40))

	// 3. Change vote ("Изменить") with same cookie -> success_7d=0, fail_7d=1, fail_reasons=[{reason:"min_order",count:1}].
	w2 := doFeedbackPost(t, h, offerID.String(), "198.51.100.1:1000", `{"verdict":"failed","reason":"min_order"}`, guestTok)
	require.Equal(t, http.StatusOK, w2.Code)
	assert.Empty(t, w2.Header().Values("Set-Cookie"))

	offerAfter2 := getJSON[offerSnapshot](t, h, "/api/v1/offers/"+offerID.String(), http.StatusOK)
	assert.Equal(t, int32(0), offerAfter2.Verification.Success7d)
	assert.Equal(t, int32(1), offerAfter2.Verification.Fail7d)
	require.NotNil(t, offerAfter2.Verification.Score)
	assert.Less(t, *offerAfter2.Verification.Score, int32(40))
	require.Len(t, offerAfter2.FailReasons, 1)
	assert.Equal(t, "min_order", offerAfter2.FailReasons[0].Reason)
	assert.Equal(t, int32(1), offerAfter2.FailReasons[0].Count)

	// 4. Clear cookies and vote a 3rd time from same IP (succeeds), then 4th attempt is blocked by 3/day IP-per-offer limit!
	w3 := doFeedbackPost(t, h, offerID.String(), "198.51.100.1:1000", `{"verdict":"failed","reason":"expired"}`)
	require.Equal(t, http.StatusOK, w3.Code)
	w4 := doFeedbackPost(t, h, offerID.String(), "198.51.100.1:1000", `{"verdict":"worked"}`)
	assertTooManyRequests(t, w4, "3;w=86400", 3)

	// Confirm only 2 sessions were created (1st vote + 3rd clear-cookies vote; 4th was rejected before DB).
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT count(*) FROM guest_sessions`).Scan(&sessionCount))
	assert.Equal(t, 2, sessionCount)
}
