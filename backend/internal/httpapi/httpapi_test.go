package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/database"
	"github.com/lDizil/promocode-checker/backend/internal/httpapi/oas"
	"github.com/lDizil/promocode-checker/backend/internal/ratelimit"
)

var (
	merchantID = uuid.MustParse("00000000-0000-4000-8000-00000000000a")
	promoID    = uuid.MustParse("00000000-0000-4000-8000-00000000000b")
)

func TestListMerchantsPagination(t *testing.T) {
	merchant := catalog.Merchant{ID: merchantID, Name: "Example Shop", VerificationEnabled: true}
	tests := []struct {
		name     string
		query    string
		repoPage catalog.Page
		rows     []catalog.Merchant
		want     oas.MerchantPage
	}{
		{
			name:     "defaults and empty result",
			repoPage: catalog.Page{Limit: 21},
			want:     oas.MerchantPage{Items: []oas.Merchant{}, Limit: 20},
		},
		{
			name:     "partial page with more results",
			query:    "?limit=1&offset=2",
			repoPage: catalog.Page{Limit: 2, Offset: 2},
			rows:     []catalog.Merchant{merchant, {Name: "Next Shop", VerificationEnabled: true}},
			want:     oas.MerchantPage{Items: []oas.Merchant{{ID: merchantID, Name: "Example Shop", VerificationEnabled: true}}, Limit: 1, Offset: 2, HasMore: true},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := catalog.New(repositoryStub{
				listMerchants: func(page catalog.Page) ([]catalog.Merchant, error) {
					if page != tt.repoPage {
						t.Fatalf("repository page = %+v, want %+v", page, tt.repoPage)
					}
					return tt.rows, nil
				},
			})
			h := mustHandler(t, service, nil, nil)
			got := getJSON[oas.MerchantPage](t, h, "/api/v1/merchants"+tt.query, http.StatusOK)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("response = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestListPromoCodesFilters(t *testing.T) {
	promo := catalog.PromoCode{
		ID: promoID, MerchantID: merchantID, Code: "SPRING20",
		Benefit:             catalog.Benefit{Kind: "free_shipping"},
		Conditions:          catalog.Conditions{CustomerType: "unknown", Platform: "unknown"},
		VerificationEnabled: true,
	}
	service := catalog.New(repositoryStub{
		listPromoCodes: func(filter catalog.PromoFilter) ([]catalog.PromoCode, error) {
			want := catalog.PromoFilter{Page: catalog.Page{Limit: 4, Offset: 7}, MerchantID: &merchantID, Category: "fashion", Query: "spring sale"}
			if !reflect.DeepEqual(filter, want) {
				t.Fatalf("repository filter = %+v, want %+v", filter, want)
			}
			return []catalog.PromoCode{promo}, nil
		},
	})

	h := mustHandler(t, service, nil, nil)
	got := getJSON[oas.PromoCodePage](t, h, "/api/v1/promocodes?limit=3&offset=7&merchant_id="+merchantID.String()+"&category=fashion&search=spring+sale", http.StatusOK)
	want := oas.PromoCodePage{
		Items: []oas.PromoCode{{
			ID: promoID, MerchantID: merchantID, Code: "SPRING20",
			Benefit:             oas.Benefit{Kind: oas.BenefitKindFreeShipping},
			Conditions:          oas.Conditions{CustomerType: oas.CustomerTypeUnknown, Platform: oas.PlatformUnknown},
			VerificationEnabled: true,
		}},
		Limit: 3, Offset: 7,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("response = %+v, want %+v", got, want)
	}
}

func TestListPromoCodesMerchantFilterDistinguishesOmittedFromZeroUUID(t *testing.T) {
	for _, tt := range []struct {
		name  string
		query string
		want  *uuid.UUID
	}{
		{name: "omitted"},
		{name: "zero UUID", query: "?merchant_id=" + uuid.Nil.String(), want: &uuid.Nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := mustHandler(t, catalog.New(repositoryStub{
				listPromoCodes: func(filter catalog.PromoFilter) ([]catalog.PromoCode, error) {
					if !reflect.DeepEqual(filter.MerchantID, tt.want) {
						t.Errorf("merchant filter = %v, want %v", filter.MerchantID, tt.want)
					}
					return nil, nil
				},
			}), nil, nil)
			getJSON[oas.PromoCodePage](t, h, "/api/v1/promocodes"+tt.query, http.StatusOK)
		})
	}
}

func TestCatalogDetails(t *testing.T) {
	var (
		merchant = catalog.Merchant{ID: merchantID, Name: "Example Shop", VerificationEnabled: true}
		promo    = catalog.PromoCode{
			ID: promoID, MerchantID: merchantID, Code: "SPRING20",
			Benefit:             catalog.Benefit{Kind: "free_shipping"},
			Conditions:          catalog.Conditions{CustomerType: "unknown", Platform: "unknown"},
			VerificationEnabled: true,
		}
	)

	service := catalog.New(repositoryStub{
		getMerchant: func(id uuid.UUID) (catalog.Merchant, error) {
			if id != merchantID {
				t.Fatalf("merchant ID = %q, want %q", id, merchantID)
			}
			return merchant, nil
		},
		getPromoCode: func(id uuid.UUID) (catalog.PromoCode, error) {
			if id != promoID {
				t.Fatalf("promo code ID = %q, want %q", id, promoID)
			}
			return promo, nil
		},
	})

	h := mustHandler(t, service, nil, nil)
	wantMerchant := oas.Merchant{ID: merchantID, Name: "Example Shop", VerificationEnabled: true}
	if got := getJSON[oas.Merchant](t, h, "/api/v1/merchants/"+strings.ToUpper(merchantID.String()), http.StatusOK); !reflect.DeepEqual(got, wantMerchant) {
		t.Errorf("merchant response = %+v, want %+v", got, wantMerchant)
	}
	wantPromo := oas.PromoCode{
		ID: promoID, MerchantID: merchantID, Code: "SPRING20",
		Benefit:             oas.Benefit{Kind: oas.BenefitKindFreeShipping},
		Conditions:          oas.Conditions{CustomerType: oas.CustomerTypeUnknown, Platform: oas.PlatformUnknown},
		VerificationEnabled: true,
	}
	if got := getJSON[oas.PromoCode](t, h, "/api/v1/promocodes/"+promoID.String(), http.StatusOK); !reflect.DeepEqual(got, wantPromo) {
		t.Errorf("promo code response = %+v, want %+v", got, wantPromo)
	}
}

func TestPublicVerificationMessageSerialization(t *testing.T) {
	for _, tt := range []struct {
		name    string
		enabled bool
	}{
		{name: "enabled omits message", enabled: true},
		{name: "disabled includes message", enabled: false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			service := catalog.New(repositoryStub{
				getMerchant: func(uuid.UUID) (catalog.Merchant, error) {
					return catalog.Merchant{ID: merchantID, Name: "Example Shop", VerificationEnabled: tt.enabled}, nil
				},
				getPromoCode: func(uuid.UUID) (catalog.PromoCode, error) {
					return catalog.PromoCode{
						ID: promoID, MerchantID: merchantID, Code: "SPRING20",
						Benefit:             catalog.Benefit{Kind: "free_shipping"},
						Conditions:          catalog.Conditions{CustomerType: "unknown", Platform: "unknown"},
						VerificationEnabled: tt.enabled,
					}, nil
				},
			})
			h := mustHandler(t, service, nil, nil)

			for _, target := range []string{"/api/v1/merchants/" + merchantID.String(), "/api/v1/promocodes/" + promoID.String()} {
				raw := getJSON[map[string]any](t, h, target, http.StatusOK)
				if raw["verification_enabled"] != tt.enabled {
					t.Errorf("%s verification_enabled = %v, want %v", target, raw["verification_enabled"], tt.enabled)
				}
				msg, hasMsg := raw["verification_message"]
				if tt.enabled && hasMsg {
					t.Errorf("%s should omit verification_message when enabled, got %v", target, msg)
				}
				if !tt.enabled && msg != catalog.VerificationUnavailableMessage {
					t.Errorf("%s verification_message = %v, want %q", target, msg, catalog.VerificationUnavailableMessage)
				}
			}
		})
	}
}

func TestPromoCodeProjectsLatestCheckAndOmitsEmptyProducts(t *testing.T) {
	finishedAt := time.Date(2026, 12, 1, 12, 0, 0, 123456000, time.UTC)
	platform := "web"
	repo := repositoryStub{getPromoCode: func(uuid.UUID) (catalog.PromoCode, error) {
		return catalog.PromoCode{
			ID:         promoID,
			MerchantID: merchantID,
			Code:       "SPRING20",
			Benefit:    catalog.Benefit{Kind: "free_shipping"},
			Conditions: catalog.Conditions{
				CustomerType:    "unknown",
				Platform:        "unknown",
				IncludeProducts: []string{},
				ExcludeProducts: []string{},
			},
			Verification: &catalog.Check{
				Method:     "manual",
				Status:     "inconclusive",
				FinishedAt: finishedAt,
				Context:    catalog.CheckContext{Platform: &platform},
			},
			VerificationEnabled: true,
		}, nil
	}}
	h := mustHandler(t, catalog.New(repo), nil, nil)
	result := getJSON[map[string]json.RawMessage](t, h, "/api/v1/promocodes/"+promoID.String(), http.StatusOK)

	var check map[string]any
	if err := json.Unmarshal(result["latest_check"], &check); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"method":      "manual",
		"status":      "inconclusive",
		"finished_at": "2026-12-01T12:00:00.123456Z",
		"context":     map[string]any{"platform": "web"},
	}
	if !reflect.DeepEqual(check, want) {
		t.Errorf("latest_check = %v, want %v", check, want)
	}
	var conditions map[string]json.RawMessage
	if err := json.Unmarshal(result["conditions"], &conditions); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"include_products", "exclude_products"} {
		if _, ok := conditions[field]; ok {
			t.Errorf("empty %s should not be serialized", field)
		}
	}
}

