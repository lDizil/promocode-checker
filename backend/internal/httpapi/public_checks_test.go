package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/farmclient"
	"github.com/lDizil/promocode-checker/backend/internal/guest"
	"github.com/lDizil/promocode-checker/backend/internal/httpapi/oas"
	"github.com/lDizil/promocode-checker/backend/internal/ratelimit"
	"github.com/lDizil/promocode-checker/backend/internal/storage/postgres"
	"github.com/lDizil/promocode-checker/backend/internal/verification"
)

const (
	testPublicChecksPath          = "/api/v1/checks"
	testPublicCheckMerchantsPath  = "/api/v1/checks/merchants"
	testPublicCheckOrigin         = "https://example.com"
	testPublicCheckPersonalErrMsg = "Персональные и одноразовые промокоды нельзя проверять автоматически"
)

func performPublicCheckPost(
	t *testing.T,
	h http.Handler,
	remoteIP, body, contentType string,
	cookies ...*http.Cookie,
) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader = http.NoBody
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, testPublicCheckOrigin+testPublicChecksPath, reader)
	req.RemoteAddr = remoteIP + ":23456"
	req.Header.Set("Origin", testPublicCheckOrigin)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestPublicCheckMerchantsHTTPRateLimitAndDegradation(t *testing.T) {
	now := testHTTPNow
	merchantID := uuid.New()
	logo := "https://lavka.yandex.ru/logo.png"

	limiter, err := ratelimit.NewMemoryLimiter(1000, time.Minute, func() time.Time { return now })
	require.NoError(t, err)
	defer limiter.Close()

	guestRepo := newMemoryGuestRepo()
	guestSvc, err := guest.NewService(guestRepo, testSubmissionGuestConfig(func() time.Time { return now }))
	require.NoError(t, err)

	stub := verificationStub{
		listPublicCheckMerchants: func(context.Context) (verification.PublicCheckMerchantsView, error) {
			return verification.PublicCheckMerchantsView{
				Enabled: true,
				Items: []verification.PublicCheckMerchantView{{
					ID:                  merchantID,
					Name:                "Яндекс Лавка",
					Slug:                "yandex-lavka",
					SiteURL:             "https://lavka.yandex.ru",
					LogoURL:             &logo,
					VerificationEnabled: true,
					Available:           true,
					Platforms:           []string{"web", "mobile_web"},
					CustomerTypes:       []string{"all", "new"},
					Regions:             []string{"RU-MOW"},
				}},
			}, nil
		},
	}

	h, err := New(Dependencies{
		Verification: stub,
		Guest:        guestSvc,
		RateLimiter:  limiter,
	})
	require.NoError(t, err)

	// 1. Read-only GET returns merchants, Cache-Control: no-store, no Set-Cookie, no guest created.
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testPublicCheckMerchantsPath, http.NoBody)
	req.RemoteAddr = "198.51.100.70:1111"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	assert.Empty(t, w.Header().Values("Set-Cookie"))
	assert.Empty(t, guestRepo.sessions)

	var resp oas.PublicCheckMerchantsResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.True(t, resp.Enabled)
	require.Len(t, resp.Items, 1)
	assert.Equal(t, merchantID, resp.Items[0].ID)
	assert.Equal(t, "yandex-lavka", resp.Items[0].Slug)
	assert.True(t, resp.Items[0].Available)
	assert.Equal(t, logo, resp.Items[0].LogoURL.Value)

	// 2. Enforces ReadIPPolicy (120/min, burst 30): 29 more succeed, 31st -> 429.
	for range ratelimit.ReadIPPolicy.Burst - 1 {
		r2 := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testPublicCheckMerchantsPath, http.NoBody)
		r2.RemoteAddr = "198.51.100.70:1111"
		w2 := httptest.NewRecorder()
		h.ServeHTTP(w2, r2)
		require.Equal(t, http.StatusOK, w2.Code)
	}
	rOver := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testPublicCheckMerchantsPath, http.NoBody)
	rOver.RemoteAddr = "198.51.100.70:1111"
	wOver := httptest.NewRecorder()
	h.ServeHTTP(wOver, rOver)
	assertTooManyRequests(t, wOver, "120;w=60", 120)

	// 3. When verification orchestrator is not configured, degrades gracefully without 500.
	hNil, err := New(Dependencies{})
	require.NoError(t, err)
	wNil := httptest.NewRecorder()
	hNil.ServeHTTP(wNil, httptest.NewRequestWithContext(t.Context(), http.MethodGet, testPublicCheckMerchantsPath, http.NoBody))
	require.Equal(t, http.StatusOK, wNil.Code)
	assert.JSONEq(t, `{"enabled":false,"items":[]}`, wNil.Body.String())
}

