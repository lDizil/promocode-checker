package domain

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

const (
	PlatformWeb       = "web"
	PlatformMobileWeb = "mobile_web"
	PlatformApp       = "app"

	NodeTypeWeb     = "web"
	NodeTypeAndroid = "android"

	NodeStatusOnline   = "online"
	NodeStatusDraining = "draining"
	NodeStatusOffline  = "offline"

	SlotStatusIdle    = "idle"
	SlotStatusBusy    = "busy"
	SlotStatusOffline = "offline"

	RotationActive   = "active"
	RotationDraining = "draining"
	RotationDisabled = "disabled"

	ProxySchemeHTTP   = "http"
	ProxySchemeHTTPS  = "https"
	ProxySchemeSOCKS5 = "socks5"

	ProxyHealthHealthy  = "healthy"
	ProxyHealthDegraded = "degraded"
	ProxyHealthDisabled = "disabled"

	CircuitClosed   = "closed"
	CircuitOpen     = "open"
	CircuitHalfOpen = "half_open"

	CustomerTypeAll      = "all"
	CustomerTypeNew      = "new"
	CustomerTypeExisting = "existing"

	SessionStatusReady       = "ready"
	SessionStatusBusy        = "busy"
	SessionStatusCooldown    = "cooldown"
	SessionStatusNeedsReauth = "needs_reauth"
	SessionStatusBanned      = "banned"
	SessionStatusDisabled    = "disabled"

	PriorityAdmin       = "admin"
	PriorityUserRequest = "user_request"
	PriorityScheduled   = "scheduled"

	JobStatusQueued    = "queued"
	JobStatusRunning   = "running"
	JobStatusCompleted = "completed"
	JobStatusFailed    = "failed"
	JobStatusCancelled = "cancelled"

	OutcomeApplied      = "applied"
	OutcomeRejected     = "rejected"
	OutcomeInconclusive = "inconclusive"

	SessionHealthOK          = "ok"
	SessionHealthCaptcha     = "captcha"
	SessionHealthNeedsReauth = "needs_reauth"
	SessionHealthBanned      = "banned"

	InconclusiveCaptcha          = "captcha"
	InconclusiveSessionBanned    = "session_banned"
	InconclusiveNeedsReauth      = "needs_reauth"
	InconclusiveNoHealthySession = "no_healthy_session"
	InconclusiveTimeout          = "timeout"
	InconclusiveShopUnavailable  = "shop_unavailable"
	InconclusiveCancelled        = "cancelled"
	InconclusiveInternalError    = "internal_error"

	ArtifactScreenshot = "screenshot"
	ArtifactHTML       = "html"
	ArtifactUIDump     = "ui_dump"
	ArtifactLog        = "log"

	DefaultRegion     = "RU-MOW"
	DefaultTimeoutSec = 90
	MinTimeoutSec     = 15
	MaxTimeoutSec     = 300

	MaxArtifactsPerJob = 5
	MaxArtifactBytes   = 5 * 1024 * 1024
)

func IsValidPlatform(v string) bool {
	return v == PlatformWeb || v == PlatformMobileWeb || v == PlatformApp
}

func IsValidNodeType(v string) bool {
	return v == NodeTypeWeb || v == NodeTypeAndroid
}

func IsValidSlotStatus(v string) bool {
	return v == SlotStatusIdle || v == SlotStatusBusy || v == SlotStatusOffline
}

func IsValidRotationStatus(v string) bool {
	return v == RotationActive || v == RotationDraining || v == RotationDisabled
}

func IsValidProxyScheme(v string) bool {
	return v == ProxySchemeHTTP || v == ProxySchemeHTTPS || v == ProxySchemeSOCKS5
}

func IsValidProxyHealth(v string) bool {
	return v == ProxyHealthHealthy || v == ProxyHealthDegraded || v == ProxyHealthDisabled
}

func IsValidCustomerType(v string) bool {
	return v == CustomerTypeAll || v == CustomerTypeNew || v == CustomerTypeExisting
}

func IsValidSessionStatus(v string) bool {
	switch v {
	case SessionStatusReady, SessionStatusBusy, SessionStatusCooldown,
		SessionStatusNeedsReauth, SessionStatusBanned, SessionStatusDisabled:
		return true
	default:
		return false
	}
}

