package catalog

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	defaultLimit   = 20
	maxLimit       = 100
	maxOffset      = 10_000
	maxCategoryLen = 64
	maxQueryLen    = 100
)

var (
	ErrInvalidInput = errors.New("invalid catalog input")
	ErrNotFound     = errors.New("catalog resource not found")
	idPattern       = regexp.MustCompile(`^[[:xdigit:]]{8}-[[:xdigit:]]{4}-[[:xdigit:]]{4}-[[:xdigit:]]{4}-[[:xdigit:]]{12}$`)
)

type validationError string

func (e validationError) Error() string { return ErrInvalidInput.Error() + ": " + string(e) }

func (e validationError) Unwrap() error { return ErrInvalidInput }

func ValidationMessage(err error) string {
	var inputErr validationError
	if errors.As(err, &inputErr) {
		return string(inputErr)
	}
	return ""
}

type Repository interface {
	ListMerchants(ctx context.Context, page Page) ([]Merchant, error)
	GetMerchant(ctx context.Context, id string) (Merchant, error)
	ListPromoCodes(ctx context.Context, filter PromoFilter) ([]PromoCode, error)
	GetPromoCode(ctx context.Context, id string) (PromoCode, error)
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

func (s *Service) GetMerchant(ctx context.Context, id string) (Merchant, error) {
	if !idPattern.MatchString(id) {
		return Merchant{}, validationError("merchant ID must be a UUID")
	}
	return s.repo.GetMerchant(ctx, id)
}

func (s *Service) ListPromoCodes(ctx context.Context, filter PromoFilter) (PageResult[PromoCode], error) {
	page, err := normalizePage(filter.Page)
	if err != nil {
		return PageResult[PromoCode]{}, err
	}

	filter.Category = strings.TrimSpace(filter.Category)
	filter.Query = strings.TrimSpace(filter.Query)
	if filter.MerchantID != "" && !idPattern.MatchString(filter.MerchantID) {
		return PageResult[PromoCode]{}, validationError("merchant_id must be a UUID")
	}
	if !validTextFilter(filter.Category, maxCategoryLen) {
		return PageResult[PromoCode]{}, validationError(fmt.Sprintf("category must be valid UTF-8 with no NUL bytes and at most %d characters", maxCategoryLen))
	}
	if !validTextFilter(filter.Query, maxQueryLen) {
		return PageResult[PromoCode]{}, validationError(fmt.Sprintf("search must be valid UTF-8 with no NUL bytes and at most %d characters", maxQueryLen))
	}

	filter.Page = Page{Limit: page.Limit + 1, Offset: page.Offset}
	rows, err := s.repo.ListPromoCodes(ctx, filter)
	if err != nil {
		return PageResult[PromoCode]{}, err
	}
	return asPage(rows, page), nil
}

func (s *Service) GetPromoCode(ctx context.Context, id string) (PromoCode, error) {
	if !idPattern.MatchString(id) {
		return PromoCode{}, validationError("promo code ID must be a UUID")
	}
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
