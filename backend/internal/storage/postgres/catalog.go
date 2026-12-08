package postgres

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/storage/postgres/catalogsql"
)

type CatalogStore struct {
	queries *catalogsql.Queries
}

var _ catalog.Repository = (*CatalogStore)(nil)

func NewCatalog(db catalogsql.DBTX) *CatalogStore {
	return &CatalogStore{queries: catalogsql.New(db)}
}

func (s *CatalogStore) ListMerchants(ctx context.Context, page catalog.Page) ([]catalog.Merchant, error) {
	rows, err := s.queries.ListMerchants(ctx, catalogsql.ListMerchantsParams{
		PageOffset: int64(page.Offset),
		PageSize:   int64(page.Limit),
	})
	if err != nil {
		return nil, fmt.Errorf("list merchants: %w", err)
	}

	var merchants []catalog.Merchant
	for _, row := range rows {
		merchants = append(merchants, mapMerchant(row))
	}
	return merchants, nil
}

func (s *CatalogStore) GetMerchant(ctx context.Context, id uuid.UUID) (catalog.Merchant, error) {
	row, err := s.queries.GetMerchant(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return catalog.Merchant{}, catalog.ErrNotFound
	}
	if err != nil {
		return catalog.Merchant{}, fmt.Errorf("get merchant: %w", err)
	}
	return mapMerchant(row), nil
}

func (s *CatalogStore) ListPromoCodes(ctx context.Context, filter catalog.PromoFilter) ([]catalog.PromoCode, error) {
	rows, err := s.queries.ListPromoCodes(ctx, catalogsql.ListPromoCodesParams{
		MerchantID: filter.MerchantID,
		Category:   filter.Category,
		Search:     filter.Query,
		PageOffset: int64(filter.Page.Offset),
		PageSize:   int64(filter.Page.Limit),
	})
	if err != nil {
		return nil, fmt.Errorf("list promo codes: %w", err)
	}

	codes := make([]catalog.PromoCode, 0, len(rows))
	for i := range rows {
		codes = append(codes, mapPromoCode(rows[i]))
	}
	return codes, nil
}

func (s *CatalogStore) GetPromoCode(ctx context.Context, id uuid.UUID) (catalog.PromoCode, error) {
	row, err := s.queries.GetPromoCode(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return catalog.PromoCode{}, catalog.ErrNotFound
	}
	if err != nil {
		return catalog.PromoCode{}, fmt.Errorf("get promo code: %w", err)
	}
	return mapPromoCode(row), nil
}

func mapMerchant(row catalogsql.PublicMerchant) catalog.Merchant {
	return catalog.Merchant{
		ID:          row.ID,
		Name:        row.Name,
		SiteURL:     safeHTTPURL(row.SiteURL),
		Description: row.Description,
	}
}

func mapPromoCode(row catalogsql.PublicPromoCode) catalog.PromoCode {
	code := catalog.PromoCode{
		ID:         row.ID,
		MerchantID: row.MerchantID,
		Code:       row.Code,
		Category:   row.Category,
		Benefit: catalog.Benefit{
			Kind:     row.BenefitKind,
			Value:    row.BenefitValue,
			Currency: row.Currency,
		},
		Conditions: catalog.Conditions{
			CustomerType:     row.CustomerType,
			Platform:         row.Platform,
			MinOrderMinor:    row.MinOrderMinor,
			MinOrderCurrency: row.MinOrderCurrency,
			IncludeProducts:  row.IncludeProducts,
			ExcludeProducts:  row.ExcludeProducts,
		},
		ValidFrom:  utcTime(row.ValidFrom),
		ValidUntil: utcTime(row.ValidUntil),
	}

	if row.TargetURL != nil {
		code.ApplyURL = safeHTTPURL(*row.TargetURL)
	}
	if code.ApplyURL == "" {
		code.ApplyURL = safeHTTPURL(row.SiteURL)
	}
	if row.SourceURL != nil {
		if source := safeHTTPURL(*row.SourceURL); source != "" {
			code.SourceURL = &source
		}
	}
	if row.CheckFinishedAt != nil && row.CheckMethod != nil && row.CheckStatus != nil {
		code.Verification = &catalog.Check{
			Method:     *row.CheckMethod,
			Status:     *row.CheckStatus,
			FinishedAt: row.CheckFinishedAt.UTC(),
			Context: catalog.CheckContext{
				CustomerType: row.CheckCustomerType,
				Platform:     row.CheckPlatform,
			},
		}
	}
	return code
}

func safeHTTPURL(value string) string {
	value = strings.TrimSpace(value)
	parsed, err := url.Parse(value)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || strings.Contains(value, "\\") {
		return ""
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return ""
	}
	return value
}

func utcTime(ts *time.Time) *time.Time {
	if ts == nil {
		return nil
	}
	value := ts.UTC()
	return &value
}
