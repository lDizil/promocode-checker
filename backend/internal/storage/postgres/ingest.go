package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lDizil/promocode-checker/backend/internal/ingest"
	"github.com/lDizil/promocode-checker/backend/internal/storage/postgres/catalogsql"
)

const (
	histKeyKind             = "kind"
	histKeyValue            = "value"
	histKeyCurrency         = "currency"
	histKeyBenefit          = "benefit"
	histKeyCustomerType     = "customer_type"
	histKeyPlatform         = "platform"
	histKeyMinOrderMinor    = "min_order_minor"
	histKeyMinOrderCurrency = "min_order_currency"
	histKeyValidUntil       = "valid_until"
	lifecycleExpired        = "expired"
	lifecycleEnded          = "ended"
)

var _ ingest.Repository = (*CatalogStore)(nil)

func (s *CatalogStore) ListMerchantsForIngest(ctx context.Context) ([]ingest.MerchantRef, error) {
	rows, err := s.queries.ListMerchantsForIngest(ctx)
	if err != nil {
		return nil, fmt.Errorf("list merchants for ingest: %w", err)
	}
	out := make([]ingest.MerchantRef, len(rows))
	for i, row := range rows {
		out[i] = ingest.MerchantRef{
			ID:       row.ID,
			Name:     row.Name,
			SiteURL:  safeHTTPURL(row.SiteURL),
			Category: row.Category,
		}
	}
	return out, nil
}