func TestInvalidCatalogRequest(t *testing.T) {
	h := mustHandler(t, catalog.New(repositoryStub{}), nil, nil)
	for _, tt := range []struct {
		target  string
		message string
	}{
		{"/api/v1/merchants?limit=0", "limit must be a single integer between 1 and 100"},
		{"/api/v1/merchants?limit=101", "limit must be a single integer between 1 and 100"},
		{"/api/v1/merchants?limit=1&limit=2", "limit must be a single integer between 1 and 100"},
		{"/api/v1/merchants?limit=%XX", "invalid query string"},
		{"/api/v1/merchants?offset=sensitive-input", "offset must be a single integer between 0 and 10000"},
		{"/api/v1/merchants?offset=10001", "offset must be a single integer between 0 and 10000"},
		{"/api/v1/merchants/not-a-uuid", "merchant ID must be a UUID"},
		{"/api/v1/promocodes/not-a-uuid", "promo code ID must be a UUID"},
		{"/api/v1/promocodes?merchant_id=not-a-uuid", "merchant_id must be a single UUID"},
		{"/api/v1/promocodes?merchant_id=", "merchant_id must be a single UUID"},
		{"/api/v1/promocodes?search=first&search=second", "invalid request"},
		{"/api/v1/promocodes?category=%00", "category must be valid UTF-8 with no NUL bytes and at most 64 characters"},
		{"/api/v1/promocodes?search=%FF", "search must be valid UTF-8 with no NUL bytes and at most 100 characters"},
	} {
		t.Run(tt.target, func(t *testing.T) {
			got := getJSON[map[string]string](t, h, tt.target, http.StatusBadRequest)
			if len(got) != 1 || got["error"] != tt.message {
				t.Errorf("response = %v, want only error %q", got, tt.message)
			}
		})
	}
}

