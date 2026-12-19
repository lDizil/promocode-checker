package catalog

import (
	"time"

	"github.com/google/uuid"
)

const VerificationUnavailableMessage = "Проверка временно недоступна"

type VisibilityStatus string

const (
	VisibilityVisible  VisibilityStatus = "visible"
	VisibilityHidden   VisibilityStatus = "hidden"
	VisibilityArchived VisibilityStatus = "archived"
)

type Merchant struct {
	ID                  uuid.UUID
	Name                string
	SiteURL             string
	Description         *string
	VerificationEnabled bool
}

type PromoCode struct {
	ID                  uuid.UUID
	MerchantID          uuid.UUID
	Code                string
	Category            string
	Benefit             Benefit
	Conditions          Conditions
	ValidFrom           *time.Time
	ValidUntil          *time.Time
	ApplyURL            string
	SourceURL           *string
	Verification        *Check
	VerificationEnabled bool
}

type PromoCheckJob struct {
	ID          uuid.UUID
	PromoCodeID uuid.UUID
	Method      string
	Status      string
	CreatedAt   time.Time
}

type AdminMerchant struct {
	ID                           uuid.UUID
	Slug                         *string
	Name                         string
	SiteURL                      string
	Description                  *string
	VisibilityStatus             VisibilityStatus
	Visible                      bool
	EffectiveVisible             bool
	VerificationEnabled          bool
	EffectiveVerificationEnabled bool
	ArchivedAt                   *time.Time
	PromoCodeCount               int64
	PromoCheckCount              int64
}

type AdminMerchantFilter struct {
	Page                Page
	Status              VisibilityStatus
	VerificationEnabled *bool
	Query               string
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
	Page         Page
	MerchantID   *uuid.UUID
	Category     string
	Query        string
	CustomerType string
	MinOrderMax  *int64
	Sort         string
}

type PageResult[T any] struct {
	Items   []T
	Limit   int
	Offset  int
	HasMore bool
}
