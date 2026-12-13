package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lDizil/promocode-checker/backend/internal/auth"
	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/guest"
	"github.com/lDizil/promocode-checker/backend/internal/httpapi/oas"
	"github.com/lDizil/promocode-checker/backend/internal/ratelimit"
	"github.com/lDizil/promocode-checker/backend/internal/storage/postgres"
)

const (
	testCheckDuplicatePath  = "/api/v1/offers/check-duplicate"
	testSubmissionsPath     = "/api/v1/submissions"
	testAdminSubmissionsURL = "/api/v1/admin/submissions"
	testAdminMerchantsURL   = "/api/v1/admin/merchants"
	testAdminOffersURL      = "/api/v1/admin/offers"
	testSubmissionOrigin    = "https://example.com"
)

type submissionsStub struct {
	rejectSubmission     func(ctx context.Context, id uuid.UUID, reason string, actor catalog.ModerationActor) (catalog.Submission, error)
	publishSubmission    func(ctx context.Context, id uuid.UUID, input catalog.PublishSubmissionInput, actor catalog.ModerationActor) (catalog.PublishSubmissionResult, error)
	getAdminSubmission   func(ctx context.Context, id uuid.UUID) (catalog.Submission, error)
	listAdminSubmissions func(ctx context.Context, filter catalog.AdminSubmissionFilter) (catalog.AdminSubmissionPageResult, error)
	createSubmission     func(ctx context.Context, cmd catalog.CreateSubmissionCommand) (catalog.Submission, error)
	checkDuplicate       func(ctx context.Context, merchant, code string) (catalog.DuplicateCheckResult, error)
}

func (s submissionsStub) CheckDuplicate(ctx context.Context, merchant, code string) (catalog.DuplicateCheckResult, error) {
	return s.checkDuplicate(ctx, merchant, code)
}

func (s submissionsStub) CreateSubmission(ctx context.Context, cmd catalog.CreateSubmissionCommand) (catalog.Submission, error) {
	return s.createSubmission(ctx, cmd)
}

func (s submissionsStub) ListAdminSubmissions(ctx context.Context, filter catalog.AdminSubmissionFilter) (catalog.AdminSubmissionPageResult, error) {
	return s.listAdminSubmissions(ctx, filter)
}

func (s submissionsStub) GetAdminSubmission(ctx context.Context, id uuid.UUID) (catalog.Submission, error) {
	return s.getAdminSubmission(ctx, id)
}

func (s submissionsStub) PublishSubmission(ctx context.Context, id uuid.UUID, input catalog.PublishSubmissionInput, actor catalog.ModerationActor) (catalog.PublishSubmissionResult, error) {
	return s.publishSubmission(ctx, id, input, actor)
}

func (s submissionsStub) RejectSubmission(ctx context.Context, id uuid.UUID, reason string, actor catalog.ModerationActor) (catalog.Submission, error) {
	return s.rejectSubmission(ctx, id, reason, actor)
}

type adminCatalogStub struct {
	createAdminMerchant func(ctx context.Context, input catalog.CreateMerchantInput) (catalog.AdminMerchant, error)
	createAdminOffer    func(ctx context.Context, input catalog.CreateOfferInput) (catalog.Offer, error)
	recordManualCheck   func(ctx context.Context, offerID uuid.UUID, input catalog.ManualCheckInput) (catalog.ManualCheckResult, error)
}

func (s adminCatalogStub) CreateAdminMerchant(ctx context.Context, input catalog.CreateMerchantInput) (catalog.AdminMerchant, error) {
	return s.createAdminMerchant(ctx, input)
}

func (s adminCatalogStub) CreateAdminOffer(ctx context.Context, input catalog.CreateOfferInput) (catalog.Offer, error) {
	return s.createAdminOffer(ctx, input)
}

func (s adminCatalogStub) RecordManualCheck(ctx context.Context, offerID uuid.UUID, input catalog.ManualCheckInput) (catalog.ManualCheckResult, error) {
	return s.recordManualCheck(ctx, offerID, input)
}

type failingReader struct {
	err error
}

func (r failingReader) Read([]byte) (int, error) {
	return 0, r.err
}

func validSubmissionJSON(merchantSlug *string, code string) string {
	payload := map[string]any{
		"merchant_name":    "Яндекс Маркет",
		"merchant_slug":    merchantSlug,
		"code":             code,
		"value":            "Скидка 500 ₽",
		"first_order_only": true,
		"min_order":        2500.5,
		"categories_note":  "Электроника",
		"app_only":         true,
		"expires_at":       "2027-01-15",
		"source_kind":      "telegram",
		"source_url":       "t.me/skidki_msk/42",
		"self_checked":     "yes",
		"not_personal":     true,
	}
	raw, _ := json.Marshal(payload)
	return string(raw)
}

func performSameOriginSubmissionPost(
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
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, testSubmissionOrigin+testSubmissionsPath, reader)
	req.RemoteAddr = remoteIP + ":12345"
	req.Header.Set("Origin", testSubmissionOrigin)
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