func IsValidAdminSessionStatus(v string) bool {
	switch v {
	case SessionStatusReady, SessionStatusCooldown,
		SessionStatusNeedsReauth, SessionStatusBanned, SessionStatusDisabled:
		return true
	default:
		return false
	}
}

func IsValidPriority(v string) bool {
	return v == PriorityAdmin || v == PriorityUserRequest || v == PriorityScheduled
}

func IsValidJobStatus(v string) bool {
	switch v {
	case JobStatusQueued, JobStatusRunning, JobStatusCompleted, JobStatusFailed, JobStatusCancelled:
		return true
	default:
		return false
	}
}

func IsValidOutcome(v string) bool {
	return v == OutcomeApplied || v == OutcomeRejected || v == OutcomeInconclusive
}

func IsValidRejectReason(v string) bool {
	switch v {
	case "expired", "min_order", "products", "new_customers",
		"not_stackable", "smaller_discount", "region_unavailable", "other":
		return true
	default:
		return false
	}
}

func IsValidInconclusiveReason(v string) bool {
	switch v {
	case InconclusiveCaptcha, InconclusiveSessionBanned, InconclusiveNeedsReauth,
		InconclusiveNoHealthySession, InconclusiveTimeout, InconclusiveShopUnavailable,
		InconclusiveCancelled, InconclusiveInternalError:
		return true
	default:
		return false
	}
}

func IsValidSessionHealth(v string) bool {
	switch v {
	case SessionHealthOK, SessionHealthCaptcha, SessionHealthNeedsReauth, SessionHealthBanned:
		return true
	default:
		return false
	}
}

func IsValidArtifactKind(v string) bool {
	switch v {
	case ArtifactScreenshot, ArtifactHTML, ArtifactUIDump, ArtifactLog:
		return true
	default:
		return false
	}
}

func IsCircuitTrippingReason(reason string) bool {
	switch reason {
	case InconclusiveCaptcha, InconclusiveShopUnavailable, InconclusiveTimeout, InconclusiveInternalError:
		return true
	default:
		return false
	}
}

// EffectiveCircuitState resolves an open circuit whose cooldown window has elapsed to half_open.
func EffectiveCircuitState(state string, openUntil *time.Time, now time.Time) (effectiveState string, blocked bool) {
	if state != CircuitOpen {
		return state, false
	}
	if openUntil != nil && !openUntil.After(now) {
		return CircuitHalfOpen, false
	}
	return CircuitOpen, true
}