func TestMalformedQueryDoesNotHideMissingRoute(t *testing.T) {
	h := mustHandler(t, nil, nil, nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/nonexistent?x=%XX", http.NoBody))
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", w.Code, http.StatusNotFound)
	}
}

func TestCatalogErrorsHideDetails(t *testing.T) {
	tests := []struct {
		name    string
		err     error
		status  int
		message string
		logPart string
	}{
		{"wrapped invalid input", fmt.Errorf("sensitive-storage-detail: %w", catalog.ErrInvalidInput), http.StatusBadRequest, "invalid input", ""},
		{"not found", fmt.Errorf("sensitive-storage-detail: %w", catalog.ErrNotFound), http.StatusNotFound, "not found", ""},
		{"merchant archived", fmt.Errorf("sensitive-storage-detail: %w", catalog.ErrMerchantArchived), http.StatusConflict, "merchant is archived", ""},
		{"verification disabled", fmt.Errorf("sensitive-storage-detail: %w", catalog.ErrVerificationDisabled), http.StatusServiceUnavailable, catalog.VerificationUnavailableMessage, ""},
		{"storage failure", errors.New("sensitive-storage-detail"), http.StatusInternalServerError, "internal server error", "error_type="},
		{
			name: "postgres failure",
			err: fmt.Errorf("sensitive-wrapper: %w", &pgconn.PgError{
				Code:    "42501",
				Message: "sensitive-sql-message",
				Detail:  "sensitive-sql-detail",
			}),
			status:  http.StatusInternalServerError,
			message: "internal server error",
			logPart: "error_type=*pgconn.PgError sqlstate=42501",
		},
		{"invalid SQLSTATE", &pgconn.PgError{Code: "sensitive-sql-code"}, http.StatusInternalServerError, "internal server error", "error_type=*pgconn.PgError"},
		{"cancellation", fmt.Errorf("sensitive-wrapper: %w", context.Canceled), http.StatusInternalServerError, "internal server error", "context_error=canceled"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logs bytes.Buffer
			service := catalog.New(repositoryStub{
				getMerchant: func(uuid.UUID) (catalog.Merchant, error) { return catalog.Merchant{}, tt.err },
			})
			h := mustHandler(t, service, nil, slog.New(slog.NewTextHandler(&logs, nil)))
			got := getJSON[map[string]string](t, h, "/api/v1/merchants/"+merchantID.String()+"?q=sensitive-query", tt.status)
			if len(got) != 1 || got["error"] != tt.message {
				t.Errorf("response = %v, want only error %q", got, tt.message)
			}
			if strings.Contains(logs.String(), "sensitive-") || strings.Contains(logs.String(), merchantID.String()) {
				t.Errorf("log leaks request or storage details: %s", logs.String())
			}
			if tt.logPart != "" && (!strings.Contains(logs.String(), `route="GET /api/v1/merchants/{id}"`) || !strings.Contains(logs.String(), tt.logPart)) {
				t.Errorf("log missing route or %q: %s", tt.logPart, logs.String())
			}
		})
	}
}