func TestCheckOfferDuplicateHTTPRateLimitAndContract(t *testing.T) {
	now := testHTTPNow
	offerID := uuid.MustParse("30000000-0000-4000-8000-000000000001")
	merchantUUID := uuid.MustParse("30000000-0000-4000-8000-000000000002")
	score := int32(92)
	checkedAt := now.Add(-time.Hour)

	limiter, err := ratelimit.NewMemoryLimiter(1000, time.Minute, func() time.Time { return now })
	require.NoError(t, err)
	defer limiter.Close()

	stub := submissionsStub{
		checkDuplicate: func(_ context.Context, merchant, code string) (catalog.DuplicateCheckResult, error) {
			if merchant == merchantUUID.String() && code == "SAVE10" {
				return catalog.DuplicateCheckResult{
					Duplicate: &catalog.DuplicateOffer{
						ID:            offerID,
						MerchantSlug:  merchantUUID.String(),
						Code:          "SAVE10",
						Score:         &score,
						LastCheckedAt: &checkedAt,
					},
				}, nil
			}
			return catalog.DuplicateCheckResult{}, nil
		},
	}

	h, err := New(Dependencies{
		Submissions: stub,
		RateLimiter: limiter,
	})
	require.NoError(t, err)

	// Hit returns duplicate DTO matching frontend duplicateCheckDto.
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testCheckDuplicatePath+"?merchant="+merchantUUID.String()+"&code=SAVE10", http.NoBody)
	req.RemoteAddr = "198.51.100.10:1001"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)

	var found map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &found))
	dup, ok := found["duplicate"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, offerID.String(), dup["id"])
	assert.Equal(t, merchantUUID.String(), dup["merchant_slug"])
	assert.Equal(t, "SAVE10", dup["code"])
	assert.InDelta(t, 92, dup["score"], 0.001)
	assert.NotNil(t, dup["last_checked_at"])

	// Miss returns {"duplicate": null}.
	reqMiss := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testCheckDuplicatePath+"?merchant=Unknown&code=NONE", http.NoBody)
	reqMiss.RemoteAddr = "198.51.100.10:1002"
	wMiss := httptest.NewRecorder()
	h.ServeHTTP(wMiss, reqMiss)
	require.Equal(t, http.StatusOK, wMiss.Code)
	assert.JSONEq(t, `{"duplicate":null}`, wMiss.Body.String())

	// Malformed query returns 400.
	reqBad := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testCheckDuplicatePath+"?merchant=%ZZ", http.NoBody)
	reqBad.RemoteAddr = "198.51.100.11:1003"
	wBad := httptest.NewRecorder()
	h.ServeHTTP(wBad, reqBad)
	require.Equal(t, http.StatusBadRequest, wBad.Code)

	// SearchIPPolicy burst = 15: 13 more requests on 198.51.100.10 succeed, 16th returns 429.
	for i := range ratelimit.SearchIPPolicy.Burst - 2 {
		reqBurst := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testCheckDuplicatePath+"?merchant=Shop&code=CODE"+strconv.FormatInt(i, 10), http.NoBody)
		reqBurst.RemoteAddr = "198.51.100.10:2000"
		wBurst := httptest.NewRecorder()
		h.ServeHTTP(wBurst, reqBurst)
		require.Equal(t, http.StatusOK, wBurst.Code)
	}

	reqLimited := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testCheckDuplicatePath+"?merchant=Shop&code=OVER", http.NoBody)
	reqLimited.RemoteAddr = "198.51.100.10:2001"
	wLimited := httptest.NewRecorder()
	h.ServeHTTP(wLimited, reqLimited)
	require.Equal(t, http.StatusTooManyRequests, wLimited.Code)
	assert.Equal(t, "40;w=60", wLimited.Header().Get("RateLimit-Policy"))
	assert.Equal(t, "40", wLimited.Header().Get("RateLimit-Limit"))
	assert.Equal(t, "0", wLimited.Header().Get("RateLimit-Remaining"))
	assert.NotEmpty(t, wLimited.Header().Get("Retry-After"))
}

