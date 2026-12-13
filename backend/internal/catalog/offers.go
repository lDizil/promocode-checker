package catalog

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

type Offer struct {
	ID                  uuid.UUID
	Type                string
	MerchantID          uuid.UUID
	Merchant            OfferMerchant
	Title               string
	DescriptionShort    *string
	MechanicText        *string
	Code                *string
	Category            string
	CategorySlug        string
	Value               OfferValue
	Conditions          OfferConditions
	Availability        *OfferAvailability
	StartsAt            *time.Time
	ExpiresAt           *time.Time
	EndedAt             *time.Time
	ClockStart          *string
	AfterEnd            *string
	Gotchas             []string
	Audience            []string
	Source              *OfferSource
	ApplyURL            string
	TargetURL           string
	AdMarking           *AdMarking
	Verification        OfferVerification
	VerificationEnabled bool
	Lifecycle           string
	ChangedNote         *string
	History             []OfferHistoryItem
}

type OfferMerchant struct {
	ID      uuid.UUID
	Slug    string
	Name    string
	SiteURL string
	LogoURL *string
}

type OfferValue struct {
	Kind         string
	Amount       float64
	Value        *string
	Currency     *string
	DurationDays *int32
	Label        *string
}

type OfferConditions struct {
	CustomerType      string
	Platform          string
	MinOrder          *float64
	MinOrderMinor     *int64
	MinOrderCurrency  *string
	CategoriesInclude []string
	CategoriesExclude []string
	StackableWith     []string
	RegionAllow       []string
	RegionDeny        []string
	Requirements      []string
}

type OfferAvailability struct {
	Status string
	Reason *string
}

type OfferSource struct {
	Kind   string
	Name   *string
	URL    *string
	SeenAt *time.Time
}

type AdMarking struct {
	Advertiser string
	INN        string
	ERID       string
}

type FailReasonStat struct {
	Reason string
	Count  int
}

type OfferVerification struct {
	LastCheckedAt *time.Time
	Method        *string
	Score         *int32
	Success7d     int32
	Fail7d        int32
	FailReasons   []FailReasonStat
	CheckStatus   *string
	CheckContext  *CheckContext
}

type OfferHistoryItem struct {
	ID          uuid.UUID
	Date        time.Time
	EventType   string
	Title       string
	Description *string
	State       string
	OldValues   json.RawMessage
	NewValues   json.RawMessage
}

type MerchantFAQItem struct {
	Question string
	Answer   string
}

type MerchantSummary struct {
	ID                  uuid.UUID
	Slug                string
	Name                string
	SiteURL             string
	LogoURL             *string
	Category            string
	CategorySlug        string
	OfferCount          int64
	Featured            bool
	VerificationEnabled bool
}

type MerchantProfile struct {
	MerchantSummary
	Description       *string
	UpdatedAt         *time.Time
	HowToApply        []string
	FAQ               []MerchantFAQItem
	LastWorkingCodeAt *time.Time
}

type MerchantFilter struct {
	Page     Page
	Category string
	Featured *bool
	Query    string
}

type OfferFilter struct {
	Page              Page
	MerchantID        *uuid.UUID
	OfferTypes        []string
	Kind              string
	Category          string
	CustomerType      string
	MinOrderMax       *int64
	AvailableInRF     *bool
	NoCard            bool
	NoForeignCard     bool
	NoKYC             bool
	NoPhone           bool
	Forever           bool
	ReliableOnly      bool
	Audiences         []string
	Lifecycles        []string
	IncludeEnded      bool
	Query             string
	MatchedCategories []string
	Sort              string
}

type OfferPageResult struct {
	Items   []Offer
	Total   int64
	Limit   int
	Offset  int
	HasMore bool
}

type MerchantOffersResult struct {
	Merchant MerchantProfile
	Items    []Offer
	Total    int64
	Limit    int
	Offset   int
	HasMore  bool
}

type RecentOffersResult struct {
	VerifiedToday  int64
	MerchantsCount int64
	JustNow        []Offer
	EarlierToday   []Offer
}

type SearchResult struct {
	Query          string
	Merchants      []MerchantSummary
	Offers         []Offer
	MerchantsTotal int64
	OffersTotal    int64
	Limit          int
	Offset         int
	HasMore        bool
}

type SearchSuggestItem struct {
	Kind         string
	ID           string
	Title        string
	Subtitle     *string
	MerchantID   *uuid.UUID
	Slug         *string
	LogoURL      *string
	CategorySlug *string
	OfferCount   *int64
}

type DidYouMean struct {
	MerchantID uuid.UUID
	Name       string
	Slug       string
}

type SearchSuggestResult struct {
	Items      []SearchSuggestItem
	DidYouMean *DidYouMean
}

type OfferValuePatch struct {
	Kind         string
	Value        Change[*string]
	Currency     Change[*string]
	DurationDays Change[*int32]
	Label        Change[*string]
}

type OfferConditionsPatch struct {
	CustomerType     string
	Platform         string
	MinOrderMinor    Change[*int64]
	MinOrderCurrency Change[*string]
	IncludeProducts  []string
	ExcludeProducts  []string
	StackableWith    Change[[]string]
	RegionAllow      []string
	RegionDeny       []string
	Requirements     []string
}

type OfferAvailabilityPatch struct {
	Status string
	Reason Change[*string]
}

type OfferSourcePatch struct {
	Kind   string
	Name   Change[*string]
	URL    Change[*string]
	SeenAt Change[*time.Time]
}

type OfferPatch struct {
	Title              Change[*string]
	DescriptionShort   Change[*string]
	MechanicText       Change[*string]
	Value              *OfferValuePatch
	Conditions         *OfferConditionsPatch
	Availability       Change[*OfferAvailabilityPatch]
	StartsAt           Change[*time.Time]
	ExpiresAt          Change[*time.Time]
	EndedAt            Change[*time.Time]
	ClockStart         Change[*string]
	AfterEnd           Change[*string]
	Gotchas            Change[[]string]
	Audience           Change[[]string]
	TargetURL          Change[*string]
	Source             Change[*OfferSourcePatch]
	AdMarking          Change[*AdMarking]
	Lifecycle          *string
	ChangedNote        Change[*string]
	ChangeHash         Change[*string]
	HistoryTitle       *string
	HistoryDescription Change[*string]
}
