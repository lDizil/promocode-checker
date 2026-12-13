package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lDizil/promocode-checker/backend/internal/auth"
	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/httpapi/oas"
	"github.com/lDizil/promocode-checker/backend/internal/storage/postgres"
)

const (
	testHTTPJWTSecret = "synthetic-httpapi-jwt-signing-secret-0123456789"
	testAdminSub      = "sensitive-admin-subject"
	testEditorSub     = "sensitive-editor-subject"
	testMissingSub    = "sensitive-missing-subject"
)

var (
	testHTTPNow        = time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	testAdminAccountID = uuid.MustParse("10000000-0000-4000-8000-000000000001")
	testEditorAcctID   = uuid.MustParse("10000000-0000-4000-8000-000000000002")
)

type jwtTestTokens struct {
	admin   string
	editor  string
	missing string
	expired string
}

type userStoreStub struct {
	lookup func(ctx context.Context, authSubject string) (auth.User, error)
}

func (s userStoreStub) GetUserByAuthSubject(ctx context.Context, authSubject string) (auth.User, error) {
	return s.lookup(ctx, authSubject)
}

type adminMerchantsStub struct {
	listMerchants           func(ctx context.Context, filter catalog.AdminMerchantFilter) (catalog.PageResult[catalog.AdminMerchant], error)
	getMerchant             func(ctx context.Context, id uuid.UUID) (catalog.AdminMerchant, error)
	setMerchantVisibility   func(ctx context.Context, id uuid.UUID, visible bool) (catalog.AdminMerchant, error)
	setMerchantVerification func(ctx context.Context, id uuid.UUID, enabled bool) (catalog.AdminMerchant, error)
	archiveMerchant         func(ctx context.Context, id uuid.UUID) (catalog.AdminMerchant, error)
}

func (s adminMerchantsStub) ListMerchants(ctx context.Context, filter catalog.AdminMerchantFilter) (catalog.PageResult[catalog.AdminMerchant], error) {
	return s.listMerchants(ctx, filter)
}

func (s adminMerchantsStub) GetMerchant(ctx context.Context, id uuid.UUID) (catalog.AdminMerchant, error) {
	return s.getMerchant(ctx, id)
}

func (s adminMerchantsStub) SetMerchantVisibility(ctx context.Context, id uuid.UUID, visible bool) (catalog.AdminMerchant, error) {
	return s.setMerchantVisibility(ctx, id, visible)
}

func (s adminMerchantsStub) SetMerchantVerification(ctx context.Context, id uuid.UUID, enabled bool) (catalog.AdminMerchant, error) {
	return s.setMerchantVerification(ctx, id, enabled)
}

func (s adminMerchantsStub) ArchiveMerchant(ctx context.Context, id uuid.UUID) (catalog.AdminMerchant, error) {
	return s.archiveMerchant(ctx, id)
}

func newTestAuthAndTokens(t *testing.T) (*auth.Authenticator, jwtTestTokens) {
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

	adminTok, err := auth.SignHS256Token(testHTTPJWTSecret, testAdminSub, testHTTPNow.Add(time.Hour))
	require.NoError(t, err)
	editorTok, err := auth.SignHS256Token(testHTTPJWTSecret, testEditorSub, testHTTPNow.Add(time.Hour))
	require.NoError(t, err)
	missingTok, err := auth.SignHS256Token(testHTTPJWTSecret, testMissingSub, testHTTPNow.Add(time.Hour))
	require.NoError(t, err)
	expiredTok, err := auth.SignHS256Token(testHTTPJWTSecret, testAdminSub, testHTTPNow.Add(-time.Minute))
	require.NoError(t, err)

	return authenticator, jwtTestTokens{
		admin:   adminTok,
		editor:  editorTok,
		missing: missingTok,
		expired: expiredTok,
	}
}

func newJWTTestHandler(
	t *testing.T,
	writer catalog.WriteRepository,
	adminMerchants AdminMerchants,
	logger *slog.Logger,
) (http.Handler, jwtTestTokens) {
	t.Helper()
	authenticator, tokens := newTestAuthAndTokens(t)

	h, err := New(Dependencies{
		Writer:         writer,
		AdminMerchants: adminMerchants,
		Auth:           authenticator,
		Logger:         logger,
	})
	require.NoError(t, err)

	return h, tokens
}

