package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/lDizil/promocode-checker/backend/internal/guest"
	"github.com/lDizil/promocode-checker/backend/internal/httpapi/oas"
	"github.com/lDizil/promocode-checker/backend/internal/ratelimit"
	"github.com/lDizil/promocode-checker/backend/internal/verification"
)

const publicPersonalCodeForbiddenMessage = "Персональные и одноразовые промокоды нельзя проверять автоматически"

func publicCheckPostRateChecks(keys rateLimitKeys, sessionID *uuid.UUID) []ratelimit.Check {
	checks := make([]ratelimit.Check, 0, 5)
	if sessionID != nil {
		checks = append(checks, publicCheckSessionRateChecks(*sessionID)...)
	}
	checks = append(checks,
		ratelimit.Check{Scope: ratelimit.ScopeIP, Key: keys.ip, Policy: ratelimit.CheckIPHourlyPolicy},
		ratelimit.Check{Scope: ratelimit.ScopeIP, Key: keys.ip, Policy: ratelimit.CheckIPDailyPolicy},
		ratelimit.Check{Scope: ratelimit.ScopeSubnet, Key: keys.subnet, Policy: ratelimit.CheckSubnetHourlyPolicy},
	)
	return checks
}

func publicCheckSessionRateChecks(sessionID uuid.UUID) []ratelimit.Check {
	key := sessionID.String()
	return []ratelimit.Check{
		{Scope: ratelimit.ScopeSession, Key: key, Policy: ratelimit.CheckSessionHourlyPolicy},
		{Scope: ratelimit.ScopeSession, Key: key, Policy: ratelimit.CheckSessionDailyPolicy},
	}
}

func publicCheckStatusRateChecks(keys rateLimitKeys, sessionID *uuid.UUID) []ratelimit.Check {
	checks := make([]ratelimit.Check, 0, 3)
	if sessionID != nil {
		checks = append(checks, ratelimit.Check{
			Scope:  ratelimit.ScopeSession,
			Key:    sessionID.String(),
			Policy: ratelimit.CheckStatusSessionPolicy,
		})
	}
	checks = append(checks,
		ratelimit.Check{Scope: ratelimit.ScopeIP, Key: keys.ip, Policy: ratelimit.CheckStatusIPPolicy},
		ratelimit.Check{Scope: ratelimit.ScopeSubnet, Key: keys.subnet, Policy: ratelimit.CheckStatusSubnetPolicy},
	)
	return checks
}

func (h *handler) peekPreDBLimits(w http.ResponseWriter, r *http.Request, operation string, checks []ratelimit.Check) bool {
	if h.rateLimiter == nil {
		return true
	}
	var denied *ratelimit.Decision
	for _, check := range checks {
		dec, err := h.rateLimiter.Peek(r.Context(), check)
		if err != nil {
			h.logFailure(r.Context(), operation, "rate limit check failed", err)
			_ = writeJSON(w, http.StatusInternalServerError, oas.Error{Error: errInternalServerMessage})
			return false
		}
		if !dec.Allowed && (denied == nil || dec.RetryAfter > denied.RetryAfter) {
			d := dec
			denied = &d
		}
	}
	if denied != nil {
		writeTooManyRequests(w, *denied)
		return false
	}
	return true
}

func (h *handler) enforcePublicCheckLimits(w http.ResponseWriter, r *http.Request, keys rateLimitKeys) (*http.Request, bool) {
	if !h.peekPreDBLimits(w, r, oas.CreatePublicCheckOperation, publicCheckPostRateChecks(keys, nil)) {
		return r, false
	}
	ctx := r.Context()
	sessionID, rawToken, _, err := h.lookupGuestSession(ctx)
	if err != nil {
		h.logFailure(ctx, oas.CreatePublicCheckOperation, "guest session lookup failed", err)
		_ = writeJSON(w, http.StatusInternalServerError, oas.Error{Error: errInternalServerMessage})
		return r, false
	}
	nextReq := r.WithContext(withGuestLookupState(ctx, guestLookupState{
		sessionID: sessionID,
		rawToken:  rawToken,
		lookedUp:  true,
	}))
	return nextReq, h.allowRequest(w, nextReq, oas.CreatePublicCheckOperation, publicCheckPostRateChecks(keys, sessionID))
}

