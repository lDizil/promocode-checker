package farmclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

const (
	defaultRequestTimeout = 10 * time.Second
	maxResponseBodyBytes  = 1 << 20 // 1 MiB
	maxErrorMessageRunes  = 300
	maxJobIDLen           = 128
)

var safeJobIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

type Config struct {
	BaseURL      string
	ServiceToken string
	Timeout      time.Duration
	HTTPClient   *http.Client
}

type HTTPClient struct {
	baseURL      string
	serviceToken string
	client       *http.Client
}

var _ Client = (*HTTPClient)(nil)

// NewHTTPClient validates configuration and returns a Checker Farm Consumer REST API client.
func NewHTTPClient(cfg Config) (*HTTPClient, error) {
	baseURL, err := validateBaseURL(cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	token := strings.TrimSpace(cfg.ServiceToken)
	if token == "" || token != cfg.ServiceToken || strings.ContainsFunc(token, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}) {
		return nil, errors.New("checker farm service token must be a non-empty Bearer token without whitespace or control characters")
	}

	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultRequestTimeout
	}

	var httpClient *http.Client
	if cfg.HTTPClient == nil {
		httpClient = &http.Client{Timeout: timeout}
	} else {
		copied := *cfg.HTTPClient
		if copied.Timeout <= 0 {
			copied.Timeout = timeout
		}
		httpClient = &copied
	}
	// Never forward Bearer service tokens across HTTP redirects, even with a custom HTTPClient.
	httpClient.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}

	return &HTTPClient{
		baseURL:      baseURL,
		serviceToken: token,
		client:       httpClient,
	}, nil
}

func (c *HTTPClient) Enabled() bool {
	return c != nil
}

func (c *HTTPClient) Capabilities(ctx context.Context) (CapabilitiesResponse, error) {
	var resp CapabilitiesResponse
	if err := c.doJSON(ctx, http.MethodGet, "/internal/v1/capabilities", nil, []int{http.StatusOK}, &resp); err != nil {
		return CapabilitiesResponse{}, err
	}
	if resp.Merchants == nil {
		resp.Merchants = []MerchantCapability{}
	}
	for i := range resp.Merchants {
		if resp.Merchants[i].Platforms == nil {
			resp.Merchants[i].Platforms = []string{}
		}
		if resp.Merchants[i].CustomerTypes == nil {
			resp.Merchants[i].CustomerTypes = []string{}
		}
		if resp.Merchants[i].Regions == nil {
			resp.Merchants[i].Regions = []string{}
		}
	}
	return resp, nil
}

func (c *HTTPClient) SubmitCheck(ctx context.Context, req SubmitCheckRequest) (SubmitCheckResponse, error) {
	var resp SubmitCheckResponse
	if err := c.doJSON(ctx, http.MethodPost, "/internal/v1/checks", req, []int{http.StatusAccepted, http.StatusOK}, &resp); err != nil {
		return SubmitCheckResponse{}, err
	}
	if _, err := sanitizeJobID(resp.JobID); err != nil {
		return SubmitCheckResponse{}, fmt.Errorf("%w: checker farm response has invalid job_id", ErrUnavailable)
	}
	return resp, nil
}

func (c *HTTPClient) GetCheck(ctx context.Context, jobID string) (CheckStatusResponse, error) {
	escaped, err := sanitizeJobID(jobID)
	if err != nil {
		return CheckStatusResponse{}, err
	}
	var resp CheckStatusResponse
	if err := c.doJSON(ctx, http.MethodGet, "/internal/v1/checks/"+escaped, nil, []int{http.StatusOK}, &resp); err != nil {
		return CheckStatusResponse{}, err
	}
	if _, err := sanitizeJobID(resp.JobID); err != nil || strings.TrimSpace(resp.Status) == "" {
		return CheckStatusResponse{}, fmt.Errorf("%w: checker farm status response has invalid job_id or missing status", ErrUnavailable)
	}
	return resp, nil
}

func (c *HTTPClient) CancelCheck(ctx context.Context, jobID string) (CancelCheckResponse, error) {
	escaped, err := sanitizeJobID(jobID)
	if err != nil {
		return CancelCheckResponse{}, err
	}
	var resp CancelCheckResponse
	if err := c.doJSON(ctx, http.MethodPost, "/internal/v1/checks/"+escaped+"/cancel", nil, []int{http.StatusOK}, &resp); err != nil {
		return CancelCheckResponse{}, err
	}
	if _, err := sanitizeJobID(resp.JobID); err != nil {
		return CancelCheckResponse{}, fmt.Errorf("%w: checker farm cancel response has invalid job_id", ErrUnavailable)
	}
	return resp, nil
}

func (c *HTTPClient) doJSON(ctx context.Context, method, path string, reqBody any, okStatuses []int, out any) error {
	var bodyReader io.Reader
	if reqBody != nil {
		encoded, err := json.Marshal(reqBody)
		if err != nil {
			return fmt.Errorf("marshal checker farm request: %w", err)
		}
		bodyReader = bytes.NewReader(encoded)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bodyReader)
	if err != nil {
		return fmt.Errorf("create checker farm request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.serviceToken)
	req.Header.Set("Accept", "application/json")
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.client.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) && ctx.Err() != nil {
			return err
		}
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBodyBytes+1))
	if err != nil {
		return fmt.Errorf("%w: read response body: %w", ErrUnavailable, err)
	}
	if len(raw) > maxResponseBodyBytes {
		return fmt.Errorf("%w: response body exceeds %d bytes", ErrUnavailable, maxResponseBodyBytes)
	}

	if !slices.Contains(okStatuses, resp.StatusCode) {
		return mapStatusError(resp.StatusCode, raw)
	}

	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("%w: decode checker farm response: %w", ErrUnavailable, err)
		}
	}
	return nil
}

func validateBaseURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errors.New("checker farm base URL must be a valid HTTP(S) URL without credentials, query, or fragment")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", errors.New("checker farm base URL must use http or https scheme")
	}
	return strings.TrimRight(trimmed, "/"), nil
}

func sanitizeJobID(jobID string) (string, error) {
	if jobID == "" ||
		len(jobID) > maxJobIDLen ||
		jobID == "." ||
		jobID == ".." ||
		!safeJobIDPattern.MatchString(jobID) {
		return "", fmt.Errorf("%w: invalid farm job ID", ErrInvalidRequest)
	}
	return url.PathEscape(jobID), nil
}

func mapStatusError(code int, raw []byte) error {
	var payload struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(raw, &payload)
	msg := strings.TrimSpace(payload.Error)
	if msg == "" {
		msg = strings.TrimSpace(payload.Message)
	}
	runes := []rune(msg)
	if len(runes) > maxErrorMessageRunes {
		msg = string(runes[:maxErrorMessageRunes])
	}

	var sentinel error
	switch code {
	case http.StatusUnauthorized, http.StatusForbidden:
		sentinel = ErrUnauthorized
	case http.StatusConflict:
		sentinel = ErrIdempotencyConflict
	case http.StatusUnprocessableEntity:
		sentinel = ErrAdapterUnavailable
	case http.StatusBadRequest:
		sentinel = ErrInvalidRequest
	case http.StatusNotFound:
		sentinel = ErrNotFound
	default:
		sentinel = ErrUnavailable
	}
	return &StatusError{Sentinel: sentinel, StatusCode: code, Message: msg}
}