func TestNewRejectsEnabledAuthWithoutDependencies(t *testing.T) {
	enabledAuth, err := auth.NewAuthenticator(auth.Config{StaticAdminToken: testAdminToken})
	require.NoError(t, err)
	disabledAuth, err := auth.NewAuthenticator(auth.Config{})
	require.NoError(t, err)

	_, err = New(Dependencies{Auth: enabledAuth, AdminMerchants: adminMerchantsStub{}})
	require.Error(t, err)

	_, err = New(Dependencies{Auth: enabledAuth, Writer: writerStub{}})
	require.Error(t, err)

	for _, tc := range []struct {
		name string
		auth *auth.Authenticator
	}{
		{name: "nil auth fails closed", auth: nil},
		{name: "disabled auth fails closed", auth: disabledAuth},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, newErr := New(Dependencies{Auth: tc.auth})
			require.NoError(t, newErr)

			w := performCatalogWrite(t, h, http.MethodGet, "/api/v1/admin/merchants", "Bearer "+testAdminToken, "")
			assertCatalogWriteError(t, w, http.StatusUnauthorized, "unauthorized")
			assert.Equal(t, "Bearer", w.Header().Get("WWW-Authenticate"))
		})
	}
}

func TestAdminMerchantsRBACAndUnreadBody(t *testing.T) {
	adminRoutes := []struct {
		method string
		target string
		body   string
	}{
		{http.MethodGet, "/api/v1/admin/merchants", ""},
		{http.MethodGet, "/api/v1/admin/merchants/" + merchantID.String(), ""},
		{http.MethodPut, "/api/v1/admin/merchants/" + merchantID.String() + "/visibility", `{"visible":false}`},
		{http.MethodPut, "/api/v1/admin/merchants/" + merchantID.String() + "/verification", `{"enabled":false}`},
		{http.MethodPost, "/api/v1/admin/merchants/" + merchantID.String() + "/archive", ""},
	}

	var logs bytes.Buffer
	h, tokens := newJWTTestHandler(t, writerStub{}, adminMerchantsStub{}, slog.New(slog.NewTextHandler(&logs, nil)))

	authCases := []struct {
		name          string
		authorization string
		wantStatus    int
		wantMessage   string
		wantChallenge string
	}{
		{name: "anonymous", authorization: "", wantStatus: http.StatusUnauthorized, wantMessage: "unauthorized", wantChallenge: "Bearer"},
		{name: "invalid bearer", authorization: "Bearer not-a-valid-token", wantStatus: http.StatusUnauthorized, wantMessage: "unauthorized", wantChallenge: "Bearer"},
		{name: "expired jwt", authorization: "Bearer " + tokens.expired, wantStatus: http.StatusUnauthorized, wantMessage: "unauthorized", wantChallenge: "Bearer"},
		{name: "tampered jwt", authorization: "Bearer " + tokens.admin + "tampered", wantStatus: http.StatusUnauthorized, wantMessage: "unauthorized", wantChallenge: "Bearer"},
		{name: "editor forbidden", authorization: "Bearer " + tokens.editor, wantStatus: http.StatusForbidden, wantMessage: "forbidden"},
		{name: "unknown user forbidden", authorization: "Bearer " + tokens.missing, wantStatus: http.StatusForbidden, wantMessage: "forbidden"},
	}

	for _, ac := range authCases {
		t.Run(ac.name, func(t *testing.T) {
			for _, route := range adminRoutes {
				req := httptest.NewRequestWithContext(t.Context(), route.method, route.target, http.NoBody)
				if route.method == http.MethodPut {
					req.Header.Set("Content-Type", "application/json")
					req.Body = io.NopCloser(unreadRequestBody{t})
				}
				if ac.authorization != "" {
					req.Header.Set("Authorization", ac.authorization)
				}
				w := httptest.NewRecorder()
				h.ServeHTTP(w, req)

				assertCatalogWriteError(t, w, ac.wantStatus, ac.wantMessage)
				assert.Equal(t, ac.wantChallenge, w.Header().Get("WWW-Authenticate"))
				assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
			}
		})
	}
	assert.Empty(t, logs.String(), "auth/rbac denials must not log request data")
}

