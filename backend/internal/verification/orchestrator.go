package verification

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/lDizil/promocode-checker/backend/internal/farmclient"
)

const (
	maxRegionLen          = 32
	maxReasonTextRunes    = 500
	submitFailDrainWindow = 5 * time.Second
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
		return CheckOutcomeView{}, fmt.Errorf("%w: merchant slug is not configured", ErrFarmDisabled)
	}

	platform := resolvePlatform(normalized.Platform, target.Platform)
	customerType := resolveCustomerType(normalized.CustomerType, target.CustomerType)
	merchantSlug := strings.TrimSpace(*target.MerchantSlug)
	now := o.now().UTC()
	newCheckID := uuid.New()
	idemKey := "check-" + newCheckID.String()

	reserved, err := o.repo.ReserveOrReuseOfferCheck(ctx, ReserveCheckParams{
		OfferID:        target.OfferID,
		MerchantSlug:   merchantSlug,
		Platform:       platform,
		CustomerType:   customerType,
		Region:         normalized.Region,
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

	submitReq := buildSubmitRequest(target, merchantSlug, idemKey, platform, customerType, normalized.Region, normalized.Priority, o.checkTimeout)
	submitResp, submitErr := o.farm.SubmitCheck(ctx, submitReq)
	if submitErr != nil {
		o.drainFailedSubmit(ctx, reserved.Record, platform, customerType, normalized.Region, submitErr)
		return CheckOutcomeView{}, mapFarmClientError(submitErr)
	}

	attached, err := o.repo.AttachFarmJobID(ctx, reserved.Record.ID, submitResp.JobID, o.now().UTC())
	if err != nil {
		return CheckOutcomeView{}, fmt.Errorf("attach farm job id: %w", err)
	}
	return recordToOutcomeView(attached), nil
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
		stringValue(record.RequestedCustomerType, farmclient.CustomerTypeAll),
		stringValue(record.RequestedPlatform, farmclient.PlatformWeb),
		stringValue(record.Region, DefaultRegion),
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
	active, err := o.repo.ListActiveFarmChecks(ctx, limit)
	if err != nil {
		return SyncBatchStats{}, err
	}

	stats := SyncBatchStats{Checked: len(active)}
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
		stringValue(record.RequestedCustomerType, farmclient.CustomerTypeAll),
		stringValue(record.RequestedPlatform, farmclient.PlatformWeb),
		stringValue(record.Region, DefaultRegion),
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

func (o *Orchestrator) drainFailedSubmit(ctx context.Context, record CheckRecord, platform, customerType, region string, submitErr error) {
	inconclusiveReason := farmclient.InconclusiveReasonInternalError
	if errors.Is(submitErr, farmclient.ErrAdapterUnavailable) {
		inconclusiveReason = farmclient.InconclusiveReasonShopUnavailable
	}
	resultJSON, err := marshalInconclusiveResult(customerType, platform, region, "farm_submit_failed", inconclusiveReason)
	if err != nil {
		return
	}
	drainCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), submitFailDrainWindow)
	defer cancel()
	if _, markErr := o.repo.MarkCheckSubmitFailed(drainCtx, record.ID, resultJSON, o.now().UTC()); markErr != nil {
		o.logger.ErrorContext(drainCtx, "failed to drain unsubmitted queued check", "check_id", record.ID.String(), "error_type", fmt.Sprintf("%T", markErr))
	}
}

var (
	allowedPlatforms     = []string{farmclient.PlatformWeb, farmclient.PlatformMobileWeb, farmclient.PlatformApp}
	allowedCustomerTypes = []string{farmclient.CustomerTypeAll, farmclient.CustomerTypeNew, farmclient.CustomerTypeExisting}
	allowedPriorities    = []string{farmclient.PriorityUserRequest, farmclient.PriorityScheduled, farmclient.PriorityAdmin}
)

