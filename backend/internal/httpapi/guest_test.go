package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lDizil/promocode-checker/backend/internal/auth"
	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/guest"
	"github.com/lDizil/promocode-checker/backend/internal/httpapi/oas"
	"github.com/lDizil/promocode-checker/backend/internal/ratelimit"
)

type memoryGuestRepo struct {
	mu       sync.Mutex
	sessions map[string]guest.Session
}

func newMemoryGuestRepo() *memoryGuestRepo {
	return &memoryGuestRepo{sessions: make(map[string]guest.Session)}
}

func (r *memoryGuestRepo) CreateGuestSession(_ context.Context, tokenHash []byte, now, expiresAt time.Time) (guest.Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := guest.Session{
		ID:             uuid.New(),
		CreatedAt:      now,
		LastSeenAt:     now,
		TokenRotatedAt: now,
		ExpiresAt:      expiresAt,
	}
	r.sessions[string(tokenHash)] = s
	return s, nil
}

func (r *memoryGuestRepo) GetGuestSessionByTokenHash(_ context.Context, tokenHash []byte, now time.Time) (guest.Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.sessions[string(tokenHash)]
	if !ok || !s.ExpiresAt.After(now) {
		return guest.Session{}, guest.ErrSessionNotFound
	}
	return s, nil
}

func (r *memoryGuestRepo) TouchGuestSession(_ context.Context, id uuid.UUID, now, expiresAt time.Time, clearPrev bool) (guest.Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for k := range r.sessions {
		s := r.sessions[k]
		if s.ID != id || !s.ExpiresAt.After(now) {
			continue
		}
		if now.After(s.LastSeenAt) {
			s.LastSeenAt = now
		}
		if expiresAt.After(s.ExpiresAt) {
			s.ExpiresAt = expiresAt
		}
		if clearPrev && s.PrevTokenExpiresAt != nil && !s.PrevTokenExpiresAt.After(now) {
			s.PrevTokenExpiresAt = nil
		}
		r.sessions[k] = s
		return s, nil
	}
	return guest.Session{}, guest.ErrSessionNotFound
}

func (r *memoryGuestRepo) RotateGuestSessionToken(_ context.Context, id uuid.UUID, currentHash, newHash []byte, now, prevExpiresAt, expiresAt time.Time) (guest.Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.sessions[string(currentHash)]
	if !ok || s.ID != id || !s.ExpiresAt.After(now) {
		return guest.Session{}, guest.ErrSessionNotFound
	}
	delete(r.sessions, string(currentHash))
	prevExp := prevExpiresAt
	s.TokenRotatedAt = now
	s.LastSeenAt = now
	s.ExpiresAt = expiresAt
	s.PrevTokenExpiresAt = &prevExp
	r.sessions[string(newHash)] = s
	return s, nil
}

func (r *memoryGuestRepo) DeleteExpiredGuestSessions(context.Context, time.Time, int32) (int64, error) {
	return 0, nil
}

func newTestGuestService(t *testing.T, nowFn func() time.Time) *guest.Service {
	t.Helper()
	repo := newMemoryGuestRepo()
	svc, err := guest.NewService(repo, guest.Config{
		SessionTTL:    90 * 24 * time.Hour,
		TouchInterval: time.Hour,
		RenewAfter:    15 * 24 * time.Hour,
		RotateAfter:   30 * 24 * time.Hour,
		RotateGrace:   60 * time.Second,
		Now:           nowFn,
	})
	require.NoError(t, err)
	return svc
}

func addTestGuestCookie(req *http.Request, val string) {
	req.AddCookie(&http.Cookie{
		Name:     guest.CookieName,
		Value:    val,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	})
}

func TestReadCatalogRoutesNeverEmitSetCookie(t *testing.T) {
	svc := newTestGuestService(t, nil)
	h, err := New(Dependencies{
		Catalog: catalog.New(repositoryStub{
			listMerchants:  func(catalog.Page) ([]catalog.Merchant, error) { return nil, nil },
			listPromoCodes: func(catalog.PromoFilter) ([]catalog.PromoCode, error) { return nil, nil },
		}),
		Guest: svc,
	})
	require.NoError(t, err)

	for _, target := range []string{"/api/v1/merchants", "/api/v1/promocodes"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody))
		assert.Equal(t, http.StatusOK, w.Code)
		assert.Empty(t, w.Header().Values("Set-Cookie"))
	}
}

