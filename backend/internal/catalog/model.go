package catalog

import "time"

type Merchant struct {
	ID          string
	Name        string
	SiteURL     string
	Description *string
}

type PromoCode struct {
	ID           string
	MerchantID   string
	Code         string
	Category     string
	Benefit      Benefit
	Conditions   Conditions
	ValidFrom    *time.Time
	ValidUntil   *time.Time
	ApplyURL     string
	SourceURL    *string
	Verification *Check
}

type Benefit struct {
	Kind     string
	Value    *string
	Currency *string
}

type Conditions struct {
	CustomerType     string
	Platform         string
	MinOrderMinor    *int64
	MinOrderCurrency *string
	IncludeProducts  []string
	ExcludeProducts  []string
}

type Check struct {
	Method     string
	Status     string
	ReasonCode *string
	FinishedAt time.Time
	Context    CheckContext
}

type CheckContext struct {
	CustomerType *string
	Platform     *string
}

type Page struct {
	Limit  int
	Offset int
}

type PromoFilter struct {
	Page       Page
	MerchantID string
	Category   string
	Query      string
}

type PageResult[T any] struct {
	Items   []T
	Limit   int
	Offset  int
	HasMore bool
}