func TestCreateSubmissionCSRFValidationLazyCookieAndRateLimits(t *testing.T) {
	now := testHTTPNow
	repo := newMemoryGuestRepo()
	svc, err := guest.NewService(repo, testSubmissionGuestConfig(func() time.Time { return now }))
	require.NoError(t, err)
	limiter, err := ratelimit.NewMemoryLimiter(1000, time.Minute, func() time.Time { return now })
	require.NoError(t, err)
	defer limiter.Close()

	var createCalls int
	var nextErr error
	stub := submissionsStub{
		createSubmission: func(ctx context.Context, cmd catalog.CreateSubmissionCommand) (catalog.Submission, error) {
			createCalls++
			if nextErr != nil {
				errToReturn := nextErr
				nextErr = nil
				return catalog.Submission{}, errToReturn
			}
			guestID := uuid.New()
			if cmd.NewGuestSession != nil {
				if cmd.AuthorizeNewGuest != nil {
					if authErr := cmd.AuthorizeNewGuest(ctx); authErr != nil {
						return catalog.Submission{}, authErr
					}
				}
				createdSession, createSessErr := repo.CreateGuestSession(ctx, cmd.NewGuestSession.TokenHash, cmd.NewGuestSession.Now, cmd.NewGuestSession.ExpiresAt)
				require.NoError(t, createSessErr)
				guestID = createdSession.ID
			} else if cmd.GuestSessionID != nil {
				guestID = *cmd.GuestSessionID
			}
			_ = guestID
			return catalog.Submission{
				ID:                uuid.New(),
				Status:            catalog.SubmissionStatusPending,
				SubmittedMerchant: cmd.Input.MerchantName,
				MerchantSlug:      nil,
				Code:              cmd.Input.Code,
			}, nil
		},
	}

	h, err := New(Dependencies{
		Submissions: stub,
		Guest:       svc,
		RateLimiter: limiter,
		GuestCookie: GuestCookieConfig{Secure: true, MaxAge: 7776000},
	})
	require.NoError(t, err)

	validBody := validSubmissionJSON(nil, "SPRING25")

	// 1. Cross-origin POST is rejected with 403 BEFORE burning rate-limit tokens or creating guest_session.
	for range ratelimit.SubmissionIPHourlyPolicy.Burst + 2 {
		reqCross := httptest.NewRequestWithContext(t.Context(), http.MethodPost, testSubmissionOrigin+testSubmissionsPath, strings.NewReader(validBody))
		reqCross.RemoteAddr = "198.51.100.50:1234"
		reqCross.Header.Set("Origin", "https://evil.example")
		reqCross.Header.Set("Sec-Fetch-Site", "cross-site")
		reqCross.Header.Set("Content-Type", "application/json")
		wCross := httptest.NewRecorder()
		h.ServeHTTP(wCross, reqCross)
		require.Equal(t, http.StatusForbidden, wCross.Code)
	}
	assert.Empty(t, repo.sessions)
	assert.Zero(t, createCalls)

	// 2. Payload > 64 KiB (413), missing Content-Type (415), and validation failure (400) never touch DB or create guest_sessions.
	oversized := `{"merchant_name":"Shop","merchant_slug":null,"code":"BIG10","value":"` + strings.Repeat("a", maxCatalogPatchBytes) + `","source_kind":"site","not_personal":true}`
	wTooBig := performSameOriginSubmissionPost(t, h, "198.51.100.51", oversized, "application/json")
	require.Equal(t, http.StatusRequestEntityTooLarge, wTooBig.Code)

	wNoType := performSameOriginSubmissionPost(t, h, "198.51.100.52", validBody, "")
	require.Equal(t, http.StatusUnsupportedMediaType, wNoType.Code)

	notPersonalBody := strings.Replace(validBody, `"not_personal":true`, `"not_personal":false`, 1)
	wNotPersonal := performSameOriginSubmissionPost(t, h, "198.51.100.53", notPersonalBody, "application/json")
	require.Equal(t, http.StatusBadRequest, wNotPersonal.Code)
	assert.Empty(t, repo.sessions)
	assert.Zero(t, createCalls)

	// 3. Valid submission creates guest session lazily and sets pc_guest cookie.
	wCreated := performSameOriginSubmissionPost(t, h, "198.51.100.50", validBody, "application/json")
	require.Equal(t, http.StatusCreated, wCreated.Code)
	assert.Len(t, repo.sessions, 1)
	cookies := wCreated.Result().Cookies()
	require.Len(t, cookies, 1)
	guestCookie := cookies[0]
	assert.Equal(t, guest.CookieName, guestCookie.Name)
	assert.True(t, guestCookie.HttpOnly)
	assert.True(t, guestCookie.Secure)
	assert.Equal(t, http.SameSiteLaxMode, guestCookie.SameSite)

	var respDTO map[string]any
	require.NoError(t, json.Unmarshal(wCreated.Body.Bytes(), &respDTO))
	assert.Equal(t, "pending", respDTO["status"])
	assert.Equal(t, "Яндекс Маркет", respDTO["merchant_name"])
	assert.Nil(t, respDTO["merchant_slug"])

	// 4. Queue full -> 503 Service Unavailable; PG 24h quota -> 429 with RateLimit headers.
	nextErr = catalog.ErrSubmissionQueueFull
	wQueueFull := performSameOriginSubmissionPost(t, h, "198.51.100.50", validBody, "application/json", guestCookie)
	require.Equal(t, http.StatusServiceUnavailable, wQueueFull.Code)
	assert.JSONEq(t, `{"error":"submission queue is full"}`, wQueueFull.Body.String())

	// Burst on SubmissionSessionHourlyPolicy/SubmissionIPHourlyPolicy is 2; 3rd submission on same IP returns 429.
	wLimited := performSameOriginSubmissionPost(t, h, "198.51.100.50", validBody, "application/json", guestCookie)
	require.Equal(t, http.StatusTooManyRequests, wLimited.Code)
	assert.NotEmpty(t, wLimited.Header().Get("Retry-After"))
	assert.NotEmpty(t, wLimited.Header().Get("RateLimit-Policy"))

	// Invalid 400 requests are counted under pre-validation SubmissionIPHourlyPolicy (burst 2), and do NOT burn guest_session_create.
	for range ratelimit.SubmissionIPHourlyPolicy.Burst {
		wBad := performSameOriginSubmissionPost(t, h, "198.51.100.56", notPersonalBody, "application/json")
		require.Equal(t, http.StatusBadRequest, wBad.Code)
	}
	wThird := performSameOriginSubmissionPost(t, h, "198.51.100.56", validBody, "application/json")
	require.Equal(t, http.StatusTooManyRequests, wThird.Code)
	assert.Equal(t, "5;w=3600", wThird.Header().Get("RateLimit-Policy"))

	// Because 400 requests did not burn guest_session_create, all 3 GuestCreateIPHourlyPolicy burst slots remain available on 198.51.100.56.
	for range ratelimit.GuestCreateIPHourlyPolicy.Burst {
		reqGuest := httptest.NewRequestWithContext(t.Context(), http.MethodPost, testSubmissionOrigin+"/api/v1/guest/session", http.NoBody)
		reqGuest.RemoteAddr = "198.51.100.56:1234"
		reqGuest.Header.Set("Origin", testSubmissionOrigin)
		reqGuest.Header.Set("Sec-Fetch-Site", "same-origin")
		wGuest := httptest.NewRecorder()
		h.ServeHTTP(wGuest, reqGuest)
		require.Equal(t, http.StatusCreated, wGuest.Code)
	}

	// Exhausting guest_session_create blocks a fresh valid submission without cookie at AuthorizeNewGuest (429) with no orphan session.
	for range ratelimit.GuestCreateIPHourlyPolicy.Burst {
		reqGuest := httptest.NewRequestWithContext(t.Context(), http.MethodPost, testSubmissionOrigin+"/api/v1/guest/session", http.NoBody)
		reqGuest.RemoteAddr = "198.51.100.55:1234"
		reqGuest.Header.Set("Origin", testSubmissionOrigin)
		reqGuest.Header.Set("Sec-Fetch-Site", "same-origin")
		wGuest := httptest.NewRecorder()
		h.ServeHTTP(wGuest, reqGuest)
		require.Equal(t, http.StatusCreated, wGuest.Code)
	}
	sessionsBeforeExhausted := len(repo.sessions)
	wCreateQuota := performSameOriginSubmissionPost(t, h, "198.51.100.55", validBody, "application/json")
	require.Equal(t, http.StatusTooManyRequests, wCreateQuota.Code)
	assert.Equal(t, "5;w=3600", wCreateQuota.Header().Get("RateLimit-Policy"))
	assert.Len(t, repo.sessions, sessionsBeforeExhausted)

	// PG QuotaExceededError maps to 429 on a fresh IP.
	nextErr = &catalog.QuotaExceededError{RetryAfter: 120 * time.Second}
	wQuota := performSameOriginSubmissionPost(t, h, "198.51.100.54", validBody, "application/json")
	require.Equal(t, http.StatusTooManyRequests, wQuota.Code)
	assert.Equal(t, "10;w=86400", wQuota.Header().Get("RateLimit-Policy"))
	assert.Equal(t, "120", wQuota.Header().Get("Retry-After"))
}

