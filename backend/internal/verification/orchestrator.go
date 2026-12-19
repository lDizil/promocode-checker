package verification

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/lDizil/promocode-checker/backend/internal/farmclient"
)

const (
	maxRegionLen          = 32
	maxReasonTextRunes    = 500
	detachedCleanupWindow = 5 * time.Second
)

type Config struct {
	CheckTimeout time.Duration
	CacheTTL     time.Duration
	Logger       *slog.Logger
	Now          func() time.Time
}

type Orchestrator struct {
	repo         Repository
	farm         farmclient.Client
	checkTimeout time.Duration
	cacheTTL     time.Duration
	logger       *slog.Logger
	now          func() time.Time
}

func NewOrchestrator(repo Repository, farm farmclient.Client, cfg Config) *Orchestrator {
	if farm == nil {
		farm = farmclient.NewDisabledClient()
	}
	checkTimeout := cfg.CheckTimeout
	if checkTimeout <= 0 {
		checkTimeout = DefaultCheckTimeout
	}
	cacheTTL := cfg.CacheTTL
	if cacheTTL <= 0 {
		cacheTTL = DefaultCacheTTL
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	return &Orchestrator{
		repo:         repo,
		farm:         farm,
		checkTimeout: checkTimeout,
		cacheTTL:     cacheTTL,
		logger:       logger,
		now:          nowFn,
	}
}

func (o *Orchestrator) Enabled() bool {
	return o != nil && o.farm != nil && o.farm.Enabled()
}

func (o *Orchestrator) Capabilities(ctx context.Context) (CapabilitiesView, error) {
	if !o.Enabled() {
		return CapabilitiesView{Enabled: false, Merchants: []farmclient.MerchantCapability{}}, nil
	}
	resp, err := o.farm.Capabilities(ctx)
	if err != nil {
		if errors.Is(err, farmclient.ErrFarmDisabled) {
			return CapabilitiesView{Enabled: false, Merchants: []farmclient.MerchantCapability{}}, nil
		}
		return CapabilitiesView{}, mapFarmClientError(err)
	}
	merchants := resp.Merchants
	if merchants == nil {
		merchants = []farmclient.MerchantCapability{}
	}
	return CapabilitiesView{
		Enabled:   true,
		Merchants: merchants,
	}, nil
}

func (o *Orchestrator) StartOfferCheck(ctx context.Context, input StartOfferCheckInput) (CheckOutcomeView, error) {
	normalized, err := normalizeStartInput(input)
	if err != nil {
		return CheckOutcomeView{}, err
	}

	target, err := o.repo.GetOfferVerificationTarget(ctx, normalized.OfferID)
	if err != nil {
		return CheckOutcomeView{}, err
	}
	if targetErr := validateOfferTarget(target); targetErr != nil {
		return CheckOutcomeView{}, targetErr
	}
	if !o.Enabled() {
		return CheckOutcomeView{}, ErrFarmDisabled
	}
	if target.MerchantSlug == nil || strings.TrimSpace(*target.MerchantSlug) == "" {
		return CheckOutcomeView{}, ErrMerchantNotConfigured
	}

	checkCtx := checkContext{
		Platform:     resolvePlatform(normalized.Platform, target.Platform),
		CustomerType: resolveCustomerType(normalized.CustomerType, target.CustomerType),
		Region:       normalized.Region,
	}
	merchantSlug := strings.TrimSpace(*target.MerchantSlug)
	now := o.now().UTC()
	newCheckID := uuid.New()
	idemKey := "check-" + newCheckID.String()

	reserved, err := o.repo.ReserveOrReuseOfferCheck(ctx, ReserveCheckParams{
		OfferID:        target.OfferID,
		MerchantSlug:   merchantSlug,
		Platform:       checkCtx.Platform,
		CustomerType:   checkCtx.CustomerType,
		Region:         checkCtx.Region,
		Priority:       normalized.Priority,
		ForceRefresh:   normalized.ForceRefresh,
		CacheTTL:       o.cacheTTL,
		Now:            now,
		NewCheckID:     newCheckID,
		IdempotencyKey: idemKey,
	})
	if err != nil {
		return CheckOutcomeView{}, err
	}
	if reserved.Cached || reserved.Coalesced {
		view := recordToOutcomeView(reserved.Record)
		view.Cached = reserved.Cached
		view.Coalesced = reserved.Coalesced
		return view, nil
	}

	attached, err := o.submitAndAttachFarmCheck(ctx, reserved.Record.ID, target, merchantSlug, idemKey, checkCtx, normalized.Priority)
	if err != nil {
		return CheckOutcomeView{}, err
	}
	return recordToOutcomeView(attached), nil
}

func (o *Orchestrator) submitAndAttachFarmCheck(
	ctx context.Context,
	checkID uuid.UUID,
	target OfferTarget,
	merchantSlug string,
	idemKey string,
	checkCtx checkContext,
	priority string,
) (CheckRecord, error) {
	submitReq := buildSubmitRequest(target, merchantSlug, idemKey, checkCtx, priority, o.checkTimeout)
	submitResp, submitErr := o.farm.SubmitCheck(ctx, submitReq)
	if submitErr != nil {
		inconclusiveReason := farmclient.InconclusiveReasonInternalError
		if errors.Is(submitErr, farmclient.ErrAdapterUnavailable) {
			inconclusiveReason = farmclient.InconclusiveReasonShopUnavailable
		}
		o.drainUnattachedCheck(ctx, checkID, checkCtx, "farm_submit_failed", inconclusiveReason)
		return CheckRecord{}, mapFarmClientError(submitErr)
	}

	attachCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), detachedCleanupWindow)
	defer cancel()
	attached, err := o.repo.AttachFarmJobID(attachCtx, checkID, submitResp.JobID, o.now().UTC())
	if err != nil {
		o.cancelOrphanFarmJob(ctx, checkID, submitResp.JobID)
		o.drainUnattachedCheck(ctx, checkID, checkCtx, "farm_attach_failed", farmclient.InconclusiveReasonInternalError)
		return CheckRecord{}, fmt.Errorf("attach farm job id: %w", err)
	}
	return attached, nil
}