func TestCreatePublicCheckCSRFRateLimitsGlobalBypassAndLazyCookie(t *testing.T) {
	now := testHTTPNow
	merchantID := uuid.New()
	checkID := uuid.New()

	guestRepo := newMemoryGuestRepo()
	guestSvc, err := guest.NewService(guestRepo, testSubmissionGuestConfig(func() time.Time { return now }))
	require.NoError(t, err)
	limiter, err := ratelimit.NewMemoryLimiter(10000, time.Minute, func() time.Time { return now })
	require.NoError(t, err)
	defer limiter.Close()

	var (
		nextCached    bool
		nextCoalesced bool
		nextErr       error
		startCalls    int
	)

	stub := verificationStub{
		startPublicCheck: func(ctx context.Context, input verification.StartPublicCheckInput) (verification.PublicCheckView, error) {
			startCalls++
			if nextErr != nil {
				errOut := nextErr
				nextErr = nil
				return verification.PublicCheckView{}, errOut
			}
			needsFarm := !nextCached && !nextCoalesced
			needsGuest := input.NewGuestSession != nil
			if input.AuthorizeNewCheck != nil {
				if authErr := input.AuthorizeNewCheck(ctx, needsFarm, needsGuest); authErr != nil {
					return verification.PublicCheckView{}, authErr
				}
			}
			var createdGuestID *uuid.UUID
			if input.NewGuestSession != nil {
				sess, createErr := guestRepo.CreateGuestSession(ctx, input.NewGuestSession.TokenHash, input.NewGuestSession.Now, input.NewGuestSession.ExpiresAt)
				require.NoError(t, createErr)
				id := sess.ID
				createdGuestID = &id
			}
			return verification.PublicCheckView{
				ID:                    checkID,
				MerchantID:            merchantID,
				MerchantName:          "Яндекс Лавка",
				Code:                  strings.ToUpper(strings.TrimSpace(input.Code)),
				IsInCatalog:           false,
				Status:                verification.StatusQueued,
				Cached:                nextCached,
				Coalesced:             nextCoalesced,
				Platform:              farmclient.PlatformWeb,
				CustomerType:          farmclient.CustomerTypeAll,
				Region:                verification.DefaultRegion,
				CreatedAt:             now,
				CreatedGuestSessionID: createdGuestID,
			}, nil
		},
	}

	h, err := New(Dependencies{
		Verification: stub,
		Guest:        guestSvc,
		RateLimiter:  limiter,
		GuestCookie:  GuestCookieConfig{Secure: true, MaxAge: 7776000},
	})
	require.NoError(t, err)

	validBody := fmt.Sprintf(`{"merchant_id":%q,"code":"LAVKA300"}`, merchantID.String())

	// 1. Cross-origin POST rejected with 403 BEFORE spending IP/Subnet quotas or creating guest_session.
	for range ratelimit.CheckIPHourlyPolicy.Burst + 3 {
		reqCross := httptest.NewRequestWithContext(t.Context(), http.MethodPost, testPublicCheckOrigin+testPublicChecksPath, strings.NewReader(validBody))
		reqCross.RemoteAddr = "198.51.100.80:1111"
		reqCross.Header.Set("Origin", "https://evil.example")
		reqCross.Header.Set("Sec-Fetch-Site", "cross-site")
		reqCross.Header.Set("Content-Type", "application/json")
		wCross := httptest.NewRecorder()
		h.ServeHTTP(wCross, reqCross)
		require.Equal(t, http.StatusForbidden, wCross.Code)
	}
	assert.Empty(t, guestRepo.sessions)
	assert.Zero(t, startCalls)

	// 2. Body > 64 KiB -> 413, missing Content-Type -> 415, bad platform enum -> 400.
	oversized := fmt.Sprintf(`{"merchant_id":%q,"code":%q}`, merchantID.String(), strings.Repeat("A", maxCatalogPatchBytes))
	wBig := performPublicCheckPost(t, h, "198.51.100.81", oversized, "application/json")
	require.Equal(t, http.StatusRequestEntityTooLarge, wBig.Code)

	wNoCT := performPublicCheckPost(t, h, "198.51.100.82", validBody, "")
	require.Equal(t, http.StatusUnsupportedMediaType, wNoCT.Code)

	wBadEnum := performPublicCheckPost(t, h, "198.51.100.83", fmt.Sprintf(`{"merchant_id":%q,"code":"SALE10","platform":"desktop"}`, merchantID.String()), "application/json")
	assertCatalogWriteError(t, wBadEnum, http.StatusBadRequest, "invalid request body: platform")
	assert.Empty(t, guestRepo.sessions)

	// 3. Valid POST lazily creates pc_guest cookie and returns 202 Accepted.
	w1 := performPublicCheckPost(t, h, "198.51.100.80", validBody, "application/json")
	require.Equal(t, http.StatusAccepted, w1.Code, w1.Body.String())
	cookies := w1.Result().Cookies()
	require.Len(t, cookies, 1)
	guestCookie := cookies[0]
	assert.Equal(t, guest.CookieName, guestCookie.Name)
	assert.True(t, guestCookie.HttpOnly)
	assert.True(t, guestCookie.Secure)
	assert.Equal(t, http.SameSiteLaxMode, guestCookie.SameSite)
	assert.Len(t, guestRepo.sessions, 1)

	// 4. Domain error mapping: ADR-02 personal -> 409 Russian message, disabled -> 503, not configured -> 422, not found -> 404.
	nextErr = verification.ErrPersonalCodeForbidden
	wPers := performPublicCheckPost(t, h, "198.51.100.84", validBody, "application/json")
	assertCatalogWriteError(t, wPers, http.StatusConflict, testPublicCheckPersonalErrMsg)

	nextErr = verification.ErrVerificationDisabled
	wDis := performPublicCheckPost(t, h, "198.51.100.85", validBody, "application/json")
	assertCatalogWriteError(t, wDis, http.StatusServiceUnavailable, catalog.VerificationUnavailableMessage)

	nextErr = verification.ErrMerchantNotConfigured
	wUnconf := performPublicCheckPost(t, h, "198.51.100.86", validBody, "application/json")
	assertCatalogWriteError(t, wUnconf, http.StatusUnprocessableEntity, "merchant is not configured for farm verification")

	nextErr = verification.ErrNotFound
	wNotFound := performPublicCheckPost(t, h, "198.51.100.87", validBody, "application/json")
	assertCatalogWriteError(t, wNotFound, http.StatusNotFound, "not found")

	// None of the failing requests created orphan guest sessions.
	assert.Len(t, guestRepo.sessions, 1)

	// 5. Active check caps (per guest=2, global=100) return 429 with Retry-After and RateLimit headers.
	nextErr = &verification.ActiveCheckLimitError{Scope: verification.ActiveCheckLimitScopeGuest, Limit: 2, RetryAfter: 15 * time.Second}
	wGuestCap := performPublicCheckPost(t, h, "198.51.100.88", validBody, "application/json", guestCookie)
	assertTooManyRequests(t, wGuestCap, "2;w=60", 2)

	nextErr = &verification.ActiveCheckLimitError{Scope: verification.ActiveCheckLimitScopeGlobal, Limit: 100, RetryAfter: 15 * time.Second}
	wGlobalCap := performPublicCheckPost(t, h, "198.51.100.89", validBody, "application/json")
	assertTooManyRequests(t, wGlobalCap, "100;w=60", 100)

	// 6. Session hourly burst=2: guestCookie spent 1 on lazy creation + 1 on wGuestCap -> 3rd hits 429 (5;w=3600) even from a fresh IP!
	wSessLimit := performPublicCheckPost(t, h, "198.51.100.90", validBody, "application/json", guestCookie)
	assertTooManyRequests(t, wSessLimit, "5;w=3600", 5)

	// 7. IP hourly burst=2 on a fresh IP: 2 calls succeed, 3rd returns 429 (8;w=3600).
	for range ratelimit.CheckIPHourlyPolicy.Burst {
		wOK := performPublicCheckPost(t, h, "198.51.100.91", validBody, "application/json")
		require.Equal(t, http.StatusAccepted, wOK.Code)
	}
	wIPLimit := performPublicCheckPost(t, h, "198.51.100.91", validBody, "application/json")
	assertTooManyRequests(t, wIPLimit, "8;w=3600", 8)

	// 8. Global farm rate limit (30/min burst 30): exhaust remaining global tokens, then verify:
	//    - new farm submission returns 429 (30;w=60),
	//    - cache-hit (200) and coalesced (200) BYPASS the global farm limit!
	for range ratelimit.CheckFarmGlobalPolicy.Burst {
		_, _ = limiter.AllowAll(t.Context(), []ratelimit.Check{{
			Scope:  ratelimit.ScopeGlobal,
			Key:    "",
			Policy: ratelimit.CheckFarmGlobalPolicy,
		}})
	}

	wGlobalExhausted := performPublicCheckPost(t, h, "198.51.101.10", validBody, "application/json")
	assertTooManyRequests(t, wGlobalExhausted, "30;w=60", 30)

	nextCached = true
	wCached := performPublicCheckPost(t, h, "198.51.101.11", validBody, "application/json")
	require.Equal(t, http.StatusOK, wCached.Code, wCached.Body.String())
	var cachedDTO oas.PublicCheckResponse
	require.NoError(t, json.Unmarshal(wCached.Body.Bytes(), &cachedDTO))
	assert.True(t, cachedDTO.Cached)
	assert.False(t, cachedDTO.Coalesced)

	nextCached = false
	nextCoalesced = true
	wCoalesced := performPublicCheckPost(t, h, "198.51.101.12", validBody, "application/json")
	require.Equal(t, http.StatusOK, wCoalesced.Code, wCoalesced.Body.String())
	var coalescedDTO oas.PublicCheckResponse
	require.NoError(t, json.Unmarshal(wCoalesced.Body.Bytes(), &coalescedDTO))
	assert.False(t, coalescedDTO.Cached)
	assert.True(t, coalescedDTO.Coalesced)
}

