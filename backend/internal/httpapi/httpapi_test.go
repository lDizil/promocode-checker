package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/httpapi/oas"
)

const (
	merchantID = "00000000-0000-4000-8000-000000000001"
	promoID    = "00000000-0000-4000-8000-000000000002"
)

func TestListMerchantsPagination(t *testing.T) {
	merchant := catalog.Merchant{ID: merchantID, Name: "Example Shop"}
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
			query:    "?limit=1&limit=2&offset=2",
			repoPage: catalog.Page{Limit: 2, Offset: 2},
			rows:     []catalog.Merchant{merchant, {Name: "Next Shop"}},
			want:     oas.MerchantPage{Items: []oas.Merchant{{ID: merchantID, Name: "Example Shop"}}, Limit: 1, Offset: 2, HasMore: true},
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
	promo := catalog.PromoCode{ID: promoID, MerchantID: merchantID, Code: "SPRING20"}
	service := catalog.New(repositoryStub{
		listPromoCodes: func(filter catalog.PromoFilter) ([]catalog.PromoCode, error) {
			want := catalog.PromoFilter{Page: catalog.Page{Limit: 4, Offset: 7}, MerchantID: merchantID, Category: "fashion", Query: "spring sale"}
			if filter != want {
				t.Fatalf("repository filter = %+v, want %+v", filter, want)
			}
			return []catalog.PromoCode{promo}, nil
		},
	})

	h := mustHandler(t, service, nil, nil)
	got := getJSON[oas.PromoCodePage](t, h, "/api/v1/promocodes?limit=3&offset=7&merchant_id="+merchantID+"&category=fashion&search=spring+sale&search=winter", http.StatusOK)
	want := oas.PromoCodePage{
		Items: []oas.PromoCode{{ID: promoID, MerchantID: merchantID, Code: "SPRING20"}},
		Limit: 3, Offset: 7,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("response = %+v, want %+v", got, want)
	}
}

func TestCatalogDetails(t *testing.T) {
	var (
		merchant = catalog.Merchant{ID: merchantID, Name: "Example Shop"}
		promo    = catalog.PromoCode{ID: promoID, MerchantID: merchantID, Code: "SPRING20"}
	)

	service := catalog.New(repositoryStub{
		getMerchant: func(id string) (catalog.Merchant, error) {
			if id != merchantID {
				t.Fatalf("merchant ID = %q, want %q", id, merchantID)
			}
			return merchant, nil
		},
		getPromoCode: func(id string) (catalog.PromoCode, error) {
			if id != promoID {
				t.Fatalf("promo code ID = %q, want %q", id, promoID)
			}
			return promo, nil
		},
	})

	h := mustHandler(t, service, nil, nil)
	wantMerchant := oas.Merchant{ID: merchantID, Name: "Example Shop"}
	if got := getJSON[oas.Merchant](t, h, "/api/v1/merchants/"+merchantID, http.StatusOK); got != wantMerchant {
		t.Errorf("merchant response = %+v, want %+v", got, merchant)
	}
	wantPromo := oas.PromoCode{ID: promoID, MerchantID: merchantID, Code: "SPRING20"}
	if got := getJSON[oas.PromoCode](t, h, "/api/v1/promocodes/"+promoID, http.StatusOK); !reflect.DeepEqual(got, wantPromo) {
		t.Errorf("promo code response = %+v, want %+v", got, promo)
	}
}