func TestEnsureGuestSessionLifecycleAndCookieAttributes(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	svc := newTestGuestService(t, func() time.Time { return now })
	limiter, err := ratelimit.NewMemoryLimiter(1000, time.Minute, func() time.Time { return now })
	require.NoError(t, err)
	defer limiter.Close()

	for _, secure := range []bool{true, false} {
		t.Run("secure="+strconv.FormatBool(secure), func(t *testing.T) {
			h, newErr := New(Dependencies{
				Guest:       svc,
				RateLimiter: limiter,
				GuestCookie: GuestCookieConfig{Secure: secure, MaxAge: 7776000},
			})
			require.NoError(t, newErr)

			ip := "198.51.100." + strconv.Itoa(map[bool]int{true: 1, false: 2}[secure]) + ":12345"

			// 1. First request without cookie -> 201 Created + Set-Cookie.
			req1 := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "https://example.com/api/v1/guest/session", http.NoBody)
			req1.RemoteAddr = ip
			w1 := httptest.NewRecorder()
			h.ServeHTTP(w1, req1)

			require.Equal(t, http.StatusCreated, w1.Code)
			assert.Equal(t, "no-store", w1.Header().Get("Cache-Control"))

			var body1 map[string]any
			require.NoError(t, json.Unmarshal(w1.Body.Bytes(), &body1))
			assert.Len(t, body1, 1)
			assert.Contains(t, body1, "expires_at")

			cookies := w1.Result().Cookies()
			require.Len(t, cookies, 1)
			c := cookies[0]
			assert.Equal(t, guest.CookieName, c.Name)
			assert.True(t, guest.ValidateRawToken(c.Value))
			assert.Equal(t, "/", c.Path)
			assert.Equal(t, 7776000, c.MaxAge)
			assert.True(t, c.HttpOnly)
			assert.Equal(t, secure, c.Secure)
			assert.Equal(t, http.SameSiteLaxMode, c.SameSite)
			assert.Empty(t, c.Domain)

			// 2. Repeated calls with valid cookie -> 200 OK without Set-Cookie and without burning guest_session_create.
			for range 5 {
				req2 := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "https://example.com/api/v1/guest/session", http.NoBody)
				req2.RemoteAddr = ip
				addTestGuestCookie(req2, c.Value)
				w2 := httptest.NewRecorder()
				h.ServeHTTP(w2, req2)

				require.Equal(t, http.StatusOK, w2.Code)
				assert.Empty(t, w2.Header().Values("Set-Cookie"))
			}

			// 3. Malformed or duplicate cookie falls back to creating a fresh session (201) + new Set-Cookie.
			reqBad := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "https://example.com/api/v1/guest/session", http.NoBody)
			reqBad.RemoteAddr = ip
			addTestGuestCookie(reqBad, "malformed")
			wBad := httptest.NewRecorder()
			h.ServeHTTP(wBad, reqBad)
			require.Equal(t, http.StatusCreated, wBad.Code)
			require.Len(t, wBad.Result().Cookies(), 1)

			reqDup := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "https://example.com/api/v1/guest/session", http.NoBody)
			reqDup.RemoteAddr = ip
			addTestGuestCookie(reqDup, c.Value)
			addTestGuestCookie(reqDup, c.Value)
			wDup := httptest.NewRecorder()
			h.ServeHTTP(wDup, reqDup)
			require.Equal(t, http.StatusCreated, wDup.Code)
			require.Len(t, wDup.Result().Cookies(), 1)

			// 4th create (1st + malformed + duplicate + 4th) hits guest_session_create burst=3 -> 429!
			req4 := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "https://example.com/api/v1/guest/session", http.NoBody)
			req4.RemoteAddr = ip
			w4 := httptest.NewRecorder()
			h.ServeHTTP(w4, req4)
			assertTooManyRequests(t, w4, "5;w=3600", 5)
		})
	}
}