func TestGetPublicCheckHTTPRateLimitsAndReadOnlyContract(t *testing.T) {
	now := testHTTPNow
	checkID := uuid.New()
	merchantID := uuid.New()

	guestRepo := newMemoryGuestRepo()
	guestSvc, err := guest.NewService(guestRepo, testSubmissionGuestConfig(func() time.Time { return now }))
	require.NoError(t, err)
	limiter, err := ratelimit.NewMemoryLimiter(1000, time.Minute, func() time.Time { return now })
	require.NoError(t, err)
	defer limiter.Close()

	var getErr error
	stub := verificationStub{
		getPublicCheck: func(_ context.Context, id uuid.UUID) (verification.PublicCheckView, error) {
			if getErr != nil {
				return verification.PublicCheckView{}, getErr
			}
			return verification.PublicCheckView{
				ID:           id,
				MerchantID:   merchantID,
				MerchantName: "Яндекс Лавка",
				Code:         "LAVKA300",
				IsInCatalog:  false,
				Status:       verification.StatusRunning,
				Platform:     farmclient.PlatformWeb,
				CustomerType: farmclient.CustomerTypeAll,
				Region:       verification.DefaultRegion,
				CreatedAt:    now,
			}, nil
		},
	}

	h, err := New(Dependencies{
		Verification: stub,
		Guest:        guestSvc,
		RateLimiter:  limiter,
	})
	require.NoError(t, err)

	// 1. Read-only GET returns 200, Cache-Control: no-store, no Set-Cookie, no guest_session created.
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testPublicChecksPath+"/"+checkID.String(), http.NoBody)
	req.RemoteAddr = "198.51.102.10:1234"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	assert.Empty(t, w.Header().Values("Set-Cookie"))
	assert.Empty(t, guestRepo.sessions)
	assert.NotContains(t, w.Body.String(), "farm_job_id")
	assert.NotContains(t, w.Body.String(), "guest_session_id")

	// 2. Invalid UUID -> 400; missing -> 404.
	reqBad := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testPublicChecksPath+"/not-a-uuid", http.NoBody)
	reqBad.RemoteAddr = "198.51.102.11:1234"
	wBad := httptest.NewRecorder()
	h.ServeHTTP(wBad, reqBad)
	assertCatalogWriteError(t, wBad, http.StatusBadRequest, "check ID must be a UUID")

	getErr = verification.ErrNotFound
	reqMiss := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testPublicChecksPath+"/"+checkID.String(), http.NoBody)
	reqMiss.RemoteAddr = "198.51.102.12:1234"
	wMiss := httptest.NewRecorder()
	h.ServeHTTP(wMiss, reqMiss)
	assertCatalogWriteError(t, wMiss, http.StatusNotFound, "not found")
	getErr = nil

	// 3. Per-IP status limit (60/min, burst 15): 14 more on 198.51.102.10 succeed, 16th -> 429 (60;w=60).
	for range ratelimit.CheckStatusIPPolicy.Burst - 1 {
		rLoop := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testPublicChecksPath+"/"+checkID.String(), http.NoBody)
		rLoop.RemoteAddr = "198.51.102.10:1234"
		wLoop := httptest.NewRecorder()
		h.ServeHTTP(wLoop, rLoop)
		require.Equal(t, http.StatusOK, wLoop.Code)
	}
	rIPOver := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testPublicChecksPath+"/"+checkID.String(), http.NoBody)
	rIPOver.RemoteAddr = "198.51.102.10:1234"
	wIPOver := httptest.NewRecorder()
	h.ServeHTTP(wIPOver, rIPOver)
	assertTooManyRequests(t, wIPOver, "60;w=60", 60)

	// 4. Per-guest session status limit (30/min, burst 10): 10 succeed, 11th -> 429 (30;w=60).
	createdGuest, err := guestSvc.Create(t.Context())
	require.NoError(t, err)
	for i := range int(ratelimit.CheckStatusSessionPolicy.Burst) {
		rSess := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testPublicChecksPath+"/"+checkID.String(), http.NoBody)
		rSess.RemoteAddr = "198.51.102." + strconv.Itoa(20+i) + ":1234"
		addTestGuestCookie(rSess, createdGuest.RawToken)
		wSess := httptest.NewRecorder()
		h.ServeHTTP(wSess, rSess)
		require.Equal(t, http.StatusOK, wSess.Code)
	}
	rSessOver := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testPublicChecksPath+"/"+checkID.String(), http.NoBody)
	rSessOver.RemoteAddr = "198.51.102.99:1234"
	addTestGuestCookie(rSessOver, createdGuest.RawToken)
	wSessOver := httptest.NewRecorder()
	h.ServeHTTP(wSessOver, rSessOver)
	assertTooManyRequests(t, wSessOver, "30;w=60", 30)
}

