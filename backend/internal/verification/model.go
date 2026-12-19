package verification

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/lDizil/promocode-checker/backend/internal/farmclient"
)

const (
	MethodCartTest = "cart_test"
	MethodAPI      = "api"
	MethodManual   = "manual"

	StatusQueued       = "queued"
	StatusRunning      = "running"
	StatusApplied      = "applied"
	StatusRejected     = "rejected"
	StatusInconclusive = "inconclusive"

	DefaultRegion                 = "RU-MOW"
	DefaultCheckTimeout           = 90 * time.Second
	DefaultCacheTTL               = 6 * time.Hour
	DefaultPollBatch              = 25
	DefaultAbandonedUnattachedAge = 60 * time.Second
	MaxGuestActiveChecks          = int64(2)
	MaxDailyGuestChecks           = int64(15)
	MaxGlobalActiveChecks         = int64(100)
	DefaultActiveCheckRetryAfter  = 15 * time.Second
	DefaultRecheckFreshnessTTL    = 24 * time.Hour
	DefaultRecheckBatchSize       = 5
	DefaultRecheckMaxActiveGlobal = 20

	ActiveCheckLimitScopeGuest  = "guest"
	ActiveCheckLimitScopeDaily  = "guest_daily"
	ActiveCheckLimitScopeGlobal = "global"
)

var (
	ErrNotFound                 = errors.New("verification target not found")
	ErrInvalidInput             = errors.New("invalid verification input")
	ErrPersonalCodeForbidden    = errors.New("personal or one-time promo codes cannot be verified automatically")
	ErrMerchantArchived         = errors.New("merchant is archived")
	ErrMerchantNotConfigured    = errors.New("merchant is not configured for farm verification")
	ErrVerificationDisabled     = errors.New("verification is disabled")
	ErrFarmDisabled             = errors.New("checker farm is disabled")
	ErrAdapterUnavailable       = errors.New("checker farm adapter is unavailable")
	ErrCheckNotCancellable      = errors.New("check cannot be cancelled in its current state")
	ErrConflict                 = errors.New("verification check conflict")
	ErrActiveCheckLimitExceeded = errors.New("active check limit exceeded")
)

type ActiveCheckLimitError struct {
	Scope      string
	Limit      int64
	RetryAfter time.Duration
}

func (e *ActiveCheckLimitError) Error() string {
	return ErrActiveCheckLimitExceeded.Error()
}

func (e *ActiveCheckLimitError) Unwrap() error {
	return ErrActiveCheckLimitExceeded
}

type validationError string

func (e validationError) Error() string { return ErrInvalidInput.Error() + ": " + string(e) }

func (e validationError) Unwrap() error { return ErrInvalidInput }

func ValidationMessage(err error) string {
	if inputErr, ok := errors.AsType[validationError](err); ok {
		return string(inputErr)
	}
	return ""
}

type CapabilitiesView struct {
	Enabled   bool
	Merchants []farmclient.MerchantCapability
}

type StartOfferCheckInput struct {
	OfferID      uuid.UUID
	Platform     string
	CustomerType string
	Region       string
	Priority     string
	ForceRefresh bool
}

type CheckDiscount struct {
	Minor    *int64   `json:"minor,omitempty"`
	Currency *string  `json:"currency,omitempty"`
	Percent  *float64 `json:"percent,omitempty"`
}

type CheckOutcomeView struct {
	ID                 uuid.UUID
	OfferID            uuid.UUID
	MerchantSlug       string
	FarmJobID          *string
	Method             string
	Status             string
	Cached             bool
	Coalesced          bool
	Platform           string
	CustomerType       string
	Region             string
	Discount           *CheckDiscount
	RejectReason       *string
	RawReason          *string
	InconclusiveReason *string
	ConditionsNote     *string
	CreatedAt          time.Time
	StartedAt          *time.Time
	FinishedAt         *time.Time
}

type SyncBatchStats struct {
	Checked   int
	Synced    int
	Failed    int
	Abandoned int64
}

// OfferTarget holds the offer and merchant state needed to validate and build a farm check.
type OfferTarget struct {
	OfferID             uuid.UUID
	MerchantID          *uuid.UUID
	MerchantSlug        *string
	OfferType           string
	Code                *string
	Category            *string
	CustomerType        string
	Platform            string
	MinOrderMinor       *int64
	MinOrderCurrency    *string
	IncludeProducts     []string
	IsPersonal          bool
	IsOneTime           bool
	TermsUpdatedAt      time.Time
	MerchantArchivedAt  *time.Time
	VerificationEnabled bool
}

// CheckRecord represents a persisted promo_checks row in Core DB.
type CheckRecord struct {
	ID                    uuid.UUID
	PromoCodeID           uuid.UUID
	Method                string
	Status                string
	Result                json.RawMessage
	FarmJobID             *string
	IdempotencyKey        *string
	MerchantSlug          *string
	RequestedPlatform     *string
	RequestedCustomerType *string
	Region                *string
	Priority              string
	CreatedAt             time.Time
	StartedAt             *time.Time
	FinishedAt            *time.Time
	ExpiresAt             *time.Time
	UpdatedAt             time.Time
}

type ReserveCheckParams struct {
	OfferID        uuid.UUID
	MerchantSlug   string
	Platform       string
	CustomerType   string
	Region         string
	Priority       string
	ForceRefresh   bool
	CacheTTL       time.Duration
	Now            time.Time
	NewCheckID     uuid.UUID
	IdempotencyKey string
}

type ReserveCheckResult struct {
	Record    CheckRecord
	Cached    bool
	Coalesced bool
}

