package ingest

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	defaultRequestTimeout = 15 * time.Second
	defaultMaxBodyBytes   = 4 << 20
	defaultUserAgent      = "Mozilla/5.0 (compatible; PromocodeCheckerIngest/1.0; +https://github.com/lDizil/promocode-checker)"
)

type FetchOptions struct {
	RequestTimeout time.Duration
	RequestDelay   time.Duration
	MaxBodyBytes   int64
	UserAgent      string
	Client         *http.Client
}

type FetchResponse struct {
	StatusCode  int
	FinalURL    string
	ContentType string
	Body        []byte
	Blocked     bool
	BlockReason string
}

type HTTPFetcher struct {
	client       *http.Client
	requestDelay time.Duration
	maxBodyBytes int64
	userAgent    string

	mu       sync.Mutex
	lastHost map[string]time.Time
}

func NewHTTPFetcher(opts FetchOptions) *HTTPFetcher {
	timeout := opts.RequestTimeout
	if timeout <= 0 {
		timeout = defaultRequestTimeout
	}
	maxBytes := opts.MaxBodyBytes
	if maxBytes <= 0 {
		maxBytes = defaultMaxBodyBytes
	}
	ua := strings.TrimSpace(opts.UserAgent)
	if ua == "" {
		ua = defaultUserAgent
	}
	client := opts.Client
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	return &HTTPFetcher{
		client:       client,
		requestDelay: opts.RequestDelay,
		maxBodyBytes: maxBytes,
		userAgent:    ua,
		lastHost:     make(map[string]time.Time),
	}
}

func (f *HTTPFetcher) Fetch(ctx context.Context, targetURL string) (FetchResponse, error) {
	parsed, err := ValidateHTTPURL(targetURL)
	if err != nil {
		return FetchResponse{}, err
	}
	if waitErr := f.waitForHostSlot(ctx, parsed.Hostname()); waitErr != nil {
		return FetchResponse{}, waitErr
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), http.NoBody)
	if err != nil {
		return FetchResponse{}, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("User-Agent", f.userAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,text/markdown,text/plain;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "ru-RU,ru;q=0.9,en-US;q=0.8,en;q=0.7")

	resp, err := f.client.Do(req)
	if err != nil {
		return FetchResponse{}, fmt.Errorf("fetch %s: %w", sanitizeURLForLog(parsed), err)
	}
	defer func() { _ = resp.Body.Close() }()

	finalURL := parsed.String()
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = sanitizeURLForLog(resp.Request.URL)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, f.maxBodyBytes+1))
	if err != nil {
		return FetchResponse{}, fmt.Errorf("read response %s: %w", finalURL, err)
	}
	if int64(len(body)) > f.maxBodyBytes {
		return FetchResponse{}, fmt.Errorf("response from %s exceeds %d bytes", finalURL, f.maxBodyBytes)
	}

	if reason := detectBlock(resp, body, finalURL); reason != "" {
		return FetchResponse{
			StatusCode:  resp.StatusCode,
			FinalURL:    finalURL,
			ContentType: resp.Header.Get("Content-Type"),
			Blocked:     true,
			BlockReason: reason,
		}, nil
	}

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return FetchResponse{}, fmt.Errorf("unexpected status %d from %s", resp.StatusCode, finalURL)
	}

	return FetchResponse{
		StatusCode:  resp.StatusCode,
		FinalURL:    finalURL,
		ContentType: resp.Header.Get("Content-Type"),
		Body:        body,
	}, nil
}

func (f *HTTPFetcher) waitForHostSlot(ctx context.Context, host string) error {
	if f.requestDelay <= 0 || host == "" {
		return nil
	}
	f.mu.Lock()
	prev, ok := f.lastHost[host]
	now := time.Now()
	var wait time.Duration
	if ok {
		if elapsed := now.Sub(prev); elapsed < f.requestDelay {
			wait = f.requestDelay - elapsed
		}
	}
	f.lastHost[host] = now.Add(wait)
	f.mu.Unlock()

	if wait <= 0 {
		return nil
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func detectBlock(resp *http.Response, body []byte, finalURL string) string {
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return "http_401"
	case http.StatusForbidden:
		return "http_403"
	case http.StatusTooManyRequests:
		return "http_429"
	case 498:
		return "http_498_antibot"
	}

	lowerURL := strings.ToLower(finalURL)
	if strings.Contains(lowerURL, "/exhkqyad") || strings.Contains(lowerURL, "__rr=1") {
		return "waf_redirect_challenge"
	}

	sampleLen := min(len(body), 8192)
	lowerBody := strings.ToLower(string(body[:sampleLen]))
	switch {
	case strings.Contains(lowerBody, "/exhkqyad"):
		return "servicepipe_js_challenge"
	case strings.Contains(lowerBody, "smartcaptcha.cloud.yandex"):
		return "yandex_smartcaptcha"
	case strings.Contains(lowerBody, "cf-challenge") || strings.Contains(lowerBody, "challenges.cloudflare.com/turnstile"):
		return "cloudflare_challenge"
	case resp.StatusCode == http.StatusServiceUnavailable && strings.Contains(lowerBody, "qrator"):
		return "qrator_challenge"
	case resp.StatusCode == http.StatusServiceUnavailable:
		return "http_503"
	default:
		return ""
	}
}

func sanitizeURLForLog(parsed *url.URL) string {
	if parsed == nil {
		return ""
	}
	clone := *parsed
	clone.User = nil
	return clone.String()
}