func TestPromoCodeOmitsInternalReasonAndEmptyProducts(t *testing.T) {
	finishedAt := time.Date(2026, 12, 1, 12, 0, 0, 123456000, time.UTC)
	reason := "timeout"
	platform := "web"
	repo := repositoryStub{getPromoCode: func(string) (catalog.PromoCode, error) {
		return catalog.PromoCode{
			ID:         promoID,
			MerchantID: merchantID,
			Code:       "SPRING20",
			Conditions: catalog.Conditions{
				IncludeProducts: []string{},
				ExcludeProducts: []string{},
			},
			Verification: &catalog.Check{
				Method:     "manual",
				Status:     "inconclusive",
				ReasonCode: &reason,
				FinishedAt: finishedAt,
				Context:    catalog.CheckContext{Platform: &platform},
			},
		}, nil
	}}
	h := mustHandler(t, catalog.New(repo), nil, nil)
	result := getJSON[map[string]json.RawMessage](t, h, "/api/v1/promocodes/"+promoID, http.StatusOK)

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
		{"/api/v1/merchants?limit=0", "limit must be a positive integer"},
		{"/api/v1/merchants?limit=101", "limit must be between 1 and 100"},
		{"/api/v1/merchants?limit=%XX", "invalid query string"},
		{"/api/v1/merchants?offset=sensitive-input", "offset must be an integer"},
		{"/api/v1/merchants?offset=10001", "offset must be between 0 and 10000"},
		{"/api/v1/merchants/not-a-uuid", "merchant ID must be a UUID"},
		{"/api/v1/promocodes/not-a-uuid", "promo code ID must be a UUID"},
		{"/api/v1/promocodes?merchant_id=not-a-uuid", "merchant_id must be a UUID"},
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
				getMerchant: func(string) (catalog.Merchant, error) { return catalog.Merchant{}, tt.err },
			})
			h := mustHandler(t, service, nil, slog.New(slog.NewTextHandler(&logs, nil)))
			got := getJSON[map[string]string](t, h, "/api/v1/merchants/"+merchantID+"?q=sensitive-query", tt.status)
			if len(got) != 1 || got["error"] != tt.message {
				t.Errorf("response = %v, want only error %q", got, tt.message)
			}
			if strings.Contains(logs.String(), "sensitive-") || strings.Contains(logs.String(), merchantID) {
				t.Errorf("log leaks request or storage details: %s", logs.String())
			}
			if tt.logPart != "" && (!strings.Contains(logs.String(), `route="GET /api/v1/merchants/{id}"`) || !strings.Contains(logs.String(), tt.logPart)) {
				t.Errorf("log missing route or %q: %s", tt.logPart, logs.String())
			}
		})
	}
}

func TestCatalogUnmatchedPath(t *testing.T) {
	h := mustHandler(t, nil, nil, nil)
	for _, target := range []string{"/api/v1", "/api/v1/merchants/", "/api/v1/promocodes/", "/api/v1/promo-codes", "/api/v1/promo-codes/" + promoID} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, target, nil))
		if w.Code != http.StatusNotFound {
			t.Errorf("%s: status = %d, want %d", target, w.Code, http.StatusNotFound)
		}
	}
}

func TestCatalogRejectsPost(t *testing.T) {
	h := mustHandler(t, nil, nil, nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/promocodes", nil))
	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("status = %d, want %d", w.Code, http.StatusMethodNotAllowed)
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

func mustHandler(t *testing.T, service Catalog, ready func(context.Context) error, logger *slog.Logger) http.Handler {
	t.Helper()
	h, err := New(service, nil, "", ready, logger)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func getJSON[T any](t *testing.T, h http.Handler, target string, wantStatus int) T {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, target, nil))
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
	getMerchant    func(string) (catalog.Merchant, error)
	listPromoCodes func(catalog.PromoFilter) ([]catalog.PromoCode, error)
	getPromoCode   func(string) (catalog.PromoCode, error)
}

func (s repositoryStub) ListMerchants(_ context.Context, page catalog.Page) ([]catalog.Merchant, error) {
	return s.listMerchants(page)
}

func (s repositoryStub) GetMerchant(_ context.Context, id string) (catalog.Merchant, error) {
	return s.getMerchant(id)
}

func (s repositoryStub) ListPromoCodes(_ context.Context, filter catalog.PromoFilter) ([]catalog.PromoCode, error) {
	return s.listPromoCodes(filter)
}

func (s repositoryStub) GetPromoCode(_ context.Context, id string) (catalog.PromoCode, error) {
	return s.getPromoCode(id)
}
