package httpapi

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/guest"
	"github.com/lDizil/promocode-checker/backend/internal/httpapi/oas"
	"github.com/lDizil/promocode-checker/backend/internal/ratelimit"
)

func (h *handler) SubmitOfferFeedback(
	ctx context.Context,
	request *oas.FeedbackRequest,
	params oas.SubmitOfferFeedbackParams,
) (oas.SubmitOfferFeedbackRes, error) {
	if h.feedback == nil || h.guest == nil {
		return nil, errors.New("feedback service not configured")
	}

	input, err := catalog.ValidateFeedbackInput(feedbackInputFromOAS(request))
	if err != nil {
		return nil, err
	}

	if checkErr := h.feedback.CheckOfferForFeedback(ctx, params.ID); checkErr != nil {
		return nil, checkErr
	}

	clientIP := clientIPFromContext(ctx)
	keys := clientRateLimitKeys(clientIP)
	cookieInput, _ := guest.CookieInputFromContext(ctx)

	existingSession, err := h.lookupValidGuestSession(ctx, cookieInput)
	if err != nil {
		return nil, err
	}

	checks := feedbackVoteChecks(keys, params.ID, existingSession)
	dec, err := h.rateLimiter.AllowAll(ctx, checks)
	if err != nil {
		return nil, err
	}
	if !dec.Allowed {
		return tooManyRequestsOAS(dec), nil
	}

	submitParams, resolvedCookie, preparedGuest, denied, err := h.prepareFeedbackGuest(
		ctx, cookieInput, existingSession, keys,
	)
	if err != nil {
		return nil, err
	}
	if denied != nil {
		return denied, nil
	}
	submitParams.OfferID = params.ID
	submitParams.Input = input

	result, err := h.feedback.SubmitFeedback(ctx, submitParams)
	if err != nil {
		return nil, err
	}

	if existingSession == nil && result.GuestSessionID != uuid.Nil {
		// Record the newly created session's first vote against session-scoped limits
		// so subsequent changes with pc_guest cannot exceed 3/day on the same offer.
		if _, rlErr := h.rateLimiter.AllowAll(
			context.WithoutCancel(ctx),
			feedbackSessionChecks(result.GuestSessionID, params.ID),
		); rlErr != nil {
			h.logFailure(ctx, oas.SubmitOfferFeedbackOperation, "feedback lazy session rate limit record failed", rlErr)
		}
	}

	h.emitFeedbackGuestCookie(ctx, resolvedCookie, preparedGuest)
	return feedbackResponseDTO(result), nil
}

func (h *handler) lookupValidGuestSession(ctx context.Context, cookieInput guest.CookieInput) (*guest.Session, error) {
	if cookieInput.State != guest.CookieValid {
		return nil, nil //nolint:nilnil // absent or invalid cookie triggers lazy session creation
	}
	sess, err := h.guest.Lookup(ctx, cookieInput.RawToken)
	if err == nil {
		return &sess, nil
	}
	if errors.Is(err, guest.ErrSessionNotFound) {
		return nil, nil //nolint:nilnil // expired or unknown token triggers lazy session creation
	}
	return nil, err
}

func (h *handler) prepareFeedbackGuest(
	ctx context.Context,
	cookieInput guest.CookieInput,
	existingSession *guest.Session,
	keys rateLimitKeys,
) (
	submitParams catalog.SubmitFeedbackParams,
	resolved *guest.ResolveResult,
	prepared *guest.PreparedSession,
	denied *oas.TooManyRequestsHeaders,
	err error,
) {
	if existingSession != nil {
		res, resolveErr := h.guest.Resolve(ctx, cookieInput.RawToken)
		if resolveErr == nil {
			id := res.Session.ID
			submitParams.GuestSessionID = &id
			return submitParams, &res, nil, nil, nil
		}
		if !errors.Is(resolveErr, guest.ErrSessionNotFound) {
			return catalog.SubmitFeedbackParams{}, nil, nil, nil, resolveErr
		}
		// Session expired or removed between Lookup and Resolve: check create quota before lazy issue.
		dec, rlErr := h.rateLimiter.AllowAll(ctx, guestCreateChecks(keys))
		if rlErr != nil {
			return catalog.SubmitFeedbackParams{}, nil, nil, nil, rlErr
		}
		if !dec.Allowed {
			return catalog.SubmitFeedbackParams{}, nil, nil, tooManyRequestsOAS(dec), nil
		}
	}

	prep, prepErr := h.guest.PrepareCreate()
	if prepErr != nil {
		return catalog.SubmitFeedbackParams{}, nil, nil, nil, prepErr
	}
	submitParams.NewGuest = &catalog.NewGuestSessionParams{
		TokenHash: prep.TokenHash[:],
		Now:       prep.Now,
		ExpiresAt: prep.ExpiresAt,
	}
	return submitParams, nil, &prep, nil, nil
}