func TestEnsureGuestSessionRenewAndRotateReissuesCookie(t *testing.T) {
	curNow := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	svc := newTestGuestService(t, func() time.Time { return curNow })
	h, err := New(Dependencies{
		Guest:       svc,
		GuestCookie: GuestCookieConfig{Secure: true, MaxAge: 7776000},
	})
	require.NoError(t, err)

	reqCreate := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/guest/session", http.NoBody)
	wCreate := httptest.NewRecorder()
	h.ServeHTTP(wCreate, reqCreate)
	require.Equal(t, http.StatusCreated, wCreate.Code)
	tok0 := wCreate.Result().Cookies()[0].Value

	// Advance 16 days -> sliding renew keeps same token and re-issues Set-Cookie with 200 OK.
	curNow = curNow.Add(16 * 24 * time.Hour)
	reqRenew := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/guest/session", http.NoBody)
	addTestGuestCookie(reqRenew, tok0)
	wRenew := httptest.NewRecorder()
	h.ServeHTTP(wRenew, reqRenew)
	require.Equal(t, http.StatusOK, wRenew.Code)
	require.Len(t, wRenew.Result().Cookies(), 1)
	assert.Equal(t, tok0, wRenew.Result().Cookies()[0].Value)

	// Advance to 31 days since creation -> rotation issues a new token and Set-Cookie with 200 OK.
	curNow = curNow.Add(15 * 24 * time.Hour)
	reqRotate := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/guest/session", http.NoBody)
	addTestGuestCookie(reqRotate, tok0)
	wRotate := httptest.NewRecorder()
	h.ServeHTTP(wRotate, reqRotate)
	require.Equal(t, http.StatusOK, wRotate.Code)
	require.Len(t, wRotate.Result().Cookies(), 1)
	tok1 := wRotate.Result().Cookies()[0].Value
	assert.True(t, guest.ValidateRawToken(tok1))
	assert.NotEqual(t, tok0, tok1)

	// Advance past 90-day TTL -> valid-format expired cookie falls back to creating a fresh session (201 + new Set-Cookie).
	curNow = curNow.Add(91 * 24 * time.Hour)
	reqExpired := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/guest/session", http.NoBody)
	addTestGuestCookie(reqExpired, tok1)
	wExpired := httptest.NewRecorder()
	h.ServeHTTP(wExpired, reqExpired)
	require.Equal(t, http.StatusCreated, wExpired.Code)
	require.Len(t, wExpired.Result().Cookies(), 1)
	tok2 := wExpired.Result().Cookies()[0].Value
	assert.True(t, guest.ValidateRawToken(tok2))
	assert.NotEqual(t, tok1, tok2)
}

func TestEnsureGuestSessionCrossOriginRejectedWithoutBurningQuota(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	svc := newTestGuestService(t, func() time.Time { return now })
	limiter, err := ratelimit.NewMemoryLimiter(1000, time.Minute, func() time.Time { return now })
	require.NoError(t, err)
	defer limiter.Close()

	h, err := New(Dependencies{
		Guest:       svc,
		RateLimiter: limiter,
		GuestCookie: GuestCookieConfig{Secure: true, MaxAge: 7776000},
	})
	require.NoError(t, err)

	const clientIP = "203.0.113.55:44321"
	for _, tc := range []struct {
		name         string
		origin       string
		secFetchSite string
	}{
		{name: "evil origin", origin: "https://evil.example"},
		{name: "sibling subdomain origin", origin: "https://evil.example.com"},
		{name: "sec-fetch-site cross-site", secFetchSite: "cross-site"},
		{name: "sec-fetch-site same-site", secFetchSite: "same-site"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for range 15 {
				req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "https://example.com/api/v1/guest/session", http.NoBody)
				req.RemoteAddr = clientIP
				if tc.origin != "" {
					req.Header.Set("Origin", tc.origin)
				}
				if tc.secFetchSite != "" {
					req.Header.Set("Sec-Fetch-Site", tc.secFetchSite)
				}
				w := httptest.NewRecorder()
				h.ServeHTTP(w, req)

				assert.Equal(t, http.StatusForbidden, w.Code)
				assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
				var body map[string]string
				require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
				assert.Equal(t, "cross-origin request rejected", body["error"])
			}
		})
	}

	// Same-origin POST after 60 cross-origin attempts must still succeed (201), proving quotas were not burned.
	reqOK := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "https://example.com/api/v1/guest/session", http.NoBody)
	reqOK.RemoteAddr = clientIP
	reqOK.Header.Set("Origin", "https://example.com")
	reqOK.Header.Set("Sec-Fetch-Site", "same-origin")
	wOK := httptest.NewRecorder()
	h.ServeHTTP(wOK, reqOK)
	assert.Equal(t, http.StatusCreated, wOK.Code)
}

