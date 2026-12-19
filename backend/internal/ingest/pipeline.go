package ingest

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
)

type Pipeline struct {
	repo     Repository
	adapters map[AdapterKind]SourceAdapter
	logger   *slog.Logger
	now      func() time.Time
}

func NewPipeline(repo Repository, logger *slog.Logger, adapters ...SourceAdapter) *Pipeline {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	adapterMap := make(map[AdapterKind]SourceAdapter, len(adapters))
	for _, adapter := range adapters {
		if adapter != nil {
			adapterMap[adapter.Kind()] = adapter
		}
	}
	return &Pipeline{
		repo:     repo,
		adapters: adapterMap,
		logger:   logger,
		now:      func() time.Time { return time.Now().UTC() },
	}
}

func (p *Pipeline) RunOnce(ctx context.Context, sources []SourceConfig) (RunSummary, error) {
	summary := RunSummary{
		StartedAt: p.now(),
	}

	merchants, err := p.repo.ListMerchantsForIngest(ctx)
	if err != nil {
		return summary, fmt.Errorf("load merchants for ingest: %w", err)
	}
	resolver := NewMerchantResolver(merchants)
	extractor := NewExtractor(resolver)

	for i := range sources {
		src := &sources[i]
		if !src.Enabled {
			continue
		}
		if ctx.Err() != nil {
			return summary, ctx.Err()
		}
		summary.SourcesTotal++
		srcSummary := p.runSource(ctx, *src, resolver, extractor)
		summary.Sources = append(summary.Sources, srcSummary)
		accumulateSummary(&summary, srcSummary)
	}

	summary.FinishedAt = p.now()
	p.logger.InfoContext(ctx, "ingest run finished",
		"sources_total", summary.SourcesTotal,
		"sources_ok", summary.SourcesOK,
		"sources_unchanged", summary.SourcesUnchanged,
		"sources_blocked", summary.SourcesBlocked,
		"sources_failed", summary.SourcesFailed,
		"items_collected", summary.ItemsCollected,
		"offers_inserted", summary.OffersInserted,
		"offers_updated", summary.OffersUpdated,
		"offers_unchanged", summary.OffersUnchanged,
		"offers_ended", summary.OffersEnded,
		"filtered_personal", summary.FilteredPersonal,
		"skipped_no_code", summary.SkippedNoCode,
		"skipped_no_merchant", summary.SkippedNoMerchant,
		"skipped_invalid", summary.SkippedInvalid,
		"skipped_queue_full", summary.SkippedQueueFull,
		"page_changes", summary.PageChanges,
		"duration_ms", summary.FinishedAt.Sub(summary.StartedAt).Milliseconds(),
	)
	return summary, nil
}

func (p *Pipeline) runSource(
	ctx context.Context,
	src SourceConfig,
	resolver *MerchantResolver,
	extractor *Extractor,
) SourceSummary {
	out := SourceSummary{
		SourceKey:   src.Key,
		AdapterKind: src.AdapterKind,
	}

	adapter, ok := p.adapters[src.AdapterKind]
	if !ok {
		out.Status = CollectStatusError
		out.Err = fmt.Errorf("%w: %s", ErrUnsupportedAdapter, src.AdapterKind)
		p.recordSourceFailure(ctx, src, resolver, CollectStatusError, out.Err)
		return out
	}

	state, _, err := p.repo.GetSourceState(ctx, src.AdapterKind, src.Key)
	if err != nil {
		out.Status = CollectStatusError
		out.Err = fmt.Errorf("read source state: %w", err)
		return out
	}

	collected, err := adapter.Collect(ctx, src, state)
	if err != nil {
		out.Status = CollectStatusError
		out.Err = err
		p.recordSourceFailure(ctx, src, resolver, CollectStatusError, err)
		p.logger.WarnContext(ctx, "ingest source failed",
			"source_key", src.Key,
			"adapter", string(src.AdapterKind),
			"error", err,
		)
		return out
	}

	out.Status = collected.Status
	out.BlockReason = collected.BlockReason
	out.ItemsCollected = len(collected.Items)

	if collected.Status == CollectStatusBlocked {
		blockErr := fmt.Errorf("%w: %s", ErrBlockedSource, collected.BlockReason)
		p.recordSourceFailure(ctx, src, resolver, CollectStatusBlocked, blockErr)
		p.logger.WarnContext(ctx, "ingest source blocked",
			"source_key", src.Key,
			"adapter", string(src.AdapterKind),
			"reason", collected.BlockReason,
		)
		return out
	}

	out.PageTermsChanged = p.saveCollectedSourceState(ctx, src, resolver, collected)
	p.processCollectedItems(ctx, src, collected, extractor, &out)
	return out
}

