package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/netip"

	"github.com/google/uuid"

	"github.com/lDizil/promocode-checker/backend/internal/auth"
	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/guest"
	"github.com/lDizil/promocode-checker/backend/internal/httpapi/oas"
	"github.com/lDizil/promocode-checker/backend/internal/ratelimit"
)

const errSubmissionsNotConfigured = "submissions service not configured"

type submissionGuestContextKey struct{}

type submissionGuestState struct {
	sessionID *uuid.UUID
	rawToken  string
	lookedUp  bool
}

type rateLimitExceededError struct {
	decision ratelimit.Decision
}

func (e *rateLimitExceededError) Error() string {
	return "rate limit exceeded"
}

func withSubmissionGuestState(ctx context.Context, state submissionGuestState) context.Context {
	return context.WithValue(ctx, submissionGuestContextKey{}, state)
}

func submissionGuestStateFromContext(ctx context.Context) (submissionGuestState, bool) {
	if ctx == nil {
		return submissionGuestState{}, false
	}
	state, ok := ctx.Value(submissionGuestContextKey{}).(submissionGuestState)
	return state, ok && state.lookedUp
}

func submissionRateChecks(ipKey, subnetKey string, sessionID *uuid.UUID) []ratelimit.Check {
	checks := make([]ratelimit.Check, 0, 6)
	if sessionID != nil {
		key := sessionID.String()
		checks = append(checks,
			ratelimit.Check{Scope: ratelimit.ScopeSession, Key: key, Policy: ratelimit.SubmissionSessionHourlyPolicy},
			ratelimit.Check{Scope: ratelimit.ScopeSession, Key: key, Policy: ratelimit.SubmissionSessionDailyPolicy},
		)
	}
	checks = append(checks,
		ratelimit.Check{Scope: ratelimit.ScopeIP, Key: ipKey, Policy: ratelimit.SubmissionIPHourlyPolicy},
		ratelimit.Check{Scope: ratelimit.ScopeIP, Key: ipKey, Policy: ratelimit.SubmissionIPDailyPolicy},
		ratelimit.Check{Scope: ratelimit.ScopeSubnet, Key: subnetKey, Policy: ratelimit.SubmissionSubnetHourlyPolicy},
		ratelimit.Check{Scope: ratelimit.ScopeGlobal, Key: "", Policy: ratelimit.SubmissionGlobalHourlyPolicy},
	)
	return checks
}

func (h *handler) enforceSubmissionLimits(w http.ResponseWriter, r *http.Request, ipKey, subnetKey string) (*http.Request, bool) {
	ctx := r.Context()
	sessionID, rawToken, err := h.lookupSubmissionGuest(ctx)
	if err != nil {
		h.logFailure(ctx, oas.CreateSubmissionOperation, "guest session lookup failed", err)
		_ = writeJSON(w, http.StatusInternalServerError, oas.Error{Error: errInternalServerMessage})
		return r, false
	}
	nextReq := r.WithContext(withSubmissionGuestState(ctx, submissionGuestState{
		sessionID: sessionID,
		rawToken:  rawToken,
		lookedUp:  true,
	}))
	return nextReq, h.allowRequest(w, nextReq, oas.CreateSubmissionOperation, submissionRateChecks(ipKey, subnetKey, sessionID))
}

func (h *handler) requireSubmissions() (Submissions, bool) {
	if h.submissions == nil {
		return nil, false
	}
	return h.submissions, true
}

func (h *handler) CheckOfferDuplicate(ctx context.Context, params oas.CheckOfferDuplicateParams) (oas.CheckOfferDuplicateRes, error) {
	submissions, ok := h.requireSubmissions()
	if !ok {
		return nil, errors.New(errSubmissionsNotConfigured)
	}

	res, err := submissions.CheckDuplicate(ctx, params.Merchant.Value, params.Code.Value)
	if err != nil {
		return nil, err
	}
	if res.Duplicate == nil {
		return &oas.DuplicateCheckResponse{Duplicate: oas.NilDuplicateOffer{Null: true}}, nil
	}
	d := res.Duplicate
	return &oas.DuplicateCheckResponse{
		Duplicate: oas.NewNilDuplicateOffer(oas.DuplicateOffer{
			ID:            d.ID,
			MerchantSlug:  d.MerchantSlug,
			Code:          d.Code,
			Score:         nilInt32(d.Score),
			LastCheckedAt: nilDateTime(d.LastCheckedAt),
		}),
	}, nil
}