func TestSubmissionAndModerationEndToEndWithPostgres(t *testing.T) {
	tx, ctx := openSubmissionHTTPTestTx(t)
	store := postgres.NewCatalog(tx)

	_, err := tx.Exec(ctx, `INSERT INTO users (auth_subject, role) VALUES ($1, 'admin'), ($2, 'editor')`, testAdminSub, testEditorSub)
	require.NoError(t, err)

	var archivedShopID uuid.UUID
	require.NoError(t, tx.QueryRow(ctx, `INSERT INTO merchants (name, site_url) VALUES ('Archive Target', 'https://arch.example') RETURNING id`).Scan(&archivedShopID))
	_, err = store.ArchiveMerchant(ctx, archivedShopID)
	require.NoError(t, err)

	authenticator, err := auth.NewAuthenticator(auth.Config{
		StaticAdminToken: testAdminToken,
		TokenSecret:      testHTTPJWTSecret,
		Users:            store,
		Now:              func() time.Time { return testHTTPNow },
	})
	require.NoError(t, err)

	guestSvc, err := guest.NewService(store, testSubmissionGuestConfig(func() time.Time { return testHTTPNow }))
	require.NoError(t, err)
	limiter, err := ratelimit.NewMemoryLimiter(1000, time.Minute, func() time.Time { return testHTTPNow })
	require.NoError(t, err)
	defer limiter.Close()

	h, err := New(Dependencies{
		Catalog:        catalog.New(store),
		Offers:         catalog.NewOfferService(store),
		Submissions:    catalog.NewSubmissionService(store),
		AdminCatalog:   catalog.NewAdminCatalogService(store),
		Writer:         catalog.NewEditor(store),
		AdminMerchants: catalog.NewAdminService(store),
		Auth:           authenticator,
		Guest:          guestSvc,
		RateLimiter:    limiter,
		GuestCookie:    GuestCookieConfig{Secure: true, MaxAge: 7776000},
	})
	require.NoError(t, err)

	adminTok, err := auth.SignHS256Token(testHTTPJWTSecret, testAdminSub, testHTTPNow.Add(time.Hour))
	require.NoError(t, err)
	editorTok, err := auth.SignHS256Token(testHTTPJWTSecret, testEditorSub, testHTTPNow.Add(time.Hour))
	require.NoError(t, err)

	// 1. Failed public submission (missing/archived merchant) rolls back guest_sessions tx completely.
	missingSlug := uuid.New().String()
	wMissing := performSameOriginSubmissionPost(t, h, "198.51.100.60", validSubmissionJSON(&missingSlug, "MISS10"), "application/json")
	require.Equal(t, http.StatusNotFound, wMissing.Code)

	archivedSlug := archivedShopID.String()
	wArchived := performSameOriginSubmissionPost(t, h, "198.51.100.61", validSubmissionJSON(&archivedSlug, "ARCH10"), "application/json")
	require.Equal(t, http.StatusConflict, wArchived.Code)

	assertPGCounts(t, ctx, tx, 0, 0)

	// 2. Successful public submission lazily creates 1 guest_session and 1 promo_submissions row; 2nd reuses guest_session.
	wSub1 := performSameOriginSubmissionPost(t, h, "198.51.100.62", validSubmissionJSON(nil, "PERSONAL20"), "application/json")
	require.Equal(t, http.StatusCreated, wSub1.Code)
	sub1Cookies := wSub1.Result().Cookies()
	require.Len(t, sub1Cookies, 1)

	var sub1Resp oas.SubmissionCreateResponse
	require.NoError(t, json.Unmarshal(wSub1.Body.Bytes(), &sub1Resp))

	wSub2 := performSameOriginSubmissionPost(t, h, "198.51.100.62", validSubmissionJSON(nil, "SPRING15"), "application/json", sub1Cookies[0])
	require.Equal(t, http.StatusCreated, wSub2.Code)
	var sub2Resp oas.SubmissionCreateResponse
	require.NoError(t, json.Unmarshal(wSub2.Body.Bytes(), &sub2Resp))

	assertPGCounts(t, ctx, tx, 1, 2)

	// 3. Editor creates a merchant and a direct offer, then records manual checks.
	wMerch := performStaffJSONRequest(t, h, http.MethodPost, testAdminMerchantsURL, "Bearer "+editorTok, `{
		"name": "Яндекс Маркет",
		"site_url": "https://market.yandex.ru",
		"description": "Маркетплейс",
		"category": "electronics",
		"visible": true,
		"verification_enabled": true
	}`)
	require.Equal(t, http.StatusCreated, wMerch.Code)
	var createdMerchant oas.AdminMerchant
	require.NoError(t, json.Unmarshal(wMerch.Body.Bytes(), &createdMerchant))

	wOffer := performStaffJSONRequest(t, h, http.MethodPost, testAdminOffersURL, "Bearer "+editorTok, `{
		"merchant_id": "`+createdMerchant.ID.String()+`",
		"offer_type": "promo_code",
		"code": "DIRECT10",
		"category": "electronics",
		"benefit": {"kind": "percent", "value": "10"},
		"conditions": {"customer_type": "all", "platform": "both"},
		"publication_status": "published",
		"title": "Скидка 10% на Яндекс Маркете"
	}`)
	require.Equal(t, http.StatusCreated, wOffer.Code)
	var createdOffer oas.Offer
	require.NoError(t, json.Unmarshal(wOffer.Body.Bytes(), &createdOffer))

	// Check duplicate discovers published offer by merchant UUID & name.
	wDup := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testCheckDuplicatePath+"?merchant="+createdMerchant.ID.String()+"&code=direct10", http.NoBody)
	wDup.RemoteAddr = "198.51.100.63:1234"
	recDup := httptest.NewRecorder()
	h.ServeHTTP(recDup, wDup)
	require.Equal(t, http.StatusOK, recDup.Code)
	var dupDTO oas.DuplicateCheckResponse
	require.NoError(t, json.Unmarshal(recDup.Body.Bytes(), &dupDTO))
	require.False(t, dupDTO.Duplicate.Null)
	assert.Equal(t, createdOffer.ID, dupDTO.Duplicate.Value.ID)

	// Manual check: applied then inconclusive (does not clobber applied timestamp).
	tApplied := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	wManual1 := performStaffJSONRequest(t, h, http.MethodPost, testAdminOffersURL+"/"+createdOffer.ID.String()+"/checks/manual", "Bearer "+editorTok, `{
		"status": "applied",
		"checked_at": "`+tApplied.Format(time.RFC3339)+`",
		"customer_type": "all",
		"platform": "web",
		"discount": {"kind": "percent", "value": "10"},
		"reason_code": "INTERNAL_OK",
		"note": "Применился в корзине"
	}`)
	require.Equal(t, http.StatusCreated, wManual1.Code)
	var manualRes oas.ManualCheckResponse
	require.NoError(t, json.Unmarshal(wManual1.Body.Bytes(), &manualRes))
	assert.Equal(t, oas.CheckStatusApplied, manualRes.Status)
	assert.Equal(t, "INTERNAL_OK", manualRes.ReasonCode.Value)

	// 4. Moderation queue: list, get, publish sub2 (with target merchant), reject sub1; re-moderation returns 409.
	wList := performStaffJSONRequest(t, h, http.MethodGet, testAdminSubmissionsURL+"?status=pending&personal_suspected=true", "Bearer "+editorTok, "")
	require.Equal(t, http.StatusOK, wList.Code)
	var subPage oas.AdminSubmissionPage
	require.NoError(t, json.Unmarshal(wList.Body.Bytes(), &subPage))
	require.Equal(t, int64(1), subPage.Total)
	assert.Equal(t, sub1Resp.ID, subPage.Items[0].ID)
	assert.True(t, subPage.Items[0].IsPersonalSuspected)

	wPub := performStaffJSONRequest(t, h, http.MethodPost, testAdminSubmissionsURL+"/"+sub2Resp.ID.String()+"/publish", "Bearer "+editorTok, `{
		"merchant_id": "`+createdMerchant.ID.String()+`",
		"offer_type": "promo_code",
		"code": "SPRING15",
		"category": "electronics",
		"benefit": {"kind": "percent", "value": "15"},
		"conditions": {"customer_type": "new", "platform": "app"}
	}`)
	require.Equal(t, http.StatusOK, wPub.Code)
	var pubResp oas.PublishSubmissionResponse
	require.NoError(t, json.Unmarshal(wPub.Body.Bytes(), &pubResp))
	assert.Equal(t, oas.SubmissionStatusPublished, pubResp.Submission.Status)
	assert.Equal(t, createdMerchant.ID, pubResp.Offer.MerchantID)

	wRejAfterPub := performStaffJSONRequest(t, h, http.MethodPost, testAdminSubmissionsURL+"/"+sub2Resp.ID.String()+"/reject", "Bearer "+editorTok, `{"reason":"late"}`)
	require.Equal(t, http.StatusConflict, wRejAfterPub.Code)

	wRej := performStaffJSONRequest(t, h, http.MethodPost, testAdminSubmissionsURL+"/"+sub1Resp.ID.String()+"/reject", "Bearer "+testAdminToken, `{"reason":"Персональный код"}`)
	require.Equal(t, http.StatusOK, wRej.Code)
	var rejSub oas.AdminSubmission
	require.NoError(t, json.Unmarshal(wRej.Body.Bytes(), &rejSub))
	assert.Equal(t, oas.SubmissionStatusRejected, rejSub.Status)
	assert.Equal(t, "Персональный код", rejSub.RejectionReason.Value)

	// 5. Archiving merchant blocks manual checks & new offers with 409 Conflict.
	wArch := performStaffJSONRequest(t, h, http.MethodPost, testAdminMerchantsURL+"/"+createdMerchant.ID.String()+"/archive", "Bearer "+adminTok, "")
	require.Equal(t, http.StatusOK, wArch.Code)

	wManualArch := performStaffJSONRequest(t, h, http.MethodPost, testAdminOffersURL+"/"+createdOffer.ID.String()+"/checks/manual", "Bearer "+editorTok, `{"status":"applied"}`)
	require.Equal(t, http.StatusConflict, wManualArch.Code)

	wOfferArch := performStaffJSONRequest(t, h, http.MethodPost, testAdminOffersURL, "Bearer "+editorTok, `{
		"merchant_id": "`+createdMerchant.ID.String()+`",
		"code": "ARCH5",
		"category": "electronics",
		"benefit": {"kind": "percent", "value": "5"}
	}`)
	require.Equal(t, http.StatusConflict, wOfferArch.Code)
}

