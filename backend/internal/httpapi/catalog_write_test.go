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
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lDizil/promocode-checker/backend/internal/auth"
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
				{http.MethodPatch, "/api/v1/merchants/" + merchantID.String(), `{"name":"Example Shop"}`},
				{http.MethodDelete, "/api/v1/merchants/" + merchantID.String(), ""},
				{http.MethodPatch, "/api/v1/promocodes/" + promoID.String(), `{"target_url":null}`},
				{http.MethodDelete, "/api/v1/promocodes/" + promoID.String(), ""},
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

func TestCatalogWritesRoleMatrix(t *testing.T) {
	var logs bytes.Buffer
	h, tokens := newJWTTestHandler(t, writerStub{
		updateMerchant:  func(uuid.UUID, catalog.MerchantPatch) error { return nil },
		updatePromoCode: func(uuid.UUID, catalog.PromoCodePatch) error { return nil },
		hideMerchant:    func(uuid.UUID) error { return nil },
		hidePromoCode:   func(uuid.UUID) error { return nil },
	}, adminMerchantsStub{}, slog.New(slog.NewTextHandler(&logs, nil)))

	for _, request := range []struct {
		name   string
		method string
		target string
		body   string
	}{
		{"editor patch merchant", http.MethodPatch, "/api/v1/merchants/" + merchantID.String(), `{"name":"Updated"}`},
		{"editor patch promo", http.MethodPatch, "/api/v1/promocodes/" + promoID.String(), `{"target_url":null}`},
	} {
		t.Run(request.name, func(t *testing.T) {
			w := performCatalogWrite(t, h, request.method, request.target, "Bearer "+tokens.editor, request.body)
			assertCatalogWriteNoContent(t, w)
		})
	}

	for _, request := range []struct {
		name   string
		target string
	}{
		{"editor delete merchant forbidden", "/api/v1/merchants/" + merchantID.String()},
		{"editor delete promo forbidden", "/api/v1/promocodes/" + promoID.String()},
	} {
		t.Run(request.name, func(t *testing.T) {
			w := performCatalogWrite(t, h, http.MethodDelete, request.target, "Bearer "+tokens.editor, "")
			assertCatalogWriteError(t, w, http.StatusForbidden, "forbidden")
			if got := w.Header().Get("WWW-Authenticate"); got != "" {
				t.Errorf("WWW-Authenticate = %q, want empty", got)
			}
		})
	}
	if logs.Len() != 0 {
		t.Errorf("forbidden failures should not log request data: %s", &logs)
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
	authenticator, err := auth.NewAuthenticator(auth.Config{StaticAdminToken: testAdminToken})
	if err != nil {
		t.Fatal(err)
	}
	h, err := New(Dependencies{
		Catalog:        service,
		Writer:         writerStub{},
		AdminMerchants: adminMerchantsStub{},
		Auth:           authenticator,
		CheckReady:     func(context.Context) error { return nil },
	})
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
		updateMerchant: func(id uuid.UUID, patch catalog.MerchantPatch) error {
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
		w := performCatalogWrite(t, h, http.MethodPatch, "/api/v1/merchants/"+merchantID.String(), "bearer "+testAdminToken, body)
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
		updatePromoCode: func(id uuid.UUID, patch catalog.PromoCodePatch) error {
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
		w := performCatalogWrite(t, h, http.MethodPatch, "/api/v1/promocodes/"+promoID.String(), "Bearer "+testAdminToken, body)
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
		hideMerchant: func(id uuid.UUID) error {
			calls = append(calls, "merchant:"+id.String())
			return nil
		},
		hidePromoCode: func(id uuid.UUID) error {
			calls = append(calls, "promo:"+id.String())
			return nil
		},
	}, testAdminToken, nil)

	for _, target := range []string{"/api/v1/merchants/" + merchantID.String(), "/api/v1/promocodes/" + promoID.String()} {
		w := performCatalogWrite(t, h, http.MethodDelete, target, "Bearer "+testAdminToken, "")
		assertCatalogWriteNoContent(t, w)
	}
	if want := []string{"merchant:" + merchantID.String(), "promo:" + promoID.String()}; !reflect.DeepEqual(calls, want) {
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
		{"missing", "/api/v1/merchants/" + merchantID.String(), ""},
		{"empty object", "/api/v1/merchants/" + merchantID.String(), `{}`},
		{"null name", "/api/v1/merchants/" + merchantID.String(), `{"name":null}`},
		{"merchant id", "/api/v1/merchants/" + merchantID.String(), `{"name":"Shop","id":"sensitive-input"}`},
		{"promo code", "/api/v1/promocodes/" + promoID.String(), `{"code":"sensitive-input"}`},
		{"response field", "/api/v1/promocodes/" + promoID.String(), `{"apply_url":"https://example.test"}`},
		{"nested unknown field", "/api/v1/promocodes/" + promoID.String(), `{"benefit":{"kind":"percent","extra":"sensitive-input"}}`},
		{"invalid date", "/api/v1/promocodes/" + promoID.String(), `{"valid_from":"sensitive-input"}`},
		{"trailing JSON", "/api/v1/merchants/" + merchantID.String(), `{"name":"Shop"} {"description":"sensitive-input"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := performCatalogWrite(t, h, http.MethodPatch, tt.target, "Bearer "+testAdminToken, tt.body)
			assertCatalogWriteError(t, w, http.StatusBadRequest, "invalid request body")
		})
	}
}

func TestCatalogPatchTransportErrors(t *testing.T) {
	var writes int
	h := newWriteHandler(t, writerStub{updateMerchant: func(uuid.UUID, catalog.MerchantPatch) error {
		writes++
		return nil
	}}, testAdminToken, nil)
	const body = `{"name":"Shop"}`
	exact := body + strings.Repeat(" ", (64<<10)-len(body))
	for _, tt := range []struct {
		name, body, contentType, authorization string
		streaming                              bool
		status                                 int
		message                                string
	}{
		{"at limit", exact, "application/json; charset=utf-8", "Bearer " + testAdminToken, false, http.StatusNoContent, ""},
		{"over limit", exact + " ", "application/json", "Bearer " + testAdminToken, false, http.StatusRequestEntityTooLarge, "request body exceeds 64 KiB"},
		{"over limit without length", exact + " ", "application/json", "Bearer " + testAdminToken, true, http.StatusRequestEntityTooLarge, "request body exceeds 64 KiB"},
		{"unsupported media", body, "text/sensitive-input", "Bearer " + testAdminToken, false, http.StatusUnsupportedMediaType, "request body must use application/json"},
		{"missing media with body", body, "", "Bearer " + testAdminToken, false, http.StatusUnsupportedMediaType, "request body must use application/json"},
		{"auth first for missing media", body, "", "", false, http.StatusUnauthorized, "unauthorized"},
		{"auth first", exact + " ", "text/sensitive-input", "", false, http.StatusUnauthorized, "unauthorized"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPatch, "/api/v1/merchants/"+merchantID.String(), strings.NewReader(tt.body))
			if tt.streaming {
				req.ContentLength = -1
			}
			if tt.status == http.StatusUnauthorized {
				req.Body = io.NopCloser(unreadRequestBody{t})
			}
			req.Header.Set("Content-Type", tt.contentType)
			req.Header.Set("Authorization", tt.authorization)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if tt.status == http.StatusNoContent {
				assertCatalogWriteNoContent(t, w)
				return
			}
			assertCatalogWriteError(t, w, tt.status, tt.message)
			wantChallenge := ""
			if tt.status == http.StatusUnauthorized {
				wantChallenge = "Bearer"
			}
			if got := w.Header().Get("WWW-Authenticate"); got != wantChallenge {
				t.Errorf("WWW-Authenticate = %q, want %q", got, wantChallenge)
			}
			if got := w.Header().Get("Cache-Control"); got != "no-store" {
				t.Errorf("Cache-Control = %q, want no-store", got)
			}
		})
	}
	if writes != 1 {
		t.Errorf("writes = %d, want only one valid request", writes)
	}
}

type unreadRequestBody struct{ t *testing.T }

func (b unreadRequestBody) Read([]byte) (int, error) {
	b.t.Error("request body read before auth")
	return 0, io.EOF
}

func TestCatalogPatchSchemaConstraints(t *testing.T) {
	h := newWriteHandler(t, writerStub{}, testAdminToken, nil)
	for _, tt := range []struct{ name, path, body, field string }{
		{"merchant name too long", "/merchants/" + merchantID.String(), `{"name":"` + strings.Repeat("я", 201) + `"}`, "name"},
		{"benefit kind", "/promocodes/" + promoID.String(), `{"benefit":{"kind":"sensitive-input"}}`, "benefit.kind"},
		{"decimal syntax", "/promocodes/" + promoID.String(), `{"benefit":{"kind":"percent","value":"1e1"}}`, "benefit.value"},
		{"currency pattern", "/promocodes/" + promoID.String(), `{"benefit":{"kind":"fixed","value":"10","currency":"rub"}}`, "benefit.currency"},
		{"missing required condition", "/promocodes/" + promoID.String(), `{"conditions":{"platform":"web"}}`, "conditions.customer_type"},
		{"conditions enum", "/promocodes/" + promoID.String(), `{"conditions":{"customer_type":"unknown","platform":"sensitive-input"}}`, "conditions.platform"},
		{"product count", "/promocodes/" + promoID.String(), `{"conditions":{"customer_type":"all","platform":"both","include_products":[` + strings.Repeat(`"phone",`, 100) + `"case"]}}`, "conditions.include_products"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := performCatalogWrite(t, h, http.MethodPatch, "/api/v1"+tt.path, "Bearer "+testAdminToken, tt.body)
			assertCatalogWriteError(t, w, http.StatusBadRequest, "invalid request body: "+tt.field)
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
		{fmt.Errorf("sensitive-input: %w", catalog.ErrMerchantArchived), http.StatusConflict, "merchant is archived"},
		{errors.New("sensitive-storage-failure"), http.StatusInternalServerError, "internal server error"},
	} {
		t.Run(tt.message, func(t *testing.T) {
			var logs bytes.Buffer
			h := newWriteHandler(t, writerStub{hideMerchant: func(uuid.UUID) error {
				return tt.err
			}}, testAdminToken, slog.New(slog.NewTextHandler(&logs, nil)))
			w := performCatalogWrite(t, h, http.MethodDelete, "/api/v1/merchants/"+merchantID.String(), "Bearer "+testAdminToken, "")
			assertCatalogWriteError(t, w, tt.status, tt.message)
			if strings.Contains(logs.String(), "sensitive-") || strings.Contains(logs.String(), testAdminToken) || strings.Contains(logs.String(), merchantID.String()) {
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
	authenticator, err := auth.NewAuthenticator(auth.Config{StaticAdminToken: token})
	if err != nil {
		t.Fatal(err)
	}
	h, err := New(Dependencies{
		Writer:         writer,
		AdminMerchants: adminMerchantsStub{},
		Auth:           authenticator,
		Logger:         logger,
	})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func performCatalogWrite(t *testing.T, h http.Handler, method, target, authorization, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, target, strings.NewReader(body))
	if method == http.MethodPatch || method == http.MethodPut {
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
	updateMerchant  func(uuid.UUID, catalog.MerchantPatch) error
	updatePromoCode func(uuid.UUID, catalog.PromoCodePatch) error
	hideMerchant    func(uuid.UUID) error
	hidePromoCode   func(uuid.UUID) error
}

func (w writerStub) UpdateMerchant(_ context.Context, id uuid.UUID, patch catalog.MerchantPatch) error {
	return w.updateMerchant(id, patch)
}

func (w writerStub) UpdatePromoCode(_ context.Context, id uuid.UUID, patch catalog.PromoCodePatch) error {
	return w.updatePromoCode(id, patch)
}

func (w writerStub) HideMerchant(_ context.Context, id uuid.UUID) error {
	return w.hideMerchant(id)
}

func (w writerStub) HidePromoCode(_ context.Context, id uuid.UUID) error {
	return w.hidePromoCode(id)
}