func TestAdminMerchantsUserStoreErrorReturns500WithoutLeaks(t *testing.T) {
	var logs bytes.Buffer
	pgFailure := fmt.Errorf("sensitive-wrapper: %w", &pgconn.PgError{
		Code:    "08006",
		Message: "sensitive-db-error-message",
		Detail:  "sensitive-db-detail",
	})
	authenticator, err := auth.NewAuthenticator(auth.Config{
		TokenSecret: testHTTPJWTSecret,
		Users: userStoreStub{
			lookup: func(context.Context, string) (auth.User, error) {
				return auth.User{}, pgFailure
			},
		},
		Now: func() time.Time { return testHTTPNow },
	})
	require.NoError(t, err)

	h, err := New(Dependencies{
		Writer:         writerStub{},
		AdminMerchants: adminMerchantsStub{},
		Auth:           authenticator,
		Logger:         slog.New(slog.NewTextHandler(&logs, nil)),
	})
	require.NoError(t, err)

	token, err := auth.SignHS256Token(testHTTPJWTSecret, testAdminSub, testHTTPNow.Add(time.Hour))
	require.NoError(t, err)

	w := performCatalogWrite(t, h, http.MethodGet, "/api/v1/admin/merchants/"+merchantID.String(), "Bearer "+token, "")
	assertCatalogWriteError(t, w, http.StatusInternalServerError, "internal server error")
	assert.Empty(t, w.Header().Get("WWW-Authenticate"))

	logText := logs.String()
	assert.Contains(t, logText, "error_type=*pgconn.PgError")
	assert.Contains(t, logText, "sqlstate=08006")
	assert.NotContains(t, logText, "sensitive-")
	assert.NotContains(t, logText, token)
	assert.NotContains(t, logText, testHTTPJWTSecret)
	assert.NotContains(t, logText, merchantID.String())
}

func TestAdminMerchantsMalformedQueryEnforcesAuthFirst(t *testing.T) {
	var logs bytes.Buffer
	h, tokens := newJWTTestHandler(t, writerStub{}, adminMerchantsStub{
		listMerchants: func(context.Context, catalog.AdminMerchantFilter) (catalog.PageResult[catalog.AdminMerchant], error) {
			t.Fatal("malformed query must not reach AdminMerchants service")
			return catalog.PageResult[catalog.AdminMerchant]{}, nil
		},
	}, slog.New(slog.NewTextHandler(&logs, nil)))

	const target = "/api/v1/admin/merchants?status=%XX"

	wAnon := performCatalogWrite(t, h, http.MethodGet, target, "", "")
	assertCatalogWriteError(t, wAnon, http.StatusUnauthorized, "unauthorized")
	assert.Equal(t, "Bearer", wAnon.Header().Get("WWW-Authenticate"))

	wEditor := performCatalogWrite(t, h, http.MethodGet, target, "Bearer "+tokens.editor, "")
	assertCatalogWriteError(t, wEditor, http.StatusForbidden, "forbidden")
	assert.Empty(t, wEditor.Header().Get("WWW-Authenticate"))

	wAdmin := performCatalogWrite(t, h, http.MethodGet, target, "Bearer "+tokens.admin, "")
	assertCatalogWriteError(t, wAdmin, http.StatusBadRequest, "invalid query string")
	assert.Empty(t, logs.String())
}