func (h *handler) CreateSubmission(ctx context.Context, request *oas.SubmissionCreateRequest) (oas.CreateSubmissionRes, error) {
	submissions, ok := h.requireSubmissions()
	if !ok {
		return nil, errors.New(errSubmissionsNotConfigured)
	}
	if h.guest == nil {
		return nil, errors.New("guest session service not configured")
	}

	normalized, err := catalog.ValidateSubmissionInput(submissionInputFromDTO(request))
	if err != nil {
		return nil, err
	}

	existingSessionID, matchedToken, err := h.resolveSubmissionGuest(ctx)
	if err != nil {
		return nil, err
	}

	ipKey, subnetKey := submissionClientRateKeys(ctx)
	cmd, prepared, err := h.buildCreateSubmissionCommand(normalized, existingSessionID, ipKey, subnetKey)
	if err != nil {
		return nil, err
	}

	created, err := submissions.CreateSubmission(ctx, cmd)
	if rlErr, isRL := errors.AsType[*rateLimitExceededError](err); isRL {
		return tooManyRequestsOAS(rlErr.decision), nil
	}
	if quotaErr, isQuota := errors.AsType[*catalog.QuotaExceededError](err); isQuota {
		return tooManyRequestsOAS(ratelimit.Decision{
			Allowed:    false,
			Policy:     ratelimit.SubmissionSessionDailyPolicy,
			RetryAfter: quotaErr.RetryAfter,
			ResetAfter: quotaErr.RetryAfter,
		}), nil
	}
	if err != nil {
		return nil, err
	}

	h.finalizeSubmissionGuestCookie(ctx, existingSessionID, matchedToken, prepared)
	return &oas.SubmissionCreateResponse{
		ID:           created.ID,
		Status:       oas.SubmissionCreateResponseStatusPending,
		MerchantName: created.SubmittedMerchant,
		MerchantSlug: nilString(created.MerchantSlug),
	}, nil
}

func submissionClientRateKeys(ctx context.Context) (ipKey, subnetKey string) {
	var clientIP netip.Addr
	if resolvedIP, ok := clientIPFromContext(ctx); ok {
		clientIP = resolvedIP
	}
	return clientRateLimitKeys(clientIP)
}

func (h *handler) resolveSubmissionGuest(ctx context.Context) (sessionID *uuid.UUID, matchedToken string, err error) {
	if cached, ok := submissionGuestStateFromContext(ctx); ok {
		return cached.sessionID, cached.rawToken, nil
	}
	return h.lookupSubmissionGuest(ctx)
}

func (h *handler) lookupSubmissionGuest(ctx context.Context) (sessionID *uuid.UUID, matchedToken string, err error) {
	if h.guest == nil {
		return nil, "", nil
	}
	cookieInput, _ := guest.CookieInputFromContext(ctx)
	if cookieInput.State != guest.CookieValid {
		return nil, "", nil
	}
	session, err := h.guest.Lookup(ctx, cookieInput.RawToken)
	if errors.Is(err, guest.ErrSessionNotFound) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	id := session.ID
	return &id, cookieInput.RawToken, nil
}

func (h *handler) buildCreateSubmissionCommand(
	normalized catalog.NormalizedSubmissionInput,
	existingSessionID *uuid.UUID,
	ipKey, subnetKey string,
) (catalog.CreateSubmissionCommand, guest.PreparedSession, error) {
	cmd := catalog.CreateSubmissionCommand{
		Input:          normalized,
		GuestSessionID: existingSessionID,
	}
	if existingSessionID != nil {
		return cmd, guest.PreparedSession{}, nil
	}

	prepared, err := h.guest.PrepareCreate()
	if err != nil {
		return catalog.CreateSubmissionCommand{}, guest.PreparedSession{}, err
	}
	cmd.Now = prepared.Now
	cmd.NewGuestSession = &catalog.NewGuestSessionParams{
		TokenHash: prepared.TokenHash[:],
		Now:       prepared.Now,
		ExpiresAt: prepared.ExpiresAt,
	}
	// Check and charge guest_session_create only inside the DB transaction right before INSERT INTO guest_sessions.
	cmd.AuthorizeNewGuest = func(txCtx context.Context) error {
		dec, rlErr := h.rateLimiter.AllowAll(txCtx, guestCreateChecks(ipKey, subnetKey))
		if rlErr != nil {
			return rlErr
		}
		if !dec.Allowed {
			return &rateLimitExceededError{decision: dec}
		}
		return nil
	}
	return cmd, prepared, nil
}

