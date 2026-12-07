package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHealthDoesNotCheckReadiness(t *testing.T) {
	h := New(func(context.Context) error {
		t.Fatal("liveness must not call readiness")
		return nil
	}, nil)
	got := getStatus(t, h, "/health", http.StatusOK)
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

			h := New(checkReady, slog.New(slog.NewTextHandler(&logs, nil)))
			got := getStatus(t, h, "/ready?q=sensitive-query", tt.code)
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

func getStatus(t *testing.T, h http.Handler, target string, wantCode int) map[string]string {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, target, nil))
	if w.Code != wantCode {
		t.Fatalf("status = %d, want %d: %s", w.Code, wantCode, w.Body)
	}
	contentType := w.Header().Get("Content-Type")
	if mediaType, _, err := mime.ParseMediaType(contentType); err != nil || mediaType != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", contentType)
	}
	if cache := w.Header().Get("Cache-Control"); cache != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", cache)
	}

	var result map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	return result
}