func TestRateLimitingAllCategoriesAndBypassProtection(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	svc := newTestGuestService(t, func() time.Time { return now })
	limiter, err := ratelimit.NewMemoryLimiter(1000, time.Minute, func() time.Time { return now })
	require.NoError(t, err)
	defer limiter.Close()

	offersStub := offerServiceStub{
		listMerchantProfiles: func(catalog.MerchantFilter) (catalog.MerchantProfilePageResult, error) {
			return catalog.MerchantProfilePageResult{Items: []catalog.MerchantProfile{}, Limit: 20}, nil
		},
		searchCatalog: func(catalog.OfferFilter) (catalog.SearchResult, error) {
			return catalog.SearchResult{Merchants: []catalog.MerchantSummary{}, Offers: []catalog.Offer{}, Limit: 20}, nil
		},
	}

	var logs bytes.Buffer
	h, err := New(Dependencies{
		Catalog:        catalog.New(repositoryStub{listMerchants: func(catalog.Page) ([]catalog.Merchant, error) { return nil, nil }}),
		Offers:         offersStub,
		Guest:          svc,
		RateLimiter:    limiter,
		TrustedProxies: []netip.Prefix{netip.MustParsePrefix("172.28.0.0/24")},
		GuestCookie:    GuestCookieConfig{Secure: false, MaxAge: 7776000},
		Logger:         slog.New(slog.NewTextHandler(&logs, nil)),
	})
	require.NoError(t, err)

	t.Run("trailing slash on protected routes cannot bypass read rate limit", func(t *testing.T) {
		const ip = "198.51.100.11:1000"
		targets := []struct {
			method string
			path   string
		}{
			{http.MethodGet, "/api/v1/admin/merchants/"},
			{http.MethodPatch, "/api/v1/merchants/"},
			{http.MethodDelete, "/api/v1/merchants/"},
			{http.MethodPatch, "/api/v1/promocodes/"},
			{http.MethodDelete, "/api/v1/promocodes/"},
			{http.MethodGet, "/api/v1/nonexistent"},
		}
		for i := range int(ratelimit.ReadIPPolicy.Burst) {
			tc := targets[i%len(targets)]
			req := httptest.NewRequestWithContext(t.Context(), tc.method, tc.path, http.NoBody)
			req.RemoteAddr = ip
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			assert.Equal(t, http.StatusNotFound, w.Code)
		}

		for _, tc := range targets {
			req := httptest.NewRequestWithContext(t.Context(), tc.method, tc.path, http.NoBody)
			req.RemoteAddr = ip
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			assertTooManyRequests(t, w, "120;w=60", 120)
		}
	})

	t.Run("HEAD on admin route goes under read limit", func(t *testing.T) {
		const ip = "198.51.100.12:1000"
		for range ratelimit.ReadIPPolicy.Burst {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodHead, "/api/v1/admin/merchants", http.NoBody)
			req.RemoteAddr = ip
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			assert.Equal(t, http.StatusMethodNotAllowed, w.Code)
		}

		req := httptest.NewRequestWithContext(t.Context(), http.MethodHead, "/api/v1/admin/merchants", http.NoBody)
		req.RemoteAddr = ip
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		assertTooManyRequests(t, w, "120;w=60", 120)
	})

	t.Run("search and list?search share tighter search limit before malformed query 400", func(t *testing.T) {
		const ip = "198.51.100.13:1000"
		for i := range int(ratelimit.SearchIPPolicy.Burst) {
			target := "/api/v1/search?q=ozon"
			if i%2 == 1 {
				target = "/api/v1/merchants?search=ozon"
			}
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody)
			req.RemoteAddr = ip
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			assert.Equal(t, http.StatusOK, w.Code)
		}

		// Malformed query with search must still hit 429 before returning 400.
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/merchants?search=ozon&limit=%XX", http.NoBody)
		req.RemoteAddr = ip
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		assertTooManyRequests(t, w, "40;w=60", 40)
	})

	t.Run("guest session endpoint pre-DB limit triggers on repeated 200 OK calls", func(t *testing.T) {
		const ip = "198.51.100.14:1000"
		req1 := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/guest/session", http.NoBody)
		req1.RemoteAddr = ip
		w1 := httptest.NewRecorder()
		h.ServeHTTP(w1, req1)
		require.Equal(t, http.StatusCreated, w1.Code)
		tok := w1.Result().Cookies()[0].Value

		// Burst is 10 total calls (1 already spent above -> 9 more 200 OK calls, 11th -> 429).
		for range ratelimit.GuestEndpointIPPolicy.Burst - 1 {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/guest/session", http.NoBody)
			req.RemoteAddr = ip
			addTestGuestCookie(req, tok)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			assert.Equal(t, http.StatusOK, w.Code)
		}

		reqLimit := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/guest/session", http.NoBody)
		reqLimit.RemoteAddr = ip
		addTestGuestCookie(reqLimit, tok)
		wLimit := httptest.NewRecorder()
		h.ServeHTTP(wLimit, reqLimit)
		assertTooManyRequests(t, wLimit, "30;w=60", 30)
	})

	t.Run("trusted proxy isolates client XFF IP while untrusted remote cannot spoof", func(t *testing.T) {
		for range ratelimit.SearchIPPolicy.Burst {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/search?q=test", http.NoBody)
			req.RemoteAddr = "172.28.0.10:1234"
			req.Header.Set("X-Forwarded-For", "203.0.113.80")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			assert.Equal(t, http.StatusOK, w.Code)
		}

		// 203.0.113.80 is exhausted, while 203.0.113.81 through same proxy is unaffected.
		reqBlocked := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/search?q=test", http.NoBody)
		reqBlocked.RemoteAddr = "172.28.0.10:1234"
		reqBlocked.Header.Set("X-Forwarded-For", "203.0.113.80")
		wBlocked := httptest.NewRecorder()
		h.ServeHTTP(wBlocked, reqBlocked)
		assertTooManyRequests(t, wBlocked, "40;w=60", 40)

		reqOther := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/search?q=test", http.NoBody)
		reqOther.RemoteAddr = "172.28.0.10:1234"
		reqOther.Header.Set("X-Forwarded-For", "203.0.113.81")
		wOther := httptest.NewRecorder()
		h.ServeHTTP(wOther, reqOther)
		assert.Equal(t, http.StatusOK, wOther.Code)
	})

	assert.Empty(t, logs.String())
}