func normalizeStartInput(input StartOfferCheckInput) (StartOfferCheckInput, error) {
	if input.OfferID == uuid.Nil {
		return StartOfferCheckInput{}, validationError("offer_id must be a valid UUID")
	}
	platform := strings.TrimSpace(input.Platform)
	if platform != "" && !slices.Contains(allowedPlatforms, platform) {
		return StartOfferCheckInput{}, validationError("platform must be web, mobile_web, or app")
	}
	customerType := strings.TrimSpace(input.CustomerType)
	if customerType != "" && !slices.Contains(allowedCustomerTypes, customerType) {
		return StartOfferCheckInput{}, validationError("customer_type must be all, new, or existing")
	}
	region := strings.TrimSpace(input.Region)
	if region == "" {
		region = DefaultRegion
	}
	if !validShortToken(region, maxRegionLen) {
		return StartOfferCheckInput{}, validationError("region must be a valid non-whitespace code up to 32 characters")
	}
	priority := strings.TrimSpace(input.Priority)
	if priority == "" {
		priority = farmclient.PriorityAdmin
	}
	if !slices.Contains(allowedPriorities, priority) {
		return StartOfferCheckInput{}, validationError("priority must be user_request, scheduled, or admin")
	}

	input.Platform = platform
	input.CustomerType = customerType
	input.Region = region
	input.Priority = priority
	return input, nil
}

func validateOfferTarget(target OfferTarget) error {
	if target.OfferType != "promo_code" || target.Code == nil || strings.TrimSpace(*target.Code) == "" {
		return validationError("only promo_code offers with a non-empty code can be verified")
	}
	if target.IsPersonal || target.IsOneTime {
		return ErrPersonalCodeForbidden
	}
	if target.MerchantID == nil {
		return validationError("offer must belong to a merchant before verification")
	}
	if target.MerchantArchivedAt != nil {
		return ErrMerchantArchived
	}
	if !target.VerificationEnabled {
		return ErrVerificationDisabled
	}
	return nil
}

func resolvePlatform(requested, offerPlatform string) string {
	if requested != "" {
		return requested
	}
	if offerPlatform == farmclient.PlatformApp {
		return farmclient.PlatformApp
	}
	return farmclient.PlatformWeb
}

func resolveCustomerType(requested, offerCustomerType string) string {
	if requested != "" {
		return requested
	}
	switch offerCustomerType {
	case farmclient.CustomerTypeNew, farmclient.CustomerTypeExisting:
		return offerCustomerType
	default:
		return farmclient.CustomerTypeAll
	}
}

func buildSubmitRequest(
	target OfferTarget,
	merchantSlug, idempotencyKey, platform, customerType, region, priority string,
	timeout time.Duration,
) farmclient.SubmitCheckRequest {
	var hint *farmclient.BasketHint
	var categories []string
	switch {
	case len(target.IncludeProducts) > 0:
		categories = append([]string(nil), target.IncludeProducts...)
	case target.Category != nil && strings.TrimSpace(*target.Category) != "":
		categories = []string{strings.TrimSpace(*target.Category)}
	}
	if target.MinOrderMinor != nil || len(categories) > 0 {
		currency := ""
		if target.MinOrderCurrency != nil && strings.TrimSpace(*target.MinOrderCurrency) != "" {
			currency = strings.TrimSpace(*target.MinOrderCurrency)
		} else if target.MinOrderMinor != nil {
			currency = "RUB"
		}
		hint = &farmclient.BasketHint{
			MinOrderMinor: target.MinOrderMinor,
			Currency:      currency,
			Categories:    categories,
		}
	}

	timeoutSec := max(1, int(timeout/time.Second))
	return farmclient.SubmitCheckRequest{
		IdempotencyKey: idempotencyKey,
		MerchantSlug:   merchantSlug,
		Code:           strings.TrimSpace(*target.Code),
		Platform:       platform,
		CustomerType:   customerType,
		Region:         region,
		BasketHint:     hint,
		Priority:       priority,
		TimeoutSec:     timeoutSec,
	}
}