func TestPublicChecksEndToEndWithPostgresAndMockFarm(t *testing.T) {
	dsn := os.Getenv("PROMOCODE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("PROMOCODE_TEST_DATABASE_URL is not set")
	}

	cfg, err := pgx.ParseConfig(dsn)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)

	conn, err := pgx.ConnectConfig(ctx, cfg)
	require.NoError(t, err)
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_ = conn.Close(cleanupCtx)
	})

	tx, err := conn.Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_ = tx.Rollback(cleanupCtx)
	})

	suffix := uuid.NewString()[:8]
	lavkaSlug := "pub-lavka-" + suffix
	kuperSlug := "pub-kuper-" + suffix
	hiddenSlug := "pub-hidden-" + suffix
	archivedSlug := "pub-arch-" + suffix

	var (
		farmMu        sync.Mutex
		farmFailCaps  atomic.Bool
		farmGetCalls  atomic.Int32
		farmSubmits   atomic.Int32
		farmJobs      = make(map[string]farmclient.CheckStatusResponse)
		farmJobByCode = make(map[string]string)
	)
	farmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testFarmServiceToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/internal/v1/capabilities":
			if farmFailCaps.Load() {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"error":"farm temporarily unavailable"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(farmclient.CapabilitiesResponse{
				GeneratedAt: time.Now().UTC(),
				Merchants: []farmclient.MerchantCapability{
					{MerchantSlug: lavkaSlug, DisplayName: "Лавка", Platforms: []string{"web", "mobile_web"}, CustomerTypes: []string{"all", "new"}, Regions: []string{"RU-MOW"}, Available: true},
					{MerchantSlug: kuperSlug, DisplayName: "Купер", Platforms: []string{"web"}, CustomerTypes: []string{"all"}, Regions: []string{"RU-MOW"}, Available: true},
					{MerchantSlug: hiddenSlug, DisplayName: "Скрытый", Platforms: []string{"web"}, CustomerTypes: []string{"all"}, Regions: []string{"RU-MOW"}, Available: true},
					{MerchantSlug: archivedSlug, DisplayName: "Архивный", Platforms: []string{"web"}, CustomerTypes: []string{"all"}, Regions: []string{"RU-MOW"}, Available: true},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/internal/v1/checks":
			var req farmclient.SubmitCheckRequest
			if decErr := json.NewDecoder(r.Body).Decode(&req); decErr != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			n := farmSubmits.Add(1)
			jobID := fmt.Sprintf("pub-farm-job-%d-%s", n, uuid.NewString()[:8])
			now := time.Now().UTC()
			farmMu.Lock()
			farmJobs[jobID] = farmclient.CheckStatusResponse{
				JobID:          jobID,
				IdempotencyKey: req.IdempotencyKey,
				MerchantSlug:   req.MerchantSlug,
				Platform:       req.Platform,
				CustomerType:   req.CustomerType,
				Region:         req.Region,
				Status:         farmclient.JobStatusQueued,
				CreatedAt:      now,
			}
			farmJobByCode[req.Code] = jobID
			farmMu.Unlock()
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(farmclient.SubmitCheckResponse{JobID: jobID, Status: farmclient.JobStatusQueued, CreatedAt: now})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/internal/v1/checks/"):
			farmGetCalls.Add(1)
			jobID := strings.TrimPrefix(r.URL.Path, "/internal/v1/checks/")
			farmMu.Lock()
			job, ok := farmJobs[jobID]
			farmMu.Unlock()
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(job)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(farmSrv.Close)

	store := postgres.NewCatalog(tx)
	lavka, err := store.CreateAdminMerchant(ctx, catalog.CreateMerchantInput{
		Name: "Публичная Лавка " + suffix, SiteURL: "https://lavka.example.ru", Slug: &lavkaSlug, Visible: true, VerificationEnabled: true,
	})
	require.NoError(t, err)
	kuper, err := store.CreateAdminMerchant(ctx, catalog.CreateMerchantInput{
		Name: "Публичный Купер " + suffix, SiteURL: "https://kuper.example.ru", Slug: &kuperSlug, Visible: true, VerificationEnabled: false,
	})
	require.NoError(t, err)
	hidden, err := store.CreateAdminMerchant(ctx, catalog.CreateMerchantInput{
		Name: "Скрытый Магазин " + suffix, SiteURL: "https://hidden.example.ru", Slug: &hiddenSlug, Visible: false, VerificationEnabled: true,
	})
	require.NoError(t, err)
	archived, err := store.CreateAdminMerchant(ctx, catalog.CreateMerchantInput{
		Name: "Архивный Магазин " + suffix, SiteURL: "https://archived.example.ru", Slug: &archivedSlug, Visible: true, VerificationEnabled: true,
	})
	require.NoError(t, err)
	_, err = store.ArchiveMerchant(ctx, archived.ID)
	require.NoError(t, err)

	var publishedOfferID uuid.UUID
	require.NoError(t, tx.QueryRow(ctx, `
		INSERT INTO promo_codes (merchant_id, offer_type, title, code, category, benefit_kind, benefit_value, currency, publication_status, terms_updated_at)
		VALUES ($1, 'promo_code', 'Каталожный код', 'CATALOG300', 'food', 'fixed', 300, 'RUB', 'published', now() - interval '1 hour')
		RETURNING id
	`, lavka.ID).Scan(&publishedOfferID))

	_, err = tx.Exec(ctx, `
		INSERT INTO promo_codes (merchant_id, offer_type, code, is_personal, is_one_time, publication_status)
		VALUES ($1, 'promo_code', 'DBPERSONAL1', true, false, 'check_only')
	`, lavka.ID)
	require.NoError(t, err)

	fc, err := farmclient.NewHTTPClient(farmclient.Config{
		BaseURL: farmSrv.URL, ServiceToken: testFarmServiceToken, Timeout: 5 * time.Second,
	})
	require.NoError(t, err)
	orch := verification.NewOrchestrator(store, fc, verification.Config{
		CheckTimeout: 90 * time.Second, CacheTTL: 6 * time.Hour, Logger: slog.New(slog.DiscardHandler),
	})
	guestSvc, err := guest.NewService(store, testSubmissionGuestConfig(time.Now))
	require.NoError(t, err)
	limiter, err := ratelimit.NewMemoryLimiter(1000, time.Minute, time.Now)
	require.NoError(t, err)
	defer limiter.Close()

	h, err := New(Dependencies{
		Catalog:      catalog.New(store),
		Offers:       catalog.NewOfferService(store),
		Verification: orch,
		Guest:        guestSvc,
		RateLimiter:  limiter,
		GuestCookie:  GuestCookieConfig{Secure: true, MaxAge: 7776000},
	})
	require.NoError(t, err)

	// 1. GET /api/v1/checks/merchants intersects visible non-archived merchants with farm capabilities.
	wMerch := httptest.NewRecorder()
	reqMerch := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testPublicCheckMerchantsPath, http.NoBody)
	reqMerch.RemoteAddr = "198.51.103.1:1000"
	h.ServeHTTP(wMerch, reqMerch)
	require.Equal(t, http.StatusOK, wMerch.Code)
	var merchResp oas.PublicCheckMerchantsResponse
	require.NoError(t, json.Unmarshal(wMerch.Body.Bytes(), &merchResp))
	assert.True(t, merchResp.Enabled)
	require.Len(t, merchResp.Items, 2)
	bySlug := map[string]oas.PublicCheckMerchant{}
	for _, item := range merchResp.Items {
		bySlug[item.Slug] = item
	}
	assert.True(t, bySlug[lavkaSlug].Available)
	assert.False(t, bySlug[kuperSlug].VerificationEnabled)
	assert.False(t, bySlug[kuperSlug].Available)

	// Graceful degradation when farm returns 503.
	farmFailCaps.Store(true)
	wDeg := httptest.NewRecorder()
	reqDeg := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testPublicCheckMerchantsPath, http.NoBody)
	reqDeg.RemoteAddr = "198.51.103.2:1000"
	h.ServeHTTP(wDeg, reqDeg)
	require.Equal(t, http.StatusOK, wDeg.Code)
	assert.JSONEq(t, `{"enabled":false,"items":[]}`, wDeg.Body.String())
	farmFailCaps.Store(false)

	// 2. Guard checks: ADR-02 personal (heuristic + DB) -> 409 Russian message, disabled -> 503, hidden/archived -> 404.
	wUUIDPers := performPublicCheckPost(t, h, "198.51.103.10", fmt.Sprintf(`{"merchant_id":%q,"code":"550e8400-e29b-41d4-a716-446655440000"}`, lavka.ID), "application/json")
	assertCatalogWriteError(t, wUUIDPers, http.StatusConflict, testPublicCheckPersonalErrMsg)

	wDBPers := performPublicCheckPost(t, h, "198.51.103.11", fmt.Sprintf(`{"merchant_id":%q,"code":"dbpersonal1"}`, lavka.ID), "application/json")
	assertCatalogWriteError(t, wDBPers, http.StatusConflict, testPublicCheckPersonalErrMsg)

	wKuperDis := performPublicCheckPost(t, h, "198.51.103.12", fmt.Sprintf(`{"merchant_id":%q,"code":"KUPER10"}`, kuper.ID), "application/json")
	assertCatalogWriteError(t, wKuperDis, http.StatusServiceUnavailable, catalog.VerificationUnavailableMessage)

	wHidden := performPublicCheckPost(t, h, "198.51.103.13", fmt.Sprintf(`{"merchant_id":%q,"code":"HIDE10"}`, hidden.ID), "application/json")
	assertCatalogWriteError(t, wHidden, http.StatusNotFound, "not found")

	wArch := performPublicCheckPost(t, h, "198.51.103.14", fmt.Sprintf(`{"merchant_id":%q,"code":"ARCH10"}`, archived.ID), "application/json")
	assertCatalogWriteError(t, wArch, http.StatusNotFound, "not found")

	// 3. New code creates check_only (invisible in catalog) + lazy pc_guest cookie; duplicate coalesces (200).
	wNew := performPublicCheckPost(t, h, "198.51.103.20", fmt.Sprintf(`{"merchant_id":%q,"code":"NEWPUB10"}`, lavka.ID), "application/json")
	require.Equal(t, http.StatusAccepted, wNew.Code, wNew.Body.String())
	assert.NotContains(t, wNew.Body.String(), "farm_job_id")
	newCookies := wNew.Result().Cookies()
	require.Len(t, newCookies, 1)

	var newResp oas.PublicCheckResponse
	require.NoError(t, json.Unmarshal(wNew.Body.Bytes(), &newResp))
	assert.Equal(t, oas.FarmCheckStatusQueued, newResp.Status)
	assert.False(t, newResp.IsInCatalog)
	assert.False(t, newResp.OfferID.Set)
	assert.Equal(t, "NEWPUB10", newResp.Code)
	assert.Equal(t, int32(1), farmSubmits.Load())

	// check_only code is invisible in /api/v1/offers and /api/v1/promocodes!
	wOffers := httptest.NewRecorder()
	reqOffers := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/offers?search=NEWPUB10", http.NoBody)
	reqOffers.RemoteAddr = "198.51.103.21:1000"
	h.ServeHTTP(wOffers, reqOffers)
	require.Equal(t, http.StatusOK, wOffers.Code)
	var offerPage oas.OfferPage
	require.NoError(t, json.Unmarshal(wOffers.Body.Bytes(), &offerPage))
	assert.Zero(t, offerPage.Total)

	// Coalesce while active -> 200 OK without calling farm submit again.
	wCoal := performPublicCheckPost(t, h, "198.51.103.22", fmt.Sprintf(`{"merchant_id":%q,"code":"newpub10"}`, lavka.ID), "application/json")
	require.Equal(t, http.StatusOK, wCoal.Code)
	var coalResp oas.PublicCheckResponse
	require.NoError(t, json.Unmarshal(wCoal.Body.Bytes(), &coalResp))
	assert.Equal(t, newResp.ID, coalResp.ID)
	assert.True(t, coalResp.Coalesced)
	assert.Equal(t, int32(1), farmSubmits.Load())

	// 4. GET /api/v1/checks/{id} reads ONLY Core DB (0 farm GET calls!) and never sets cookie.
	reqPoll := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testPublicChecksPath+"/"+newResp.ID.String(), http.NoBody)
	reqPoll.RemoteAddr = "198.51.103.23:1000"
	wPoll := httptest.NewRecorder()
	h.ServeHTTP(wPoll, reqPoll)
	require.Equal(t, http.StatusOK, wPoll.Code)
	assert.Equal(t, "no-store", wPoll.Header().Get("Cache-Control"))
	assert.Empty(t, wPoll.Header().Values("Set-Cookie"))
	assert.Zero(t, farmGetCalls.Load(), "public GET /api/v1/checks/{id} must never query Checker Farm synchronously")

	// Complete job on farm and run background SyncCheck -> public GET reflects applied discount & subsequent POST is cached!
	farmMu.Lock()
	jobID := farmJobByCode["NEWPUB10"]
	job := farmJobs[jobID]
	startTS := time.Now().UTC()
	endTS := startTS.Add(2 * time.Second)
	outcome := farmclient.OutcomeApplied
	minor := int64(30000)
	cur := "RUB"
	note := "Корзина 1 500 ₽"
	job.Status = farmclient.JobStatusCompleted
	job.Outcome = &outcome
	job.DiscountMinor = &minor
	job.Currency = &cur
	job.AppliedConditionsNote = &note
	job.StartedAt = &startTS
	job.FinishedAt = &endTS
	farmJobs[jobID] = job
	farmMu.Unlock()

	_, err = orch.SyncCheck(ctx, newResp.ID)
	require.NoError(t, err)
	farmGetCallsBeforePoll := farmGetCalls.Load()

	reqPollDone := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testPublicChecksPath+"/"+newResp.ID.String(), http.NoBody)
	reqPollDone.RemoteAddr = "198.51.103.23:1000"
	wPollDone := httptest.NewRecorder()
	h.ServeHTTP(wPollDone, reqPollDone)
	require.Equal(t, http.StatusOK, wPollDone.Code)
	assert.Equal(t, farmGetCallsBeforePoll, farmGetCalls.Load())
	var doneResp oas.PublicCheckResponse
	require.NoError(t, json.Unmarshal(wPollDone.Body.Bytes(), &doneResp))
	assert.Equal(t, oas.FarmCheckStatusApplied, doneResp.Status)
	assert.True(t, doneResp.Discount.Set)
	assert.Equal(t, int64(30000), doneResp.Discount.Value.Minor.Value)

	// Cached POST returns 200 OK with cached=true without new farm submit.
	wCached := performPublicCheckPost(t, h, "198.51.103.24", fmt.Sprintf(`{"merchant_id":%q,"code":"NEWPUB10"}`, lavka.ID), "application/json")
	require.Equal(t, http.StatusOK, wCached.Code)
	var cachedResp oas.PublicCheckResponse
	require.NoError(t, json.Unmarshal(wCached.Body.Bytes(), &cachedResp))
	assert.True(t, cachedResp.Cached)
	assert.Equal(t, oas.FarmCheckStatusApplied, cachedResp.Status)
	assert.Equal(t, int32(1), farmSubmits.Load())

	// 5. Existing published offer reuse sets is_in_catalog=true and offer_id!
	wCatalog := performPublicCheckPost(t, h, "198.51.103.25", fmt.Sprintf(`{"merchant_id":%q,"code":"catalog300"}`, lavka.ID), "application/json", newCookies[0])
	require.Equal(t, http.StatusAccepted, wCatalog.Code, wCatalog.Body.String())
	var catalogResp oas.PublicCheckResponse
	require.NoError(t, json.Unmarshal(wCatalog.Body.Bytes(), &catalogResp))
	assert.True(t, catalogResp.IsInCatalog)
	assert.True(t, catalogResp.OfferID.Set)
	assert.Equal(t, publishedOfferID, catalogResp.OfferID.Value)

	// 6. Hiding merchant causes GET /api/v1/checks/{id} to return 404.
	_, err = store.SetMerchantVisibility(ctx, lavka.ID, false)
	require.NoError(t, err)
	reqAfterHide := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testPublicChecksPath+"/"+catalogResp.ID.String(), http.NoBody)
	reqAfterHide.RemoteAddr = "198.51.103.26:1000"
	wAfterHide := httptest.NewRecorder()
	h.ServeHTTP(wAfterHide, reqAfterHide)
	assertCatalogWriteError(t, wAfterHide, http.StatusNotFound, "not found")
}