func TestAuthFailGuardTwoPhaseLimiting(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	limiter, err := ratelimit.NewMemoryLimiter(1000, time.Minute, func() time.Time { return now })
	require.NoError(t, err)
	defer limiter.Close()

	var authLookupCalls int
	store := userStoreStub{
		lookup: func(_ context.Context, subject string) (auth.User, error) {
			authLookupCalls++
			if subject == testAdminSub {
				return auth.User{ID: testAdminAccountID, AuthSubject: testAdminSub, Role: auth.RoleAdmin}, nil
			}
			return auth.User{ID: testEditorAcctID, AuthSubject: testEditorSub, Role: auth.RoleEditor}, nil
		},
	}
	authenticator, err := auth.NewAuthenticator(auth.Config{
		StaticAdminToken: testAdminToken,
		TokenSecret:      testHTTPJWTSecret,
		Users:            store,
		Now:              func() time.Time { return now },
	})
	require.NoError(t, err)

	adminTok, err := auth.SignHS256Token(testHTTPJWTSecret, testAdminSub, now.Add(time.Hour))
	require.NoError(t, err)
	editorTok, err := auth.SignHS256Token(testHTTPJWTSecret, testEditorSub, now.Add(time.Hour))
	require.NoError(t, err)

	h, err := New(Dependencies{
		Writer: writerStub{},
		AdminMerchants: adminMerchantsStub{
			listMerchants: func(context.Context, catalog.AdminMerchantFilter) (catalog.PageResult[catalog.AdminMerchant], error) {
				return catalog.PageResult[catalog.AdminMerchant]{}, nil
			},
		},
		Auth:        authenticator,
		RateLimiter: limiter,
	})
	require.NoError(t, err)

	const ip = "198.51.100.77:5555"

	// 25 valid admin requests must NOT consume Auth-Fail Guard quota.
	for range 25 {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/admin/merchants", http.NoBody)
		req.RemoteAddr = ip
		req.Header.Set("Authorization", "Bearer "+adminTok)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code)
	}

	// 20 failing requests (10 x 401 + 10 x 403).
	for i := range 20 {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/admin/merchants", http.NoBody)
		req.RemoteAddr = ip
		if i%2 == 0 {
			req.Header.Set("Authorization", "Bearer invalid")
		} else {
			req.Header.Set("Authorization", "Bearer "+editorTok)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if i%2 == 0 {
			require.Equal(t, http.StatusUnauthorized, w.Code)
		} else {
			require.Equal(t, http.StatusForbidden, w.Code)
		}
	}

	// 21st request (even with valid admin token!) is blocked with 429 BEFORE JWT verification and DB user lookup!
	lookupsBefore := authLookupCalls
	reqBlocked := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/admin/merchants", http.NoBody)
	reqBlocked.RemoteAddr = ip
	reqBlocked.Header.Set("Authorization", "Bearer "+adminTok)
	wBlocked := httptest.NewRecorder()
	h.ServeHTTP(wBlocked, reqBlocked)
	assertTooManyRequests(t, wBlocked, "20;w=300", 20)
	assert.Equal(t, lookupsBefore, authLookupCalls, "blocked IP must not hit DB user lookup")
}