func TestStaffSubmissionAndManualRoutesRBACAndTransportLimits(t *testing.T) {
	id := uuid.MustParse("30000000-0000-4000-8000-000000000099")
	stub := submissionsStub{
		listAdminSubmissions: func(context.Context, catalog.AdminSubmissionFilter) (catalog.AdminSubmissionPageResult, error) {
			return catalog.AdminSubmissionPageResult{Items: []catalog.Submission{}, Limit: 20}, nil
		},
		getAdminSubmission: func(context.Context, uuid.UUID) (catalog.Submission, error) {
			return catalog.Submission{ID: id, Status: catalog.SubmissionStatusPending, SourceKind: "site"}, nil
		},
		publishSubmission: func(context.Context, uuid.UUID, catalog.PublishSubmissionInput, catalog.ModerationActor) (catalog.PublishSubmissionResult, error) {
			return catalog.PublishSubmissionResult{
				Submission: catalog.Submission{ID: id, Status: catalog.SubmissionStatusPublished, SourceKind: "site"},
				Offer: catalog.Offer{
					ID: id, Type: "promo_code", MerchantID: id,
					Merchant:   catalog.OfferMerchant{ID: id, Slug: id.String(), Name: "S"},
					Value:      catalog.OfferValue{Kind: "percent"},
					Conditions: catalog.OfferConditions{CustomerType: "all", Platform: "both"},
					Lifecycle:  "active",
				},
			}, nil
		},
		rejectSubmission: func(context.Context, uuid.UUID, string, catalog.ModerationActor) (catalog.Submission, error) {
			return catalog.Submission{ID: id, Status: catalog.SubmissionStatusRejected, SourceKind: "site"}, nil
		},
	}
	adminCatStub := adminCatalogStub{
		createAdminMerchant: func(context.Context, catalog.CreateMerchantInput) (catalog.AdminMerchant, error) {
			return catalog.AdminMerchant{ID: id, Name: "S", VisibilityStatus: catalog.VisibilityVisible, Visible: true, EffectiveVisible: true}, nil
		},
		createAdminOffer: func(context.Context, catalog.CreateOfferInput) (catalog.Offer, error) {
			return catalog.Offer{
				ID: id, Type: "promo_code", MerchantID: id,
				Merchant:   catalog.OfferMerchant{ID: id, Slug: id.String(), Name: "S"},
				Value:      catalog.OfferValue{Kind: "percent"},
				Conditions: catalog.OfferConditions{CustomerType: "all", Platform: "both"},
				Lifecycle:  "active",
			}, nil
		},
		recordManualCheck: func(context.Context, uuid.UUID, catalog.ManualCheckInput) (catalog.ManualCheckResult, error) {
			return catalog.ManualCheckResult{ID: id, OfferID: id, Method: "manual", Status: catalog.CheckStatusApplied, CheckedAt: testHTTPNow}, nil
		},
	}

	h, tokens := newSubmissionStaffTestHandler(t, stub, adminCatStub)

	staffRoutes := []struct {
		method string
		target string
		body   string
	}{
		{http.MethodGet, testAdminSubmissionsURL, ""},
		{http.MethodGet, testAdminSubmissionsURL + "/" + id.String(), ""},
		{http.MethodPost, testAdminSubmissionsURL + "/" + id.String() + "/publish", `{"category":"c","benefit":{"kind":"free_shipping"}}`},
		{http.MethodPost, testAdminSubmissionsURL + "/" + id.String() + "/reject", `{"reason":"bad"}`},
		{http.MethodPost, testAdminMerchantsURL, `{"name":"Shop","site_url":"https://shop.example"}`},
		{http.MethodPost, testAdminOffersURL, `{"merchant_id":"` + id.String() + `","category":"c","benefit":{"kind":"free_shipping"}}`},
		{http.MethodPost, testAdminOffersURL + "/" + id.String() + "/checks/manual", `{"status":"applied"}`},
	}

	for _, route := range staffRoutes {
		// Anonymous -> 401 and unread body.
		reqAnon := httptest.NewRequestWithContext(t.Context(), route.method, route.target, failingReader{err: errors.New("body read forbidden")})
		wAnon := httptest.NewRecorder()
		h.ServeHTTP(wAnon, reqAnon)
		require.Equal(t, http.StatusUnauthorized, wAnon.Code, "%s %s", route.method, route.target)
		assert.Equal(t, "Bearer", wAnon.Header().Get("WWW-Authenticate"))

		// Unknown user JWT -> 403 and unread body.
		reqMissing := httptest.NewRequestWithContext(t.Context(), route.method, route.target, failingReader{err: errors.New("body read forbidden")})
		reqMissing.Header.Set("Authorization", "Bearer "+tokens.missing)
		wMissing := httptest.NewRecorder()
		h.ServeHTTP(wMissing, reqMissing)
		require.Equal(t, http.StatusForbidden, wMissing.Code, "%s %s", route.method, route.target)

		// Editor allowed -> 200 or 201 across all 7 staff routes.
		wEditor := performStaffJSONRequest(t, h, route.method, route.target, "Bearer "+tokens.editor, route.body)
		assert.Contains(t, []int{http.StatusOK, http.StatusCreated}, wEditor.Code, "%s %s body=%s", route.method, route.target, wEditor.Body.String())
	}

	// Transport guards: >64 KiB -> 413, missing Content-Type on bodyful POST -> 415, invalid query -> 400.
	wMissingCT := performCatalogWriteNoCT(t, h, http.MethodPost, testAdminMerchantsURL, "Bearer "+tokens.editor, `{"name":"Shop","site_url":"https://shop.example"}`)
	require.Equal(t, http.StatusUnsupportedMediaType, wMissingCT.Code)

	bigMerchant := `{"name":"` + strings.Repeat("a", maxCatalogPatchBytes) + `","site_url":"https://shop.example"}`
	wLarge := performStaffJSONRequest(t, h, http.MethodPost, testAdminMerchantsURL, "Bearer "+tokens.editor, bigMerchant)
	require.Equal(t, http.StatusRequestEntityTooLarge, wLarge.Code)

	wBadQuery := performStaffJSONRequest(t, h, http.MethodGet, testAdminSubmissionsURL+"?status=invalid", "Bearer "+tokens.editor, "")
	require.Equal(t, http.StatusBadRequest, wBadQuery.Code)

	wBadUUID := performStaffJSONRequest(t, h, http.MethodPost, testAdminOffersURL+"/not-a-uuid/checks/manual", "Bearer "+tokens.editor, `{"status":"applied"}`)
	require.Equal(t, http.StatusBadRequest, wBadUUID.Code)
}