type checkResultPayload struct {
	Context            checkResultContext `json:"context"`
	Discount           *CheckDiscount     `json:"discount,omitempty"`
	RejectReason       *string            `json:"reject_reason,omitempty"`
	RawReason          *string            `json:"raw_reason,omitempty"`
	InconclusiveReason *string            `json:"inconclusive_reason,omitempty"`
	ReasonCode         *string            `json:"reason_code,omitempty"`
	ConditionsNote     *string            `json:"conditions_note,omitempty"`
}

type checkResultContext struct {
	CustomerType string `json:"customer_type"`
	Platform     string `json:"platform"`
	Region       string `json:"region,omitempty"`
}

type checkHistoryPayload struct {
	Method         string             `json:"method"`
	Status         string             `json:"status"`
	Context        checkResultContext `json:"context"`
	Discount       *CheckDiscount     `json:"discount,omitempty"`
	RejectReason   *string            `json:"reject_reason,omitempty"`
	ConditionsNote *string            `json:"conditions_note,omitempty"`
}

func buildFinalizeParams(
	record CheckRecord,
	farmStatus farmclient.CheckStatusResponse,
	cacheTTL time.Duration,
	now time.Time,
) (FinalizeCheckParams, error) {
	status, inconclusiveReason := resolveOutcomeStatus(farmStatus)
	isDecisive := status == StatusApplied || status == StatusRejected

	ctxPayload := checkResultContext{
		CustomerType: firstNonEmpty(farmStatus.CustomerType, stringValue(record.RequestedCustomerType, farmclient.CustomerTypeAll)),
		Platform:     firstNonEmpty(farmStatus.Platform, stringValue(record.RequestedPlatform, farmclient.PlatformWeb)),
		Region:       firstNonEmpty(farmStatus.Region, stringValue(record.Region, DefaultRegion)),
	}
	discount := extractCheckDiscount(farmStatus)
	conditionsNote := trimOptional(farmStatus.AppliedConditionsNote, maxReasonTextRunes)
	rejectReason, rawReason, reasonCode := extractOutcomeReasons(status, farmStatus, inconclusiveReason)

	resultJSON, err := json.Marshal(checkResultPayload{
		Context:            ctxPayload,
		Discount:           discount,
		RejectReason:       rejectReason,
		RawReason:          rawReason,
		InconclusiveReason: inconclusiveReason,
		ReasonCode:         reasonCode,
		ConditionsNote:     conditionsNote,
	})
	if err != nil {
		return FinalizeCheckParams{}, fmt.Errorf("marshal check result: %w", err)
	}

	startedAt, finishedAt := resolveCheckTimestamps(record, farmStatus, isDecisive, now)
	var expiresAt *time.Time
	var historyJSON json.RawMessage
	var historyTitle string
	var historyDesc *string
	if isDecisive {
		exp := finishedAt.Add(cacheTTL)
		expiresAt = &exp
		historyTitle, historyDesc, historyJSON, err = buildDecisiveHistory(status, ctxPayload, discount, rejectReason, rawReason, conditionsNote)
		if err != nil {
			return FinalizeCheckParams{}, err
		}
	}

	return FinalizeCheckParams{
		CheckID:        record.ID,
		OfferID:        record.PromoCodeID,
		Status:         status,
		ResultJSON:     resultJSON,
		HistoryJSON:    historyJSON,
		HistoryTitle:   historyTitle,
		HistoryDesc:    historyDesc,
		StartedAt:      startedAt,
		FinishedAt:     finishedAt,
		ExpiresAt:      expiresAt,
		Now:            now,
		IsDecisive:     isDecisive,
		Discount:       discount,
		RejectReason:   rejectReason,
		ConditionsNote: conditionsNote,
	}, nil
}