func TestAuthFailGuardDebitsOnCanceledContext(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	limiter, err := ratelimit.NewMemoryLimiter(1000, time.Minute, func() time.Time { return now })
	require.NoError(t, err)
	defer limiter.Close()

	var cancelReq context.CancelFunc
	store := userStoreStub{
		lookup: func(_ context.Context, _ string) (auth.User, error) {
			if cancelReq != nil {
				cancelReq()
			}
			return auth.User{ID: testEditorAcctID, AuthSubject: testEditorSub, Role: auth.RoleEditor}, nil
		},
	}
	authenticator, err := auth.NewAuthenticator(auth.Config{
		TokenSecret: testHTTPJWTSecret,
		Users:       store,
		Now:         func() time.Time { return now },
	})
	require.NoError(t, err)

	editorTok, err := auth.SignHS256Token(testHTTPJWTSecret, testEditorSub, now.Add(time.Hour))
	require.NoError(t, err)

	h, err := New(Dependencies{
		Writer:         writerStub{},
		AdminMerchants: adminMerchantsStub{},
		Auth:           authenticator,
		RateLimiter:    limiter,
	})
	require.NoError(t, err)

	const ip = "198.51.100.88:5555"
	for range 20 {
		reqCtx, cancel := context.WithCancel(t.Context())
		cancelReq = cancel
		req := httptest.NewRequestWithContext(reqCtx, http.MethodGet, "/api/v1/admin/merchants", http.NoBody)
		req.RemoteAddr = ip
		req.Header.Set("Authorization", "Bearer "+editorTok)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		cancel()
		require.Equal(t, http.StatusForbidden, w.Code)
	}

	reqBlocked := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/admin/merchants", http.NoBody)
	reqBlocked.RemoteAddr = ip
	reqBlocked.Header.Set("Authorization", "Bearer "+editorTok)
	wBlocked := httptest.NewRecorder()
	h.ServeHTTP(wBlocked, reqBlocked)
	assertTooManyRequests(t, wBlocked, "20;w=300", 20)
}