func (p *Pipeline) saveCollectedSourceState(
	ctx context.Context,
	src SourceConfig,
	resolver *MerchantResolver,
	collected CollectResult,
) bool {
	update := SourceStateUpdate{
		AdapterKind: src.AdapterKind,
		SourceKey:   src.Key,
		SourceName:  fallbackName(src.DisplayName, src.Key),
		SourceURL:   src.URL,
		MerchantID:  resolveSourceMerchantID(src, resolver),
		Status:      collected.Status,
		SeenAt:      p.now(),
	}
	if collected.Snapshot != nil {
		if collected.Snapshot.ContentHash != "" {
			hash := collected.Snapshot.ContentHash
			update.ChangeHash = &hash
		}
		if collected.Snapshot.MaxCursor != "" {
			cursor := collected.Snapshot.MaxCursor
			update.Cursor = &cursor
		}
		if collected.Snapshot.Excerpt != "" {
			excerpt := collected.Snapshot.Excerpt
			update.RawExcerpt = &excerpt
		}
	}

	res, err := p.repo.SaveSourceState(ctx, update)
	if err != nil {
		p.logger.WarnContext(ctx, "save source state failed",
			"source_key", src.Key,
			"adapter", string(src.AdapterKind),
			"error", err,
		)
		return false
	}
	if res.TermsChanged {
		p.logger.InfoContext(ctx, "source content hash changed",
			"source_key", src.Key,
			"adapter", string(src.AdapterKind),
		)
	}
	return res.TermsChanged
}

func (p *Pipeline) processCollectedItems(
	ctx context.Context,
	src SourceConfig,
	collected CollectResult,
	extractor *Extractor,
	out *SourceSummary,
) {
	seenExternalIDs := make([]string, 0, len(collected.Items))

	for i := range collected.Items {
		item := &collected.Items[i]
		res := extractor.Extract(*item)
		if res.FilteredPersonal {
			out.FilteredPersonal++
		}
		if res.SkippedNoCode {
			out.SkippedNoCode++
		}
		out.SkippedNoMerchant += res.SkippedNoMerchant
		out.SkippedInvalid += res.SkippedInvalid

		for j := range res.Offers {
			offer := &res.Offers[j]
			seenExternalIDs = append(seenExternalIDs, offer.ExternalID)
			outcome, err := p.repo.UpsertOffer(ctx, *offer)
			if err != nil {
				out.SkippedInvalid++
				p.logger.WarnContext(ctx, "upsert ingested offer failed",
					"source_key", src.Key,
					"external_id", offer.ExternalID,
					"error", err,
				)
				continue
			}
			switch outcome.Action {
			case UpsertInserted:
				out.OffersInserted++
			case UpsertTermsUpdated:
				out.OffersUpdated++
			case UpsertSeenUnchanged:
				out.OffersUnchanged++
			case UpsertSkippedQueueFull:
				if out.SkippedQueueFull == 0 {
					p.logger.WarnContext(ctx, "moderation queue capacity reached for ingest; skipping new candidates",
						"source_key", src.Key,
					)
				}
				out.SkippedQueueFull++
			}
		}
	}

	if collected.Status == CollectStatusOK && collected.Snapshot != nil && collected.Snapshot.SnapshotComplete {
		ended, err := p.repo.EndMissingSnapshotOffers(ctx, src.AdapterKind, src.Key, seenExternalIDs, p.now())
		if err != nil {
			p.logger.WarnContext(ctx, "end missing snapshot offers failed",
				"source_key", src.Key,
				"error", err,
			)
		} else {
			out.OffersEnded += int(ended)
		}
	}
}

func (p *Pipeline) recordSourceFailure(
	ctx context.Context,
	src SourceConfig,
	resolver *MerchantResolver,
	status CollectStatus,
	cause error,
) {
	errMsg := truncateRunes(cause.Error(), 400)
	_, saveErr := p.repo.SaveSourceState(ctx, SourceStateUpdate{
		AdapterKind: src.AdapterKind,
		SourceKey:   src.Key,
		SourceName:  fallbackName(src.DisplayName, src.Key),
		SourceURL:   src.URL,
		MerchantID:  resolveSourceMerchantID(src, resolver),
		Status:      status,
		ErrorText:   &errMsg,
		SeenAt:      p.now(),
	})
	if saveErr != nil {
		p.logger.WarnContext(ctx, "save source failure state failed",
			"source_key", src.Key,
			"error", saveErr,
		)
	}
}

func accumulateSummary(total *RunSummary, src SourceSummary) {
	switch src.Status {
	case CollectStatusOK:
		total.SourcesOK++
	case CollectStatusUnchanged:
		total.SourcesUnchanged++
	case CollectStatusBlocked:
		total.SourcesBlocked++
	case CollectStatusError:
		total.SourcesFailed++
	}
	total.ItemsCollected += src.ItemsCollected
	total.OffersInserted += src.OffersInserted
	total.OffersUpdated += src.OffersUpdated
	total.OffersUnchanged += src.OffersUnchanged
	total.OffersEnded += src.OffersEnded
	total.FilteredPersonal += src.FilteredPersonal
	total.SkippedNoCode += src.SkippedNoCode
	total.SkippedNoMerchant += src.SkippedNoMerchant
	total.SkippedInvalid += src.SkippedInvalid
	total.SkippedQueueFull += src.SkippedQueueFull
	if src.PageTermsChanged {
		total.PageChanges++
	}
}

func resolveSourceMerchantID(src SourceConfig, resolver *MerchantResolver) *uuid.UUID {
	resolved, ok := resolver.Resolve(src.DisplayName, "", []string{src.URL}, src.Defaults)
	if !ok {
		return nil
	}
	return resolved.MerchantID
}

func fallbackName(name, key string) string {
	if trimmed := strings.TrimSpace(name); trimmed != "" {
		return trimmed
	}
	return key
}