type Node struct {
	ID              uuid.UUID       `json:"id"`
	Name            string          `json:"name"`
	NodeType        string          `json:"node_type"`
	Status          string          `json:"status"`
	Version         string          `json:"version"`
	Metadata        json.RawMessage `json:"metadata"`
	LastHeartbeatAt time.Time       `json:"last_heartbeat_at"`
	CreatedAt       time.Time       `json:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
	Devices         []Device        `json:"devices"`
	DeviceCount     int             `json:"device_count"`
	ActiveDevices   int             `json:"active_devices"`
	BusyDevices     int             `json:"busy_devices"`
}

type Device struct {
	ID              uuid.UUID `json:"id"`
	NodeID          uuid.UUID `json:"node_id"`
	ExternalID      string    `json:"external_id"`
	Platform        string    `json:"platform"`
	IsPhysical      bool      `json:"is_physical"`
	OSVersion       string    `json:"os_version"`
	InstalledApps   []string  `json:"installed_apps"`
	SlotStatus      string    `json:"slot_status"`
	RotationStatus  string    `json:"rotation_status"`
	BatteryPct      *int32    `json:"battery_pct"`
	TempC           *float32  `json:"temp_c"`
	LastHeartbeatAt time.Time `json:"last_heartbeat_at"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type Proxy struct {
	ID            uuid.UUID  `json:"id"`
	Label         string     `json:"label"`
	Scheme        string     `json:"scheme"`
	Endpoint      string     `json:"endpoint"`
	HasAuth       bool       `json:"has_auth"`
	Region        string     `json:"region"`
	HealthStatus  string     `json:"health_status"`
	FailCount     int        `json:"fail_count"`
	CooldownUntil *time.Time `json:"cooldown_until"`
	LastCheckedAt *time.Time `json:"last_checked_at"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

// EncodeProxyAuth serializes proxy credentials as a compact JSON pair solely for encryption at rest.
func EncodeProxyAuth(username, secret string) ([]byte, error) {
	return json.Marshal([2]string{username, secret})
}

// DecodeProxyAuth deserializes proxy credentials decrypted from storage.
func DecodeProxyAuth(raw []byte) (username, secret string, err error) {
	var pair [2]string
	err = json.Unmarshal(raw, &pair)
	if err != nil {
		return "", "", err
	}
	return pair[0], pair[1], nil
}

type Adapter struct {
	MerchantSlug            string          `json:"merchant_slug"`
	DisplayName             string          `json:"display_name"`
	Platforms               []string        `json:"platforms"`
	Enabled                 bool            `json:"enabled"`
	MaxRPS                  float64         `json:"max_rps"`
	CooldownSec             int             `json:"cooldown_sec"`
	CircuitFailureThreshold int             `json:"circuit_failure_threshold"`
	CircuitState            string          `json:"circuit_state"`
	CircuitFailures         int             `json:"circuit_failures"`
	CircuitOpenUntil        *time.Time      `json:"circuit_open_until"`
	LastDispatchAt          *time.Time      `json:"last_dispatch_at"`
	ConfigJSON              json.RawMessage `json:"config_json"`
	UpdatedAt               time.Time       `json:"updated_at"`
}

type Session struct {
	ID            uuid.UUID  `json:"id"`
	MerchantSlug  string     `json:"merchant_slug"`
	Platform      string     `json:"platform"`
	CustomerType  string     `json:"customer_type"`
	Region        string     `json:"region"`
	AccountLabel  string     `json:"account_label"`
	HasAuthState  bool       `json:"has_auth_state"`
	ProxyID       *uuid.UUID `json:"proxy_id"`
	Status        string     `json:"status"`
	CooldownUntil *time.Time `json:"cooldown_until"`
	LastUsedAt    *time.Time `json:"last_used_at"`
	FailStreak    int        `json:"fail_streak"`
	Notes         string     `json:"notes"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

type FarmJob struct {
	ID                    uuid.UUID       `json:"job_id"`
	IdempotencyKey        string          `json:"idempotency_key"`
	MerchantSlug          string          `json:"merchant_slug"`
	Code                  string          `json:"code"`
	Platform              string          `json:"platform"`
	CustomerType          string          `json:"customer_type"`
	Region                string          `json:"region"`
	BasketHint            json.RawMessage `json:"basket_hint"`
	Priority              string          `json:"priority"`
	TimeoutSec            int             `json:"timeout_sec"`
	Status                string          `json:"status"`
	Outcome               *string         `json:"outcome"`
	DiscountMinor         *int64          `json:"discount_minor"`
	Currency              *string         `json:"currency"`
	DiscountPercent       *float64        `json:"discount_percent"`
	AppliedConditionsNote *string         `json:"applied_conditions_note"`
	RejectReason          *string         `json:"reject_reason"`
	RawReason             *string         `json:"raw_reason"`
	InconclusiveReason    *string         `json:"inconclusive_reason"`
	AssignedNodeID        *uuid.UUID      `json:"assigned_node_id"`
	AssignedDeviceID      *uuid.UUID      `json:"assigned_device_id"`
	AssignedSessionID     *uuid.UUID      `json:"assigned_session_id"`
	LeaseExpiresAt        *time.Time      `json:"lease_expires_at"`
	Attempts              int             `json:"attempts"`
	MaxAttempts           int             `json:"max_attempts"`
	CreatedAt             time.Time       `json:"created_at"`
	StartedAt             *time.Time      `json:"started_at"`
	FinishedAt            *time.Time      `json:"finished_at"`
	UpdatedAt             time.Time       `json:"updated_at"`
}

type ArtifactMeta struct {
	ID          uuid.UUID       `json:"id"`
	JobID       uuid.UUID       `json:"job_id"`
	Kind        string          `json:"kind"`
	ContentType string          `json:"content_type"`
	SizeBytes   int             `json:"size_bytes"`
	Meta        json.RawMessage `json:"meta"`
	CreatedAt   time.Time       `json:"created_at"`
}

type Artifact struct {
	ArtifactMeta
	Data []byte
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

type Capabilities struct {
	GeneratedAt time.Time            `json:"generated_at"`
	Merchants   []MerchantCapability `json:"merchants"`
}

type CreateCheckInput struct {
	IdempotencyKey string
	MerchantSlug   string
	Code           string
	Platform       string
	CustomerType   string
	Region         string
	BasketHint     json.RawMessage
	Priority       string
	TimeoutSec     int
}

type DeviceFilter struct {
	NodeID         *uuid.UUID
	Platform       string
	RotationStatus string
	SlotStatus     string
}

type SessionFilter struct {
	MerchantSlug string
	Platform     string
	Status       string
}

type CreateSessionInput struct {
	MerchantSlug       string
	Platform           string
	CustomerType       string
	Region             string
	AccountLabel       string
	AuthStateEncrypted []byte
	ProxyID            *uuid.UUID
	Status             string
	Notes              string
}

type UpdateSessionInput struct {
	Status             *string
	ResetCooldown      bool
	CooldownUntilSet   bool
	CooldownUntil      *time.Time
	ProxyIDSet         bool
	ProxyID            *uuid.UUID
	Notes              *string
	AuthStateEncrypted []byte
}

type CreateProxyInput struct {
	Label         string
	Scheme        string
	Endpoint      string
	AuthEncrypted []byte
	Region        string
	HealthStatus  string
}

type UpdateProxyInput struct {
	Scheme           *string
	Endpoint         *string
	ClearAuth        bool
	AuthEncrypted    []byte
	Region           *string
	HealthStatus     *string
	ResetCooldown    bool
	CooldownUntilSet bool
	CooldownUntil    *time.Time
}

type UpsertAdapterInput struct {
	MerchantSlug            string
	DisplayName             *string
	Platforms               []string
	Enabled                 *bool
	MaxRPS                  *float64
	CooldownSec             *int
	CircuitFailureThreshold *int
	ConfigJSON              json.RawMessage
}

type JobFilter struct {
	MerchantSlug string
	Status       string
	Outcome      string
	Limit        int
	Offset       int
}

type JobPage struct {
	Items  []FarmJob `json:"items"`
	Total  int       `json:"total"`
	Limit  int       `json:"limit"`
	Offset int       `json:"offset"`
}

type JobDebug struct {
	FarmJob
	Artifacts []ArtifactMeta `json:"artifacts"`
}

type RegisterNodeInput struct {
	Name     string
	NodeType string
	Version  string
	Metadata json.RawMessage
	Devices  []RegisterDeviceInput
}

type RegisterDeviceInput struct {
	ExternalID    string
	Platform      string
	IsPhysical    bool
	OSVersion     string
	InstalledApps []string
}

type RegisterNodeResult struct {
	Node    Node
	Devices []Device
}

type HeartbeatDeviceInput struct {
	ExternalID string
	SlotStatus string
	BatteryPct *int32
	TempC      *float32
}

type HeartbeatResult struct {
	NodeStatus string
	Devices    []Device
}

type JobLease struct {
	JobID            uuid.UUID
	MerchantSlug     string
	Code             string
	Platform         string
	CustomerType     string
	Region           string
	BasketHintJSON   string
	TimeoutSec       int32
	SessionID        uuid.UUID
	AuthStateJSON    string
	ProxyURL         string
	DeviceExternalID string
	LeaseExpiresAt   time.Time
}

type ArtifactUpload struct {
	Kind        string
	ContentType string
	Data        []byte
	MetaJSON    json.RawMessage
}

type ReportResultInput struct {
	NodeID                uuid.UUID
	JobID                 uuid.UUID
	Outcome               string
	DiscountMinor         *int64
	Currency              *string
	DiscountPercent       *float64
	AppliedConditionsNote *string
	RejectReason          *string
	RawReason             *string
	InconclusiveReason    *string
	SessionHealth         string
	Artifacts             []ArtifactUpload
}

type MaintenanceSummary struct {
	RequeuedJobs     int
	TimedOutJobs     int
	ReleasedSessions int
	OfflinedNodes    int
}