func (o *Orchestrator) GetCheck(ctx context.Context, checkID uuid.UUID, refresh bool) (CheckOutcomeView, error) {
	record, err := o.repo.GetCheck(ctx, checkID)
	if err != nil {
		return CheckOutcomeView{}, err
	}
	if refresh && isActiveStatus(record.Status) && record.FarmJobID != nil && *record.FarmJobID != "" && o.Enabled() {
		return o.SyncCheck(ctx, checkID)
	}
	return recordToOutcomeView(record), nil
}

func (o *Orchestrator) CancelCheck(ctx context.Context, checkID uuid.UUID) (CheckOutcomeView, error) {
	record, err := o.repo.GetCheck(ctx, checkID)
	if err != nil {
		return CheckOutcomeView{}, err
	}
	if record.Status != StatusQueued {
		return CheckOutcomeView{}, ErrCheckNotCancellable
	}

	if record.FarmJobID != nil && *record.FarmJobID != "" && o.Enabled() {
		if _, cancelErr := o.farm.CancelCheck(ctx, *record.FarmJobID); cancelErr != nil {
			switch {
			case errors.Is(cancelErr, farmclient.ErrNotFound):
				// Already absent on farm; safe to cancel locally.
			case errors.Is(cancelErr, farmclient.ErrInvalidRequest), errors.Is(cancelErr, farmclient.ErrIdempotencyConflict):
				return CheckOutcomeView{}, ErrCheckNotCancellable
			default:
				return CheckOutcomeView{}, mapFarmClientError(cancelErr)
			}
		}
	}

	resultJSON, err := marshalInconclusiveResult(
		checkContextFromRecord(record),
		farmclient.InconclusiveReasonCancelled,
		farmclient.InconclusiveReasonCancelled,
	)
	if err != nil {
		return CheckOutcomeView{}, err
	}
	updated, err := o.repo.CancelQueuedCheck(ctx, checkID, resultJSON, o.now().UTC())
	if err != nil {
		return CheckOutcomeView{}, err
	}
	return recordToOutcomeView(updated), nil
}

func (o *Orchestrator) SyncCheck(ctx context.Context, checkID uuid.UUID) (CheckOutcomeView, error) {
	record, err := o.repo.GetCheck(ctx, checkID)
	if err != nil {
		return CheckOutcomeView{}, err
	}
	if isTerminalStatus(record.Status) || record.FarmJobID == nil || *record.FarmJobID == "" {
		return recordToOutcomeView(record), nil
	}
	if !o.Enabled() {
		return CheckOutcomeView{}, ErrFarmDisabled
	}

	farmStatus, err := o.farm.GetCheck(ctx, *record.FarmJobID)
	if err != nil {
		return CheckOutcomeView{}, mapFarmClientError(err)
	}

	now := o.now().UTC()
	switch farmStatus.Status {
	case farmclient.JobStatusQueued:
		_ = o.repo.TouchCheckUpdatedAt(ctx, record.ID, now)
		return recordToOutcomeView(record), nil
	case farmclient.JobStatusRunning:
		return o.syncRunningCheck(ctx, record, farmStatus, now)
	case farmclient.JobStatusCompleted, farmclient.JobStatusFailed, farmclient.JobStatusCancelled:
		return o.syncTerminalCheck(ctx, record, farmStatus, now)
	default:
		return CheckOutcomeView{}, fmt.Errorf("%w: unexpected farm check status %q", ErrAdapterUnavailable, farmStatus.Status)
	}
}