func (h *handler) emitFeedbackGuestCookie(ctx context.Context, resolved *guest.ResolveResult, prepared *guest.PreparedSession) {
	var token string
	switch {
	case prepared != nil:
		token = prepared.RawToken
	case resolved != nil && resolved.CookieAction == guest.CookieActionSet:
		token = resolved.RawToken
	default:
		return
	}
	setGuestCookie(ctx, h.newGuestCookie(token, h.guestCookie.MaxAge))
}

func feedbackInputFromOAS(req *oas.FeedbackRequest) catalog.FeedbackInput {
	return catalog.FeedbackInput{
		Verdict: catalog.FeedbackVerdict(req.Verdict),
		Reason:  optionalFailReason(req.Reason.Get()),
		Comment: optionalValue(req.Comment.Get()),
	}
}

func optionalFailReason(v oas.FailReason, set bool) *catalog.FailReason {
	if !set {
		return nil
	}
	reason := catalog.FailReason(v)
	return &reason
}

func feedbackResponseDTO(res catalog.FeedbackResult) *oas.FeedbackResponse {
	return &oas.FeedbackResponse{
		OfferID: res.OfferID,
		Verdict: oas.FeedbackVerdict(res.Verdict),
		Reason:  nilFailReason(res.Reason),
		Score:   int(res.Score),
	}
}

func nilFailReason(v *catalog.FailReason) oas.NilFailReason {
	if v == nil {
		return oas.NilFailReason{Null: true}
	}
	return oas.NewNilFailReason(oas.FailReason(*v))
}

func feedbackEndpointChecks(keys rateLimitKeys) []ratelimit.Check {
	return []ratelimit.Check{
		{Scope: ratelimit.ScopeIP, Key: keys.ip, Policy: ratelimit.FeedbackIPPolicy},
		{Scope: ratelimit.ScopeSubnet, Key: keys.subnet, Policy: ratelimit.FeedbackSubnetPolicy},
	}
}

func feedbackVoteChecks(keys rateLimitKeys, offerID uuid.UUID, sess *guest.Session) []ratelimit.Check {
	offerKey := offerID.String()
	checks := []ratelimit.Check{
		{Scope: ratelimit.ScopeIP, Key: keys.ip + "|" + offerKey, Policy: ratelimit.FeedbackOfferIPPolicy},
		{Scope: ratelimit.ScopeSubnet, Key: keys.subnet + "|" + offerKey, Policy: ratelimit.FeedbackOfferSubnetPolicy},
	}
	if sess != nil {
		return append(checks, feedbackSessionChecks(sess.ID, offerID)...)
	}
	return append(checks, guestCreateChecks(keys)...)
}

func feedbackSessionChecks(sessID, offerID uuid.UUID) []ratelimit.Check {
	sessKey := sessID.String()
	offerKey := offerID.String()
	return []ratelimit.Check{
		{Scope: ratelimit.ScopeSession, Key: sessKey, Policy: ratelimit.FeedbackSessionHourlyPolicy},
		{Scope: ratelimit.ScopeSession, Key: sessKey, Policy: ratelimit.FeedbackSessionDailyPolicy},
		{Scope: ratelimit.ScopeSession, Key: sessKey + "|" + offerKey, Policy: ratelimit.FeedbackOfferSessionDailyPolicy},
	}
}