func TestCatalogRoutingFailuresAreNotCached(t *testing.T) {
	h := mustHandler(t, nil, nil, nil)
	for _, target := range []string{"/api/v1", "/api/v1/", "/api/v1/merchants/", "/api/v1/promocodes/", "/api/v1/promo-codes", "/api/v1/promo-codes/" + promoID.String()} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody))
		if w.Code != http.StatusNotFound || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: response = %d, headers = %v; want 404 no-store", target, w.Code, w.Header())
		}
	}

	for _, method := range []string{http.MethodPost, http.MethodHead} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), method, "/api/v1/promocodes", http.NoBody))
		if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Allow") != "GET" {
			t.Errorf("%s: response = %d, headers = %v; want 405 no-store with GET allowed", method, w.Code, w.Header())
		}
	}

	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodOptions, "/api/v1/promocodes/"+promoID.String(), http.NoBody))
	if w.Code != http.StatusNoContent || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Access-Control-Allow-Methods") != "DELETE,GET,PATCH" {
		t.Errorf("OPTIONS: response = %d, headers = %v; want 204 no-store with DELETE, GET and PATCH allowed", w.Code, w.Header())
	}
}

func TestHealthDoesNotCheckReadiness(t *testing.T) {
	h := mustHandler(t, nil, func(context.Context) error {
		t.Fatal("liveness must not call readiness")
		return nil
	}, nil)
	got := getJSON[map[string]string](t, h, "/health", http.StatusOK)
	if got["status"] != "ok" {
		t.Errorf("unexpected health response: %v", got)
	}
}

