package verification

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/lDizil/promocode-checker/backend/internal/farmclient"
)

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

func buildSubmitRequest(
	target OfferTarget,
	merchantSlug, idempotencyKey string,
	checkCtx checkContext,
	priority string,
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
		Platform:       checkCtx.Platform,
		CustomerType:   checkCtx.CustomerType,
		Region:         checkCtx.Region,
		BasketHint:     hint,
		Priority:       priority,
		TimeoutSec:     timeoutSec,
	}
}

func buildFinalizeParams(
	record CheckRecord,
	farmStatus farmclient.CheckStatusResponse,
	cacheTTL time.Duration,
	now time.Time,
) (FinalizeCheckParams, error) {
	status, inconclusiveReason := resolveOutcomeStatus(farmStatus)
	isDecisive := status == StatusApplied || status == StatusRejected

	recCtx := checkContextFromRecord(record)
	ctxPayload := checkResultContext{
		CustomerType: firstNonEmpty(farmStatus.CustomerType, recCtx.CustomerType),
		Platform:     firstNonEmpty(farmStatus.Platform, recCtx.Platform),
		Region:       firstNonEmpty(farmStatus.Region, recCtx.Region),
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
		CheckID:      record.ID,
		OfferID:      record.PromoCodeID,
		Status:       status,
		ResultJSON:   resultJSON,
		HistoryJSON:  historyJSON,
		HistoryTitle: historyTitle,
		HistoryDesc:  historyDesc,
		StartedAt:    startedAt,
		FinishedAt:   finishedAt,
		ExpiresAt:    expiresAt,
		Now:          now,
		IsDecisive:   isDecisive,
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

func marshalInconclusiveResult(checkCtx checkContext, reasonCode, inconclusiveReason string) (json.RawMessage, error) {
	payload := checkResultPayload{
		Context: checkResultContext{
			CustomerType: checkCtx.CustomerType,
			Platform:     checkCtx.Platform,
			Region:       checkCtx.Region,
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