type FinalizeCheckParams struct {
	CheckID      uuid.UUID
	OfferID      uuid.UUID
	Status       string
	ResultJSON   json.RawMessage
	HistoryJSON  json.RawMessage
	HistoryTitle string
	HistoryDesc  *string
	StartedAt    *time.Time
	FinishedAt   time.Time
	ExpiresAt    *time.Time
	Now          time.Time
	IsDecisive   bool
}

type PublicMerchantInfo struct {
	ID                  uuid.UUID
	Name                string
	Slug                *string
	SiteURL             string
	LogoURL             *string
	VerificationEnabled bool
}

type PublicCheckMerchantView struct {
	ID                  uuid.UUID
	Name                string
	Slug                string
	SiteURL             string
	LogoURL             *string
	VerificationEnabled bool
	Available           bool
	Platforms           []string
	CustomerTypes       []string
	Regions             []string
}

type PublicCheckMerchantsView struct {
	Enabled bool
	Items   []PublicCheckMerchantView
}

type NewGuestSessionParams struct {
	TokenHash []byte
	Now       time.Time
	ExpiresAt time.Time
}

type StartPublicCheckInput struct {
	MerchantID        uuid.UUID
	Code              string
	Platform          string
	CustomerType      string
	Region            string
	GuestSessionID    *uuid.UUID
	NewGuestSession   *NewGuestSessionParams
	AuthorizeNewCheck func(ctx context.Context, needsFarmSubmit, needsNewGuest bool) error
}

type PublicCheckView struct {
	ID                    uuid.UUID
	MerchantID            uuid.UUID
	MerchantName          string
	Code                  string
	OfferID               *uuid.UUID
	IsInCatalog           bool
	Status                string
	Cached                bool
	Coalesced             bool
	Platform              string
	CustomerType          string
	Region                string
	Discount              *CheckDiscount
	RejectReason          *string
	RawReason             *string
	InconclusiveReason    *string
	ConditionsNote        *string
	CreatedAt             time.Time
	StartedAt             *time.Time
	FinishedAt            *time.Time
	CreatedGuestSessionID *uuid.UUID
}

type PublicCheckRecord struct {
	CheckRecord
	MerchantID   uuid.UUID
	MerchantName string
	Code         string
	IsInCatalog  bool
}

type ReservePublicCheckParams struct {
	MerchantID        uuid.UUID
	MerchantName      string
	MerchantSlug      string
	Code              string
	Platform          string
	CustomerType      string
	Region            string
	CacheTTL          time.Duration
	Now               time.Time
	NewCheckID        uuid.UUID
	IdempotencyKey    string
	MaxGuestActive    int64
	MaxGuestDaily     int64
	MaxGlobalActive   int64
	GuestSessionID    *uuid.UUID
	NewGuestSession   *NewGuestSessionParams
	AuthorizeNewCheck func(ctx context.Context, needsFarmSubmit, needsNewGuest bool) error
}

type ReservePublicCheckResult struct {
	Record                CheckRecord
	Target                OfferTarget
	MerchantID            uuid.UUID
	MerchantName          string
	Code                  string
	IsInCatalog           bool
	Cached                bool
	Coalesced             bool
	CreatedGuestSessionID *uuid.UUID
}

type RecheckOfferCandidate struct {
	OfferID      uuid.UUID
	MerchantSlug string
	Platform     string
	CustomerType string
}

type ListOffersDueForRecheckParams struct {
	WebSlugs    []string
	AppSlugs    []string
	StaleBefore time.Time
	Now         time.Time
	Limit       int
}

type Repository interface {
	GetOfferVerificationTarget(ctx context.Context, offerID uuid.UUID) (OfferTarget, error)
	ReserveOrReuseOfferCheck(ctx context.Context, params ReserveCheckParams) (ReserveCheckResult, error)
	AttachFarmJobID(ctx context.Context, checkID uuid.UUID, farmJobID string, now time.Time) (CheckRecord, error)
	MarkCheckSubmitFailed(ctx context.Context, checkID uuid.UUID, resultJSON json.RawMessage, now time.Time) (CheckRecord, error)
	GetCheck(ctx context.Context, checkID uuid.UUID) (CheckRecord, error)
	TouchCheckUpdatedAt(ctx context.Context, checkID uuid.UUID, now time.Time) error
	MarkCheckRunning(ctx context.Context, checkID uuid.UUID, startedAt, now time.Time) (CheckRecord, error)
	CancelQueuedCheck(ctx context.Context, checkID uuid.UUID, resultJSON json.RawMessage, now time.Time) (CheckRecord, error)
	FinalizeCheck(ctx context.Context, params FinalizeCheckParams) (CheckRecord, error)
	ListActiveFarmChecks(ctx context.Context, limit int) ([]CheckRecord, error)
	DrainAbandonedUnattachedChecks(ctx context.Context, abandonedBefore, now time.Time) (int64, error)
	ListPublicMerchantsBySlugs(ctx context.Context, slugs []string) ([]PublicMerchantInfo, error)
	GetPublicCheckMerchant(ctx context.Context, merchantID uuid.UUID) (PublicMerchantInfo, error)
	ReserveOrReusePublicCheck(ctx context.Context, params ReservePublicCheckParams) (ReservePublicCheckResult, error)
	GetPublicCheck(ctx context.Context, checkID uuid.UUID) (PublicCheckRecord, error)
	CountActiveChecksGlobal(ctx context.Context) (int64, error)
	ListOffersDueForRecheck(ctx context.Context, params ListOffersDueForRecheckParams) ([]RecheckOfferCandidate, error)
}

func isTerminalStatus(status string) bool {
	switch status {
	case StatusApplied, StatusRejected, StatusInconclusive:
		return true
	default:
		return false
	}
}

func isActiveStatus(status string) bool {
	return status == StatusQueued || status == StatusRunning
}
