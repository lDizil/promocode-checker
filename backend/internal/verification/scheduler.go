package verification

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/lDizil/promocode-checker/backend/internal/farmclient"
)

const (
	maxRecheckBatchSize       = 50
	maxRecheckActiveGlobalCap = 100
)

type RecheckConfig struct {
	FreshnessTTL    time.Duration
	BatchSize       int
	MaxActiveGlobal int
	Logger          *slog.Logger
	Now             func() time.Time
}

type RecheckCycleStats struct {
	Checked   int
	Coalesced int
	Skipped   int
	Errors    int
}

type RecheckScheduler struct {
	orchestrator    *Orchestrator
	freshnessTTL    time.Duration
	batchSize       int
	maxActiveGlobal int
	logger          *slog.Logger
	now             func() time.Time
}

func NewRecheckScheduler(orchestrator *Orchestrator, cfg RecheckConfig) *RecheckScheduler {
	freshnessTTL := cfg.FreshnessTTL
	if freshnessTTL <= 0 {
		freshnessTTL = DefaultRecheckFreshnessTTL
	}
	batchSize := cfg.BatchSize
	if batchSize <= 0 {
		batchSize = DefaultRecheckBatchSize
	}
	if batchSize > maxRecheckBatchSize {
		batchSize = maxRecheckBatchSize
	}
	maxActive := cfg.MaxActiveGlobal
	if maxActive <= 0 {
		maxActive = DefaultRecheckMaxActiveGlobal
	}
	if maxActive > maxRecheckActiveGlobalCap {
		maxActive = maxRecheckActiveGlobalCap
	}
	logger := cfg.Logger
	if logger == nil && orchestrator != nil {
		logger = orchestrator.logger
	}
	if logger == nil {
		logger = slog.Default()
	}
	nowFn := cfg.Now
	if nowFn == nil && orchestrator != nil {
		nowFn = orchestrator.now
	}
	if nowFn == nil {
		nowFn = time.Now
	}

	return &RecheckScheduler{
		orchestrator:    orchestrator,
		freshnessTTL:    freshnessTTL,
		batchSize:       batchSize,
		maxActiveGlobal: maxActive,
		logger:          logger,
		now:             nowFn,
	}
}

func (s *RecheckScheduler) RunRecheckCycle(ctx context.Context) (RecheckCycleStats, error) {
	if s == nil || s.orchestrator == nil || !s.orchestrator.Enabled() {
		return RecheckCycleStats{}, nil
	}

	caps, err := s.orchestrator.Capabilities(ctx)
	if err != nil {
		return RecheckCycleStats{}, err
	}
	availCaps, webSlugs, appSlugs := collectAvailableCapabilities(caps.Merchants)
	if len(webSlugs) == 0 && len(appSlugs) == 0 {
		return RecheckCycleStats{}, nil
	}

	activeCount, err := s.orchestrator.repo.CountActiveChecksGlobal(ctx)
	if err != nil {
		return RecheckCycleStats{}, err
	}
	headroom := s.maxActiveGlobal - int(activeCount)
	if headroom <= 0 {
		s.logger.InfoContext(
			ctx,
			"catalog recheck cycle deferred due to active check headroom",
			"active_checks", activeCount,
			"max_active_global", s.maxActiveGlobal,
		)
		return RecheckCycleStats{}, nil
	}

	now := s.now().UTC()
	limit := min(s.batchSize, headroom)
	candidates, err := s.orchestrator.repo.ListOffersDueForRecheck(ctx, ListOffersDueForRecheckParams{
		WebSlugs:    webSlugs,
		AppSlugs:    appSlugs,
		StaleBefore: now.Add(-s.freshnessTTL),
		Now:         now,
		Limit:       limit,
	})
	if err != nil {
		return RecheckCycleStats{}, err
	}

	var stats RecheckCycleStats
	for i := range candidates {
		if ctx.Err() != nil {
			return stats, ctx.Err()
		}
		s.processCandidate(ctx, candidates[i], availCaps, &stats)
	}

	s.logger.InfoContext(
		ctx,
		"catalog recheck cycle finished",
		"checked", stats.Checked,
		"coalesced", stats.Coalesced,
		"skipped", stats.Skipped,
		"errors", stats.Errors,
	)
	return stats, nil
}