type countingGuestRepo struct {
	*memoryGuestRepo
	lookups atomic.Int64
}

func (r *countingGuestRepo) GetGuestSessionByTokenHash(ctx context.Context, tokenHash []byte, now time.Time) (guest.Session, error) {
	r.lookups.Add(1)
	return r.memoryGuestRepo.GetGuestSessionByTokenHash(ctx, tokenHash, now)
}

func TestPublicCheckPreDBLimitProtectsGuestLookup(t *testing.T) {
	now := testHTTPNow
	merchantID := uuid.New()
	checkID := uuid.New()

	limiter, err := ratelimit.NewMemoryLimiter(1000, time.Minute, func() time.Time { return now })
	require.NoError(t, err)
	defer limiter.Close()

	guestRepo := &countingGuestRepo{memoryGuestRepo: newMemoryGuestRepo()}
	guestSvc, err := guest.NewService(guestRepo, testSubmissionGuestConfig(func() time.Time { return now }))
	require.NoError(t, err)

	stub := verificationStub{
		startPublicCheck: func(_ context.Context, input verification.StartPublicCheckInput) (verification.PublicCheckView, error) {
			return verification.PublicCheckView{
				ID:           uuid.New(),
				MerchantID:   input.MerchantID,
				MerchantName: "Яндекс Лавка",
				Code:         input.Code,
				Status:       verification.StatusQueued,
				Platform:     farmclient.PlatformWeb,
				CustomerType: farmclient.CustomerTypeAll,
				Region:       verification.DefaultRegion,
				CreatedAt:    now,
			}, nil
		},
		getPublicCheck: func(_ context.Context, id uuid.UUID) (verification.PublicCheckView, error) {
			return verification.PublicCheckView{
				ID:           id,
				MerchantID:   merchantID,
				MerchantName: "Яндекс Лавка",
				Code:         "LAVKA300",
				Status:       verification.StatusQueued,
				Platform:     farmclient.PlatformWeb,
				CustomerType: farmclient.CustomerTypeAll,
				Region:       verification.DefaultRegion,
				CreatedAt:    now,
			}, nil
		},
	}

	h, err := New(Dependencies{
		Verification: stub,
		Guest:        guestSvc,
		RateLimiter:  limiter,
		Logger:       slog.New(slog.DiscardHandler),
	})
	require.NoError(t, err)

	// Syntactically valid 43-char base64url token not present in DB.
	forgedCookie := &http.Cookie{
		Name:     guest.CookieName,
		Value:    strings.Repeat("A", 43),
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	}
	body := fmt.Sprintf(`{"merchant_id":%q,"code":"LAVKA300"}`, merchantID.String())

	// Exhaust POST IP hourly burst (2) -> lookups performed on allowed requests.
	for range ratelimit.CheckIPHourlyPolicy.Burst {
		w := performPublicCheckPost(t, h, "198.51.104.10", body, "application/json", forgedCookie)
		require.Equal(t, http.StatusAccepted, w.Code)
	}
	lookupsAfterBurst := guestRepo.lookups.Load()
	assert.Equal(t, ratelimit.CheckIPHourlyPolicy.Burst, lookupsAfterBurst)

	// Further POST requests from the same IP with forged cookies MUST be rejected pre-DB (zero extra DB lookups!).
	for range 3 {
		w := performPublicCheckPost(t, h, "198.51.104.10", body, "application/json", forgedCookie)
		require.Equal(t, http.StatusTooManyRequests, w.Code)
		assert.NotEmpty(t, w.Header().Get("Retry-After"))
	}
	assert.Equal(t, lookupsAfterBurst, guestRepo.lookups.Load(), "forged cookies must not hit guest_sessions once IP limit is exhausted")

	// Same pre-DB protection for GET /api/v1/checks/{id} polling.
	for range ratelimit.CheckStatusIPPolicy.Burst {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testPublicChecksPath+"/"+checkID.String(), http.NoBody)
		req.RemoteAddr = "198.51.104.11:1000"
		req.AddCookie(forgedCookie)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code)
	}
	lookupsAfterStatusBurst := guestRepo.lookups.Load()
	for range 3 {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testPublicChecksPath+"/"+checkID.String(), http.NoBody)
		req.RemoteAddr = "198.51.104.11:1000"
		req.AddCookie(forgedCookie)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		require.Equal(t, http.StatusTooManyRequests, w.Code)
	}
	assert.Equal(t, lookupsAfterStatusBurst, guestRepo.lookups.Load(), "forged cookies on status polling must not hit guest_sessions once IP limit is exhausted")
}

