package farmclient

import (
	"context"
	"errors"
	"fmt"
	"time"
)

const (
	PlatformWeb       = "web"
	PlatformMobileWeb = "mobile_web"
	PlatformApp       = "app"

	CustomerTypeAll      = "all"
	CustomerTypeNew      = "new"
	CustomerTypeExisting = "existing"

	PriorityUserRequest = "user_request"
	PriorityScheduled   = "scheduled"
	PriorityAdmin       = "admin"

	JobStatusQueued    = "queued"
	JobStatusRunning   = "running"
	JobStatusCompleted = "completed"
	JobStatusFailed    = "failed"
	JobStatusCancelled = "cancelled"

	OutcomeApplied      = "applied"
	OutcomeRejected     = "rejected"
	OutcomeInconclusive = "inconclusive"

	RejectReasonExpired           = "expired"
	RejectReasonMinOrder          = "min_order"
	RejectReasonProducts          = "products"
	RejectReasonNewCustomers      = "new_customers"
	RejectReasonNotStackable      = "not_stackable"
	RejectReasonSmallerDiscount   = "smaller_discount"
	RejectReasonRegionUnavailable = "region_unavailable"
	RejectReasonOther             = "other"

	InconclusiveReasonCaptcha          = "captcha"
	InconclusiveReasonSessionBanned    = "session_banned"
	InconclusiveReasonNeedsReauth      = "needs_reauth"
	InconclusiveReasonNoHealthySession = "no_healthy_session"
	InconclusiveReasonTimeout          = "timeout"
	InconclusiveReasonShopUnavailable  = "shop_unavailable"
	InconclusiveReasonCancelled        = "cancelled"
	InconclusiveReasonInternalError    = "internal_error"
)

var (
	ErrFarmDisabled        = errors.New("checker farm is disabled")
	ErrUnauthorized        = errors.New("checker farm unauthorized")
	ErrIdempotencyConflict = errors.New("checker farm idempotency conflict")
	ErrAdapterUnavailable  = errors.New("checker farm adapter unavailable")
	ErrInvalidRequest      = errors.New("checker farm invalid request")
	ErrNotFound            = errors.New("checker farm job not found")
	ErrUnavailable         = errors.New("checker farm unavailable")
)

// StatusError carries a non-success HTTP status from the Checker Farm API
// wrapped around one of the package sentinel errors.
type StatusError struct {
	Sentinel   error
	StatusCode int
	Message    string
}

func (e *StatusError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("%s (HTTP %d): %s", e.Sentinel.Error(), e.StatusCode, e.Message)
	}
	return fmt.Sprintf("%s (HTTP %d)", e.Sentinel.Error(), e.StatusCode)
}

func (e *StatusError) Unwrap() error {
	return e.Sentinel
}

type CapabilitiesResponse struct {
	GeneratedAt time.Time            `json:"generated_at"`
	Merchants   []MerchantCapability `json:"merchants"`
}

type MerchantCapability struct {
	MerchantSlug    string   `json:"merchant_slug"`
	DisplayName     string   `json:"display_name"`
	Platforms       []string `json:"platforms"`
	CustomerTypes   []string `json:"customer_types"`
	Regions         []string `json:"regions"`
	Available       bool     `json:"available"`
	CircuitState    string   `json:"circuit_state"`
	HealthySessions int      `json:"healthy_sessions"`
	OnlineSlots     int      `json:"online_slots"`
}

type BasketHint struct {
	MinOrderMinor *int64   `json:"min_order_minor,omitempty"`
	Currency      string   `json:"currency,omitempty"`
	Categories    []string `json:"categories,omitempty"`
}

type SubmitCheckRequest struct {
	IdempotencyKey string      `json:"idempotency_key"`
	MerchantSlug   string      `json:"merchant_slug"`
	Code           string      `json:"code"`
	Platform       string      `json:"platform"`
	CustomerType   string      `json:"customer_type"`
	Region         string      `json:"region"`
	BasketHint     *BasketHint `json:"basket_hint,omitempty"`
	Priority       string      `json:"priority"`
	TimeoutSec     int         `json:"timeout_sec"`
}

type SubmitCheckResponse struct {
	JobID     string    `json:"job_id"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

type CheckStatusResponse struct {
	JobID                 string     `json:"job_id"`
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

type CancelCheckResponse struct {
	JobID              string     `json:"job_id"`
	Status             string     `json:"status"`
	Outcome            *string    `json:"outcome"`
	InconclusiveReason *string    `json:"inconclusive_reason"`
	FinishedAt         *time.Time `json:"finished_at"`
}

type Client interface {
	Enabled() bool
	Capabilities(ctx context.Context) (CapabilitiesResponse, error)
	SubmitCheck(ctx context.Context, req SubmitCheckRequest) (SubmitCheckResponse, error)
	GetCheck(ctx context.Context, jobID string) (CheckStatusResponse, error)
	CancelCheck(ctx context.Context, jobID string) (CancelCheckResponse, error)
}