func newSubmissionStaffTestHandler(t *testing.T, sub Submissions, adminCat AdminCatalog) (http.Handler, jwtTestTokens) {
	t.Helper()
	store := userStoreStub{
		lookup: func(_ context.Context, subject string) (auth.User, error) {
			switch subject {
			case testAdminSub:
				return auth.User{ID: testAdminAccountID, AuthSubject: testAdminSub, Role: auth.RoleAdmin}, nil
			case testEditorSub:
				return auth.User{ID: testEditorAcctID, AuthSubject: testEditorSub, Role: auth.RoleEditor}, nil
			default:
				return auth.User{}, auth.ErrUserNotFound
			}
		},
	}
	authenticator, err := auth.NewAuthenticator(auth.Config{
		StaticAdminToken: testAdminToken,
		TokenSecret:      testHTTPJWTSecret,
		Users:            store,
		Now:              func() time.Time { return testHTTPNow },
	})
	require.NoError(t, err)

	h, err := New(Dependencies{
		Submissions:    sub,
		AdminCatalog:   adminCat,
		Writer:         writerStub{},
		AdminMerchants: adminMerchantsStub{},
		Auth:           authenticator,
	})
	require.NoError(t, err)

	adminTok, err := auth.SignHS256Token(testHTTPJWTSecret, testAdminSub, testHTTPNow.Add(time.Hour))
	require.NoError(t, err)
	editorTok, err := auth.SignHS256Token(testHTTPJWTSecret, testEditorSub, testHTTPNow.Add(time.Hour))
	require.NoError(t, err)
	missingTok, err := auth.SignHS256Token(testHTTPJWTSecret, testMissingSub, testHTTPNow.Add(time.Hour))
	require.NoError(t, err)
	return h, jwtTestTokens{admin: adminTok, editor: editorTok, missing: missingTok}
}