func TestAdminMerchantsValidationAndTransportLimits(t *testing.T) {
	merchant := catalog.AdminMerchant{
		ID:                           merchantID,
		Name:                         "Example Shop",
		SiteURL:                      "https://shop.example",
		VisibilityStatus:             catalog.VisibilityVisible,
		Visible:                      true,
		EffectiveVisible:             true,
		VerificationEnabled:          true,
		EffectiveVerificationEnabled: true,
	}
	h, tokens := newJWTTestHandler(t, writerStub{}, adminMerchantsStub{
		listMerchants: func(ctx context.Context, filter catalog.AdminMerchantFilter) (catalog.PageResult[catalog.AdminMerchant], error) {
			return catalog.NewAdminService(nil).ListMerchants(ctx, filter)
		},
		setMerchantVisibility:   func(context.Context, uuid.UUID, bool) (catalog.AdminMerchant, error) { return merchant, nil },
		setMerchantVerification: func(context.Context, uuid.UUID, bool) (catalog.AdminMerchant, error) { return merchant, nil },
	}, nil)

	for _, tc := range []struct {
		name    string
		method  string
		target  string
		body    string
		message string
	}{
		{"invalid status enum", http.MethodGet, "/api/v1/admin/merchants?status=unknown", "", "status must be visible, hidden, or archived"},
		{"invalid verification_enabled bool", http.MethodGet, "/api/v1/admin/merchants?verification_enabled=maybe", "", "verification_enabled must be a single boolean"},
		{"invalid limit", http.MethodGet, "/api/v1/admin/merchants?limit=0", "", "limit must be a single integer between 1 and 100"},
		{"invalid offset", http.MethodGet, "/api/v1/admin/merchants?offset=10001", "", "offset must be a single integer between 0 and 10000"},
		{"invalid search nul", http.MethodGet, "/api/v1/admin/merchants?search=%00", "", "search must be valid UTF-8 with no NUL bytes and at most 100 characters"},
		{"get invalid uuid", http.MethodGet, "/api/v1/admin/merchants/not-a-uuid", "", "merchant ID must be a UUID"},
		{"visibility invalid uuid", http.MethodPut, "/api/v1/admin/merchants/not-a-uuid/visibility", `{"visible":false}`, "merchant ID must be a UUID"},
		{"verification invalid uuid", http.MethodPut, "/api/v1/admin/merchants/not-a-uuid/verification", `{"enabled":false}`, "merchant ID must be a UUID"},
		{"archive invalid uuid", http.MethodPost, "/api/v1/admin/merchants/not-a-uuid/archive", "", "merchant ID must be a UUID"},
		{"visibility empty body", http.MethodPut, "/api/v1/admin/merchants/" + merchantID.String() + "/visibility", "", "invalid request body"},
		{"visibility missing field", http.MethodPut, "/api/v1/admin/merchants/" + merchantID.String() + "/visibility", `{}`, "invalid request body: visible"},
		{"visibility extra field", http.MethodPut, "/api/v1/admin/merchants/" + merchantID.String() + "/visibility", `{"visible":false,"extra":1}`, "invalid request body"},
		{"visibility wrong type", http.MethodPut, "/api/v1/admin/merchants/" + merchantID.String() + "/visibility", `{"visible":"false"}`, "invalid request body"},
		{"verification empty object", http.MethodPut, "/api/v1/admin/merchants/" + merchantID.String() + "/verification", `{}`, "invalid request body: enabled"},
		{"verification extra field", http.MethodPut, "/api/v1/admin/merchants/" + merchantID.String() + "/verification", `{"enabled":true,"extra":1}`, "invalid request body"},
		{"verification wrong type", http.MethodPut, "/api/v1/admin/merchants/" + merchantID.String() + "/verification", `{"enabled":123}`, "invalid request body"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := performCatalogWrite(t, h, tc.method, tc.target, "Bearer "+tokens.admin, tc.body)
			assertCatalogWriteError(t, w, http.StatusBadRequest, tc.message)
		})
	}

	for _, endpoint := range []struct {
		name string
		path string
		body string
	}{
		{name: "visibility", path: "/api/v1/admin/merchants/" + merchantID.String() + "/visibility", body: `{"visible":true}`},
		{name: "verification", path: "/api/v1/admin/merchants/" + merchantID.String() + "/verification", body: `{"enabled":true}`},
	} {
		exact := endpoint.body + strings.Repeat(" ", (64<<10)-len(endpoint.body))
		for _, tc := range []struct {
			name        string
			body        string
			contentType string
			streaming   bool
			wantStatus  int
			wantMessage string
		}{
			{"at 64KiB limit", exact, "application/json", false, http.StatusOK, ""},
			{"over 64KiB limit", exact + " ", "application/json", false, http.StatusRequestEntityTooLarge, "request body exceeds 64 KiB"},
			{"over 64KiB streaming", exact + " ", "application/json", true, http.StatusRequestEntityTooLarge, "request body exceeds 64 KiB"},
			{"unsupported media type", endpoint.body, "text/plain", false, http.StatusUnsupportedMediaType, "request body must use application/json"},
			{"missing media type", endpoint.body, "", false, http.StatusUnsupportedMediaType, "request body must use application/json"},
		} {
			t.Run(endpoint.name+"/"+tc.name, func(t *testing.T) {
				req := httptest.NewRequestWithContext(t.Context(), http.MethodPut, endpoint.path, strings.NewReader(tc.body))
				if tc.streaming {
					req.ContentLength = -1
				}
				if tc.contentType != "" {
					req.Header.Set("Content-Type", tc.contentType)
				}
				req.Header.Set("Authorization", "Bearer "+tokens.admin)
				w := httptest.NewRecorder()
				h.ServeHTTP(w, req)

				assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
				if tc.wantStatus == http.StatusOK {
					assert.Equal(t, http.StatusOK, w.Code)
					return
				}
				assertCatalogWriteError(t, w, tc.wantStatus, tc.wantMessage)
			})
		}
	}
}

