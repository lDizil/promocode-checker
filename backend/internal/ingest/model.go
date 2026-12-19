package ingest

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

type AdapterKind string

const (
	AdapterTelegramChannel AdapterKind = "telegram_channel"
	AdapterOfficialPage    AdapterKind = "official_page"
)

type SourceKind string

const (
	SourceKindPartnerAPI     SourceKind = "partner_api"
	SourceKindOfficialPage   SourceKind = "official_page"
	SourceKindPartnerChannel SourceKind = "partner_channel"
	SourceKindUserSubmission SourceKind = "user_submission"
	SourceKindUserForward    SourceKind = "user_forward"
)

type QuarantineStatus string

const (
	QuarantinePending   QuarantineStatus = "pending"
	QuarantineCheckOnly QuarantineStatus = "check_only"
)

type CollectStatus string

const (
	CollectStatusOK        CollectStatus = "ok"
	CollectStatusUnchanged CollectStatus = "unchanged"
	CollectStatusBlocked   CollectStatus = "blocked"
	CollectStatusError     CollectStatus = "error"
)

type UpsertAction string

const (
	UpsertInserted         UpsertAction = "inserted"
	UpsertSeenUnchanged    UpsertAction = "seen_unchanged"
	UpsertTermsUpdated     UpsertAction = "terms_updated"
	UpsertSkippedQueueFull UpsertAction = "skipped_queue_full"
)

var (
	ErrUnsupportedAdapter = errors.New("unsupported ingest adapter")
	ErrInvalidOffer       = errors.New("invalid normalized offer")
	ErrBlockedSource      = errors.New("source blocked by anti-bot or access control")
)

const maxURLLen = 2048

type SourceDefaults struct {
	IsOfficial          bool
	DefaultMerchantName string
	MerchantAliases     []string
	DefaultCategory     string
	QuarantineStatus    QuarantineStatus
}

type SourceConfig struct {
	Key         string
	AdapterKind AdapterKind
	SourceKind  SourceKind
	DisplayName string
	URL         string
	Enabled     bool
	MaxPages    int
	MaxItems    int
	Defaults    SourceDefaults
}

type SourceState struct {
	ID             uuid.UUID
	AdapterKind    AdapterKind
	SourceKey      string
	LastChangeHash *string
	LastCursor     *string
	LastStatus     CollectStatus
	LastSeenAt     *time.Time
	TermsUpdatedAt *time.Time
}

type SourceStateUpdate struct {
	AdapterKind AdapterKind
	SourceKey   string
	SourceName  string
	SourceURL   string
	MerchantID  *uuid.UUID
	Status      CollectStatus
	ChangeHash  *string
	Cursor      *string
	RawExcerpt  *string
	ErrorText   *string
	SeenAt      time.Time
}

type SourceStateResult struct {
	SourceID     uuid.UUID
	TermsChanged bool
}

type MerchantRef struct {
	ID       uuid.UUID
	Name     string
	SiteURL  string
	Category *string
}

type RawItem struct {
	SourceAdapter AdapterKind
	SourceKind    SourceKind
	SourceKey     string
	SourceName    string
	ExternalID    string
	Cursor        string
	URL           string
	TargetURL     string
	Text          string
	CodeHints     []string
	Links         []string
	PublishedAt   *time.Time
	SeenAt        time.Time
	Defaults      SourceDefaults
}

type PageSnapshot struct {
	ContentHash      string
	Excerpt          string
	MaxCursor        string
	SnapshotComplete bool
}

type CollectResult struct {
	Source      SourceConfig
	Status      CollectStatus
	Items       []RawItem
	Snapshot    *PageSnapshot
	BlockReason string
}

type ExtractedBenefit struct {
	Kind     *string
	Value    *string
	Currency *string
}

type NormalizedOffer struct {
	SourceAdapter         AdapterKind
	SourceKind            SourceKind
	SourceKey             string
	SourceName            string
	ExternalID            string
	SourceURL             *string
	SourceSeenAt          time.Time
	RawExcerpt            *string
	ChangeHash            string
	MerchantID            *uuid.UUID
	SubmittedMerchantName *string
	OfferType             string
	Title                 *string
	DescriptionShort      *string
	Code                  string
	Category              *string
	Benefit               ExtractedBenefit
	ValidUntil            *time.Time
	CustomerType          string
	Platform              string
	MinOrderMinor         *int64
	MinOrderCurrency      *string
	TargetURL             *string
	IsPersonal            bool
	IsOneTime             bool
	PublicationStatus     QuarantineStatus
}

type UpsertOutcome struct {
	OfferID uuid.UUID
	Action  UpsertAction
}

type SourceSummary struct {
	SourceKey         string
	AdapterKind       AdapterKind
	Status            CollectStatus
	BlockReason       string
	ItemsCollected    int
	OffersInserted    int
	OffersUpdated     int
	OffersUnchanged   int
	OffersEnded       int
	FilteredPersonal  int
	SkippedNoCode     int
	SkippedNoMerchant int
	SkippedInvalid    int
	SkippedQueueFull  int
	PageTermsChanged  bool
	Err               error
}

type RunSummary struct {
	StartedAt         time.Time
	FinishedAt        time.Time
	SourcesTotal      int
	SourcesOK         int
	SourcesUnchanged  int
	SourcesBlocked    int
	SourcesFailed     int
	ItemsCollected    int
	OffersInserted    int
	OffersUpdated     int
	OffersUnchanged   int
	OffersEnded       int
	FilteredPersonal  int
	SkippedNoCode     int
	SkippedNoMerchant int
	SkippedInvalid    int
	SkippedQueueFull  int
	PageChanges       int
	Sources           []SourceSummary
}

type SourceAdapter interface {
	Kind() AdapterKind
	Collect(ctx context.Context, src SourceConfig, state SourceState) (CollectResult, error)
}

type Repository interface {
	ListMerchantsForIngest(ctx context.Context) ([]MerchantRef, error)
	GetSourceState(ctx context.Context, adapter AdapterKind, sourceKey string) (SourceState, bool, error)
	SaveSourceState(ctx context.Context, update SourceStateUpdate) (SourceStateResult, error)
	UpsertOffer(ctx context.Context, offer NormalizedOffer) (UpsertOutcome, error)
	EndMissingSnapshotOffers(ctx context.Context, adapter AdapterKind, sourceKey string, keepExternalIDs []string, seenAt time.Time) (int64, error)
}