func (h *handler) finalizeSubmissionGuestCookie(
	ctx context.Context,
	existingSessionID *uuid.UUID,
	matchedToken string,
	prepared guest.PreparedSession,
) {
	if existingSessionID == nil {
		setGuestCookie(ctx, h.newGuestCookie(prepared.RawToken, h.guestCookie.MaxAge))
		return
	}
	res, err := h.guest.Resolve(ctx, matchedToken)
	if err != nil {
		h.logFailure(ctx, oas.CreateSubmissionOperation, "refresh guest session after submission failed", err)
		return
	}
	if res.CookieAction == guest.CookieActionSet {
		setGuestCookie(ctx, h.newGuestCookie(res.RawToken, h.guestCookie.MaxAge))
	}
}

func submissionInputFromDTO(req *oas.SubmissionCreateRequest) catalog.SubmissionInput {
	selfChecked := "no"
	if req.SelfChecked.Set {
		selfChecked = string(req.SelfChecked.Value)
	}
	return catalog.SubmissionInput{
		MerchantName:   req.MerchantName,
		MerchantSlug:   optionalValue(req.MerchantSlug.Get()),
		Code:           req.Code,
		Value:          req.Value,
		FirstOrderOnly: req.FirstOrderOnly.Value,
		MinOrder:       optionalValue(req.MinOrder.Get()),
		CategoriesNote: optionalValue(req.CategoriesNote.Get()),
		AppOnly:        req.AppOnly.Value,
		ExpiresAt:      optionalValue(req.ExpiresAt.Get()),
		SourceKind:     string(req.SourceKind),
		SourceURL:      optionalValue(req.SourceURL.Get()),
		SelfChecked:    selfChecked,
		NotPersonal:    req.NotPersonal,
	}
}

func (h *handler) ListAdminSubmissions(ctx context.Context, params oas.ListAdminSubmissionsParams) (oas.ListAdminSubmissionsRes, error) {
	submissions, ok := h.requireSubmissions()
	if !ok {
		return nil, errors.New(errSubmissionsNotConfigured)
	}

	result, err := submissions.ListAdminSubmissions(ctx, catalog.AdminSubmissionFilter{
		Page:              catalog.Page{Limit: params.Limit.Value, Offset: params.Offset.Value},
		Status:            string(params.Status.Value),
		MerchantID:        optionalValue(params.MerchantID.Get()),
		PersonalSuspected: optionalValue(params.PersonalSuspected.Get()),
		Query:             params.Search.Value,
	})
	if err != nil {
		return nil, err
	}

	items := make([]oas.AdminSubmission, len(result.Items))
	for i := range result.Items {
		items[i] = adminSubmissionDTO(result.Items[i])
	}
	return &oas.AdminSubmissionPage{
		Items:   items,
		Total:   result.Total,
		Limit:   result.Limit,
		Offset:  result.Offset,
		HasMore: result.HasMore,
	}, nil
}