func TestAdminMerchantsHandlersAndDTOProjection(t *testing.T) {
	archivedAt := time.Date(2026, 12, 8, 11, 30, 0, 0, time.UTC)
	desc := "Shop description"
	enabledFilter := false

	var gotFilter catalog.AdminMerchantFilter
	var logs bytes.Buffer
	h, tokens := newJWTTestHandler(t, writerStub{}, adminMerchantsStub{
		listMerchants: func(_ context.Context, filter catalog.AdminMerchantFilter) (catalog.PageResult[catalog.AdminMerchant], error) {
			gotFilter = filter
			return catalog.PageResult[catalog.AdminMerchant]{
				Items: []catalog.AdminMerchant{
					{
						ID:                           merchantID,
						Name:                         "Paused Shop",
						SiteURL:                      "https://shop.example",
						Description:                  &desc,
						VisibilityStatus:             catalog.VisibilityArchived,
						Visible:                      false,
						EffectiveVisible:             false,
						VerificationEnabled:          false,
						EffectiveVerificationEnabled: false,
						ArchivedAt:                   &archivedAt,
						PromoCodeCount:               3,
						PromoCheckCount:              7,
					},
				},
				Limit:   10,
				Offset:  5,
				HasMore: true,
			}, nil
		},
		getMerchant: func(_ context.Context, id uuid.UUID) (catalog.AdminMerchant, error) {
			if id == uuid.Nil {
				return catalog.AdminMerchant{}, catalog.ErrNotFound
			}
			return catalog.AdminMerchant{
				ID:                           id,
				Name:                         "Active Shop",
				SiteURL:                      "https://active.example",
				VisibilityStatus:             catalog.VisibilityVisible,
				Visible:                      true,
				EffectiveVisible:             true,
				VerificationEnabled:          true,
				EffectiveVerificationEnabled: true,
				PromoCodeCount:               1,
				PromoCheckCount:              2,
			}, nil
		},
		setMerchantVisibility: func(context.Context, uuid.UUID, bool) (catalog.AdminMerchant, error) {
			return catalog.AdminMerchant{}, catalog.ErrMerchantArchived
		},
		setMerchantVerification: func(context.Context, uuid.UUID, bool) (catalog.AdminMerchant, error) {
			return catalog.AdminMerchant{}, errors.New("sensitive-verification-db-error")
		},
		archiveMerchant: func(_ context.Context, id uuid.UUID) (catalog.AdminMerchant, error) {
			return catalog.AdminMerchant{
				ID:               id,
				Name:             "Archived Shop",
				SiteURL:          "https://archived.example",
				VisibilityStatus: catalog.VisibilityArchived,
				ArchivedAt:       &archivedAt,
				PromoCodeCount:   2,
				PromoCheckCount:  5,
			}, nil
		},
	}, slog.New(slog.NewTextHandler(&logs, nil)))

	// Static break-glass token works on admin list too.
	wList := performCatalogWrite(t, h, http.MethodGet, "/api/v1/admin/merchants?limit=10&offset=5&status=archived&verification_enabled=false&search=paused", "Bearer "+testAdminToken, "")
	require.Equal(t, http.StatusOK, wList.Code)
	assert.Equal(t, catalog.AdminMerchantFilter{
		Page:                catalog.Page{Limit: 10, Offset: 5},
		Status:              catalog.VisibilityArchived,
		VerificationEnabled: &enabledFilter,
		Query:               "paused",
	}, gotFilter)

	var page oas.AdminMerchantPage
	require.NoError(t, json.Unmarshal(wList.Body.Bytes(), &page))
	require.Len(t, page.Items, 1)
	assert.Equal(t, oas.AdminMerchantVisibilityArchived, page.Items[0].VisibilityStatus)
	assert.Equal(t, catalog.VerificationUnavailableMessage, page.Items[0].VerificationMessage.Value)
	assert.True(t, page.Items[0].ArchivedAt.Set)
	assert.True(t, page.Items[0].ArchivedAt.Value.Equal(archivedAt))
	assert.Equal(t, int64(3), page.Items[0].PromoCodeCount)
	assert.Equal(t, int64(7), page.Items[0].PromoCheckCount)

	// Get active merchant omits verification_message and archived_at.
	wGet := performCatalogWrite(t, h, http.MethodGet, "/api/v1/admin/merchants/"+merchantID.String(), "Bearer "+tokens.admin, "")
	require.Equal(t, http.StatusOK, wGet.Code)
	var rawActive map[string]any
	require.NoError(t, json.Unmarshal(wGet.Body.Bytes(), &rawActive))
	_, hasMsg := rawActive["verification_message"]
	_, hasArchivedAt := rawActive["archived_at"]
	assert.False(t, hasMsg)
	assert.False(t, hasArchivedAt)

	// Missing merchant -> 404.
	wMissing := performCatalogWrite(t, h, http.MethodGet, "/api/v1/admin/merchants/"+uuid.Nil.String(), "Bearer "+tokens.admin, "")
	assertCatalogWriteError(t, wMissing, http.StatusNotFound, "not found")

	// Archived merchant conflict -> 409 without logs.
	wConflict := performCatalogWrite(t, h, http.MethodPut, "/api/v1/admin/merchants/"+merchantID.String()+"/visibility", "Bearer "+tokens.admin, `{"visible":true}`)
	assertCatalogWriteError(t, wConflict, http.StatusConflict, "merchant is archived")
	assert.Empty(t, logs.String())

	// Archive -> 200.
	wArchive := performCatalogWrite(t, h, http.MethodPost, "/api/v1/admin/merchants/"+merchantID.String()+"/archive", "Bearer "+tokens.admin, "")
	require.Equal(t, http.StatusOK, wArchive.Code)

	// Internal failure -> 500 with safe log and zero leaks.
	wFail := performCatalogWrite(t, h, http.MethodPut, "/api/v1/admin/merchants/"+merchantID.String()+"/verification", "Bearer "+tokens.admin, `{"enabled":false}`)
	assertCatalogWriteError(t, wFail, http.StatusInternalServerError, "internal server error")
	assert.Contains(t, logs.String(), `route="PUT /api/v1/admin/merchants/{id}/verification"`)
	assert.NotContains(t, logs.String(), "sensitive-")
	assert.NotContains(t, logs.String(), tokens.admin)
	assert.NotContains(t, logs.String(), merchantID.String())
}

