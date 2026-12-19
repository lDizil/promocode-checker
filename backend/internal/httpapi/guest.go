package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/lDizil/promocode-checker/backend/internal/guest"
	"github.com/lDizil/promocode-checker/backend/internal/httpapi/oas"
	"github.com/lDizil/promocode-checker/backend/internal/ratelimit"
)

type (
	clientIPContextKey     struct{}
	cookieSetterContextKey struct{}
	guestLookupContextKey  struct{}
)

type guestLookupState struct {
	sessionID *uuid.UUID
	rawToken  string
	lookedUp  bool
}

func withGuestLookupState(ctx context.Context, state guestLookupState) context.Context {
	return context.WithValue(ctx, guestLookupContextKey{}, state)
}

func guestLookupStateFromContext(ctx context.Context) (guestLookupState, bool) {
	if ctx == nil {
		return guestLookupState{}, false
	}
	state, ok := ctx.Value(guestLookupContextKey{}).(guestLookupState)
	return state, ok && state.lookedUp
}

type statusResponseWriter struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (w *statusResponseWriter) WriteHeader(code int) {
	if !w.wroteHeader {
		w.status = code
		w.wroteHeader = true
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusResponseWriter) Write(p []byte) (int, error) {
	if !w.wroteHeader {
		w.status = http.StatusOK
		w.wroteHeader = true
	}
	return w.ResponseWriter.Write(p)
}

func (w *statusResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func withClientIP(ctx context.Context, addr netip.Addr) context.Context {
	return context.WithValue(ctx, clientIPContextKey{}, addr)
}

func clientIPFromContext(ctx context.Context) netip.Addr {
	if ctx == nil {
		return netip.Addr{}
	}
	addr, _ := ctx.Value(clientIPContextKey{}).(netip.Addr)
	return addr
}

func withCookieSetter(ctx context.Context, fn func(*http.Cookie)) context.Context {
	return context.WithValue(ctx, cookieSetterContextKey{}, fn)
}

func setGuestCookie(ctx context.Context, cookie *http.Cookie) {
	if ctx == nil || cookie == nil {
		return
	}
	if fn, ok := ctx.Value(cookieSetterContextKey{}).(func(*http.Cookie)); ok && fn != nil {
		fn(cookie)
	}
}

func (h *handler) EnsureGuestSession(ctx context.Context) (oas.EnsureGuestSessionRes, error) {
	if h.guest == nil {
		return nil, errors.New("guest session service not configured")
	}

	cookieInput, _ := guest.CookieInputFromContext(ctx)
	if cookieInput.State == guest.CookieValid {
		res, err := h.guest.Resolve(ctx, cookieInput.RawToken)
		if err == nil {
			if res.CookieAction == guest.CookieActionSet {
				setGuestCookie(ctx, h.newGuestCookie(res.RawToken, h.guestCookie.MaxAge))
			}
			dto := oas.EnsureGuestSessionOK{ExpiresAt: res.Session.ExpiresAt.UTC()}
			return &dto, nil
		}
		if !errors.Is(err, guest.ErrSessionNotFound) {
			return nil, err
		}
	}

	clientIP := clientIPFromContext(ctx)
	keys := clientRateLimitKeys(clientIP)
	dec, err := h.rateLimiter.AllowAll(ctx, guestCreateChecks(keys))
	if err != nil {
		return nil, err
	}
	if !dec.Allowed {
		return tooManyRequestsOAS(dec), nil
	}

	res, err := h.guest.Create(ctx)
	if err != nil {
		return nil, err
	}
	setGuestCookie(ctx, h.newGuestCookie(res.RawToken, h.guestCookie.MaxAge))
	dto := oas.EnsureGuestSessionCreated{ExpiresAt: res.Session.ExpiresAt.UTC()}
	return &dto, nil
}

func (h *handler) newGuestCookie(rawToken string, maxAge int) *http.Cookie {
	//nolint:gosec // G124: Secure defaults to true and is configurable to false only for local HTTP development.
	return &http.Cookie{
		Name:     guest.CookieName,
		Value:    rawToken,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   h.guestCookie.Secure,
		SameSite: http.SameSiteLaxMode,
	}
}

func (h *handler) clearGuestCookie() *http.Cookie {
	// MaxAge < 0 causes net/http to emit Max-Age=0, deleting the cookie immediately.
	return h.newGuestCookie("", -1)
}

func (h *handler) resolveGuestSession(ctx context.Context) (sessionID *uuid.UUID, matchedToken string, err error) {
	if cached, ok := guestLookupStateFromContext(ctx); ok {
		return cached.sessionID, cached.rawToken, nil
	}
	sessionID, matchedToken, _, err = h.lookupGuestSession(ctx)
	return sessionID, matchedToken, err
}

func (h *handler) lookupGuestSession(ctx context.Context) (sessionID *uuid.UUID, matchedToken string, shouldClear bool, err error) {
	cookieInput, _ := guest.CookieInputFromContext(ctx)
	switch cookieInput.State {
	case guest.CookieMalformed, guest.CookieDuplicate:
		return nil, "", true, nil
	case guest.CookieValid:
		if h.guest == nil {
			return nil, "", false, nil
		}
		session, lookupErr := h.guest.Lookup(ctx, cookieInput.RawToken)
		if errors.Is(lookupErr, guest.ErrSessionNotFound) {
			return nil, "", true, nil
		}
		if lookupErr != nil {
			return nil, "", false, lookupErr
		}
		id := session.ID
		return &id, cookieInput.RawToken, false, nil
	default:
		return nil, "", false, nil
	}
}

func parseGuestCookie(r *http.Request) guest.CookieInput {
	cookies := r.CookiesNamed(guest.CookieName)
	switch len(cookies) {
	case 0:
		return guest.CookieInput{State: guest.CookieAbsent}
	case 1:
		val := cookies[0].Value
		if !guest.ValidateRawToken(val) {
			return guest.CookieInput{State: guest.CookieMalformed}
		}
		return guest.CookieInput{State: guest.CookieValid, RawToken: val}
	default:
		return guest.CookieInput{State: guest.CookieDuplicate}
	}
}

func (h *handler) allowRequest(w http.ResponseWriter, r *http.Request, route string, checks []ratelimit.Check) bool {
	dec, err := h.rateLimiter.AllowAll(r.Context(), checks)
	if err != nil {
		h.logFailure(r.Context(), route, "rate limit check failed", err)
		_ = writeJSON(w, http.StatusInternalServerError, oas.Error{Error: errInternalServerMessage})
		return false
	}
	if !dec.Allowed {
		writeTooManyRequests(w, dec)
		return false
	}
	return true
}

func (h *handler) checkAuthFailGuard(w http.ResponseWriter, r *http.Request, route, ipKey string) bool {
	dec, err := h.rateLimiter.Peek(r.Context(), authFailCheck(ipKey))
	if err != nil {
		h.logFailure(r.Context(), route, "rate limit peek failed", err)
		_ = writeJSON(w, http.StatusInternalServerError, oas.Error{Error: errInternalServerMessage})
		return false
	}
	if !dec.Allowed {
		writeTooManyRequests(w, dec)
		return false
	}
	return true
}

func writeTooManyRequests(w http.ResponseWriter, dec ratelimit.Decision) {
	retrySec, resetSec, policyStr := formatRateLimitHeaders(dec)
	w.Header().Set("Retry-After", strconv.FormatInt(retrySec, 10))
	w.Header().Set("RateLimit-Limit", strconv.FormatInt(dec.Policy.Limit, 10))
	w.Header().Set("RateLimit-Remaining", "0")
	w.Header().Set("RateLimit-Reset", strconv.FormatInt(resetSec, 10))
	w.Header().Set("RateLimit-Policy", policyStr)
	_ = writeJSON(w, http.StatusTooManyRequests, oas.RateLimitError{
		Error:             "rate limit exceeded",
		RetryAfterSeconds: retrySec,
	})
}

func tooManyRequestsOAS(dec ratelimit.Decision) *oas.TooManyRequestsHeaders {
	retrySec, resetSec, policyStr := formatRateLimitHeaders(dec)
	return &oas.TooManyRequestsHeaders{
		RetryAfter:         retrySec,
		RateLimitLimit:     dec.Policy.Limit,
		RateLimitRemaining: 0,
		RateLimitReset:     resetSec,
		RateLimitPolicy:    policyStr,
		Response: oas.RateLimitError{
			Error:             "rate limit exceeded",
			RetryAfterSeconds: retrySec,
		},
	}
}

func formatRateLimitHeaders(dec ratelimit.Decision) (retrySec, resetSec int64, policyStr string) {
	retrySec = max(1, int64(dec.RetryAfter/time.Second))
	resetSec = max(retrySec, int64(dec.ResetAfter/time.Second))
	windowSec := max(1, int64(dec.Policy.Window/time.Second))
	policyStr = fmt.Sprintf("%d;w=%d", dec.Policy.Limit, windowSec)
	return retrySec, resetSec, policyStr
}

type rateLimitKeys struct {
	ip     string
	subnet string
}

func clientRateLimitKeys(addr netip.Addr) rateLimitKeys {
	if !addr.IsValid() {
		return rateLimitKeys{ip: "unknown", subnet: "unknown"}
	}
	return rateLimitKeys{
		ip:     ratelimit.NormalizeIP(addr),
		subnet: ratelimit.NormalizeSubnet(addr),
	}
}

func readChecks(keys rateLimitKeys) []ratelimit.Check {
	return []ratelimit.Check{
		{Scope: ratelimit.ScopeIP, Key: keys.ip, Policy: ratelimit.ReadIPPolicy},
		{Scope: ratelimit.ScopeSubnet, Key: keys.subnet, Policy: ratelimit.ReadSubnetPolicy},
	}
}

func searchChecks(keys rateLimitKeys) []ratelimit.Check {
	return []ratelimit.Check{
		{Scope: ratelimit.ScopeIP, Key: keys.ip, Policy: ratelimit.SearchIPPolicy},
		{Scope: ratelimit.ScopeSubnet, Key: keys.subnet, Policy: ratelimit.SearchSubnetPolicy},
	}
}

func publicPostEndpointChecks(routeName string, keys rateLimitKeys) []ratelimit.Check {
	if routeName == oas.SubmitOfferFeedbackOperation {
		return feedbackEndpointChecks(keys)
	}
	return guestEndpointChecks(keys)
}

func guestEndpointChecks(keys rateLimitKeys) []ratelimit.Check {
	return []ratelimit.Check{
		{Scope: ratelimit.ScopeIP, Key: keys.ip, Policy: ratelimit.GuestEndpointIPPolicy},
		{Scope: ratelimit.ScopeSubnet, Key: keys.subnet, Policy: ratelimit.GuestEndpointSubnetPolicy},
	}
}

func guestCreateChecks(keys rateLimitKeys) []ratelimit.Check {
	return []ratelimit.Check{
		{Scope: ratelimit.ScopeIP, Key: keys.ip, Policy: ratelimit.GuestCreateIPHourlyPolicy},
		{Scope: ratelimit.ScopeIP, Key: keys.ip, Policy: ratelimit.GuestCreateIPDailyPolicy},
		{Scope: ratelimit.ScopeSubnet, Key: keys.subnet, Policy: ratelimit.GuestCreateSubnetHourlyPolicy},
		{Scope: ratelimit.ScopeGlobal, Key: "", Policy: ratelimit.GuestCreateGlobalPolicy},
	}
}

func authFailCheck(ipKey string) ratelimit.Check {
	return ratelimit.Check{Scope: ratelimit.ScopeIP, Key: ipKey, Policy: ratelimit.AuthFailIPPolicy}
}

type operationPolicy uint8

const (
	opRead operationPolicy = iota
	opProtected
	opPublicStatefulPost
	opPublicCheckStatus
	opSearch
	opSearchIfQuery
)

var operationPolicies = map[string]operationPolicy{
	oas.UpdateMerchantOperation:                   opProtected,
	oas.HideMerchantOperation:                     opProtected,
	oas.UpdatePromoCodeOperation:                  opProtected,
	oas.HidePromoCodeOperation:                    opProtected,
	oas.ListAdminMerchantsOperation:               opProtected,
	oas.GetAdminMerchantOperation:                 opProtected,
	oas.CreateAdminMerchantOperation:              opProtected,
	oas.SetAdminMerchantVisibilityOperation:       opProtected,
	oas.SetAdminMerchantVerificationOperation:     opProtected,
	oas.ArchiveAdminMerchantOperation:             opProtected,
	oas.ListAdminSubmissionsOperation:             opProtected,
	oas.GetAdminSubmissionOperation:               opProtected,
	oas.PublishAdminSubmissionOperation:           opProtected,
	oas.RejectAdminSubmissionOperation:            opProtected,
	oas.CreateAdminOfferOperation:                 opProtected,
	oas.RecordManualOfferCheckOperation:           opProtected,
	oas.GetAdminVerificationCapabilitiesOperation: opProtected,
	oas.StartAdminOfferFarmCheckOperation:         opProtected,
	oas.GetAdminCheckOperation:                    opProtected,
	oas.CancelAdminCheckOperation:                 opProtected,
	oas.EnsureGuestSessionOperation:               opPublicStatefulPost,
	oas.CreateSubmissionOperation:                 opPublicStatefulPost,
	oas.SubmitOfferFeedbackOperation:              opPublicStatefulPost,
	oas.CreatePublicCheckOperation:                opPublicStatefulPost,
	oas.GetPublicCheckOperation:                   opPublicCheckStatus,
	oas.ListPublicCheckMerchantsOperation:         opRead,
	oas.CheckOfferDuplicateOperation:              opSearch,
	oas.SearchCatalogOperation:                    opSearch,
	oas.SuggestSearchOperation:                    opSearch,
	oas.ListMerchantsOperation:                    opSearchIfQuery,
	oas.ListOffersOperation:                       opSearchIfQuery,
	oas.ListMerchantOffersOperation:               opSearchIfQuery,
	oas.ListPromoCodesOperation:                   opSearchIfQuery,
}

func isProtectedOperation(name string) bool {
	return operationPolicies[name] == opProtected
}

func isPublicStatefulPostOperation(name string) bool {
	return operationPolicies[name] == opPublicStatefulPost
}

func isPublicCheckStatusOperation(name string) bool {
	return operationPolicies[name] == opPublicCheckStatus
}

func isSearchOperation(name string, r *http.Request) bool {
	switch operationPolicies[name] {
	case opSearch:
		return true
	case opSearchIfQuery:
		return strings.TrimSpace(r.URL.Query().Get("search")) != ""
	default:
		return false
	}
}
