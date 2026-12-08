package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/storage/postgres/catalogsql"
)

var _ catalog.WriteRepository = (*CatalogStore)(nil)

func (s *CatalogStore) UpdateMerchant(ctx context.Context, id uuid.UUID, patch catalog.MerchantPatch) error {
	return s.withTx(ctx, func(q *catalogsql.Queries) error {
		if err := lockActiveMerchant(ctx, q, id, "update merchant"); err != nil {
			return err
		}
		rows, err := q.UpdateMerchant(ctx, catalogsql.UpdateMerchantParams{
			ID:             id,
			Name:           patch.Name,
			SiteURL:        patch.SiteURL,
			SetDescription: patch.Description.Set,
			Description:    patch.Description.Value,
		})
		return catalogWriteResult("update merchant", rows, err)
	})
}

func (s *CatalogStore) UpdatePromoCode(ctx context.Context, id uuid.UUID, patch catalog.PromoCodePatch) error {
	params := catalogsql.UpdatePromoCodeParams{
		ID:            id,
		SetValidFrom:  patch.ValidFrom.Set,
		ValidFrom:     patch.ValidFrom.Value,
		SetValidUntil: patch.ValidUntil.Set,
		ValidUntil:    patch.ValidUntil.Value,
		SetTargetURL:  patch.TargetURL.Set,
		TargetURL:     patch.TargetURL.Value,
	}
	if benefit := patch.Benefit; benefit != nil {
		params.SetBenefit = true
		params.BenefitKind = benefit.Kind
		params.Currency = benefit.Currency
		if benefit.Value != nil {
			if err := params.BenefitValue.Scan(*benefit.Value); err != nil {
				return fmt.Errorf("%w: invalid numeric benefit value", catalog.ErrInvalidInput)
			}
		}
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

func (s *CatalogStore) HideMerchant(ctx context.Context, id uuid.UUID) error {
	return s.withTx(ctx, func(q *catalogsql.Queries) error {
		if err := lockActiveMerchant(ctx, q, id, "hide merchant"); err != nil {
			return err
		}
		rows, err := q.HideMerchant(ctx, id)
		return catalogWriteResult("hide merchant", rows, err)
	})
}

func (s *CatalogStore) HidePromoCode(ctx context.Context, id uuid.UUID) error {
	rows, err := s.queries.HidePromoCode(ctx, id)
	return catalogWriteResult("hide promo code", rows, err)
}

func catalogWriteResult(operation string, rows int64, err error) error {
	if err != nil {
		if mapped := mapPostgresError(err); mapped != nil {
			return mapped
		}
		return fmt.Errorf("%s: %w", operation, err)
	}
	if rows == 0 {
		return catalog.ErrNotFound
	}
	return nil
}

func mapPostgresError(err error) error {
	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	if !ok {
		return nil
	}
	switch pgErr.Code {
	case "23514":
		switch pgErr.ConstraintName {
		case "promo_codes_valid_period":
			return fmt.Errorf("%w: %w", catalog.ErrInvalidValidityPeriod, err)
		case "promo_checks_merchant_archived":
			return catalog.ErrMerchantArchived
		case "promo_checks_verification_disabled":
			return catalog.ErrVerificationDisabled
		case "promo_checks_merchant_required":
			return fmt.Errorf("%w: %w", catalog.ErrInvalidInput, err)
		}
		return fmt.Errorf("%w: %w", catalog.ErrInvalidInput, err)
	case "22P02", "22003", "22021":
		return fmt.Errorf("%w: %w", catalog.ErrInvalidInput, err)
	}
	return nil
}
