package catalog

import (
	"time"

	"github.com/google/uuid"
)

type Merchant struct {
	ID          uuid.UUID
	Name        string
	SiteURL     string
	Description *string
}

type PromoCode struct {
	ID           uuid.UUID
	MerchantID   uuid.UUID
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
	MerchantID *uuid.UUID
	Category   string
	Query      string
}

type PageResult[T any] struct {
	Items   []T
	Limit   int
	Offset  int
	HasMore bool
}