func TestHealthAndReadyExemptFromReadRateLimit(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	limiter, err := ratelimit.NewMemoryLimiter(1000, time.Minute, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	defer limiter.Close()

	service := catalog.New(repositoryStub{
		listMerchants: func(catalog.Page) ([]catalog.Merchant, error) {
			return nil, nil
		},
	})
	h, err := New(Dependencies{
		Catalog:     service,
		RateLimiter: limiter,
		CheckReady:  func(context.Context) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}

	const clientAddr = "198.51.100.10:12345"
	for i := range ratelimit.ReadIPPolicy.Burst {
		w := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/merchants", http.NoBody)
		req.RemoteAddr = clientAddr
		h.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("request %d: status = %d, want 200", i, w.Code)
		}
	}

	wLimited := httptest.NewRecorder()
	reqLimited := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/merchants", http.NoBody)
	reqLimited.RemoteAddr = clientAddr
	h.ServeHTTP(wLimited, reqLimited)
	if wLimited.Code != http.StatusTooManyRequests {
		t.Fatalf("after burst: status = %d, want 429", wLimited.Code)
	}

	for _, probe := range []string{"/health", "/ready"} {
		w := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, probe, http.NoBody)
		req.RemoteAddr = clientAddr
		h.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("%s under exhausted read limit: status = %d, want 200", probe, w.Code)
		}
	}
}

func TestReady(t *testing.T) {
	tests := []struct {
		name    string
		check   func(context.Context) error
		code    int
		status  string
		logPart string
	}{
		{"ready", func(context.Context) error { return nil }, http.StatusOK, "ready", ""},
		{"not configured", nil, http.StatusServiceUnavailable, "unavailable", "readiness check not configured"},
		{
			name:    "unavailable",
			check:   func(context.Context) error { return errors.New("sensitive-storage-detail") },
			code:    http.StatusServiceUnavailable,
			status:  "unavailable",
			logPart: "error_type=",
		},
		{
			name: "timeout even if the check returns no error",
			check: func(ctx context.Context) error {
				<-ctx.Done()
				return nil
			},
			code:    http.StatusServiceUnavailable,
			status:  "unavailable",
			logPart: "context_error=deadline_exceeded",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var (
				logs       bytes.Buffer
				checkReady func(context.Context) error
			)
			if tt.check != nil {
				checkReady = func(ctx context.Context) error {
					if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > time.Second {
						t.Fatal("readiness check must have a deadline within one second")
					}
					return tt.check(ctx)
				}
			}

			h := mustHandler(t, nil, checkReady, slog.New(slog.NewTextHandler(&logs, nil)))
			got := getJSON[map[string]string](t, h, "/ready?q=sensitive-query", tt.code)
			if len(got) != 1 || got["status"] != tt.status {
				t.Errorf("response = %v, want only status %q", got, tt.status)
			}
			if strings.Contains(logs.String(), "sensitive-") {
				t.Errorf("log leaks request or readiness details: %s", logs.String())
			}
			if tt.logPart != "" && (!strings.Contains(logs.String(), `route="GET /ready"`) || !strings.Contains(logs.String(), tt.logPart)) {
				t.Errorf("log missing route or %q: %s", tt.logPart, logs.String())
			}
		})
	}
}

