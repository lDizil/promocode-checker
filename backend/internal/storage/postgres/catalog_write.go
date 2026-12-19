package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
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

	return s.withTx(ctx, func(q *catalogsql.Queries) error {
		prev, err := q.LockPromoCodeForUpdate(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return catalog.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("lock promo code: %w", err)
		}

		updated, err := q.UpdatePromoCode(ctx, params)
		if err != nil {
			if mapped := mapPostgresError(err); mapped != nil {
				return mapped
			}
			return fmt.Errorf("update promo code: %w", err)
		}
		if updated.TermsUpdatedAt.After(prev.TermsUpdatedAt) {
			if histErr := recordPromoTermsHistory(ctx, q, prev, patch, updated.TermsUpdatedAt); histErr != nil {
				return histErr
			}
		}
		return nil
	})
}

func recordPromoTermsHistory(
	ctx context.Context,
	q *catalogsql.Queries,
	prev catalogsql.LockPromoCodeForUpdateRow,
	patch catalog.PromoCodePatch,
	occurredAt time.Time,
) error {
	oldMap := map[string]any{}
	newMap := map[string]any{}
	if patch.Benefit != nil {
		oldMap["benefit"] = map[string]any{"kind": prev.BenefitKind, "value": optionalNonEmpty(prev.BenefitValue), "currency": prev.Currency}
		newMap["benefit"] = map[string]any{"kind": patch.Benefit.Kind, "value": patch.Benefit.Value, "currency": patch.Benefit.Currency}
	}
	if patch.Conditions != nil {
		oldMap["conditions"] = map[string]any{
			"customer_type": prev.CustomerType, "platform": prev.Platform,
			"min_order_minor": prev.MinOrderMinor, "min_order_currency": prev.MinOrderCurrency,
			"include_products": prev.IncludeProducts, "exclude_products": prev.ExcludeProducts,
		}
		newMap["conditions"] = map[string]any{
			"customer_type": patch.Conditions.CustomerType, "platform": patch.Conditions.Platform,
			"min_order_minor": patch.Conditions.MinOrderMinor, "min_order_currency": patch.Conditions.MinOrderCurrency,
			"include_products": patch.Conditions.IncludeProducts, "exclude_products": patch.Conditions.ExcludeProducts,
		}
	}
	if patch.ValidFrom.Set && !timesEqual(prev.ValidFrom, patch.ValidFrom.Value) {
		oldMap["valid_from"] = prev.ValidFrom
		newMap["valid_from"] = patch.ValidFrom.Value
	}
	if patch.ValidUntil.Set && !timesEqual(prev.ValidUntil, patch.ValidUntil.Value) {
		oldMap["valid_until"] = prev.ValidUntil
		newMap["valid_until"] = patch.ValidUntil.Value
	}

	oldJSON, newJSON, err := marshalHistoryDiff(oldMap, newMap)
	if err != nil {
		return err
	}
	desc := "Условия промокода обновлены"
	if err := q.InsertOfferHistory(ctx, catalogsql.InsertOfferHistoryParams{
		OfferID:     prev.ID,
		EventType:   "terms_changed",
		OccurredAt:  &occurredAt,
		Title:       "Обновлены условия",
		Description: &desc,
		OldValues:   oldJSON,
		NewValues:   newJSON,
	}); err != nil {
		return fmt.Errorf("insert promo history: %w", err)
	}
	return nil
}

func marshalHistoryDiff(oldMap, newMap map[string]any) (oldJSON, newJSON []byte, err error) {
	if len(oldMap) > 0 {
		oldJSON, err = json.Marshal(oldMap)
		if err != nil {
			return nil, nil, fmt.Errorf("marshal old history values: %w", err)
		}
	}
	if len(newMap) > 0 {
		newJSON, err = json.Marshal(newMap)
		if err != nil {
			return nil, nil, fmt.Errorf("marshal new history values: %w", err)
		}
	}
	return oldJSON, newJSON, nil
}

func optionalNonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func timesEqual(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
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
	case "23505":
		if pgErr.ConstraintName == "merchants_slug_uidx" {
			return catalog.ErrMerchantSlugTaken
		}
	case "23514":
		switch pgErr.ConstraintName {
		case "promo_codes_valid_period":
			return fmt.Errorf("%w: %w", catalog.ErrInvalidValidityPeriod, err)
		case "promo_checks_merchant_archived":
			return catalog.ErrMerchantArchived
		case "promo_checks_verification_disabled":
			return catalog.ErrVerificationDisabled
		}
		return fmt.Errorf("%w: %w", catalog.ErrInvalidInput, err)
	case "22P02", "22003", "22021":
		return fmt.Errorf("%w: %w", catalog.ErrInvalidInput, err)
	}
	return nil
}