func (h *handler) enforcePublicCheckStatusLimits(w http.ResponseWriter, r *http.Request, keys rateLimitKeys) bool {
	if !h.peekPreDBLimits(w, r, oas.GetPublicCheckOperation, publicCheckStatusRateChecks(keys, nil)) {
		return false
	}
	ctx := r.Context()
	sessionID, _, shouldClearCookie, err := h.lookupGuestSession(ctx)
	if err != nil {
		h.logFailure(ctx, oas.GetPublicCheckOperation, "guest session lookup failed", err)
		_ = writeJSON(w, http.StatusInternalServerError, oas.Error{Error: errInternalServerMessage})
		return false
	}
	if !h.allowRequest(w, r, oas.GetPublicCheckOperation, publicCheckStatusRateChecks(keys, sessionID)) {
		return false
	}
	// BR-810 §2.3: clear malformed, duplicate, or expired pc_guest cookies on read-only status polling.
	if shouldClearCookie {
		setGuestCookie(ctx, h.clearGuestCookie())
	}
	return true
}

func (h *handler) ListPublicCheckMerchants(ctx context.Context) (oas.ListPublicCheckMerchantsRes, error) {
	svc, ok := h.requireVerification()
	if !ok {
		return &oas.PublicCheckMerchantsResponse{
			Enabled: false,
			Items:   []oas.PublicCheckMerchant{},
		}, nil
	}

	view, err := svc.ListPublicCheckMerchants(ctx)
	if err != nil {
		return nil, err
	}
	return publicCheckMerchantsDTO(view), nil
}

func (h *handler) CreatePublicCheck(ctx context.Context, req *oas.CreatePublicCheckRequest) (oas.CreatePublicCheckRes, error) {
	svc, ok := h.requireVerification()
	if !ok {
		return nil, errors.New(errVerificationNotConfigured)
	}
	if h.guest == nil {
		return nil, errors.New("guest session service not configured")
	}

	existingSessionID, matchedToken, err := h.resolveGuestSession(ctx)
	if err != nil {
		return nil, err
	}

	keys := clientRateLimitKeys(clientIPFromContext(ctx))
	input, prepared, err := h.buildStartPublicCheckInput(req, existingSessionID, keys)
	if err != nil {
		return nil, err
	}

	view, err := svc.StartPublicCheck(ctx, input)
	// If a lazy guest session was already committed before farm submission failed, still emit
	// pc_guest so the committed guest_sessions row is never orphaned.
	if err != nil && existingSessionID == nil && view.CreatedGuestSessionID != nil && *view.CreatedGuestSessionID != uuid.Nil {
		h.finalizePublicCheckGuest(ctx, existingSessionID, matchedToken, prepared, view.CreatedGuestSessionID)
	}
	if rlErr, isRL := errors.AsType[*rateLimitExceededError](err); isRL {
		return tooManyRequestsOAS(rlErr.decision), nil
	}
	if limitErr, isLimit := errors.AsType[*verification.ActiveCheckLimitError](err); isLimit {
		return tooManyRequestsOAS(activeCheckLimitDecision(limitErr)), nil
	}
	if errors.Is(err, verification.ErrPersonalCodeForbidden) {
		return &oas.CreatePublicCheckConflict{Error: publicPersonalCodeForbiddenMessage}, nil
	}
	if err != nil {
		return nil, err
	}

	h.finalizePublicCheckGuest(ctx, existingSessionID, matchedToken, prepared, view.CreatedGuestSessionID)
	dto := publicCheckDTO(view)
	if view.Cached || view.Coalesced {
		res := oas.CreatePublicCheckOK(dto)
		return &res, nil
	}
	res := oas.CreatePublicCheckAccepted(dto)
	return &res, nil
}

