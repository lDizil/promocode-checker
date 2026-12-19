package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/lDizil/promocode-checker/farm/internal/domain"
)

const maxBasketHintBytes = 16 * 1024

type createCheckRequest struct {
	IdempotencyKey string          `json:"idempotency_key"`
	MerchantSlug   string          `json:"merchant_slug"`
	Code           string          `json:"code"`
	Platform       string          `json:"platform"`
	CustomerType   string          `json:"customer_type"`
	Region         string          `json:"region"`
	BasketHint     json.RawMessage `json:"basket_hint"`
	Priority       string          `json:"priority"`
	TimeoutSec     int             `json:"timeout_sec"`
}

type createCheckResponse struct {
	JobID     uuid.UUID `json:"job_id"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

type consumerCheckResponse struct {
	JobID                 uuid.UUID  `json:"job_id"`
	IdempotencyKey        string     `json:"idempotency_key"`
	MerchantSlug          string     `json:"merchant_slug"`
	Platform              string     `json:"platform"`
	CustomerType          string     `json:"customer_type"`
	Region                string     `json:"region"`
	Status                string     `json:"status"`
	Outcome               *string    `json:"outcome"`
	DiscountMinor         *int64     `json:"discount_minor"`
	Currency              *string    `json:"currency"`
	DiscountPercent       *float64   `json:"discount_percent"`
	AppliedConditionsNote *string    `json:"applied_conditions_note"`
	RejectReason          *string    `json:"reject_reason"`
	RawReason             *string    `json:"raw_reason"`
	InconclusiveReason    *string    `json:"inconclusive_reason"`
	CreatedAt             time.Time  `json:"created_at"`
	StartedAt             *time.Time `json:"started_at"`
	FinishedAt            *time.Time `json:"finished_at"`
}

type cancelCheckResponse struct {
	JobID              uuid.UUID  `json:"job_id"`
	Status             string     `json:"status"`
	Outcome            *string    `json:"outcome"`
	InconclusiveReason *string    `json:"inconclusive_reason"`
	FinishedAt         *time.Time `json:"finished_at"`
}

func (s *Server) handleCapabilities(w http.ResponseWriter, r *http.Request) {
	caps, err := s.store.GetCapabilities(r.Context())
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, caps)
}

func (s *Server) handleCreateCheck(w http.ResponseWriter, r *http.Request) {
	var req createCheckRequest
	if err := decodeJSONBody(w, r, defaultBodyLimitBytes, &req); err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	input, err := validateCreateCheck(req)
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}

	job, err := s.store.CreateCheck(r.Context(), input)
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, createCheckResponse{
		JobID:     job.ID,
		Status:    job.Status,
		CreatedAt: job.CreatedAt.UTC(),
	})
}

func (s *Server) handleGetCheck(w http.ResponseWriter, r *http.Request) {
	jobID, err := parseUUIDParam(r.PathValue("job_id"), "job_id")
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	job, err := s.store.GetCheck(r.Context(), jobID)
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toConsumerCheckResponse(job))
}

func (s *Server) handleCancelCheck(w http.ResponseWriter, r *http.Request) {
	jobID, err := parseUUIDParam(r.PathValue("job_id"), "job_id")
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	job, err := s.store.CancelCheck(r.Context(), jobID)
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, cancelCheckResponse{
		JobID:              job.ID,
		Status:             job.Status,
		Outcome:            job.Outcome,
		InconclusiveReason: job.InconclusiveReason,
		FinishedAt:         utcPtr(job.FinishedAt),
	})
}

func validateCreateCheck(req createCheckRequest) (domain.CreateCheckInput, error) {
	idempotencyKey, err := requireBoundedString(req.IdempotencyKey, "idempotency_key", 200)
	if err != nil {
		return domain.CreateCheckInput{}, err
	}
	merchantSlug, err := requireBoundedString(req.MerchantSlug, "merchant_slug", 100)
	if err != nil {
		return domain.CreateCheckInput{}, err
	}
	code, err := requireBoundedString(req.Code, "code", 128)
	if err != nil {
		return domain.CreateCheckInput{}, err
	}

	platform, err := defaultEnum(req.Platform, domain.PlatformWeb, domain.IsValidPlatform, "platform must be one of web, mobile_web, app")
	if err != nil {
		return domain.CreateCheckInput{}, err
	}
	customerType, err := defaultEnum(req.CustomerType, domain.CustomerTypeAll, domain.IsValidCustomerType, "customer_type must be one of all, new, existing")
	if err != nil {
		return domain.CreateCheckInput{}, err
	}
	priority, err := defaultEnum(req.Priority, domain.PriorityUserRequest, domain.IsValidPriority, "priority must be one of admin, user_request, scheduled")
	if err != nil {
		return domain.CreateCheckInput{}, err
	}

	region := strings.TrimSpace(req.Region)
	if region == "" {
		region = domain.DefaultRegion
	}
	if len(region) > 64 {
		return domain.CreateCheckInput{}, domain.InvalidInput("region must be at most 64 characters")
	}

	timeoutSec := req.TimeoutSec
	if timeoutSec == 0 {
		timeoutSec = domain.DefaultTimeoutSec
	}
	if timeoutSec < domain.MinTimeoutSec || timeoutSec > domain.MaxTimeoutSec {
		return domain.CreateCheckInput{}, domain.InvalidInput("timeout_sec must be between %d and %d", domain.MinTimeoutSec, domain.MaxTimeoutSec)
	}

	basketHint, err := normalizeBasketHint(req.BasketHint)
	if err != nil {
		return domain.CreateCheckInput{}, err
	}

	return domain.CreateCheckInput{
		IdempotencyKey: idempotencyKey,
		MerchantSlug:   merchantSlug,
		Code:           code,
		Platform:       platform,
		CustomerType:   customerType,
		Region:         region,
		BasketHint:     basketHint,
		Priority:       priority,
		TimeoutSec:     timeoutSec,
	}, nil
}

func requireBoundedString(raw, name string, maxLen int) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" || len(v) > maxLen {
		return "", domain.InvalidInput("%s is required and must be at most %d characters", name, maxLen)
	}
	return v, nil
}

func defaultEnum(raw, fallback string, valid func(string) bool, errMsg string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		v = fallback
	}
	if !valid(v) {
		return "", domain.InvalidInput("%s", errMsg)
	}
	return v, nil
}

func normalizeBasketHint(raw json.RawMessage) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	if len(trimmed) > maxBasketHintBytes {
		return nil, domain.InvalidInput("basket_hint exceeds maximum allowed size")
	}
	if trimmed[0] != '{' || !json.Valid(trimmed) {
		return nil, domain.InvalidInput("basket_hint must be a JSON object")
	}
	return trimmed, nil
}

func toConsumerCheckResponse(job domain.FarmJob) consumerCheckResponse {
	return consumerCheckResponse{
		JobID:                 job.ID,
		IdempotencyKey:        job.IdempotencyKey,
		MerchantSlug:          job.MerchantSlug,
		Platform:              job.Platform,
		CustomerType:          job.CustomerType,
		Region:                job.Region,
		Status:                job.Status,
		Outcome:               job.Outcome,
		DiscountMinor:         job.DiscountMinor,
		Currency:              job.Currency,
		DiscountPercent:       job.DiscountPercent,
		AppliedConditionsNote: job.AppliedConditionsNote,
		RejectReason:          job.RejectReason,
		RawReason:             job.RawReason,
		InconclusiveReason:    job.InconclusiveReason,
		CreatedAt:             job.CreatedAt.UTC(),
		StartedAt:             utcPtr(job.StartedAt),
		FinishedAt:            utcPtr(job.FinishedAt),
	}
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}