func extractCheckDiscount(farmStatus farmclient.CheckStatusResponse) *CheckDiscount {
	if farmStatus.DiscountMinor == nil && farmStatus.DiscountPercent == nil &&
		(farmStatus.Currency == nil || strings.TrimSpace(*farmStatus.Currency) == "") {
		return nil
	}
	return &CheckDiscount{
		Minor:    farmStatus.DiscountMinor,
		Currency: trimOptional(farmStatus.Currency, 8),
		Percent:  farmStatus.DiscountPercent,
	}
}

func extractOutcomeReasons(
	status string,
	farmStatus farmclient.CheckStatusResponse,
	inconclusiveReason *string,
) (rejectReason, rawReason, reasonCode *string) {
	switch status {
	case StatusRejected:
		rejectReason = trimOptional(farmStatus.RejectReason, 64)
		if rejectReason == nil {
			def := farmclient.RejectReasonOther
			rejectReason = &def
		}
		rawReason = trimOptional(farmStatus.RawReason, maxReasonTextRunes)
		return rejectReason, rawReason, rejectReason
	case StatusInconclusive:
		return nil, nil, inconclusiveReason
	default:
		return nil, nil, nil
	}
}

func resolveCheckTimestamps(
	record CheckRecord,
	farmStatus farmclient.CheckStatusResponse,
	isDecisive bool,
	now time.Time,
) (startedAt *time.Time, finishedAt time.Time) {
	finishedAt = now
	if farmStatus.FinishedAt != nil {
		finishedAt = farmStatus.FinishedAt.UTC()
	}
	switch {
	case farmStatus.StartedAt != nil:
		s := farmStatus.StartedAt.UTC()
		startedAt = &s
	case record.StartedAt != nil:
		s := record.StartedAt.UTC()
		startedAt = &s
	case isDecisive:
		s := record.CreatedAt.UTC()
		if s.After(finishedAt) {
			s = finishedAt
		}
		startedAt = &s
	}
	if startedAt != nil && finishedAt.Before(*startedAt) {
		finishedAt = *startedAt
	}
	return startedAt, finishedAt
}

func buildDecisiveHistory(
	status string,
	ctxPayload checkResultContext,
	discount *CheckDiscount,
	rejectReason, rawReason, conditionsNote *string,
) (title string, desc *string, payload json.RawMessage, err error) {
	title = "Автопроверка в корзине: применился"
	desc = conditionsNote
	if status == StatusRejected {
		title = "Автопроверка в корзине: отклонён"
		if rawReason != nil {
			desc = rawReason
		} else {
			desc = rejectReason
		}
	}
	raw, err := json.Marshal(checkHistoryPayload{
		Method:         MethodCartTest,
		Status:         status,
		Context:        ctxPayload,
		Discount:       discount,
		RejectReason:   rejectReason,
		ConditionsNote: conditionsNote,
	})
	if err != nil {
		return "", nil, nil, fmt.Errorf("marshal check history: %w", err)
	}
	return title, desc, raw, nil
}

func resolveOutcomeStatus(farmStatus farmclient.CheckStatusResponse) (status string, inconclusiveReason *string) {
	switch farmStatus.Status {
	case farmclient.JobStatusCancelled:
		reason := trimOptional(farmStatus.InconclusiveReason, 64)
		if reason == nil {
			def := farmclient.InconclusiveReasonCancelled
			reason = &def
		}
		return StatusInconclusive, reason
	case farmclient.JobStatusFailed:
		reason := trimOptional(farmStatus.InconclusiveReason, 64)
		if reason == nil {
			def := farmclient.InconclusiveReasonInternalError
			reason = &def
		}
		return StatusInconclusive, reason
	default:
		if farmStatus.Outcome != nil {
			switch strings.TrimSpace(*farmStatus.Outcome) {
			case farmclient.OutcomeApplied:
				return StatusApplied, nil
			case farmclient.OutcomeRejected:
				return StatusRejected, nil
			}
		}
		reason := trimOptional(farmStatus.InconclusiveReason, 64)
		if reason == nil {
			def := farmclient.InconclusiveReasonInternalError
			reason = &def
		}
		return StatusInconclusive, reason
	}
}

