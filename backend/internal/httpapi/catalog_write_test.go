package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
)

const testAdminToken = "synthetic-admin-token"

func TestCatalogWritesRequireBearer(t *testing.T) {
	for _, tt := range []struct {
		name       string
		token      string
		credential string
	}{
		{name: "missing", token: testAdminToken},
		{name: "wrong scheme", token: testAdminToken, credential: "Basic " + testAdminToken},
		{name: "wrong token", token: testAdminToken, credential: "Bearer synthetic-other-token"},
		{name: "empty token", token: testAdminToken, credential: "Bearer "},
		{name: "disabled with credential", credential: "Bearer " + testAdminToken},
		{name: "disabled with empty credential", credential: "Bearer "},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var logs bytes.Buffer
			h := newWriteHandler(t, writerStub{}, tt.token, slog.New(slog.NewTextHandler(&logs, nil)))
			for _, request := range []struct{ method, target, body string }{
				{http.MethodPatch, "/api/v1/merchants/" + merchantID, `{"name":"Example Shop"}`},
				{http.MethodDelete, "/api/v1/merchants/" + merchantID, ""},
				{http.MethodPatch, "/api/v1/promocodes/" + promoID, `{"target_url":null}`},
				{http.MethodDelete, "/api/v1/promocodes/" + promoID, ""},
				{http.MethodPatch, "/api/v1/promocodes/not-a-uuid", `{"sensitive-request":`},
			} {
				w := performCatalogWrite(t, h, request.method, request.target, tt.credential, request.body)
				assertCatalogWriteError(t, w, http.StatusUnauthorized, "unauthorized")
				if got := w.Header().Get("WWW-Authenticate"); got != "Bearer" {
					t.Errorf("WWW-Authenticate = %q, want Bearer", got)
				}
			}
			if logs.Len() != 0 {
				t.Errorf("authentication failures should not log request data: %s", &logs)
			}
		})
	}
}

func TestCatalogReadsStayPublicWithAdminToken(t *testing.T) {
	service := catalog.New(repositoryStub{
		listPromoCodes: func(filter catalog.PromoFilter) ([]catalog.PromoCode, error) {
			if filter.Query != "" {
				t.Fatalf("retired q parameter must not add a filter: %+v", filter)
			}
			return nil, nil
		},
	})
	h, err := New(service, writerStub{}, testAdminToken, func(context.Context) error { return nil }, nil)
	if err != nil {
		t.Fatal(err)
	}

	for _, target := range []string{"/api/v1/promocodes?q=legacy", "/health", "/ready"} {
		getJSON[map[string]any](t, h, target, http.StatusOK)
	}
}

func TestCatalogPatchMerchant(t *testing.T) {
	var (
		name    = "Updated Shop"
		siteURL = "https://shop.example"
		patches []catalog.MerchantPatch
	)
	h := newWriteHandler(t, writerStub{
		updateMerchant: func(id string, patch catalog.MerchantPatch) error {
			if id != merchantID {
				t.Fatalf("merchant id = %q, want %q", id, merchantID)
			}
			patches = append(patches, patch)
			return nil
		},
	}, testAdminToken, nil)

	for _, body := range []string{
		`{"name":"Updated Shop","site_url":"https://shop.example"}`,
		`{"description":null}`,
		`{"description":"Updated description"}`,
	} {
		w := performCatalogWrite(t, h, http.MethodPatch, "/api/v1/merchants/"+merchantID, "bearer "+testAdminToken, body)
		assertCatalogWriteNoContent(t, w)
	}

	description := "Updated description"
	want := []catalog.MerchantPatch{
		{Name: &name, SiteURL: &siteURL},
		{Description: catalog.Change[*string]{Set: true}},
		{Description: catalog.Change[*string]{Set: true, Value: &description}},
	}
	if !reflect.DeepEqual(patches, want) {
		t.Errorf("merchant patches = %+v, want %+v", patches, want)
	}
}