func (s *CatalogStore) GetSourceState(ctx context.Context, adapter ingest.AdapterKind, sourceKey string) (ingest.SourceState, bool, error) {
	row, err := s.queries.GetIngestSource(ctx, catalogsql.GetIngestSourceParams{
		AdapterKind: string(adapter),
		SourceKey:   sourceKey,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ingest.SourceState{}, false, nil
	}
	if err != nil {
		return ingest.SourceState{}, false, fmt.Errorf("get ingest source state: %w", err)
	}
	return ingest.SourceState{
		ID:             row.ID,
		AdapterKind:    ingest.AdapterKind(row.AdapterKind),
		SourceKey:      row.SourceKey,
		LastChangeHash: row.LastChangeHash,
		LastCursor:     row.LastCursor,
		LastStatus:     ingest.CollectStatus(row.LastStatus),
		LastSeenAt:     utcTime(row.LastSeenAt),
		TermsUpdatedAt: utcTime(row.TermsUpdatedAt),
	}, true, nil
}

func (s *CatalogStore) SaveSourceState(ctx context.Context, update ingest.SourceStateUpdate) (ingest.SourceStateResult, error) {
	seenAt := normalizeDBTimestamp(update.SeenAt)
	var result ingest.SourceStateResult

	err := s.withTx(ctx, func(q *catalogsql.Queries) error {
		lockKey := fmt.Sprintf("ingest_source:%s:%s", update.AdapterKind, update.SourceKey)
		if lockErr := q.AcquireIngestAdvisoryLock(ctx, lockKey); lockErr != nil {
			return fmt.Errorf("lock ingest source: %w", lockErr)
		}

		prev, lockErr := q.LockIngestSourceForUpdate(ctx, catalogsql.LockIngestSourceForUpdateParams{
			AdapterKind: string(update.AdapterKind),
			SourceKey:   update.SourceKey,
		})
		if errors.Is(lockErr, pgx.ErrNoRows) {
			return insertNewSourceState(ctx, q, update, seenAt, &result)
		}
		if lockErr != nil {
			return fmt.Errorf("select ingest source for update: %w", lockErr)
		}
		return updateExistingSourceState(ctx, q, prev, update, seenAt, &result)
	})
	if err != nil {
		return ingest.SourceStateResult{}, err
	}
	return result, nil
}

func insertNewSourceState(
	ctx context.Context,
	q *catalogsql.Queries,
	update ingest.SourceStateUpdate,
	seenAt time.Time,
	result *ingest.SourceStateResult,
) error {
	var termsUpdatedAt *time.Time
	if update.ChangeHash != nil {
		termsUpdatedAt = &seenAt
	}
	id, err := q.InsertIngestSource(ctx, catalogsql.InsertIngestSourceParams{
		AdapterKind:    string(update.AdapterKind),
		SourceKey:      update.SourceKey,
		SourceName:     update.SourceName,
		SourceURL:      update.SourceURL,
		MerchantID:     update.MerchantID,
		LastChangeHash: update.ChangeHash,
		LastCursor:     update.Cursor,
		RawExcerpt:     update.RawExcerpt,
		LastStatus:     string(update.Status),
		LastError:      update.ErrorText,
		LastSeenAt:     &seenAt,
		TermsUpdatedAt: termsUpdatedAt,
	})
	if err != nil {
		return fmt.Errorf("insert ingest source: %w", err)
	}
	result.SourceID = id

	eventType := sourceChangeEventType(update.Status, update.ChangeHash != nil, false)
	if eventType != "" {
		if err := q.InsertIngestSourceChange(ctx, catalogsql.InsertIngestSourceChangeParams{
			IngestSourceID: id,
			EventType:      eventType,
			OccurredAt:     seenAt,
			NewHash:        update.ChangeHash,
			Excerpt:        update.RawExcerpt,
			Details:        update.ErrorText,
		}); err != nil {
			return fmt.Errorf("insert ingest source change: %w", err)
		}
	}
	return nil
}

func updateExistingSourceState(
	ctx context.Context,
	q *catalogsql.Queries,
	prev catalogsql.LockIngestSourceForUpdateRow,
	update ingest.SourceStateUpdate,
	seenAt time.Time,
	result *ingest.SourceStateResult,
) error {
	termsChanged := prev.LastChangeHash != nil && update.ChangeHash != nil && *prev.LastChangeHash != *update.ChangeHash
	baselineSet := prev.LastChangeHash == nil && update.ChangeHash != nil

	var nextTermsUpdatedAt *time.Time
	if termsChanged || baselineSet {
		ts := seenAt
		if prev.TermsUpdatedAt != nil && !ts.After(*prev.TermsUpdatedAt) {
			ts = prev.TermsUpdatedAt.Add(time.Microsecond)
		}
		nextTermsUpdatedAt = &ts
	}

	if err := q.UpdateIngestSource(ctx, catalogsql.UpdateIngestSourceParams{
		ID:             prev.ID,
		SourceName:     update.SourceName,
		SourceURL:      update.SourceURL,
		MerchantID:     update.MerchantID,
		LastChangeHash: update.ChangeHash,
		LastCursor:     update.Cursor,
		RawExcerpt:     update.RawExcerpt,
		LastStatus:     string(update.Status),
		LastError:      update.ErrorText,
		LastSeenAt:     &seenAt,
		TermsUpdatedAt: nextTermsUpdatedAt,
	}); err != nil {
		return fmt.Errorf("update ingest source: %w", err)
	}

	result.SourceID = prev.ID
	result.TermsChanged = termsChanged

	eventType := sourceChangeEventType(update.Status, baselineSet, termsChanged)
	if eventType != "" {
		if err := q.InsertIngestSourceChange(ctx, catalogsql.InsertIngestSourceChangeParams{
			IngestSourceID: prev.ID,
			EventType:      eventType,
			OccurredAt:     seenAt,
			PreviousHash:   prev.LastChangeHash,
			NewHash:        update.ChangeHash,
			Excerpt:        update.RawExcerpt,
			Details:        update.ErrorText,
		}); err != nil {
			return fmt.Errorf("insert ingest source change: %w", err)
		}
	}
	return nil
}

func sourceChangeEventType(status ingest.CollectStatus, baselineSet, termsChanged bool) string {
	switch {
	case status == ingest.CollectStatusBlocked:
		return "blocked"
	case status == ingest.CollectStatusError:
		return "error"
	case termsChanged:
		return "terms_changed"
	case baselineSet:
		return "baseline"
	default:
		return ""
	}
}

func (s *CatalogStore) UpsertOffer(ctx context.Context, offer ingest.NormalizedOffer) (ingest.UpsertOutcome, error) {
	norm, err := ingest.NormalizeAndValidate(offer)
	if err != nil {
		return ingest.UpsertOutcome{}, err
	}
	benefitNum, err := scanOptionalNumeric(norm.Benefit.Value)
	if err != nil {
		return ingest.UpsertOutcome{}, fmt.Errorf("%w: %w", ingest.ErrInvalidOffer, err)
	}
	seenAt := normalizeDBTimestamp(norm.SourceSeenAt)
	adapter := string(norm.SourceAdapter)
	sourceKind := string(norm.SourceKind)

	var outcome ingest.UpsertOutcome
	err = s.withTx(ctx, func(q *catalogsql.Queries) error {
		lockKey := fmt.Sprintf("ingest_offer:%s:%s:%s", adapter, norm.SourceKey, norm.ExternalID)
		if lockErr := q.AcquireIngestAdvisoryLock(ctx, lockKey); lockErr != nil {
			return fmt.Errorf("lock ingest offer: %w", lockErr)
		}

		prev, lockErr := q.LockIngestOfferForUpdate(ctx, catalogsql.LockIngestOfferForUpdateParams{
			SourceAdapter: &adapter,
			SourceKey:     &norm.SourceKey,
			ExternalID:    &norm.ExternalID,
		})
		if errors.Is(lockErr, pgx.ErrNoRows) {
			return insertIngestedOffer(ctx, q, norm, adapter, sourceKind, benefitNum, seenAt, &outcome)
		}
		if lockErr != nil {
			return fmt.Errorf("lock ingest offer for update: %w", lockErr)
		}
		return updateIngestedOffer(ctx, q, prev, norm, benefitNum, seenAt, &outcome)
	})
	if err != nil {
		return ingest.UpsertOutcome{}, err
	}
	return outcome, nil
}

func insertIngestedOffer(
	ctx context.Context,
	q *catalogsql.Queries,
	norm ingest.NormalizedOffer,
	adapter, sourceKind string,
	benefitNum pgtype.Numeric,
	seenAt time.Time,
	outcome *ingest.UpsertOutcome,
) error {
	lifecycle := "active"
	if norm.ValidUntil != nil && norm.ValidUntil.Before(seenAt) {
		lifecycle = lifecycleExpired
	}

	offerID, err := q.InsertIngestOffer(ctx, catalogsql.InsertIngestOfferParams{
		MerchantID:            norm.MerchantID,
		SubmittedMerchantName: norm.SubmittedMerchantName,
		OfferType:             norm.OfferType,
		Title:                 norm.Title,
		DescriptionShort:      norm.DescriptionShort,
		Code:                  &norm.Code,
		Category:              norm.Category,
		BenefitKind:           norm.Benefit.Kind,
		BenefitValue:          benefitNum,
		Currency:              norm.Benefit.Currency,
		ValidUntil:            norm.ValidUntil,
		CustomerType:          norm.CustomerType,
		Platform:              norm.Platform,
		MinOrderMinor:         norm.MinOrderMinor,
		MinOrderCurrency:      norm.MinOrderCurrency,
		TargetURL:             norm.TargetURL,
		SourceKind:            &sourceKind,
		SourceName:            optionalNonEmpty(norm.SourceName),
		SourceURL:             norm.SourceURL,
		SourceSeenAt:          &seenAt,
		SourceAdapter:         &adapter,
		SourceKey:             &norm.SourceKey,
		ExternalID:            &norm.ExternalID,
		RawExcerpt:            norm.RawExcerpt,
		PublicationStatus:     string(norm.PublicationStatus),
		Lifecycle:             lifecycle,
		ChangeHash:            &norm.ChangeHash,
	})
	if err != nil {
		if mapped := mapPostgresError(err); mapped != nil {
			return mapped
		}
		return fmt.Errorf("insert ingested offer: %w", err)
	}

	createdMap := offerTermsSnapshot(
		norm.Benefit.Kind, norm.Benefit.Value, norm.Benefit.Currency,
		norm.CustomerType, norm.Platform, norm.MinOrderMinor, norm.MinOrderCurrency, norm.ValidUntil,
	)
	createdMap["code"] = norm.Code
	newJSON, err := json.Marshal(createdMap)
	if err != nil {
		return fmt.Errorf("marshal ingested offer history: %w", err)
	}
	desc := "Оффер импортирован из открытого источника (карантин)"
	if err := q.InsertOfferHistory(ctx, catalogsql.InsertOfferHistoryParams{
		OfferID:     offerID,
		EventType:   "created",
		OccurredAt:  &seenAt,
		Title:       "Импортирован из источника",
		Description: &desc,
		NewValues:   newJSON,
		ChangeHash:  &norm.ChangeHash,
	}); err != nil {
		return fmt.Errorf("insert created offer history: %w", err)
	}

	*outcome = ingest.UpsertOutcome{
		OfferID: offerID,
		Action:  ingest.UpsertInserted,
	}
	return nil
}

func updateIngestedOffer(
	ctx context.Context,
	q *catalogsql.Queries,
	prev catalogsql.LockIngestOfferForUpdateRow,
	norm ingest.NormalizedOffer,
	benefitNum pgtype.Numeric,
	seenAt time.Time,
	outcome *ingest.UpsertOutcome,
) error {
	notExpired := norm.ValidUntil == nil || !norm.ValidUntil.Before(seenAt)
	if prev.ChangeHash != nil && *prev.ChangeHash == norm.ChangeHash {
		if (prev.Lifecycle == lifecycleEnded || prev.Lifecycle == lifecycleExpired) && notExpired {
			return reactivateUnchangedOffer(ctx, q, prev.ID, norm, seenAt, outcome)
		}
		if err := q.TouchIngestOfferSeen(ctx, catalogsql.TouchIngestOfferSeenParams{
			ID:           prev.ID,
			SourceSeenAt: &seenAt,
			SourceName:   optionalNonEmpty(norm.SourceName),
			SourceURL:    norm.SourceURL,
		}); err != nil {
			return fmt.Errorf("touch ingested offer seen_at: %w", err)
		}
		*outcome = ingest.UpsertOutcome{
			OfferID: prev.ID,
			Action:  ingest.UpsertSeenUnchanged,
		}
		return nil
	}

	nextLifecycle, nextEndedAt, changedNote, eventType := resolveUpdatedLifecycle(prev.Lifecycle, prev.EndedAt, notExpired)

	updatedAt, err := q.UpdateIngestOfferTerms(ctx, catalogsql.UpdateIngestOfferTermsParams{
		ID:               prev.ID,
		MerchantID:       norm.MerchantID,
		Title:            norm.Title,
		DescriptionShort: norm.DescriptionShort,
		Category:         norm.Category,
		BenefitKind:      norm.Benefit.Kind,
		BenefitValue:     benefitNum,
		Currency:         norm.Benefit.Currency,
		ValidUntil:       norm.ValidUntil,
		CustomerType:     norm.CustomerType,
		Platform:         norm.Platform,
		MinOrderMinor:    norm.MinOrderMinor,
		MinOrderCurrency: norm.MinOrderCurrency,
		TargetURL:        norm.TargetURL,
		SourceName:       optionalNonEmpty(norm.SourceName),
		SourceURL:        norm.SourceURL,
		SourceSeenAt:     &seenAt,
		RawExcerpt:       norm.RawExcerpt,
		ChangeHash:       &norm.ChangeHash,
		Lifecycle:        nextLifecycle,
		EndedAt:          nextEndedAt,
		ChangedNote:      changedNote,
	})
	if err != nil {
		if mapped := mapPostgresError(err); mapped != nil {
			return mapped
		}
		return fmt.Errorf("update ingested offer terms: %w", err)
	}

	if err := recordIngestTermsHistory(ctx, q, prev, norm, eventType, updatedAt); err != nil {
		return err
	}

	*outcome = ingest.UpsertOutcome{
		OfferID: prev.ID,
		Action:  ingest.UpsertTermsUpdated,
	}
	return nil
}

func reactivateUnchangedOffer(
	ctx context.Context,
	q *catalogsql.Queries,
	offerID uuid.UUID,
	norm ingest.NormalizedOffer,
	seenAt time.Time,
	outcome *ingest.UpsertOutcome,
) error {
	if err := q.ReactivateIngestOffer(ctx, catalogsql.ReactivateIngestOfferParams{
		ID:           offerID,
		SourceSeenAt: &seenAt,
		SourceName:   optionalNonEmpty(norm.SourceName),
		SourceURL:    norm.SourceURL,
	}); err != nil {
		return fmt.Errorf("reactivate ingested offer: %w", err)
	}
	desc := "Оффер снова появился на странице источника"
	if err := q.InsertOfferHistory(ctx, catalogsql.InsertOfferHistoryParams{
		OfferID:     offerID,
		EventType:   "reactivated",
		OccurredAt:  &seenAt,
		Title:       "Оффер снова активен",
		Description: &desc,
		ChangeHash:  &norm.ChangeHash,
	}); err != nil {
		return fmt.Errorf("insert reactivated offer history: %w", err)
	}
	*outcome = ingest.UpsertOutcome{
		OfferID: offerID,
		Action:  ingest.UpsertTermsUpdated,
	}
	return nil
}

func resolveUpdatedLifecycle(
	prevLifecycle string,
	prevEndedAt *time.Time,
	notExpired bool,
) (nextLifecycle string, nextEndedAt *time.Time, changedNote *string, eventType string) {
	eventType = "terms_changed"
	switch {
	case !notExpired:
		return lifecycleExpired, prevEndedAt, nil, eventType
	case prevLifecycle == lifecycleEnded || prevLifecycle == lifecycleExpired:
		return "active", nil, nil, "reactivated"
	case prevLifecycle == "active" || prevLifecycle == "changed":
		note := "Условия обновлены из источника"
		return "changed", prevEndedAt, &note, eventType
	default:
		return prevLifecycle, prevEndedAt, nil, eventType
	}
}

func (s *CatalogStore) EndMissingSnapshotOffers(
	ctx context.Context,
	adapter ingest.AdapterKind,
	sourceKey string,
	keepExternalIDs []string,
	seenAt time.Time,
) (int64, error) {
	if keepExternalIDs == nil {
		keepExternalIDs = []string{}
	}
	adapterStr := string(adapter)
	ts := normalizeDBTimestamp(seenAt)
	var endedCount int64

	err := s.withTx(ctx, func(q *catalogsql.Queries) error {
		rows, err := q.EndMissingIngestOffers(ctx, catalogsql.EndMissingIngestOffersParams{
			SeenAt:          ts,
			SourceAdapter:   &adapterStr,
			SourceKey:       &sourceKey,
			KeepExternalIds: keepExternalIDs,
		})
		if err != nil {
			return fmt.Errorf("end missing snapshot offers: %w", err)
		}
		desc := "Оффер больше не присутствует на официальной странице источника"
		for _, row := range rows {
			if histErr := q.InsertOfferHistory(ctx, catalogsql.InsertOfferHistoryParams{
				OfferID:     row.ID,
				EventType:   lifecycleEnded,
				OccurredAt:  &ts,
				Title:       "Оффер завершён",
				Description: &desc,
				ChangeHash:  row.ChangeHash,
			}); histErr != nil {
				return fmt.Errorf("insert ended offer history: %w", histErr)
			}
		}
		endedCount = int64(len(rows))
		return nil
	})
	if err != nil {
		return 0, err
	}
	return endedCount, nil
}

func recordIngestTermsHistory(
	ctx context.Context,
	q *catalogsql.Queries,
	prev catalogsql.LockIngestOfferForUpdateRow,
	norm ingest.NormalizedOffer,
	eventType string,
	occurredAt time.Time,
) error {
	oldMap := offerTermsSnapshot(
		prev.BenefitKind, optionalNonEmpty(prev.BenefitValue), prev.Currency,
		prev.CustomerType, prev.Platform, prev.MinOrderMinor, prev.MinOrderCurrency, prev.ValidUntil,
	)
	newMap := offerTermsSnapshot(
		norm.Benefit.Kind, norm.Benefit.Value, norm.Benefit.Currency,
		norm.CustomerType, norm.Platform, norm.MinOrderMinor, norm.MinOrderCurrency, norm.ValidUntil,
	)

	oldJSON, newJSON, err := marshalHistoryDiff(oldMap, newMap)
	if err != nil {
		return err
	}
	title := "Обновлены условия"
	desc := "Условия оффера обновлены при повторном импорте"
	if eventType == "reactivated" {
		title = "Оффер снова активен"
		desc = "Оффер вернулся на страницу источника"
	}
	if err := q.InsertOfferHistory(ctx, catalogsql.InsertOfferHistoryParams{
		OfferID:     prev.ID,
		EventType:   eventType,
		OccurredAt:  &occurredAt,
		Title:       title,
		Description: &desc,
		OldValues:   oldJSON,
		NewValues:   newJSON,
		ChangeHash:  &norm.ChangeHash,
	}); err != nil {
		return fmt.Errorf("insert ingest terms history: %w", err)
	}
	return nil
}

func offerTermsSnapshot(
	benefitKind, benefitValue, benefitCurrency *string,
	customerType, platform string,
	minOrderMinor *int64,
	minOrderCurrency *string,
	validUntil *time.Time,
) map[string]any {
	return map[string]any{
		histKeyBenefit: map[string]any{
			histKeyKind:     benefitKind,
			histKeyValue:    benefitValue,
			histKeyCurrency: benefitCurrency,
		},
		histKeyCustomerType:     customerType,
		histKeyPlatform:         platform,
		histKeyMinOrderMinor:    minOrderMinor,
		histKeyMinOrderCurrency: minOrderCurrency,
		histKeyValidUntil:       validUntil,
	}
}

func scanOptionalNumeric(raw *string) (pgtype.Numeric, error) {
	if raw == nil || *raw == "" {
		return pgtype.Numeric{}, nil
	}
	var num pgtype.Numeric
	if err := num.Scan(*raw); err != nil {
		return pgtype.Numeric{}, fmt.Errorf("invalid numeric value %q: %w", *raw, err)
	}
	return num, nil
}

func normalizeDBTimestamp(ts time.Time) time.Time {
	if ts.IsZero() || ts.UTC().Year() < 1 || ts.UTC().Year() > 9999 {
		return time.Now().UTC()
	}
	return ts.UTC()
}