func (s *RecheckScheduler) processCandidate(
	ctx context.Context,
	cand RecheckOfferCandidate,
	availCaps map[string]farmclient.MerchantCapability,
	stats *RecheckCycleStats,
) {
	capItem, ok := availCaps[cand.MerchantSlug]
	if !ok {
		stats.Skipped++
		return
	}
	platform, compatible := pickScheduledPlatform(cand.Platform, capItem.Platforms)
	if !compatible {
		stats.Skipped++
		return
	}
	customerType, ctCompatible := pickScheduledCustomerType(cand.CustomerType, capItem.CustomerTypes)
	if !ctCompatible {
		stats.Skipped++
		return
	}

	outcome, err := s.orchestrator.StartOfferCheck(ctx, StartOfferCheckInput{
		OfferID:      cand.OfferID,
		Platform:     platform,
		CustomerType: customerType,
		Priority:     farmclient.PriorityScheduled,
		ForceRefresh: false,
	})
	if err != nil {
		if isSkippableRecheckError(err) {
			stats.Skipped++
			return
		}
		stats.Errors++
		s.logger.WarnContext(
			ctx,
			"catalog recheck candidate failed",
			"offer_id", cand.OfferID.String(),
			"error_type", fmt.Sprintf("%T", err),
		)
		return
	}
	switch {
	case outcome.Cached:
		stats.Skipped++
	case outcome.Coalesced:
		stats.Coalesced++
	default:
		stats.Checked++
	}
}

func collectAvailableCapabilities(
	merchants []farmclient.MerchantCapability,
) (bySlug map[string]farmclient.MerchantCapability, webSlugs, appSlugs []string) {
	bySlug = make(map[string]farmclient.MerchantCapability, len(merchants))
	webSlugs = make([]string, 0, len(merchants))
	appSlugs = make([]string, 0, len(merchants))
	for i := range merchants {
		m := merchants[i]
		slug := strings.TrimSpace(m.MerchantSlug)
		if !m.Available || slug == "" {
			continue
		}
		bySlug[slug] = m
	}
	for slug := range bySlug {
		supported := filterAllowedPlatforms(bySlug[slug].Platforms)
		if len(supported) == 0 {
			webSlugs = append(webSlugs, slug)
			appSlugs = append(appSlugs, slug)
			continue
		}
		if slices.Contains(supported, farmclient.PlatformWeb) || slices.Contains(supported, farmclient.PlatformMobileWeb) {
			webSlugs = append(webSlugs, slug)
		}
		if slices.Contains(supported, farmclient.PlatformApp) {
			appSlugs = append(appSlugs, slug)
		}
	}
	slices.Sort(webSlugs)
	slices.Sort(appSlugs)
	return bySlug, webSlugs, appSlugs
}

func pickScheduledCustomerType(offerCustomerType string, capCustomerTypes []string) (string, bool) {
	supported := filterAllowedCustomerTypes(capCustomerTypes)
	if len(supported) == 0 {
		return resolveCustomerType("", offerCustomerType), true
	}

	switch strings.TrimSpace(offerCustomerType) {
	case "", "unknown", farmclient.CustomerTypeAll:
		if slices.Contains(supported, farmclient.CustomerTypeAll) {
			return farmclient.CustomerTypeAll, true
		}
		return supported[0], true
	case farmclient.CustomerTypeNew, farmclient.CustomerTypeExisting:
		target := strings.TrimSpace(offerCustomerType)
		if slices.Contains(supported, target) {
			return target, true
		}
		if slices.Contains(supported, farmclient.CustomerTypeAll) {
			return farmclient.CustomerTypeAll, true
		}
		return "", false
	default:
		if slices.Contains(supported, farmclient.CustomerTypeAll) {
			return farmclient.CustomerTypeAll, true
		}
		return supported[0], true
	}
}

func pickScheduledPlatform(offerPlatform string, capPlatforms []string) (string, bool) {
	supported := filterAllowedPlatforms(capPlatforms)
	if len(supported) == 0 {
		if offerPlatform == farmclient.PlatformApp {
			return farmclient.PlatformApp, true
		}
		return farmclient.PlatformWeb, true
	}

	switch offerPlatform {
	case farmclient.PlatformApp:
		if slices.Contains(supported, farmclient.PlatformApp) {
			return farmclient.PlatformApp, true
		}
		return "", false
	case farmclient.PlatformWeb:
		if slices.Contains(supported, farmclient.PlatformWeb) {
			return farmclient.PlatformWeb, true
		}
		if slices.Contains(supported, farmclient.PlatformMobileWeb) {
			return farmclient.PlatformMobileWeb, true
		}
		return "", false
	default:
		for _, preferred := range []string{farmclient.PlatformWeb, farmclient.PlatformMobileWeb, farmclient.PlatformApp} {
			if slices.Contains(supported, preferred) {
				return preferred, true
			}
		}
		return supported[0], true
	}
}

func isSkippableRecheckError(err error) bool {
	return errors.Is(err, ErrPersonalCodeForbidden) ||
		errors.Is(err, ErrVerificationDisabled) ||
		errors.Is(err, ErrMerchantArchived) ||
		errors.Is(err, ErrNotFound) ||
		errors.Is(err, ErrMerchantNotConfigured) ||
		errors.Is(err, ErrInvalidInput)
}
