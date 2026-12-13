package catalog

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	defaultLimit   = 20
	maxLimit       = 100
	maxOffset      = 10_000
	maxCategoryLen = 64
	maxQueryLen    = 100
)

var (
	ErrInvalidInput         = errors.New("invalid catalog input")
	ErrNotFound             = errors.New("catalog resource not found")
	ErrMerchantArchived     = errors.New("merchant is archived")
	ErrVerificationDisabled = errors.New("verification is disabled")
)

type validationError string

func (e validationError) Error() string { return ErrInvalidInput.Error() + ": " + string(e) }

func (e validationError) Unwrap() error { return ErrInvalidInput }

func ValidationMessage(err error) string {
	if inputErr, ok := errors.AsType[validationError](err); ok {
		return string(inputErr)
	}
	return ""
}

type Repository interface {
	ListMerchants(ctx context.Context, page Page) ([]Merchant, error)
	GetMerchant(ctx context.Context, id uuid.UUID) (Merchant, error)
	ListPromoCodes(ctx context.Context, filter PromoFilter) ([]PromoCode, error)
	GetPromoCode(ctx context.Context, id uuid.UUID) (PromoCode, error)
}

type Service struct {
	repo Repository
}

func New(repo Repository) *Service {
	return &Service{repo: repo}
}

func (s *Service) ListMerchants(ctx context.Context, page Page) (PageResult[Merchant], error) {
	page, err := normalizePage(page)
	if err != nil {
		return PageResult[Merchant]{}, err
	}

	rows, err := s.repo.ListMerchants(ctx, Page{Limit: page.Limit + 1, Offset: page.Offset})
	if err != nil {
		return PageResult[Merchant]{}, err
	}
	return asPage(rows, page), nil
}

func (s *Service) GetMerchant(ctx context.Context, id uuid.UUID) (Merchant, error) {
	return s.repo.GetMerchant(ctx, id)
}

func (s *Service) ListPromoCodes(ctx context.Context, filter PromoFilter) (PageResult[PromoCode], error) {
	page, err := normalizePage(filter.Page)
	if err != nil {
		return PageResult[PromoCode]{}, err
	}

	filter.Category = strings.TrimSpace(filter.Category)
	filter.Query = strings.TrimSpace(filter.Query)
	if !validTextFilter(filter.Category, maxCategoryLen) {
		return PageResult[PromoCode]{}, validationError(fmt.Sprintf("category must be valid UTF-8 with no NUL bytes and at most %d characters", maxCategoryLen))
	}
	if !validTextFilter(filter.Query, maxQueryLen) {
		return PageResult[PromoCode]{}, validationError(fmt.Sprintf("search must be valid UTF-8 with no NUL bytes and at most %d characters", maxQueryLen))
	}
	if validErr := validateOptionalCustomerType(filter.CustomerType); validErr != nil {
		return PageResult[PromoCode]{}, validErr
	}
	if filter.MinOrderMax != nil && *filter.MinOrderMax < 0 {
		return PageResult[PromoCode]{}, validationError("min_order_max must be nonnegative")
	}
	if validErr := validateOptionalSort(filter.Sort); validErr != nil {
		return PageResult[PromoCode]{}, validErr
	}

	filter.Page = Page{Limit: page.Limit + 1, Offset: page.Offset}
	rows, err := s.repo.ListPromoCodes(ctx, filter)
	if err != nil {
		return PageResult[PromoCode]{}, err
	}
	return asPage(rows, page), nil
}

func (s *Service) GetPromoCode(ctx context.Context, id uuid.UUID) (PromoCode, error) {
	return s.repo.GetPromoCode(ctx, id)
}

func normalizePage(page Page) (Page, error) {
	if page.Limit == 0 {
		page.Limit = defaultLimit
	}
	if page.Limit < 1 || page.Limit > maxLimit {
		return Page{}, validationError(fmt.Sprintf("limit must be between 1 and %d", maxLimit))
	}
	if page.Offset < 0 || page.Offset > maxOffset {
		return Page{}, validationError(fmt.Sprintf("offset must be between 0 and %d", maxOffset))
	}
	return page, nil
}

func validTextFilter(value string, maxLen int) bool {
	return utf8.ValidString(value) && strings.IndexByte(value, 0) < 0 && utf8.RuneCountInString(value) <= maxLen
}

func asPage[T any](items []T, page Page) PageResult[T] {
	hasMore := len(items) > page.Limit
	if hasMore {
		items = items[:page.Limit]
	}
	if items == nil {
		items = []T{}
	}
	return PageResult[T]{Items: items, Limit: page.Limit, Offset: page.Offset, HasMore: hasMore}
}
