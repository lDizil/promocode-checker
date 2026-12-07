package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/storage/postgres/catalogsql"
)

var _ catalog.WriteRepository = (*CatalogStore)(nil)

func (s *CatalogStore) UpdateMerchant(ctx context.Context, id string, patch catalog.MerchantPatch) error {
	rows, err := s.queries.UpdateMerchant(ctx, catalogsql.UpdateMerchantParams{
		ID:             id,
		Name:           patch.Name,
		SiteURL:        patch.SiteURL,
		SetDescription: patch.Description.Set,
		Description:    patch.Description.Value,
	})
	return catalogWriteResult("update merchant", rows, err)
}

func (s *CatalogStore) UpdatePromoCode(ctx context.Context, id string, patch catalog.PromoCodePatch) error {
	params := catalogsql.UpdatePromoCodeParams{
		ID:            id,
		SetValidFrom:  patch.ValidFrom.Set,
		ValidFrom:     writeTimestamp(patch.ValidFrom.Value),
		SetValidUntil: patch.ValidUntil.Set,
		ValidUntil:    writeTimestamp(patch.ValidUntil.Value),
		SetTargetURL:  patch.TargetURL.Set,
		TargetURL:     patch.TargetURL.Value,
	}
	if benefit := patch.Benefit; benefit != nil {
		params.SetBenefit = true
		params.BenefitKind = benefit.Kind
		params.BenefitValue = benefit.Value
		params.Currency = benefit.Currency
	}
	if conditions := patch.Conditions; conditions != nil {
		params.SetConditions = true
		params.CustomerType = conditions.CustomerType
		params.Platform = conditions.Platform
		params.MinOrderMinor = conditions.MinOrderMinor
		params.MinOrderCurrency = conditions.MinOrderCurrency
		params.IncludeProducts = conditions.IncludeProducts
		params.ExcludeProducts = conditions.ExcludeProducts
	}

	rows, err := s.queries.UpdatePromoCode(ctx, params)
	return catalogWriteResult("update promo code", rows, err)
}

func (s *CatalogStore) HideMerchant(ctx context.Context, id string) error {
	rows, err := s.queries.HideMerchant(ctx, id)
	return catalogWriteResult("hide merchant", rows, err)
}

func (s *CatalogStore) HidePromoCode(ctx context.Context, id string) error {
	rows, err := s.queries.HidePromoCode(ctx, id)
	return catalogWriteResult("hide promo code", rows, err)
}

func writeTimestamp(value *time.Time) pgtype.Timestamptz {
	if value == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: *value, Valid: true}
}

func catalogWriteResult(operation string, rows int64, err error) error {
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			switch pgErr.Code {
			case "23514", "22P02", "22003", "22021":
				if pgErr.ConstraintName == "promo_codes_valid_period" {
					return fmt.Errorf("%w: %w", catalog.ErrInvalidValidityPeriod, err)
				}
				return fmt.Errorf("%w: %w", catalog.ErrInvalidInput, err)
			}
		}
		return fmt.Errorf("%s: %w", operation, err)
	}
	if rows == 0 {
		return catalog.ErrNotFound
	}
	return nil
}