func TestCatalogPatchPromoCode(t *testing.T) {
	var (
		patches       []catalog.PromoCodePatch
		value               = "12.5"
		currency            = "RUB"
		minOrderMinor int64 = 7900
		begin               = time.Date(2027, 1, 2, 3, 4, 5, 120000000, time.UTC)
		target              = "https://shop.example/discount"
	)
	h := newWriteHandler(t, writerStub{
		updatePromoCode: func(id string, patch catalog.PromoCodePatch) error {
			if id != promoID {
				t.Fatalf("promo code id = %q, want %q", id, promoID)
			}
			patches = append(patches, patch)
			return nil
		},
	}, testAdminToken, nil)

	for _, body := range []string{
		`{
			"benefit":{"kind":"percent","value":"12.5"},
			"conditions":{
				"customer_type":"new","platform":"web",
				"min_order_minor":7900,"min_order_currency":"RUB",
				"include_products":["phone"],"exclude_products":["case"]
			},
			"valid_from":"2027-01-02T03:04:05.120Z",
			"valid_until":null,
			"target_url":"https://shop.example/discount"
		}`,
		`{"target_url":null}`,
	} {
		w := performCatalogWrite(t, h, http.MethodPatch, "/api/v1/promocodes/"+promoID, "Bearer "+testAdminToken, body)
		assertCatalogWriteNoContent(t, w)
	}

	want := []catalog.PromoCodePatch{
		{
			Benefit: &catalog.Benefit{Kind: "percent", Value: &value},
			Conditions: &catalog.Conditions{
				CustomerType: "new", Platform: "web",
				MinOrderMinor: &minOrderMinor, MinOrderCurrency: &currency,
				IncludeProducts: []string{"phone"}, ExcludeProducts: []string{"case"},
			},
			ValidFrom:  catalog.Change[*time.Time]{Set: true, Value: &begin},
			ValidUntil: catalog.Change[*time.Time]{Set: true},
			TargetURL:  catalog.Change[*string]{Set: true, Value: &target},
		},
		{TargetURL: catalog.Change[*string]{Set: true}},
	}
	if !reflect.DeepEqual(patches, want) {
		t.Errorf("promo code patches = %+v, want %+v", patches, want)
	}
}

func TestCatalogDeleteHidesResources(t *testing.T) {
	var calls []string
	h := newWriteHandler(t, writerStub{
		hideMerchant: func(id string) error {
			calls = append(calls, "merchant:"+id)
			return nil
		},
		hidePromoCode: func(id string) error {
			calls = append(calls, "promo:"+id)
			return nil
		},
	}, testAdminToken, nil)

	for _, target := range []string{"/api/v1/merchants/" + merchantID, "/api/v1/promocodes/" + promoID} {
		w := performCatalogWrite(t, h, http.MethodDelete, target, "Bearer "+testAdminToken, "")
		assertCatalogWriteNoContent(t, w)
	}
	if want := []string{"merchant:" + merchantID, "promo:" + promoID}; !reflect.DeepEqual(calls, want) {
		t.Errorf("calls = %q, want %q", calls, want)
	}
}

func TestCatalogPatchRejectsInvalidBodies(t *testing.T) {
	h := newWriteHandler(t, writerStub{}, testAdminToken, nil)
	for _, tt := range []struct {
		name   string
		target string
		body   string
	}{
		{"missing", "/api/v1/merchants/" + merchantID, ""},
		{"empty object", "/api/v1/merchants/" + merchantID, `{}`},
		{"null name", "/api/v1/merchants/" + merchantID, `{"name":null}`},
		{"merchant id", "/api/v1/merchants/" + merchantID, `{"name":"Shop","id":"sensitive-input"}`},
		{"promo code", "/api/v1/promocodes/" + promoID, `{"code":"sensitive-input"}`},
		{"response field", "/api/v1/promocodes/" + promoID, `{"apply_url":"https://example.test"}`},
		{"partial conditions", "/api/v1/promocodes/" + promoID, `{"conditions":{"platform":"web"}}`},
		{"nested unknown field", "/api/v1/promocodes/" + promoID, `{"benefit":{"kind":"percent","extra":"sensitive-input"}}`},
		{"invalid date", "/api/v1/promocodes/" + promoID, `{"valid_from":"sensitive-input"}`},
		{"trailing JSON", "/api/v1/merchants/" + merchantID, `{"name":"Shop"} {"description":"sensitive-input"}`},
		{"oversized body", "/api/v1/merchants/" + merchantID, `{"name":"Shop"}` + strings.Repeat(" ", 64<<10)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := performCatalogWrite(t, h, http.MethodPatch, tt.target, "Bearer "+testAdminToken, tt.body)
			assertCatalogWriteError(t, w, http.StatusBadRequest, "invalid request body")
		})
	}
}