func TestPublicCheckSubmitErrorEmitsLazyCookieAndStatusClearsBadCookies(t *testing.T) {
	now := testHTTPNow
	merchantID := uuid.New()
	checkID := uuid.New()
	createdGuestID := uuid.New()

	limiter, err := ratelimit.NewMemoryLimiter(1000, time.Minute, func() time.Time { return now })
	require.NoError(t, err)
	defer limiter.Close()

	guestRepo := newMemoryGuestRepo()
	guestSvc, err := guest.NewService(guestRepo, testSubmissionGuestConfig(func() time.Time { return now }))
	require.NoError(t, err)

	stub := verificationStub{
		startPublicCheck: func(_ context.Context, _ verification.StartPublicCheckInput) (verification.PublicCheckView, error) {
			return verification.PublicCheckView{CreatedGuestSessionID: &createdGuestID}, verification.ErrAdapterUnavailable
		},
		getPublicCheck: func(_ context.Context, id uuid.UUID) (verification.PublicCheckView, error) {
			return verification.PublicCheckView{
				ID:           id,
				MerchantID:   merchantID,
				MerchantName: "Яндекс Лавка",
				Code:         "LAVKA300",
				Status:       verification.StatusQueued,
				Platform:     farmclient.PlatformWeb,
				CustomerType: farmclient.CustomerTypeAll,
				Region:       verification.DefaultRegion,
				CreatedAt:    now,
			}, nil
		},
	}

	h, err := New(Dependencies{
		Verification: stub,
		Guest:        guestSvc,
		RateLimiter:  limiter,
		GuestCookie:  GuestCookieConfig{Secure: true, MaxAge: 7776000},
		Logger:       slog.New(slog.DiscardHandler),
	})
	require.NoError(t, err)

	// 1. POST /api/v1/checks: if lazy guest session committed before farm 503, Set-Cookie pc_guest is still emitted!
	body := fmt.Sprintf(`{"merchant_id":%q,"code":"FARMFAIL10"}`, merchantID.String())
	wFail := performPublicCheckPost(t, h, "198.51.105.10", body, "application/json")
	require.Equal(t, http.StatusServiceUnavailable, wFail.Code)
	failCookies := wFail.Result().Cookies()
	require.Len(t, failCookies, 1, "committed lazy guest session must emit Set-Cookie even when farm submit returns 503")
	assert.Equal(t, guest.CookieName, failCookies[0].Name)
	assert.NotEmpty(t, failCookies[0].Value)
	assert.Positive(t, failCookies[0].MaxAge)

	// 2. GET /api/v1/checks/{id}: malformed, duplicate, and unknown/expired pc_guest cookies are cleared with Max-Age=0!
	for _, tc := range []struct {
		name    string
		cookies []*http.Cookie
	}{
		{
			name: "malformed",
			cookies: []*http.Cookie{{
				Name: guest.CookieName, Value: "not-a-valid-token!", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
			}},
		},
		{
			name: "duplicate",
			cookies: []*http.Cookie{
				{Name: guest.CookieName, Value: strings.Repeat("A", 43), HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode},
				{Name: guest.CookieName, Value: strings.Repeat("B", 43), HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode},
			},
		},
		{
			name: "expired_or_unknown",
			cookies: []*http.Cookie{{
				Name: guest.CookieName, Value: strings.Repeat("C", 43), HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
			}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testPublicChecksPath+"/"+checkID.String(), http.NoBody)
			req.RemoteAddr = "198.51.105.20:1000"
			for _, c := range tc.cookies {
				req.AddCookie(c)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			require.Equal(t, http.StatusOK, w.Code)
			setCookies := w.Header().Values("Set-Cookie")
			require.Len(t, setCookies, 1)
			assert.Contains(t, setCookies[0], "pc_guest=;")
			assert.Contains(t, setCookies[0], "Max-Age=0")
			assert.Contains(t, setCookies[0], "HttpOnly")
		})
	}
}

