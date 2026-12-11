package catalog

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

type AdminMerchantRepository interface {
	ListAdminMerchants(ctx context.Context, filter AdminMerchantFilter) ([]AdminMerchant, error)
	GetAdminMerchant(ctx context.Context, id uuid.UUID) (AdminMerchant, error)
	SetMerchantVisibility(ctx context.Context, id uuid.UUID, visible bool) (AdminMerchant, error)
	SetMerchantVerification(ctx context.Context, id uuid.UUID, enabled bool) (AdminMerchant, error)
	ArchiveMerchant(ctx context.Context, id uuid.UUID) (AdminMerchant, error)
}

type AdminService struct {
	repo AdminMerchantRepository
}

func NewAdminService(repo AdminMerchantRepository) *AdminService {
	return &AdminService{repo: repo}
}

func (s *AdminService) ListMerchants(ctx context.Context, filter AdminMerchantFilter) (PageResult[AdminMerchant], error) {
	page, err := normalizePage(filter.Page)
	if err != nil {
		return PageResult[AdminMerchant]{}, err
	}

	switch filter.Status {
	case "", VisibilityVisible, VisibilityHidden, VisibilityArchived:
	default:
		return PageResult[AdminMerchant]{}, validationError("status must be visible, hidden, or archived")
	}

	filter.Query = strings.TrimSpace(filter.Query)
	if !validTextFilter(filter.Query, maxQueryLen) {
		return PageResult[AdminMerchant]{}, validationError(fmt.Sprintf("search must be valid UTF-8 with no NUL bytes and at most %d characters", maxQueryLen))
	}

	filter.Page = Page{Limit: page.Limit + 1, Offset: page.Offset}
	rows, err := s.repo.ListAdminMerchants(ctx, filter)
	if err != nil {
		return PageResult[AdminMerchant]{}, err
	}
	return asPage(rows, page), nil
}

func (s *AdminService) GetMerchant(ctx context.Context, id uuid.UUID) (AdminMerchant, error) {
	return s.repo.GetAdminMerchant(ctx, id)
}

func (s *AdminService) SetMerchantVisibility(ctx context.Context, id uuid.UUID, visible bool) (AdminMerchant, error) {
	return s.repo.SetMerchantVisibility(ctx, id, visible)
}

func (s *AdminService) SetMerchantVerification(ctx context.Context, id uuid.UUID, enabled bool) (AdminMerchant, error) {
	return s.repo.SetMerchantVerification(ctx, id, enabled)
}

func (s *AdminService) ArchiveMerchant(ctx context.Context, id uuid.UUID) (AdminMerchant, error) {
	return s.repo.ArchiveMerchant(ctx, id)
}