func marshalInconclusiveResult(customerType, platform, region, reasonCode, inconclusiveReason string) (json.RawMessage, error) {
	payload := checkResultPayload{
		Context: checkResultContext{
			CustomerType: customerType,
			Platform:     platform,
			Region:       region,
		},
		InconclusiveReason: &inconclusiveReason,
		ReasonCode:         &reasonCode,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal inconclusive check result: %w", err)
	}
	return raw, nil
}

func recordToOutcomeView(rec CheckRecord) CheckOutcomeView {
	var parsed checkResultPayload
	if len(rec.Result) > 0 {
		_ = json.Unmarshal(rec.Result, &parsed)
	}

	platform := firstNonEmpty(stringValue(rec.RequestedPlatform, ""), parsed.Context.Platform, farmclient.PlatformWeb)
	if !slices.Contains(allowedPlatforms, platform) {
		platform = farmclient.PlatformWeb
	}
	customerType := firstNonEmpty(stringValue(rec.RequestedCustomerType, ""), parsed.Context.CustomerType, farmclient.CustomerTypeAll)
	if !slices.Contains(allowedCustomerTypes, customerType) {
		customerType = farmclient.CustomerTypeAll
	}
	region := firstNonEmpty(stringValue(rec.Region, ""), parsed.Context.Region, DefaultRegion)

	return CheckOutcomeView{
		ID:                 rec.ID,
		OfferID:            rec.PromoCodeID,
		MerchantSlug:       stringValue(rec.MerchantSlug, ""),
		FarmJobID:          rec.FarmJobID,
		Method:             rec.Method,
		Status:             rec.Status,
		Platform:           platform,
		CustomerType:       customerType,
		Region:             region,
		Discount:           parsed.Discount,
		RejectReason:       parsed.RejectReason,
		RawReason:          parsed.RawReason,
		InconclusiveReason: parsed.InconclusiveReason,
		ConditionsNote:     parsed.ConditionsNote,
		CreatedAt:          rec.CreatedAt.UTC(),
		StartedAt:          utcPtr(rec.StartedAt),
		FinishedAt:         utcPtr(rec.FinishedAt),
	}
}

func mapFarmClientError(err error) error {
	switch {
	case errors.Is(err, farmclient.ErrFarmDisabled):
		return ErrFarmDisabled
	case errors.Is(err, farmclient.ErrInvalidRequest):
		return fmt.Errorf("%w: %w", ErrInvalidInput, err)
	case errors.Is(err, farmclient.ErrNotFound):
		return fmt.Errorf("%w: %w", ErrNotFound, err)
	case errors.Is(err, farmclient.ErrAdapterUnavailable),
		errors.Is(err, farmclient.ErrUnauthorized),
		errors.Is(err, farmclient.ErrIdempotencyConflict),
		errors.Is(err, farmclient.ErrUnavailable):
		return fmt.Errorf("%w: %w", ErrAdapterUnavailable, err)
	default:
		return err
	}
}

func validShortToken(val string, maxLen int) bool {
	if val == "" || !utf8.ValidString(val) || utf8.RuneCountInString(val) > maxLen {
		return false
	}
	return !strings.ContainsFunc(val, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	})
}

func trimOptional(ptr *string, maxRunes int) *string {
	if ptr == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*ptr)
	if trimmed == "" {
		return nil
	}
	runes := []rune(trimmed)
	if len(runes) > maxRunes {
		trimmed = string(runes[:maxRunes])
	}
	return &trimmed
}

func stringValue(ptr *string, fallback string) string {
	if ptr == nil || strings.TrimSpace(*ptr) == "" {
		return fallback
	}
	return strings.TrimSpace(*ptr)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	v := t.UTC()
	return &v
}