func TestGuestSessionAndRateLimitLogsLeakNothingSensitive(t *testing.T) {
	const rawToken = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	tokenHash := sha256.Sum256([]byte(rawToken))
	hashHex := hex.EncodeToString(tokenHash[:])

	var logs bytes.Buffer
	svc, err := guest.NewService(failingGuestRepo{err: errors.New("sensitive-pg-detail")}, guest.Config{
		SessionTTL:    90 * 24 * time.Hour,
		TouchInterval: time.Hour,
		RenewAfter:    15 * 24 * time.Hour,
		RotateAfter:   30 * 24 * time.Hour,
		RotateGrace:   60 * time.Second,
	})
	require.NoError(t, err)

	h, err := New(Dependencies{
		Guest:          svc,
		TrustedProxies: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")},
		Logger:         slog.New(slog.NewTextHandler(&logs, nil)),
	})
	require.NoError(t, err)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/guest/session", http.NoBody)
	req.RemoteAddr = "127.0.0.1:8080"
	req.Header.Set("X-Forwarded-For", "203.0.113.250")
	addTestGuestCookie(req, rawToken)

	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	require.Equal(t, http.StatusInternalServerError, w.Code)

	logText := logs.String()
	assert.Contains(t, logText, "error_type=")
	assert.NotContains(t, logText, rawToken)
	assert.NotContains(t, logText, hashHex)
	assert.NotContains(t, logText, "203.0.113.250")
	assert.NotContains(t, logText, "sensitive-pg-detail")
	assert.NotContains(t, logText, guest.CookieName)
}

type failingGuestRepo struct {
	err error
}

func (f failingGuestRepo) CreateGuestSession(context.Context, []byte, time.Time, time.Time) (guest.Session, error) {
	return guest.Session{}, f.err
}

func (f failingGuestRepo) GetGuestSessionByTokenHash(context.Context, []byte, time.Time) (guest.Session, error) {
	return guest.Session{}, f.err
}

func (f failingGuestRepo) TouchGuestSession(context.Context, uuid.UUID, time.Time, time.Time, bool) (guest.Session, error) {
	return guest.Session{}, f.err
}

func (f failingGuestRepo) RotateGuestSessionToken(context.Context, uuid.UUID, []byte, []byte, time.Time, time.Time, time.Time) (guest.Session, error) {
	return guest.Session{}, f.err
}

func (f failingGuestRepo) DeleteExpiredGuestSessions(context.Context, time.Time, int32) (int64, error) {
	return 0, f.err
}

func assertTooManyRequests(t *testing.T, w *httptest.ResponseRecorder, wantPolicy string, wantLimit int64) {
	t.Helper()
	require.Equal(t, http.StatusTooManyRequests, w.Code)
	assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	assert.Contains(t, w.Header().Get("Content-Type"), "application/json")

	retryHeader, err := strconv.ParseInt(w.Header().Get("Retry-After"), 10, 64)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, retryHeader, int64(1))

	limitHeader, err := strconv.ParseInt(w.Header().Get("RateLimit-Limit"), 10, 64)
	require.NoError(t, err)
	assert.Equal(t, wantLimit, limitHeader)

	assert.Equal(t, "0", w.Header().Get("RateLimit-Remaining"))

	resetHeader, err := strconv.ParseInt(w.Header().Get("RateLimit-Reset"), 10, 64)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, resetHeader, retryHeader)

	assert.Equal(t, wantPolicy, w.Header().Get("RateLimit-Policy"))

	var body oas.RateLimitError
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, "rate limit exceeded", body.Error)
	assert.Equal(t, retryHeader, body.RetryAfterSeconds)

	// No IP/subnet/session leaks in headers or JSON body.
	raw := w.Body.String()
	assert.NotContains(t, raw, "198.51.100")
	assert.NotContains(t, raw, "203.0.113")
	assert.NotContains(t, strings.ToLower(w.Header().Get("RateLimit-Policy")), "198.51.100")
}