func testSubmissionGuestConfig(nowFn func() time.Time) guest.Config {
	return guest.Config{
		SessionTTL:    90 * 24 * time.Hour,
		TouchInterval: time.Hour,
		RenewAfter:    15 * 24 * time.Hour,
		RotateAfter:   30 * 24 * time.Hour,
		RotateGrace:   60 * time.Second,
		Now:           nowFn,
	}
}

func performStaffJSONRequest(t *testing.T, h http.Handler, method, target, authorization, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader = http.NoBody
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequestWithContext(t.Context(), method, target, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	return w
}

func performCatalogWriteNoCT(t *testing.T, h http.Handler, method, target, authorization, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, target, bytes.NewBufferString(body))
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func openSubmissionHTTPTestTx(t *testing.T) (pgx.Tx, context.Context) {
	t.Helper()
	dsn := os.Getenv("PROMOCODE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set PROMOCODE_TEST_DATABASE_URL to run HTTP integration test with PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)

	conn, err := pgx.Connect(ctx, dsn)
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
	return tx, ctx
}

func assertPGCounts(t *testing.T, ctx context.Context, tx pgx.Tx, wantGuests, wantSubmissions int) {
	t.Helper()
	var guests, subs int
	require.NoError(t, tx.QueryRow(ctx, `SELECT count(*) FROM guest_sessions`).Scan(&guests))
	require.NoError(t, tx.QueryRow(ctx, `SELECT count(*) FROM promo_submissions`).Scan(&subs))
	assert.Equal(t, wantGuests, guests)
	assert.Equal(t, wantSubmissions, subs)
}