func TestCatalogWriteErrorsHideDetails(t *testing.T) {
	for _, tt := range []struct {
		err     error
		status  int
		message string
	}{
		{fmt.Errorf("sensitive-input: %w", catalog.ErrInvalidInput), http.StatusBadRequest, "invalid input"},
		{fmt.Errorf("sensitive-input: %w", catalog.ErrNotFound), http.StatusNotFound, "not found"},
		{errors.New("sensitive-storage-failure"), http.StatusInternalServerError, "internal server error"},
	} {
		t.Run(tt.message, func(t *testing.T) {
			var logs bytes.Buffer
			h := newWriteHandler(t, writerStub{hideMerchant: func(string) error {
				return tt.err
			}}, testAdminToken, slog.New(slog.NewTextHandler(&logs, nil)))
			w := performCatalogWrite(t, h, http.MethodDelete, "/api/v1/merchants/"+merchantID, "Bearer "+testAdminToken, "")
			assertCatalogWriteError(t, w, tt.status, tt.message)
			if strings.Contains(logs.String(), "sensitive-") || strings.Contains(logs.String(), testAdminToken) || strings.Contains(logs.String(), merchantID) {
				t.Errorf("log leaks request or storage details: %s", &logs)
			}
			if tt.status == http.StatusInternalServerError && !strings.Contains(logs.String(), `route="DELETE /api/v1/merchants/{id}"`) {
				t.Errorf("log missing route: %s", &logs)
			}
		})
	}
}

func newWriteHandler(t *testing.T, writer catalog.WriteRepository, token string, logger *slog.Logger) http.Handler {
	t.Helper()
	h, err := New(nil, writer, token, nil, logger)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func performCatalogWrite(t *testing.T, h http.Handler, method, target, authorization, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if method == http.MethodPatch {
		req.Header.Set("Content-Type", "application/json")
	}
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
	return w
}

func assertCatalogWriteNoContent(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	if w.Code != http.StatusNoContent || w.Body.Len() != 0 {
		t.Fatalf("response = %d %q, want empty 204", w.Code, w.Body)
	}
}

func assertCatalogWriteError(t *testing.T, w *httptest.ResponseRecorder, status int, message string) {
	t.Helper()
	if w.Code != status {
		t.Fatalf("status = %d, want %d: %s", w.Code, status, w.Body)
	}
	var result map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result) != 1 || result["error"] != message {
		t.Errorf("response = %v, want only error %q", result, message)
	}
}

// An unconfigured write is unexpected and fails the test.
type writerStub struct {
	updateMerchant  func(string, catalog.MerchantPatch) error
	updatePromoCode func(string, catalog.PromoCodePatch) error
	hideMerchant    func(string) error
	hidePromoCode   func(string) error
}

func (w writerStub) UpdateMerchant(_ context.Context, id string, patch catalog.MerchantPatch) error {
	return w.updateMerchant(id, patch)
}

func (w writerStub) UpdatePromoCode(_ context.Context, id string, patch catalog.PromoCodePatch) error {
	return w.updatePromoCode(id, patch)
}

func (w writerStub) HideMerchant(_ context.Context, id string) error {
	return w.hideMerchant(id)
}

func (w writerStub) HidePromoCode(_ context.Context, id string) error {
	return w.hidePromoCode(id)
}