func (o *Orchestrator) SyncActiveChecks(ctx context.Context, limit int) (SyncBatchStats, error) {
	if !o.Enabled() {
		return SyncBatchStats{}, nil
	}
	if limit <= 0 {
		limit = DefaultPollBatch
	}

	now := o.now().UTC()
	drained, drainErr := o.repo.DrainAbandonedUnattachedChecks(ctx, now.Add(-DefaultAbandonedUnattachedAge), now)
	if drainErr != nil {
		o.logger.WarnContext(ctx, "drain abandoned unattached checks failed", "error_type", fmt.Sprintf("%T", drainErr))
	} else if drained > 0 {
		o.logger.WarnContext(ctx, "drained abandoned unattached checks", "drained_count", drained)
	}

	active, err := o.repo.ListActiveFarmChecks(ctx, limit)
	if err != nil {
		return SyncBatchStats{Abandoned: drained}, err
	}

	stats := SyncBatchStats{Checked: len(active), Abandoned: drained}
	for i := range active {
		if ctx.Err() != nil {
			return stats, ctx.Err()
		}
		if _, syncErr := o.SyncCheck(ctx, active[i].ID); syncErr != nil {
			stats.Failed++
			o.logger.WarnContext(ctx, "sync active farm check failed", "check_id", active[i].ID.String(), "error_type", fmt.Sprintf("%T", syncErr))
			continue
		}
		stats.Synced++
	}
	return stats, nil
}

func (o *Orchestrator) syncRunningCheck(
	ctx context.Context,
	record CheckRecord,
	farmStatus farmclient.CheckStatusResponse,
	now time.Time,
) (CheckOutcomeView, error) {
	startedAt := now
	if farmStatus.StartedAt != nil {
		startedAt = farmStatus.StartedAt.UTC()
	} else if record.StartedAt != nil {
		startedAt = record.StartedAt.UTC()
	}
	updated, err := o.repo.MarkCheckRunning(ctx, record.ID, startedAt, now)
	if err != nil {
		if errors.Is(err, ErrVerificationDisabled) || errors.Is(err, ErrMerchantArchived) {
			return o.drainBlockedQueuedCheck(ctx, record, err, now)
		}
		return CheckOutcomeView{}, err
	}
	return recordToOutcomeView(updated), nil
}

func (o *Orchestrator) syncTerminalCheck(
	ctx context.Context,
	record CheckRecord,
	farmStatus farmclient.CheckStatusResponse,
	now time.Time,
) (CheckOutcomeView, error) {
	params, err := buildFinalizeParams(record, farmStatus, o.cacheTTL, now)
	if err != nil {
		return CheckOutcomeView{}, err
	}
	finalized, err := o.repo.FinalizeCheck(ctx, params)
	if err != nil {
		if errors.Is(err, ErrVerificationDisabled) || errors.Is(err, ErrMerchantArchived) {
			return o.drainBlockedQueuedCheck(ctx, record, err, now)
		}
		return CheckOutcomeView{}, err
	}
	return recordToOutcomeView(finalized), nil
}

func (o *Orchestrator) drainBlockedQueuedCheck(ctx context.Context, record CheckRecord, blockErr error, now time.Time) (CheckOutcomeView, error) {
	reasonCode := "verification_disabled"
	if errors.Is(blockErr, ErrMerchantArchived) {
		reasonCode = "merchant_archived"
	}
	resultJSON, err := marshalInconclusiveResult(
		checkContextFromRecord(record),
		reasonCode,
		farmclient.InconclusiveReasonCancelled,
	)
	if err != nil {
		return CheckOutcomeView{}, err
	}
	drained, err := o.repo.CancelQueuedCheck(ctx, record.ID, resultJSON, now)
	if err != nil {
		return CheckOutcomeView{}, err
	}
	return recordToOutcomeView(drained), nil
}

func (o *Orchestrator) drainUnattachedCheck(
	ctx context.Context,
	checkID uuid.UUID,
	checkCtx checkContext,
	reasonCode, inconclusiveReason string,
) {
	resultJSON, err := marshalInconclusiveResult(checkCtx, reasonCode, inconclusiveReason)
	if err != nil {
		return
	}
	drainCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), detachedCleanupWindow)
	defer cancel()
	if _, markErr := o.repo.MarkCheckSubmitFailed(drainCtx, checkID, resultJSON, o.now().UTC()); markErr != nil {
		o.logger.ErrorContext(drainCtx, "failed to drain unattached queued check", "check_id", checkID.String(), "error_type", fmt.Sprintf("%T", markErr))
	}
}

func (o *Orchestrator) cancelOrphanFarmJob(ctx context.Context, checkID uuid.UUID, farmJobID string) {
	cancelCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), detachedCleanupWindow)
	defer cancel()
	if _, err := o.farm.CancelCheck(cancelCtx, farmJobID); err != nil && !errors.Is(err, farmclient.ErrNotFound) {
		o.logger.WarnContext(cancelCtx, "failed to cancel orphan farm job after attach error", "check_id", checkID.String(), "error_type", fmt.Sprintf("%T", err))
	}
}