func TestPublicCheckPersistentDailyQuotaVisibilityAndOrphanCookiePostgres(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("PROMOCODE_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("PROMOCODE_TEST_DATABASE_URL is not set")
	}

	cfg, err := pgx.ParseConfig(dsn)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	t.Cleanup(cancel)

	conn, err := pgx.ConnectConfig(ctx, cfg)
	require.NoError(t, err)
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_ = conn.Close(cleanupCtx)
	})

	tx, err := conn.Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_ = tx.Rollback(cleanupCtx)
	})

	suffix := uuid.NewString()[:8]
	lavkaSlug := "lavka-q-" + suffix
	var failSubmit atomic.Bool

	farmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/internal/v1/capabilities":
			_ = json.NewEncoder(w).Encode(farmclient.CapabilitiesResponse{
				GeneratedAt: time.Now().UTC(),
				Merchants: []farmclient.MerchantCapability{
					{MerchantSlug: lavkaSlug, DisplayName: "Лавка", Platforms: []string{"web"}, CustomerTypes: []string{"all"}, Regions: []string{"RU-MOW"}, Available: true},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/internal/v1/checks":
			if failSubmit.Load() {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"error":"farm overloaded"}`))
				return
			}
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(farmclient.SubmitCheckResponse{
				JobID:     "quota-job-" + uuid.NewString()[:8],
				Status:    farmclient.JobStatusQueued,
				CreatedAt: time.Now().UTC(),
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(farmSrv.Close)

	store := postgres.NewCatalog(tx)
	lavka, err := store.CreateAdminMerchant(ctx, catalog.CreateMerchantInput{
		Name: "Квота Лавка " + suffix, SiteURL: "https://lavka.example.ru", Slug: &lavkaSlug, Visible: true, VerificationEnabled: true,
	})
	require.NoError(t, err)

	// Seed pending, rejected, hidden published, and manual check rows -> all must return 404 on GET /api/v1/checks/{id}.
	var pendingOfferID, rejectedOfferID, hiddenOfferID, visibleOfferID uuid.UUID
	require.NoError(t, tx.QueryRow(ctx, `INSERT INTO promo_codes (merchant_id, offer_type, code, publication_status) VALUES ($1, 'promo_code', 'QTPEND', 'pending') RETURNING id`, lavka.ID).Scan(&pendingOfferID))
	require.NoError(t, tx.QueryRow(ctx, `INSERT INTO promo_codes (merchant_id, offer_type, code, publication_status) VALUES ($1, 'promo_code', 'QTREJ', 'rejected') RETURNING id`, lavka.ID).Scan(&rejectedOfferID))
	require.NoError(t, tx.QueryRow(ctx, `
		INSERT INTO promo_codes (merchant_id, offer_type, title, code, category, benefit_kind, benefit_value, lifecycle, publication_status)
		VALUES ($1, 'promo_code', 'Hidden Pub', 'QTHID', 'food', 'percent', 10, 'active', 'published') RETURNING id
	`, lavka.ID).Scan(&hiddenOfferID))
	_, err = tx.Exec(ctx, `INSERT INTO feature_flags (scope, scope_id, flag, enabled) VALUES ('promo_code', $1, 'visible', false)`, hiddenOfferID)
	require.NoError(t, err)
	require.NoError(t, tx.QueryRow(ctx, `
		INSERT INTO promo_codes (merchant_id, offer_type, title, code, category, benefit_kind, benefit_value, lifecycle, publication_status)
		VALUES ($1, 'promo_code', 'Visible Pub', 'QTVIS', 'food', 'percent', 10, 'active', 'published') RETURNING id
	`, lavka.ID).Scan(&visibleOfferID))

	insertCheck := func(offerID uuid.UUID, method string) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		require.NoError(t, tx.QueryRow(ctx, `
			INSERT INTO promo_checks (
				promo_code_id, method, status, result,
				merchant_slug, requested_platform, requested_customer_type, region,
				started_at, finished_at
			)
			VALUES ($1, $2, 'applied', '{"context":{"platform":"web","customer_type":"all"}}'::jsonb, $3, 'web', 'all', 'RU-MOW', now(), now())
			RETURNING id
		`, offerID, method, lavkaSlug).Scan(&id))
		return id
	}
	blockedIDs := []uuid.UUID{
		insertCheck(pendingOfferID, "cart_test"),
		insertCheck(rejectedOfferID, "cart_test"),
		insertCheck(hiddenOfferID, "cart_test"),
		insertCheck(visibleOfferID, "manual"),
	}

	fc, err := farmclient.NewHTTPClient(farmclient.Config{
		BaseURL: farmSrv.URL, ServiceToken: testFarmServiceToken, Timeout: 5 * time.Second,
	})
	require.NoError(t, err)
	orch := verification.NewOrchestrator(store, fc, verification.Config{
		CheckTimeout: 90 * time.Second, CacheTTL: 6 * time.Hour, Logger: slog.New(slog.DiscardHandler),
	})
	guestSvc, err := guest.NewService(store, testSubmissionGuestConfig(time.Now))
	require.NoError(t, err)

	// Use NoopLimiter to simulate a fresh in-memory limiter immediately after API restart!
	h, err := New(Dependencies{
		Verification: orch,
		Guest:        guestSvc,
		RateLimiter:  ratelimit.NoopLimiter{},
		GuestCookie:  GuestCookieConfig{Secure: true, MaxAge: 7776000},
		Logger:       slog.New(slog.DiscardHandler),
	})
	require.NoError(t, err)

	for _, id := range blockedIDs {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testPublicChecksPath+"/"+id.String(), http.NoBody)
		req.RemoteAddr = "198.51.106.1:1000"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		assertCatalogWriteError(t, w, http.StatusNotFound, "not found")
	}

	// Create a real guest session and seed 15 historical checks within the last 24h.
	createdSess, err := guestSvc.Create(ctx)
	require.NoError(t, err)
	guestCookie := &http.Cookie{
		Name: guest.CookieName, Value: createdSess.RawToken, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
	}
	baseTS := time.Now().UTC().Add(-2 * time.Hour)
	for i := range int(verification.MaxDailyGuestChecks) {
		ts := baseTS.Add(time.Duration(i) * time.Minute)
		_, err = tx.Exec(ctx, `
			INSERT INTO promo_checks (promo_code_id, guest_session_id, method, status, result, created_at, finished_at, updated_at)
			VALUES ($1, $2, 'cart_test', 'inconclusive', '{"context":{"platform":"web","customer_type":"all"},"inconclusive_reason":"timeout"}'::jsonb, $3, $3, $3)
		`, visibleOfferID, createdSess.Session.ID, ts)
		require.NoError(t, err)
	}

	// 16th check is rejected by persistent PostgreSQL 24h quota with 429 + Retry-After despite NoopLimiter!
	w16 := performPublicCheckPost(t, h, "198.51.106.2", fmt.Sprintf(`{"merchant_id":%q,"code":"OVERDAILY16"}`, lavka.ID), "application/json", guestCookie)
	require.Equal(t, http.StatusTooManyRequests, w16.Code)
	assert.Equal(t, "15;w=86400", w16.Header().Get("RateLimit-Policy"))
	assert.NotEmpty(t, w16.Header().Get("Retry-After"))

	// Fresh guest when farm submit fails with 503 still receives Set-Cookie: pc_guest (no orphan guest_sessions).
	failSubmit.Store(true)
	w503 := performPublicCheckPost(t, h, "198.51.106.3", fmt.Sprintf(`{"merchant_id":%q,"code":"FAILFARM503"}`, lavka.ID), "application/json")
	require.Equal(t, http.StatusServiceUnavailable, w503.Code)
	cookies503 := w503.Result().Cookies()
	require.Len(t, cookies503, 1)
	assert.Equal(t, guest.CookieName, cookies503[0].Name)
	assert.NotEmpty(t, cookies503[0].Value)
}