func TestReadyRejectsSchemaV1AndAcceptsV2WithPostgres(t *testing.T) {
	dsn := os.Getenv("PROMOCODE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set PROMOCODE_TEST_DATABASE_URL to test /ready against PostgreSQL schema versions")
	}

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal("invalid PROMOCODE_TEST_DATABASE_URL")
	}
	cfg.ConnConfig.ConnectTimeout = 5 * time.Second

	var suffix [8]byte
	if _, err = rand.Read(suffix[:]); err != nil {
		t.Fatal(err)
	}
	schema := "test_http_ready_" + hex.EncodeToString(suffix[:])
	ident := pgx.Identifier{schema}.Sanitize()

	control := stdlib.OpenDB(*cfg.ConnConfig)
	t.Cleanup(func() { _ = control.Close() })
	if _, err = control.ExecContext(t.Context(), "CREATE SCHEMA "+ident); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, dropErr := control.ExecContext(cleanupCtx, "DROP SCHEMA "+ident+" CASCADE"); dropErr != nil {
			t.Errorf("drop isolated ready test schema: %v", dropErr)
		}
	})

	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	migrateDB := stdlib.OpenDB(*cfg.ConnConfig)
	migrateDB.SetMaxOpenConns(2)
	t.Cleanup(func() { _ = migrateDB.Close() })

	provider, err := database.NewMigrator(migrateDB, "../../migrations", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}

	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	var logs bytes.Buffer
	h := mustHandler(t, nil, func(ctx context.Context) error {
		return database.Ready(ctx, pool)
	}, slog.New(slog.NewTextHandler(&logs, nil)))

	assertReadyHTTP := func(wantCode int, wantStatus string) {
		t.Helper()
		logs.Reset()
		got := getJSON[map[string]string](t, h, "/ready", wantCode)
		if len(got) != 1 || got["status"] != wantStatus {
			t.Fatalf("GET /ready = %v, want status %q", got, wantStatus)
		}
		if wantCode == http.StatusOK {
			if logs.Len() != 0 {
				t.Fatalf("expected empty logs on 200 /ready, got %s", logs.String())
			}
			return
		}
		logText := logs.String()
		if !strings.Contains(logText, "error_type=database.schemaUnavailableError") {
			t.Fatalf("expected schemaUnavailableError in log, got %s", logText)
		}
		if strings.Contains(logText, "sqlstate=") {
			t.Fatalf("readiness check must not trigger Postgres SQL errors, got %s", logText)
		}
	}

	// Empty schema -> 503.
	assertReadyHTTP(http.StatusServiceUnavailable, "unavailable")

	// Schema v1 (missing archived_at, verification_enabled, offer_type, offer_history) -> 503 without Postgres SQL error.
	if _, err = provider.UpTo(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	assertReadyHTTP(http.StatusServiceUnavailable, "unavailable")

	// Schema v2 (missing offer_history, public_offers, guest_sessions) -> 503 without Postgres SQL error.
	if _, err = provider.UpTo(t.Context(), 2); err != nil {
		t.Fatal(err)
	}
	assertReadyHTTP(http.StatusServiceUnavailable, "unavailable")

	// Schema v3 (missing guest_sessions and ingest_sources) -> 503 without Postgres SQL error.
	if _, err = provider.UpTo(t.Context(), 3); err != nil {
		t.Fatal(err)
	}
	assertReadyHTTP(http.StatusServiceUnavailable, "unavailable")

	// Schema v4 (missing ingest_sources, promo_submissions, and promo_feedback) -> 503 without Postgres SQL error.
	if _, err = provider.UpTo(t.Context(), 4); err != nil {
		t.Fatal(err)
	}
	assertReadyHTTP(http.StatusServiceUnavailable, "unavailable")

	// Schema v5 (missing promo_submissions and promo_feedback) -> 503 without Postgres SQL error.
	if _, err = provider.UpTo(t.Context(), 5); err != nil {
		t.Fatal(err)
	}
	assertReadyHTTP(http.StatusServiceUnavailable, "unavailable")

	// Schema v6 (missing promo_feedback and ingest bridge columns) -> 503 without Postgres SQL error.
	if _, err = provider.UpTo(t.Context(), 6); err != nil {
		t.Fatal(err)
	}
	assertReadyHTTP(http.StatusServiceUnavailable, "unavailable")

	// Schema v7 (missing promo_submissions ingest bridge columns) -> 503 without Postgres SQL error.
	if _, err = provider.UpTo(t.Context(), 7); err != nil {
		t.Fatal(err)
	}
	assertReadyHTTP(http.StatusServiceUnavailable, "unavailable")

	// Schema v8 (missing merchants.slug and promo_checks orchestration columns) -> 503 without Postgres SQL error.
	if _, err = provider.UpTo(t.Context(), 8); err != nil {
		t.Fatal(err)
	}
	assertReadyHTTP(http.StatusServiceUnavailable, "unavailable")

	// Schema v9 -> 200.
	if _, err = provider.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	assertReadyHTTP(http.StatusOK, "ready")

	// Roll back to schema v8 -> 503 without Postgres SQL error.
	if _, err = provider.DownTo(t.Context(), 8); err != nil {
		t.Fatal(err)
	}
	assertReadyHTTP(http.StatusServiceUnavailable, "unavailable")

	// Roll back to schema v7 -> 503 without Postgres SQL error.
	if _, err = provider.DownTo(t.Context(), 7); err != nil {
		t.Fatal(err)
	}
	assertReadyHTTP(http.StatusServiceUnavailable, "unavailable")

	// Roll back to schema v6 -> 503 without Postgres SQL error.
	if _, err = provider.DownTo(t.Context(), 6); err != nil {
		t.Fatal(err)
	}
	assertReadyHTTP(http.StatusServiceUnavailable, "unavailable")

	// Roll back to schema v5 -> 503 without Postgres SQL error.
	if _, err = provider.DownTo(t.Context(), 5); err != nil {
		t.Fatal(err)
	}
	assertReadyHTTP(http.StatusServiceUnavailable, "unavailable")
	// Roll back to schema v4 -> 503 without Postgres SQL error.
	if _, err = provider.DownTo(t.Context(), 4); err != nil {
		t.Fatal(err)
	}
	assertReadyHTTP(http.StatusServiceUnavailable, "unavailable")

	// Roll back to schema v3 -> 503 without Postgres SQL error.
	if _, err = provider.DownTo(t.Context(), 3); err != nil {
		t.Fatal(err)
	}
	assertReadyHTTP(http.StatusServiceUnavailable, "unavailable")

	// Roll back to schema v2 -> 503 without Postgres SQL error.
	if _, err = provider.DownTo(t.Context(), 2); err != nil {
		t.Fatal(err)
	}
	assertReadyHTTP(http.StatusServiceUnavailable, "unavailable")

	// Roll back to schema v1 -> 503 without Postgres SQL error.
	if _, err = provider.DownTo(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	assertReadyHTTP(http.StatusServiceUnavailable, "unavailable")

	// Migrate back to schema v8 -> 200.
	if _, err = provider.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	assertReadyHTTP(http.StatusOK, "ready")
}

func mustHandler(t *testing.T, service Catalog, ready func(context.Context) error, logger *slog.Logger) http.Handler {
	t.Helper()
	h, err := New(Dependencies{
		Catalog:    service,
		CheckReady: ready,
		Logger:     logger,
	})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func getJSON[T any](t *testing.T, h http.Handler, target string, wantStatus int) T {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody))
	if w.Code != wantStatus {
		t.Fatalf("status = %d, want %d: %s", w.Code, wantStatus, w.Body)
	}
	contentType := w.Header().Get("Content-Type")
	if mediaType, _, err := mime.ParseMediaType(contentType); err != nil || mediaType != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", contentType)
	}
	if cache := w.Header().Get("Cache-Control"); cache != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", cache)
	}

	var result T
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	return result
}

type repositoryStub struct {
	listMerchants  func(catalog.Page) ([]catalog.Merchant, error)
	getMerchant    func(uuid.UUID) (catalog.Merchant, error)
	listPromoCodes func(catalog.PromoFilter) ([]catalog.PromoCode, error)
	getPromoCode   func(uuid.UUID) (catalog.PromoCode, error)
}

func (s repositoryStub) ListMerchants(_ context.Context, page catalog.Page) ([]catalog.Merchant, error) {
	return s.listMerchants(page)
}

func (s repositoryStub) GetMerchant(_ context.Context, id uuid.UUID) (catalog.Merchant, error) {
	return s.getMerchant(id)
}

func (s repositoryStub) ListPromoCodes(_ context.Context, filter catalog.PromoFilter) ([]catalog.PromoCode, error) {
	return s.listPromoCodes(filter)
}

func (s repositoryStub) GetPromoCode(_ context.Context, id uuid.UUID) (catalog.PromoCode, error) {
	return s.getPromoCode(id)
}
