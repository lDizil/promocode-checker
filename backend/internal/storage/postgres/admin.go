package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/storage/postgres/catalogsql"
)

var _ catalog.AdminMerchantRepository = (*CatalogStore)(nil)

func (s *CatalogStore) ListAdminMerchants(ctx context.Context, filter catalog.AdminMerchantFilter) ([]catalog.AdminMerchant, error) {
	rows, err := s.queries.ListAdminMerchants(ctx, catalogsql.ListAdminMerchantsParams{
		Status:              string(filter.Status),
		VerificationEnabled: filter.VerificationEnabled,
		Search:              filter.Query,
		PageOffset:          int64(filter.Page.Offset),
		PageSize:            int64(filter.Page.Limit),
	})
	if err != nil {
		return nil, fmt.Errorf("list admin merchants: %w", err)
	}

	merchants := make([]catalog.AdminMerchant, 0, len(rows))
	for i := range rows {
		merchants = append(merchants, mapAdminMerchant(catalogsql.GetAdminMerchantRow(rows[i])))
	}
	return merchants, nil
}

func (s *CatalogStore) GetAdminMerchant(ctx context.Context, id uuid.UUID) (catalog.AdminMerchant, error) {
	row, err := s.queries.GetAdminMerchant(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return catalog.AdminMerchant{}, catalog.ErrNotFound
	}
	if err != nil {
		return catalog.AdminMerchant{}, fmt.Errorf("get admin merchant: %w", err)
	}
	return mapAdminMerchant(row), nil
}

func (s *CatalogStore) SetMerchantVisibility(ctx context.Context, id uuid.UUID, visible bool) (catalog.AdminMerchant, error) {
	return s.mutateActiveMerchant(ctx, id, "set merchant visibility", func(q *catalogsql.Queries) error {
		return q.UpsertMerchantVisibilityFlag(ctx, catalogsql.UpsertMerchantVisibilityFlagParams{
			ID:      &id,
			Visible: visible,
		})
	})
}

func (s *CatalogStore) SetMerchantVerification(ctx context.Context, id uuid.UUID, enabled bool) (catalog.AdminMerchant, error) {
	return s.mutateActiveMerchant(ctx, id, "set merchant verification", func(q *catalogsql.Queries) error {
		return q.UpsertMerchantVerificationFlag(ctx, catalogsql.UpsertMerchantVerificationFlagParams{
			ID:      &id,
			Enabled: enabled,
		})
	})
}

func (s *CatalogStore) mutateActiveMerchant(
	ctx context.Context,
	id uuid.UUID,
	operation string,
	mutate func(*catalogsql.Queries) error,
) (catalog.AdminMerchant, error) {
	var merchant catalog.AdminMerchant
	err := s.withTx(ctx, func(q *catalogsql.Queries) error {
		if err := lockActiveMerchant(ctx, q, id, operation); err != nil {
			return err
		}
		if err := mutate(q); err != nil {
			return fmt.Errorf("%s: %w", operation, err)
		}
		row, err := q.GetAdminMerchant(ctx, id)
		if err != nil {
			return fmt.Errorf("reload merchant after %s: %w", operation, err)
		}
		merchant = mapAdminMerchant(row)
		return nil
	})
	if err != nil {
		return catalog.AdminMerchant{}, err
	}
	return merchant, nil
}

func (s *CatalogStore) ArchiveMerchant(ctx context.Context, id uuid.UUID) (catalog.AdminMerchant, error) {
	var merchant catalog.AdminMerchant
	err := s.withTx(ctx, func(q *catalogsql.Queries) error {
		if _, err := lockMerchant(ctx, q, id, "archive merchant"); err != nil {
			return err
		}
		if err := q.MarkMerchantArchived(ctx, id); err != nil {
			return fmt.Errorf("archive merchant: %w", err)
		}
		if err := q.UpsertMerchantArchiveFlags(ctx, &id); err != nil {
			return fmt.Errorf("archive merchant flags: %w", err)
		}
		row, err := q.GetAdminMerchant(ctx, id)
		if err != nil {
			return fmt.Errorf("reload archived merchant: %w", err)
		}
		merchant = mapAdminMerchant(row)
		return nil
	})
	if err != nil {
		return catalog.AdminMerchant{}, err
	}
	return merchant, nil
}

func (s *CatalogStore) EnqueuePromoCheck(ctx context.Context, promoCodeID uuid.UUID) (catalog.PromoCheckJob, error) {
	row, err := s.queries.EnqueuePromoCheck(ctx, promoCodeID)
	if errors.Is(err, pgx.ErrNoRows) {
		return catalog.PromoCheckJob{}, catalog.ErrNotFound
	}
	if err != nil {
		if mapped := mapPostgresError(err); mapped != nil {
			return catalog.PromoCheckJob{}, mapped
		}
		return catalog.PromoCheckJob{}, fmt.Errorf("enqueue promo check: %w", err)
	}
	return catalog.PromoCheckJob{
		ID:          row.ID,
		PromoCodeID: row.PromoCodeID,
		Method:      row.Method,
		Status:      row.Status,
		CreatedAt:   row.CreatedAt.UTC(),
	}, nil
}

func lockMerchant(ctx context.Context, q *catalogsql.Queries, id uuid.UUID, operation string) (catalogsql.LockMerchantForUpdateRow, error) {
	locked, err := q.LockMerchantForUpdate(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return catalogsql.LockMerchantForUpdateRow{}, catalog.ErrNotFound
	}
	if err != nil {
		return catalogsql.LockMerchantForUpdateRow{}, fmt.Errorf("%s: %w", operation, err)
	}
	return locked, nil
}

func lockActiveMerchant(ctx context.Context, q *catalogsql.Queries, id uuid.UUID, operation string) error {
	locked, err := lockMerchant(ctx, q, id, operation)
	if err != nil {
		return err
	}
	if locked.ArchivedAt != nil {
		return catalog.ErrMerchantArchived
	}
	return nil
}

func mapAdminMerchant(row catalogsql.GetAdminMerchantRow) catalog.AdminMerchant {
	return catalog.AdminMerchant{
		ID:                           row.ID,
		Slug:                         row.Slug,
		Name:                         row.Name,
		SiteURL:                      safeHTTPURL(row.SiteURL),
		Description:                  row.Description,
		VisibilityStatus:             catalog.VisibilityStatus(row.VisibilityStatus),
		Visible:                      row.Visible,
		EffectiveVisible:             row.EffectiveVisible,
		VerificationEnabled:          row.VerificationEnabled,
		EffectiveVerificationEnabled: row.EffectiveVerificationEnabled,
		ArchivedAt:                   utcTime(row.ArchivedAt),
		PromoCodeCount:               row.PromoCodeCount,
		PromoCheckCount:              row.PromoCheckCount,
	}
}
