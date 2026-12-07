package postgres

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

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
	rows, err := s.queries.FindMerchants(ctx, catalogsql.FindMerchantsParams{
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

func (s *CatalogStore) GetMerchant(ctx context.Context, id string) (catalog.Merchant, error) {
	rows, err := s.queries.FindMerchants(ctx, catalogsql.FindMerchantsParams{ID: &id, PageSize: 1})
	if err != nil {
		return catalog.Merchant{}, fmt.Errorf("get merchant: %w", err)
	}
	if len(rows) == 0 {
		return catalog.Merchant{}, catalog.ErrNotFound
	}
	return mapMerchant(rows[0]), nil
}

func (s *CatalogStore) ListPromoCodes(ctx context.Context, filter catalog.PromoFilter) ([]catalog.PromoCode, error) {
	rows, err := s.queries.FindPromoCodes(ctx, catalogsql.FindPromoCodesParams{
		MerchantID: nonEmptyText(filter.MerchantID),
		Category:   filter.Category,
		Search:     filter.Query,
		PageOffset: int64(filter.Page.Offset),
		PageSize:   int64(filter.Page.Limit),
	})
	if err != nil {
		return nil, fmt.Errorf("list promo codes: %w", err)
	}

	var codes []catalog.PromoCode
	for _, row := range rows {
		codes = append(codes, mapPromoCode(row))
	}
	return codes, nil
}

func (s *CatalogStore) GetPromoCode(ctx context.Context, id string) (catalog.PromoCode, error) {
	rows, err := s.queries.FindPromoCodes(ctx, catalogsql.FindPromoCodesParams{ID: &id, PageSize: 1})
	if err != nil {
		return catalog.PromoCode{}, fmt.Errorf("get promo code: %w", err)
	}
	if len(rows) == 0 {
		return catalog.PromoCode{}, catalog.ErrNotFound
	}
	return mapPromoCode(rows[0]), nil
}

func mapMerchant(row catalogsql.FindMerchantsRow) catalog.Merchant {
	return catalog.Merchant{
		ID:          row.ID,
		Name:        row.Name,
		SiteURL:     safeHTTPURL(row.SiteURL),
		Description: row.Description,
	}
}

func mapPromoCode(row catalogsql.FindPromoCodesRow) catalog.PromoCode {
	code := catalog.PromoCode{
		ID:         row.ID,
		MerchantID: row.MerchantID,
		Code:       row.Code,
		Category:   row.Category,
		Benefit: catalog.Benefit{
			Kind:     row.BenefitKind,
			Value:    nonEmptyText(row.BenefitValue),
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
		ValidFrom:  publicTime(row.ValidFrom),
		ValidUntil: publicTime(row.ValidUntil),
	}

	if row.TargetURL != nil {
		code.ApplyURL = safeHTTPURL(*row.TargetURL)
	}
	if code.ApplyURL == "" {
		code.ApplyURL = safeHTTPURL(row.SiteURL)
	}
	if row.SourceURL != nil {
		code.SourceURL = nonEmptyText(safeHTTPURL(*row.SourceURL))
	}
	if finished := publicTime(row.CheckFinishedAt); finished != nil && row.CheckMethod != "" && row.CheckStatus != "" {
		code.Verification = &catalog.Check{
			Method:     row.CheckMethod,
			Status:     row.CheckStatus,
			FinishedAt: *finished,
			Context: catalog.CheckContext{
				CustomerType: nonEmptyText(row.CheckCustomerType),
				Platform:     nonEmptyText(row.CheckPlatform),
			},
			ReasonCode: nonEmptyText(row.CheckReasonCode),
		}
	}
	return code
}

func nonEmptyText(value string) *string {
	if value == "" {
		return nil
	}
	return &value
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

func publicTime(ts pgtype.Timestamptz) *time.Time {
	if !ts.Valid || ts.InfinityModifier != pgtype.Finite {
		return nil
	}
	value := ts.Time.UTC()
	if year := value.Year(); year < 1 || year > 9999 {
		return nil
	}
	return &value
}
