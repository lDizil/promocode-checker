package farmclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testFarmToken = "synthetic-farm-service-token-0123456789abcdef"

func TestDisabledClient(t *testing.T) {
	c := NewDisabledClient()
	assert.False(t, c.Enabled())

	caps, err := c.Capabilities(t.Context())
	require.NoError(t, err)
	assert.Empty(t, caps.Merchants)
	assert.NotNil(t, caps.Merchants)

	_, err = c.SubmitCheck(t.Context(), SubmitCheckRequest{})
	require.ErrorIs(t, err, ErrFarmDisabled)

	_, err = c.GetCheck(t.Context(), "job-1")
	require.ErrorIs(t, err, ErrFarmDisabled)

	_, err = c.CancelCheck(t.Context(), "job-1")
	require.ErrorIs(t, err, ErrFarmDisabled)
}

func TestNewHTTPClientValidation(t *testing.T) {
	for _, tc := range []struct {
		name string
		cfg  Config
	}{
		{name: "empty URL", cfg: Config{BaseURL: "", ServiceToken: testFarmToken}},
		{name: "non-http scheme", cfg: Config{BaseURL: "ftp://farm.local", ServiceToken: testFarmToken}},
		{name: "URL with userinfo", cfg: Config{BaseURL: "http://userinfo@farm.local", ServiceToken: testFarmToken}},
		{name: "URL with query", cfg: Config{BaseURL: "http://farm.local?a=1", ServiceToken: testFarmToken}},
		{name: "empty token", cfg: Config{BaseURL: "http://127.0.0.1:8090", ServiceToken: ""}},
		{name: "token with space", cfg: Config{BaseURL: "http://127.0.0.1:8090", ServiceToken: "bad token"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewHTTPClient(tc.cfg)
			require.Error(t, err)
		})
	}
}