func (h *handler) GetAdminSubmission(ctx context.Context, params oas.GetAdminSubmissionParams) (oas.GetAdminSubmissionRes, error) {
	submissions, ok := h.requireSubmissions()
	if !ok {
		return nil, errors.New(errSubmissionsNotConfigured)
	}

	sub, err := submissions.GetAdminSubmission(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	dto := adminSubmissionDTO(sub)
	return &dto, nil
}

func (h *handler) PublishAdminSubmission(
	ctx context.Context,
	request *oas.PublishSubmissionRequest,
	params oas.PublishAdminSubmissionParams,
) (oas.PublishAdminSubmissionRes, error) {
	submissions, ok := h.requireSubmissions()
	if !ok {
		return nil, errors.New(errSubmissionsNotConfigured)
	}

	input := catalog.PublishSubmissionInput{
		MerchantID: optionalValue(request.MerchantID.Get()),
		OfferCoreInput: offerCoreFromFields(
			request.OfferType,
			request.Code,
			request.Category,
			request.Benefit,
			request.IsPersonal.Value,
			request.IsOneTime.Value,
		),
		Conditions:   optionalOfferConditions(request.Conditions),
		ValidFrom:    nullableChange(request.ValidFrom),
		ValidUntil:   nullableChange(request.ValidUntil),
		SourceURL:    nullableChange(request.SourceURL),
		OfferDetails: offerDetailsFromSource(request),
	}

	res, err := submissions.PublishSubmission(ctx, params.ID, input, moderationActorFromContext(ctx))
	if err != nil {
		return nil, err
	}
	return &oas.PublishSubmissionResponse{
		Submission: adminSubmissionDTO(res.Submission),
		Offer:      offerDTO(res.Offer),
	}, nil
}

func (h *handler) RejectAdminSubmission(
	ctx context.Context,
	request *oas.RejectSubmissionRequest,
	params oas.RejectAdminSubmissionParams,
) (oas.RejectAdminSubmissionRes, error) {
	submissions, ok := h.requireSubmissions()
	if !ok {
		return nil, errors.New(errSubmissionsNotConfigured)
	}

	sub, err := submissions.RejectSubmission(ctx, params.ID, request.Reason, moderationActorFromContext(ctx))
	if err != nil {
		return nil, err
	}
	dto := adminSubmissionDTO(sub)
	return &dto, nil
}

func moderationActorFromContext(ctx context.Context) catalog.ModerationActor {
	principal, ok := auth.PrincipalFromContext(ctx)
	if !ok {
		return catalog.ModerationActor{}
	}
	var userID *uuid.UUID
	if !principal.IsStaticToken && principal.UserID != uuid.Nil {
		id := principal.UserID
		userID = &id
	}
	return catalog.ModerationActor{
		UserID:  userID,
		Subject: principal.AuthSubject,
	}
}

func adminSubmissionDTO(s catalog.Submission) oas.AdminSubmission {
	selfChecked := oas.SubmissionSelfCheckedNo
	if s.SelfChecked {
		selfChecked = oas.SubmissionSelfCheckedYes
	}
	return oas.AdminSubmission{
		ID:                    s.ID,
		Status:                oas.SubmissionStatus(s.Status),
		MerchantID:            nilUUID(s.MerchantID),
		MerchantSlug:          nilString(s.MerchantSlug),
		SubmittedMerchantName: s.SubmittedMerchant,
		MerchantName:          nilString(s.MerchantName),
		Code:                  s.Code,
		Value:                 s.Value,
		FirstOrderOnly:        s.FirstOrderOnly,
		MinOrder:              nilFloat64(s.MinOrder),
		MinOrderMinor:         nilInt64(s.MinOrderMinor),
		CategoriesNote:        nilString(s.CategoriesNote),
		AppOnly:               s.AppOnly,
		ExpiresAt:             nilDateTime(s.ExpiresAt),
		SourceKind:            oas.SubmissionSourceKind(s.SourceKind),
		SourceURL:             nilString(s.SourceURL),
		SelfChecked:           selfChecked,
		NotPersonal:           s.NotPersonal,
		IsPersonalSuspected:   s.IsPersonalSuspected,
		PersonalFlagReason:    nilString(s.PersonalFlagReason),
		RejectionReason:       nilString(s.RejectionReason),
		PromoCodeID:           nilUUID(s.PromoCodeID),
		ModeratedAt:           nilDateTime(s.ModeratedAt),
		CreatedAt:             s.CreatedAt,
	}
}

func nilUUID(v *uuid.UUID) oas.NilUUID {
	if v == nil {
		return oas.NilUUID{Null: true}
	}
	return oas.NewNilUUID(*v)
}