func TestAdminMerchantsEndToEndWithPostgres(t *testing.T) {
	dsn := os.Getenv("PROMOCODE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set PROMOCODE_TEST_DATABASE_URL to an empty, migrated PostgreSQL test database")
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

	// Seed users, merchant, published promo code, and historical check inside the rolled-back tx.
	_, err = tx.Exec(ctx, `INSERT INTO users (auth_subject, role) VALUES ($1, 'admin'), ($2, 'editor')`, testAdminSub, testEditorSub)
	require.NoError(t, err)

	var mID, pID uuid.UUID
	require.NoError(t, tx.QueryRow(ctx, `
		INSERT INTO merchants (name, site_url, description)
		VALUES ('Alpha Market', 'https://alpha.example', 'Groceries')
		RETURNING id
	`).Scan(&mID))
	require.NoError(t, tx.QueryRow(ctx, `
		INSERT INTO promo_codes (merchant_id, code, category, publication_status, benefit_kind, terms_updated_at)
		VALUES ($1, 'ALPHA10', 'groceries', 'published', 'free_shipping', now() - interval '2 hours')
		RETURNING id
	`, mID).Scan(&pID))
	_, err = tx.Exec(ctx, `
		INSERT INTO promo_checks (promo_code_id, method, status, result, started_at, finished_at)
		VALUES ($1, 'manual', 'applied', '{}', now() - interval '1 hour', now() - interval '30 minutes')
	`, pID)
	require.NoError(t, err)
	// Seed separate check_button=false flag to verify pause/resume/archive never overwrite it.
	_, err = tx.Exec(ctx, `
		INSERT INTO feature_flags (scope, scope_id, flag, enabled)
		VALUES ('merchant', $1, 'check_button', false)
	`, mID)
	require.NoError(t, err)

	store := postgres.NewCatalog(tx)
	authenticator, err := auth.NewAuthenticator(auth.Config{
		StaticAdminToken: testAdminToken,
		TokenSecret:      testHTTPJWTSecret,
		Users:            store,
		Now:              func() time.Time { return testHTTPNow },
	})
	require.NoError(t, err)

	var logs bytes.Buffer
	h, err := New(Dependencies{
		Catalog:        catalog.New(store),
		Writer:         catalog.NewEditor(store),
		AdminMerchants: catalog.NewAdminService(store),
		Auth:           authenticator,
		Logger:         slog.New(slog.NewTextHandler(&logs, nil)),
	})
	require.NoError(t, err)

	adminTok, err := auth.SignHS256Token(testHTTPJWTSecret, testAdminSub, testHTTPNow.Add(time.Hour))
	require.NoError(t, err)
	editorTok, err := auth.SignHS256Token(testHTTPJWTSecret, testEditorSub, testHTTPNow.Add(time.Hour))
	require.NoError(t, err)

	// 1. RBAC: anonymous 401, editor 403 on admin routes, editor 204 on PATCH, admin 200 on list.
	assertCatalogWriteError(t, performCatalogWrite(t, h, http.MethodGet, "/api/v1/admin/merchants", "", ""), http.StatusUnauthorized, "unauthorized")
	assertCatalogWriteError(t, performCatalogWrite(t, h, http.MethodGet, "/api/v1/admin/merchants", "Bearer "+editorTok, ""), http.StatusForbidden, "forbidden")
	assertCatalogWriteNoContent(t, performCatalogWrite(t, h, http.MethodPatch, "/api/v1/merchants/"+mID.String(), "Bearer "+editorTok, `{"description":"Fresh groceries"}`))

	wList := performCatalogWrite(t, h, http.MethodGet, "/api/v1/admin/merchants?search=alpha", "Bearer "+adminTok, "")
	require.Equal(t, http.StatusOK, wList.Code)
	var listPage oas.AdminMerchantPage
	require.NoError(t, json.Unmarshal(wList.Body.Bytes(), &listPage))
	require.Len(t, listPage.Items, 1)
	assert.Equal(t, mID, listPage.Items[0].ID)
	assert.Equal(t, int64(1), listPage.Items[0].PromoCodeCount)
	assert.Equal(t, int64(1), listPage.Items[0].PromoCheckCount)

	// 2. Hide merchant -> disappears from public catalog and search; then restore -> reappears.
	wHide := performCatalogWrite(t, h, http.MethodPut, "/api/v1/admin/merchants/"+mID.String()+"/visibility", "Bearer "+adminTok, `{"visible":false}`)
	require.Equal(t, http.StatusOK, wHide.Code)
	getJSON[map[string]string](t, h, "/api/v1/merchants/"+mID.String(), http.StatusNotFound)
	hiddenPromos := getJSON[oas.PromoCodePage](t, h, "/api/v1/promocodes?search=alpha", http.StatusOK)
	assert.Empty(t, hiddenPromos.Items)

	wShow := performCatalogWrite(t, h, http.MethodPut, "/api/v1/admin/merchants/"+mID.String()+"/visibility", "Bearer "+adminTok, `{"visible":true}`)
	require.Equal(t, http.StatusOK, wShow.Code)
	shownMerchant := getJSON[oas.Merchant](t, h, "/api/v1/merchants/"+mID.String(), http.StatusOK)
	assert.True(t, shownMerchant.VerificationEnabled)
	assert.False(t, shownMerchant.VerificationMessage.Set)

	// 3. Pause verification without hiding -> visible in catalog with unavailable message and latest_check preserved; enqueue blocked.
	wPause := performCatalogWrite(t, h, http.MethodPut, "/api/v1/admin/merchants/"+mID.String()+"/verification", "Bearer "+adminTok, `{"enabled":false}`)
	require.Equal(t, http.StatusOK, wPause.Code)

	pausedMerchant := getJSON[oas.Merchant](t, h, "/api/v1/merchants/"+mID.String(), http.StatusOK)
	assert.False(t, pausedMerchant.VerificationEnabled)
	assert.Equal(t, catalog.VerificationUnavailableMessage, pausedMerchant.VerificationMessage.Value)

	pausedPromo := getJSON[oas.PromoCode](t, h, "/api/v1/promocodes/"+pID.String(), http.StatusOK)
	assert.False(t, pausedPromo.VerificationEnabled)
	assert.Equal(t, catalog.VerificationUnavailableMessage, pausedPromo.VerificationMessage.Value)
	assert.True(t, pausedPromo.LatestCheck.Set)

	spPaused, err := tx.Begin(ctx)
	require.NoError(t, err)
	_, err = postgres.NewCatalog(spPaused).EnqueuePromoCheck(ctx, pID)
	require.ErrorIs(t, err, catalog.ErrVerificationDisabled)
	require.NoError(t, spPaused.Rollback(ctx))

	// 4. Resume verification -> message disappears and enqueue succeeds again.
	wResume := performCatalogWrite(t, h, http.MethodPut, "/api/v1/admin/merchants/"+mID.String()+"/verification", "Bearer "+adminTok, `{"enabled":true}`)
	require.Equal(t, http.StatusOK, wResume.Code)
	resumedPromo := getJSON[oas.PromoCode](t, h, "/api/v1/promocodes/"+pID.String(), http.StatusOK)
	assert.True(t, resumedPromo.VerificationEnabled)
	assert.False(t, resumedPromo.VerificationMessage.Set)

	job, err := store.EnqueuePromoCheck(ctx, pID)
	require.NoError(t, err)
	assert.Equal(t, "queued", job.Status)

	var checkButtonEnabled bool
	require.NoError(t, tx.QueryRow(ctx, `
		SELECT enabled FROM feature_flags WHERE scope = 'merchant' AND scope_id = $1 AND flag = 'check_button'
	`, mID).Scan(&checkButtonEnabled))
	assert.False(t, checkButtonEnabled, "verification pause/resume must not overwrite check_button=false")

	// 5. Archive merchant -> disappears from public catalog, preserves promo check history and check_button, blocks further mutations with 409.
	wArchive := performCatalogWrite(t, h, http.MethodPost, "/api/v1/admin/merchants/"+mID.String()+"/archive", "Bearer "+adminTok, "")
	require.Equal(t, http.StatusOK, wArchive.Code)
	var archived oas.AdminMerchant
	require.NoError(t, json.Unmarshal(wArchive.Body.Bytes(), &archived))
	assert.Equal(t, oas.AdminMerchantVisibilityArchived, archived.VisibilityStatus)
	assert.True(t, archived.ArchivedAt.Set)
	assert.Equal(t, int64(2), archived.PromoCheckCount)

	spArchived, err := tx.Begin(ctx)
	require.NoError(t, err)
	_, err = postgres.NewCatalog(spArchived).EnqueuePromoCheck(ctx, pID)
	require.ErrorIs(t, err, catalog.ErrMerchantArchived)
	require.NoError(t, spArchived.Rollback(ctx))

	getJSON[map[string]string](t, h, "/api/v1/merchants/"+mID.String(), http.StatusNotFound)
	getJSON[map[string]string](t, h, "/api/v1/promocodes/"+pID.String(), http.StatusNotFound)

	assertCatalogWriteError(t, performCatalogWrite(t, h, http.MethodPut, "/api/v1/admin/merchants/"+mID.String()+"/visibility", "Bearer "+adminTok, `{"visible":true}`), http.StatusConflict, "merchant is archived")
	assertCatalogWriteError(t, performCatalogWrite(t, h, http.MethodPut, "/api/v1/admin/merchants/"+mID.String()+"/verification", "Bearer "+adminTok, `{"enabled":true}`), http.StatusConflict, "merchant is archived")
	assertCatalogWriteError(t, performCatalogWrite(t, h, http.MethodPatch, "/api/v1/merchants/"+mID.String(), "Bearer "+adminTok, `{"name":"Renamed"}`), http.StatusConflict, "merchant is archived")
	assertCatalogWriteError(t, performCatalogWrite(t, h, http.MethodDelete, "/api/v1/merchants/"+mID.String(), "Bearer "+adminTok, ""), http.StatusConflict, "merchant is archived")

	// Idempotent archive preserves original archived_at and existing check_button setting.
	wArchiveAgain := performCatalogWrite(t, h, http.MethodPost, "/api/v1/admin/merchants/"+mID.String()+"/archive", "Bearer "+adminTok, "")
	require.Equal(t, http.StatusOK, wArchiveAgain.Code)
	var archivedAgain oas.AdminMerchant
	require.NoError(t, json.Unmarshal(wArchiveAgain.Body.Bytes(), &archivedAgain))
	assert.True(t, archivedAgain.ArchivedAt.Value.Equal(archived.ArchivedAt.Value))

	require.NoError(t, tx.QueryRow(ctx, `
		SELECT enabled FROM feature_flags WHERE scope = 'merchant' AND scope_id = $1 AND flag = 'check_button'
	`, mID).Scan(&checkButtonEnabled))
	assert.False(t, checkButtonEnabled, "archive must not overwrite check_button=false")

	// 6. Immediate DB role downgrade takes effect without restart.
	_, err = tx.Exec(ctx, `UPDATE users SET role = 'editor' WHERE auth_subject = $1`, testAdminSub)
	require.NoError(t, err)
	assertCatalogWriteError(t, performCatalogWrite(t, h, http.MethodGet, "/api/v1/admin/merchants", "Bearer "+adminTok, ""), http.StatusForbidden, "forbidden")
	assert.Empty(t, logs.String())
}