func TestHTTPClientContractAndErrorMapping(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testFarmToken {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"invalid token"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/internal/v1/capabilities":
			_ = json.NewEncoder(w).Encode(CapabilitiesResponse{
				GeneratedAt: now,
				Merchants: []MerchantCapability{
					{
						MerchantSlug:    "yandex-lavka",
						DisplayName:     "Яндекс Лавка",
						Platforms:       []string{"web", "mobile_web"},
						CustomerTypes:   []string{"new", "existing"},
						Regions:         []string{"RU-MOW"},
						Available:       true,
						CircuitState:    "closed",
						HealthySessions: 2,
						OnlineSlots:     1,
					},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/internal/v1/checks":
			var req SubmitCheckRequest
			if decErr := json.NewDecoder(r.Body).Decode(&req); decErr != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			switch req.Code {
			case "CONFLICT":
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"error":"idempotency conflict"}`))
			case "NOADAPTER":
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = w.Write([]byte(`{"error":"adapter unavailable"}`))
			case "BADREQ":
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"invalid platform"}`))
			case "BOOM":
				w.WriteHeader(http.StatusBadGateway)
				_, _ = w.Write([]byte(`{"error":"upstream failed"}`))
			default:
				assert.Equal(t, "yandex-lavka", req.MerchantSlug)
				assert.Equal(t, "admin", req.Priority)
				assert.Equal(t, 90, req.TimeoutSec)
				w.WriteHeader(http.StatusAccepted)
				_ = json.NewEncoder(w).Encode(SubmitCheckResponse{
					JobID:     "job-123",
					Status:    JobStatusQueued,
					CreatedAt: now,
				})
			}
		case r.Method == http.MethodGet && r.URL.Path == "/internal/v1/checks/job-123":
			outcome := OutcomeApplied
			minor := int64(30000)
			cur := "RUB"
			note := "Корзина 1 650 ₽"
			started := now.Add(2 * time.Second)
			finished := now.Add(15 * time.Second)
			_ = json.NewEncoder(w).Encode(CheckStatusResponse{
				JobID:                 "job-123",
				IdempotencyKey:        "check-abc",
				MerchantSlug:          "yandex-lavka",
				Platform:              PlatformWeb,
				CustomerType:          CustomerTypeNew,
				Region:                "RU-MOW",
				Status:                JobStatusCompleted,
				Outcome:               &outcome,
				DiscountMinor:         &minor,
				Currency:              &cur,
				AppliedConditionsNote: &note,
				CreatedAt:             now,
				StartedAt:             &started,
				FinishedAt:            &finished,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/internal/v1/checks/missing":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not found"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/internal/v1/checks/job-123/cancel":
			outcome := OutcomeInconclusive
			reason := InconclusiveReasonCancelled
			finished := now.Add(3 * time.Second)
			_ = json.NewEncoder(w).Encode(CancelCheckResponse{
				JobID:              "job-123",
				Status:             JobStatusCancelled,
				Outcome:            &outcome,
				InconclusiveReason: &reason,
				FinishedAt:         &finished,
			})
		case r.URL.Path == "/internal/v1/checks/huge":
			_, _ = w.Write([]byte(`{"job_id":"` + strings.Repeat("a", maxResponseBodyBytes+10) + `"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client, err := NewHTTPClient(Config{
		BaseURL:      srv.URL + "/",
		ServiceToken: testFarmToken,
		Timeout:      5 * time.Second,
	})
	require.NoError(t, err)
	assert.True(t, client.Enabled())

	// 1. Capabilities
	caps, err := client.Capabilities(t.Context())
	require.NoError(t, err)
	require.Len(t, caps.Merchants, 1)
	assert.Equal(t, "yandex-lavka", caps.Merchants[0].MerchantSlug)
	assert.Equal(t, 2, caps.Merchants[0].HealthySessions)

	// 2. SubmitCheck success
	minOrder := int64(150000)
	submitted, err := client.SubmitCheck(t.Context(), SubmitCheckRequest{
		IdempotencyKey: "check-abc",
		MerchantSlug:   "yandex-lavka",
		Code:           "LAVKA300",
		Platform:       PlatformWeb,
		CustomerType:   CustomerTypeNew,
		Region:         "RU-MOW",
		BasketHint:     &BasketHint{MinOrderMinor: &minOrder, Currency: "RUB", Categories: []string{"products"}},
		Priority:       PriorityAdmin,
		TimeoutSec:     90,
	})
	require.NoError(t, err)
	assert.Equal(t, "job-123", submitted.JobID)
	assert.Equal(t, JobStatusQueued, submitted.Status)

	// 3. SubmitCheck error mappings
	for _, tc := range []struct {
		code string
		want error
	}{
		{code: "CONFLICT", want: ErrIdempotencyConflict},
		{code: "NOADAPTER", want: ErrAdapterUnavailable},
		{code: "BADREQ", want: ErrInvalidRequest},
		{code: "BOOM", want: ErrUnavailable},
	} {
		_, subErr := client.SubmitCheck(t.Context(), SubmitCheckRequest{
			IdempotencyKey: "k-" + tc.code,
			MerchantSlug:   "yandex-lavka",
			Code:           tc.code,
		})
		require.ErrorIs(t, subErr, tc.want)
	}

	// 4. GetCheck success, 404, invalid jobID, oversized body
	status, err := client.GetCheck(t.Context(), "job-123")
	require.NoError(t, err)
	assert.Equal(t, JobStatusCompleted, status.Status)
	require.NotNil(t, status.Outcome)
	assert.Equal(t, OutcomeApplied, *status.Outcome)
	require.NotNil(t, status.DiscountMinor)
	assert.Equal(t, int64(30000), *status.DiscountMinor)

	_, err = client.GetCheck(t.Context(), "missing")
	require.ErrorIs(t, err, ErrNotFound)

	_, err = client.GetCheck(t.Context(), "../evil")
	require.ErrorIs(t, err, ErrInvalidRequest)

	_, err = client.GetCheck(t.Context(), "huge")
	require.ErrorIs(t, err, ErrUnavailable)

	// 5. CancelCheck success
	cancelled, err := client.CancelCheck(t.Context(), "job-123")
	require.NoError(t, err)
	assert.Equal(t, JobStatusCancelled, cancelled.Status)
	require.NotNil(t, cancelled.InconclusiveReason)
	assert.Equal(t, InconclusiveReasonCancelled, *cancelled.InconclusiveReason)

	// 6. Unauthorized token -> ErrUnauthorized
	badClient, err := NewHTTPClient(Config{BaseURL: srv.URL, ServiceToken: "wrong-token-0123456789012345678901234"})
	require.NoError(t, err)
	_, err = badClient.Capabilities(t.Context())
	require.ErrorIs(t, err, ErrUnauthorized)
}

func TestHTTPClientDoesNotFollowRedirects(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://other.example/steal", http.StatusFound)
	}))
	defer srv.Close()

	client, err := NewHTTPClient(Config{BaseURL: srv.URL, ServiceToken: testFarmToken})
	require.NoError(t, err)

	_, err = client.Capabilities(t.Context())
	require.ErrorIs(t, err, ErrUnavailable)

	// Custom HTTPClient must also never follow redirects and must not be mutated in place.
	customCalled := false
	customHTTP := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			customCalled = true
			return nil
		},
	}
	clientWithCustom, err := NewHTTPClient(Config{
		BaseURL:      srv.URL,
		ServiceToken: testFarmToken,
		HTTPClient:   customHTTP,
	})
	require.NoError(t, err)

	_, err = clientWithCustom.Capabilities(t.Context())
	require.ErrorIs(t, err, ErrUnavailable)
	assert.False(t, customCalled, "custom CheckRedirect must be overridden to prevent Bearer token leakage")
	require.NotNil(t, customHTTP.CheckRedirect)
}

func TestHTTPClientSanitizeJobIDAndSubmitValidation(t *testing.T) {
	for _, bad := range []string{"", ".", "..", "../x", "a/b", `a\b`, " job", "job\n", "job?x=1", strings.Repeat("a", maxJobIDLen+1)} {
		_, err := sanitizeJobID(bad)
		require.ErrorIs(t, err, ErrInvalidRequest, "expected bad jobID %q to fail", bad)
	}
	escaped, err := sanitizeJobID("job_123.abc-456")
	require.NoError(t, err)
	assert.Equal(t, "job_123.abc-456", escaped)

	// Farm returning path-traversal job_id from SubmitCheck must be rejected as ErrUnavailable.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"job_id":"../evil","status":"queued","created_at":"2026-12-19T12:00:00Z"}`))
	}))
	defer srv.Close()

	client, err := NewHTTPClient(Config{BaseURL: srv.URL, ServiceToken: testFarmToken})
	require.NoError(t, err)
	_, err = client.SubmitCheck(t.Context(), SubmitCheckRequest{
		IdempotencyKey: "k-bad-resp",
		MerchantSlug:   "yandex-lavka",
		Code:           "TEST",
	})
	require.ErrorIs(t, err, ErrUnavailable)
}

func TestHTTPClientTimeoutMapsToUnavailable(t *testing.T) {
	unblock := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-unblock
		w.WriteHeader(http.StatusOK)
	}))
	defer func() {
		close(unblock)
		srv.Close()
	}()

	client, err := NewHTTPClient(Config{
		BaseURL:      srv.URL,
		ServiceToken: testFarmToken,
		Timeout:      40 * time.Millisecond,
	})
	require.NoError(t, err)

	_, err = client.Capabilities(t.Context())
	require.ErrorIs(t, err, ErrUnavailable)
	require.ErrorIs(t, err, context.DeadlineExceeded)
}