// GetPublicCheck polls check status strictly from Core DB using the random check UUID as a
// capability token (per DATABASE.md), allowing coalesced checks to be polled read-only without
// binding to a single guest session or exposing unrelated checks.
func (h *handler) GetPublicCheck(ctx context.Context, params oas.GetPublicCheckParams) (oas.GetPublicCheckRes, error) {
	svc, ok := h.requireVerification()
	if !ok {
		return nil, errors.New(errVerificationNotConfigured)
	}

	view, err := svc.GetPublicCheck(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	dto := publicCheckDTO(view)
	return &dto, nil
}

func (h *handler) buildStartPublicCheckInput(
	req *oas.CreatePublicCheckRequest,
	existingSessionID *uuid.UUID,
	keys rateLimitKeys,
) (verification.StartPublicCheckInput, guest.PreparedSession, error) {
	input := verification.StartPublicCheckInput{
		MerchantID:     req.MerchantID,
		Code:           req.Code,
		GuestSessionID: existingSessionID,
	}
	if req.Platform.Set {
		input.Platform = string(req.Platform.Value)
	}
	if req.CustomerType.Set {
		input.CustomerType = string(req.CustomerType.Value)
	}
	if req.Region.Set {
		input.Region = req.Region.Value
	}

	var prepared guest.PreparedSession
	if existingSessionID == nil {
		var prepErr error
		prepared, prepErr = h.guest.PrepareCreate()
		if prepErr != nil {
			return verification.StartPublicCheckInput{}, guest.PreparedSession{}, prepErr
		}
		input.NewGuestSession = &verification.NewGuestSessionParams{
			TokenHash: prepared.TokenHash[:],
			Now:       prepared.Now,
			ExpiresAt: prepared.ExpiresAt,
		}
	}

	// Atomically check global farm quota (cache-miss only) and guest_session_create inside the DB tx.
	input.AuthorizeNewCheck = func(txCtx context.Context, needsFarmSubmit, needsNewGuest bool) error {
		checks := make([]ratelimit.Check, 0, 5)
		if needsFarmSubmit {
			checks = append(checks, ratelimit.Check{
				Scope:  ratelimit.ScopeGlobal,
				Key:    "",
				Policy: ratelimit.CheckFarmGlobalPolicy,
			})
		}
		if needsNewGuest {
			checks = append(checks, guestCreateChecks(keys)...)
		}
		if len(checks) == 0 {
			return nil
		}
		dec, rlErr := h.rateLimiter.AllowAll(txCtx, checks)
		if rlErr != nil {
			return rlErr
		}
		if !dec.Allowed {
			return &rateLimitExceededError{decision: dec}
		}
		return nil
	}
	return input, prepared, nil
}

func (h *handler) finalizePublicCheckGuest(
	ctx context.Context,
	existingSessionID *uuid.UUID,
	matchedToken string,
	prepared guest.PreparedSession,
	createdSessionID *uuid.UUID,
) {
	if existingSessionID == nil {
		if createdSessionID != nil && *createdSessionID != uuid.Nil {
			if _, rlErr := h.rateLimiter.AllowAll(
				context.WithoutCancel(ctx),
				publicCheckSessionRateChecks(*createdSessionID),
			); rlErr != nil {
				h.logFailure(ctx, oas.CreatePublicCheckOperation, "public check lazy session rate limit record failed", rlErr)
			}
			setGuestCookie(ctx, h.newGuestCookie(prepared.RawToken, h.guestCookie.MaxAge))
		}
		return
	}

	res, err := h.guest.Resolve(ctx, matchedToken)
	if err != nil {
		h.logFailure(ctx, oas.CreatePublicCheckOperation, "refresh guest session after public check failed", err)
		return
	}
	if res.CookieAction == guest.CookieActionSet {
		setGuestCookie(ctx, h.newGuestCookie(res.RawToken, h.guestCookie.MaxAge))
	}
}

func activeCheckLimitDecision(limitErr *verification.ActiveCheckLimitError) ratelimit.Decision {
	retry := limitErr.RetryAfter
	if retry < time.Second {
		retry = verification.DefaultActiveCheckRetryAfter
	}
	switch limitErr.Scope {
	case verification.ActiveCheckLimitScopeDaily:
		return ratelimit.Decision{
			Allowed:    false,
			Policy:     ratelimit.CheckSessionDailyPolicy,
			Remaining:  0,
			RetryAfter: retry,
			ResetAfter: retry,
		}
	case verification.ActiveCheckLimitScopeGuest:
		return ratelimit.Decision{
			Allowed:    false,
			Policy:     ratelimit.CheckGuestActivePolicy,
			Remaining:  0,
			RetryAfter: retry,
			ResetAfter: max(retry, ratelimit.CheckGuestActivePolicy.Window),
		}
	default:
		return ratelimit.Decision{
			Allowed:    false,
			Policy:     ratelimit.CheckGlobalActivePolicy,
			Remaining:  0,
			RetryAfter: retry,
			ResetAfter: max(retry, ratelimit.CheckGlobalActivePolicy.Window),
		}
	}
}

func publicCheckMerchantsDTO(view verification.PublicCheckMerchantsView) *oas.PublicCheckMerchantsResponse {
	items := make([]oas.PublicCheckMerchant, len(view.Items))
	for i := range view.Items {
		m := &view.Items[i]
		platforms := make([]oas.FarmPlatform, 0, len(m.Platforms))
		for _, p := range m.Platforms {
			switch oas.FarmPlatform(p) {
			case oas.FarmPlatformWeb, oas.FarmPlatformMobileWeb, oas.FarmPlatformApp:
				platforms = append(platforms, oas.FarmPlatform(p))
			}
		}
		customerTypes := make([]oas.FarmCustomerType, 0, len(m.CustomerTypes))
		for _, ct := range m.CustomerTypes {
			switch oas.FarmCustomerType(ct) {
			case oas.FarmCustomerTypeAll, oas.FarmCustomerTypeNew, oas.FarmCustomerTypeExisting:
				customerTypes = append(customerTypes, oas.FarmCustomerType(ct))
			}
		}
		regions := make([]string, len(m.Regions))
		copy(regions, m.Regions)

		items[i] = oas.PublicCheckMerchant{
			ID:                  m.ID,
			Name:                m.Name,
			Slug:                m.Slug,
			SiteURL:             m.SiteURL,
			LogoURL:             nilString(m.LogoURL),
			VerificationEnabled: m.VerificationEnabled,
			Available:           m.Available,
			Platforms:           platforms,
			CustomerTypes:       customerTypes,
			Regions:             regions,
		}
	}
	return &oas.PublicCheckMerchantsResponse{
		Enabled: view.Enabled,
		Items:   items,
	}
}

func publicCheckDTO(view verification.PublicCheckView) oas.PublicCheckResponse {
	return oas.PublicCheckResponse{
		ID:                 view.ID,
		MerchantID:         view.MerchantID,
		MerchantName:       view.MerchantName,
		Code:               view.Code,
		OfferID:            optDTO(view.OfferID, oas.NewOptNilUUID),
		IsInCatalog:        view.IsInCatalog,
		Status:             oas.FarmCheckStatus(view.Status),
		Cached:             view.Cached,
		Coalesced:          view.Coalesced,
		Platform:           oas.FarmPlatform(view.Platform),
		CustomerType:       oas.FarmCustomerType(view.CustomerType),
		Region:             view.Region,
		Discount:           optPublicCheckDiscountDTO(view.Discount),
		RejectReason:       optDTO(view.RejectReason, oas.NewOptNilString),
		RawReason:          optDTO(view.RawReason, oas.NewOptNilString),
		InconclusiveReason: optDTO(view.InconclusiveReason, oas.NewOptNilString),
		ConditionsNote:     optDTO(view.ConditionsNote, oas.NewOptNilString),
		CreatedAt:          view.CreatedAt.UTC(),
		StartedAt:          optDTO(view.StartedAt, oas.NewOptNilDateTime),
		FinishedAt:         optDTO(view.FinishedAt, oas.NewOptNilDateTime),
	}
}

func optPublicCheckDiscountDTO(d *verification.CheckDiscount) oas.OptNilPublicCheckDiscount {
	if d == nil {
		return oas.OptNilPublicCheckDiscount{}
	}
	return oas.NewOptNilPublicCheckDiscount(oas.PublicCheckDiscount{
		Minor:    optDTO(d.Minor, oas.NewOptNilInt64),
		Currency: optStringAs(d.Currency, oas.NewOptNilCurrency),
		Percent:  optDTO(d.Percent, oas.NewOptNilFloat64),
	})
}
