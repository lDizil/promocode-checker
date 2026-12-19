package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/lDizil/promocode-checker/backend/internal/auth"
	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/guest"
	"github.com/lDizil/promocode-checker/backend/internal/httpapi/oas"
	"github.com/lDizil/promocode-checker/backend/internal/ratelimit"
)

var sqlStatePattern = regexp.MustCompile(`^[0-9A-Z]{5}$`)

type Catalog interface {
	ListMerchants(ctx context.Context, page catalog.Page) (catalog.PageResult[catalog.Merchant], error)
	GetMerchant(ctx context.Context, id uuid.UUID) (catalog.Merchant, error)
	ListPromoCodes(ctx context.Context, filter catalog.PromoFilter) (catalog.PageResult[catalog.PromoCode], error)
	GetPromoCode(ctx context.Context, id uuid.UUID) (catalog.PromoCode, error)
}

var _ Catalog = (*catalog.Service)(nil)

type Offers interface {
	ListMerchantProfiles(ctx context.Context, filter catalog.MerchantFilter) (catalog.MerchantProfilePageResult, error)
	GetMerchantProfile(ctx context.Context, id uuid.UUID) (catalog.MerchantProfile, error)
	ListOffers(ctx context.Context, filter catalog.OfferFilter) (catalog.OfferPageResult, error)
	ListMerchantOffers(ctx context.Context, merchantID uuid.UUID, filter catalog.OfferFilter) (catalog.MerchantOffersResult, error)
	GetOffer(ctx context.Context, id uuid.UUID) (catalog.Offer, error)
	GetRecentOffers(ctx context.Context) (catalog.RecentOffersResult, error)
	SearchCatalog(ctx context.Context, filter catalog.OfferFilter) (catalog.SearchResult, error)
	SuggestSearch(ctx context.Context, query string, limit int) (catalog.SearchSuggestResult, error)
}

var _ Offers = (*catalog.OfferService)(nil)

type AdminMerchants interface {
	ListMerchants(ctx context.Context, filter catalog.AdminMerchantFilter) (catalog.PageResult[catalog.AdminMerchant], error)
	GetMerchant(ctx context.Context, id uuid.UUID) (catalog.AdminMerchant, error)
	SetMerchantVisibility(ctx context.Context, id uuid.UUID, visible bool) (catalog.AdminMerchant, error)
	SetMerchantVerification(ctx context.Context, id uuid.UUID, enabled bool) (catalog.AdminMerchant, error)
	ArchiveMerchant(ctx context.Context, id uuid.UUID) (catalog.AdminMerchant, error)
}

var _ AdminMerchants = (*catalog.AdminService)(nil)

type GuestSessions interface {
	Lookup(ctx context.Context, rawToken string) (guest.Session, error)
	PrepareCreate() (guest.PreparedSession, error)
	Resolve(ctx context.Context, rawToken string) (guest.ResolveResult, error)
	Create(ctx context.Context) (guest.ResolveResult, error)
}

var _ GuestSessions = (*guest.Service)(nil)

type Submissions interface {
	CheckDuplicate(ctx context.Context, merchant, code string) (catalog.DuplicateCheckResult, error)
	CreateSubmission(ctx context.Context, cmd catalog.CreateSubmissionCommand) (catalog.Submission, error)
	ListAdminSubmissions(ctx context.Context, filter catalog.AdminSubmissionFilter) (catalog.AdminSubmissionPageResult, error)
	GetAdminSubmission(ctx context.Context, id uuid.UUID) (catalog.Submission, error)
	PublishSubmission(ctx context.Context, id uuid.UUID, input catalog.PublishSubmissionInput, actor catalog.ModerationActor) (catalog.PublishSubmissionResult, error)
	RejectSubmission(ctx context.Context, id uuid.UUID, reason string, actor catalog.ModerationActor) (catalog.Submission, error)
}

var _ Submissions = (*catalog.SubmissionService)(nil)

type AdminCatalog interface {
	CreateAdminMerchant(ctx context.Context, input catalog.CreateMerchantInput) (catalog.AdminMerchant, error)
	CreateAdminOffer(ctx context.Context, input catalog.CreateOfferInput) (catalog.Offer, error)
	RecordManualCheck(ctx context.Context, offerID uuid.UUID, input catalog.ManualCheckInput) (catalog.ManualCheckResult, error)
}

var _ AdminCatalog = (*catalog.AdminCatalogService)(nil)

type Feedback interface {
	CheckOfferForFeedback(ctx context.Context, offerID uuid.UUID) error
	SubmitFeedback(ctx context.Context, params catalog.SubmitFeedbackParams) (catalog.FeedbackResult, error)
}

var _ Feedback = (*catalog.FeedbackService)(nil)

type GuestCookieConfig struct {
	Secure bool
	MaxAge int
}

type Dependencies struct {
	Catalog        Catalog
	Offers         Offers
	Submissions    Submissions
	AdminCatalog   AdminCatalog
	Writer         catalog.WriteRepository
	AdminMerchants AdminMerchants
	Verification   Verification
	Feedback       Feedback
	Auth           *auth.Authenticator
	Guest          GuestSessions
	RateLimiter    ratelimit.Limiter
	TrustedProxies []netip.Prefix
	GuestCookie    GuestCookieConfig
	CheckReady     func(context.Context) error
	Logger         *slog.Logger
}

type handler struct {
	catalog        Catalog
	offers         Offers
	submissions    Submissions
	adminCatalog   AdminCatalog
	writer         catalog.WriteRepository
	adminMerchants AdminMerchants
	verification   Verification
	feedback       Feedback
	guest          GuestSessions
	rateLimiter    ratelimit.Limiter
	trustedProxies []netip.Prefix
	guestCookie    GuestCookieConfig
	checkReady     func(context.Context) error
	logger         *slog.Logger
}

type statusResponse struct {
	Status string `json:"status"`
}

func New(deps Dependencies) (http.Handler, error) {
	if deps.Auth != nil && deps.Auth.Enabled() {
		if deps.Writer == nil {
			return nil, errors.New("catalog writer is required when auth is enabled")
		}
		if deps.AdminMerchants == nil {
			return nil, errors.New("admin merchants service is required when auth is enabled")
		}
	}
	if deps.Feedback != nil && deps.Guest == nil {
		return nil, errors.New("guest session service is required when feedback is enabled")
	}
	if deps.GuestCookie.MaxAge < 0 {
		return nil, errors.New("guest cookie max-age must not be negative")
	}
	guestCookie := deps.GuestCookie
	if deps.Guest != nil && guestCookie.MaxAge == 0 {
		guestCookie.MaxAge = int((90 * 24 * time.Hour) / time.Second)
	}

	rateLimiter := deps.RateLimiter
	if rateLimiter == nil {
		rateLimiter = ratelimit.NoopLimiter{}
	}

	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}

	h := &handler{
		catalog:        deps.Catalog,
		offers:         deps.Offers,
		submissions:    deps.Submissions,
		adminCatalog:   deps.AdminCatalog,
		writer:         deps.Writer,
		adminMerchants: deps.AdminMerchants,
		verification:   deps.Verification,
		feedback:       deps.Feedback,
		guest:          deps.Guest,
		rateLimiter:    rateLimiter,
		trustedProxies: deps.TrustedProxies,
		guestCookie:    guestCookie,
		checkReady:     deps.CheckReady,
		logger:         logger,
	}
	api, err := oas.NewServer(h, newSecurityHandler(deps.Auth),
		oas.WithMiddleware(h.catalogOperationErrors),
		oas.WithErrorHandler(h.handleTransportError),
	)
	if err != nil {
		return nil, fmt.Errorf("create catalog server: %w", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", h.health)
	mux.HandleFunc("GET /ready", h.ready)
	mux.Handle("/api/v1", http.NotFoundHandler())
	mux.Handle("/api/v1/", h.catalogRoutes(api))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), requestTimeoutForPath(r.URL.Path))
		defer cancel()
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r.WithContext(ctx))
	}), nil
}

const (
	defaultRequestTimeout      = 5 * time.Second
	verificationRequestTimeout = 12 * time.Second
)

func requestTimeoutForPath(path string) time.Duration {
	if path == "/api/v1/admin/verification/capabilities" ||
		path == "/api/v1/checks" ||
		path == "/api/v1/checks/merchants" ||
		strings.HasPrefix(path, "/api/v1/admin/checks/") ||
		(strings.HasPrefix(path, "/api/v1/admin/offers/") && strings.HasSuffix(path, "/checks/farm")) {
		return verificationRequestTimeout
	}
	return defaultRequestTimeout
}

func (h *handler) catalogRoutes(server *oas.Server) http.HandlerFunc {
	cop := http.NewCrossOriginProtection()

	return func(w http.ResponseWriter, r *http.Request) {
		clientIP := ratelimit.ExtractClientIP(r, h.trustedProxies)
		keys := clientRateLimitKeys(clientIP)
		ctx := withClientIP(r.Context(), clientIP)

		// Check trailing-slash before FindPath so ogen cannot treat trailing slash on /{id} as an empty ID match.
		if strings.HasSuffix(r.URL.EscapedPath(), "/") {
			if !h.allowRequest(w, r.WithContext(ctx), "trailing_slash", readChecks(keys)) {
				return
			}
			http.NotFound(w, r)
			return
		}

		route, ok := server.FindPath(r.Method, r.URL)
		ctx = guest.WithCookieInput(ctx, parseGuestCookie(r))
		ctx = withCookieSetter(ctx, func(cookie *http.Cookie) {
			if cookie != nil {
				http.SetCookie(w, cookie)
			}
		})
		req, isProtected, proceed := h.enforceRoutePolicy(w, r.WithContext(ctx), cop, route.Name(), ok, keys)
		if !proceed {
			return
		}

		if !prepareCatalogRequest(w, req, route.Name(), ok) {
			return
		}
		if !isProtected {
			server.ServeHTTP(w, req)
			return
		}

		sw := &statusResponseWriter{ResponseWriter: w}
		server.ServeHTTP(sw, req)
		if sw.status == http.StatusUnauthorized || sw.status == http.StatusForbidden {
			if _, err := h.rateLimiter.AllowAll(context.WithoutCancel(ctx), []ratelimit.Check{authFailCheck(keys.ip)}); err != nil {
				h.logFailure(ctx, route.Name(), "auth failure rate limit update failed", err)
			}
		}
	}
}

func (h *handler) enforceRoutePolicy(
	w http.ResponseWriter,
	r *http.Request,
	cop *http.CrossOriginProtection,
	routeName string,
	matched bool,
	keys rateLimitKeys,
) (nextReq *http.Request, isProtected, proceed bool) {
	if !matched {
		return r, false, h.allowRequest(w, r, "unmatched", readChecks(keys))
	}
	if isProtectedOperation(routeName) {
		return r, true, h.checkAuthFailGuard(w, r, routeName, keys.ip)
	}
	if isPublicStatefulPostOperation(routeName) {
		if err := cop.Check(r); err != nil {
			_ = writeJSON(w, http.StatusForbidden, oas.Error{Error: "cross-origin request rejected"})
			return r, false, false
		}
		if routeName == oas.CreateSubmissionOperation {
			next, allowed := h.enforceSubmissionLimits(w, r, keys)
			return next, false, allowed
		}
		if routeName == oas.CreatePublicCheckOperation {
			next, allowed := h.enforcePublicCheckLimits(w, r, keys)
			return next, false, allowed
		}
		return r, false, h.allowRequest(w, r, routeName, publicPostEndpointChecks(routeName, keys))
	}
	if isPublicCheckStatusOperation(routeName) {
		return r, false, h.enforcePublicCheckStatusLimits(w, r, keys)
	}
	if isSearchOperation(routeName, r) {
		return r, false, h.allowRequest(w, r, routeName, searchChecks(keys))
	}
	return r, false, h.allowRequest(w, r, routeName, readChecks(keys))
}

func isBodyLimitOperation(method, routeName string) bool {
	if method == http.MethodPatch || method == http.MethodPut {
		return true
	}
	if method != http.MethodPost {
		return false
	}
	switch routeName {
	case oas.CreateSubmissionOperation,
		oas.SubmitOfferFeedbackOperation,
		oas.CreatePublicCheckOperation,
		oas.PublishAdminSubmissionOperation,
		oas.RejectAdminSubmissionOperation,
		oas.CreateAdminMerchantOperation,
		oas.CreateAdminOfferOperation,
		oas.RecordManualOfferCheckOperation,
		oas.StartAdminOfferFarmCheckOperation:
		return true
	default:
		return false
	}
}

func prepareCatalogRequest(w http.ResponseWriter, r *http.Request, routeName string, matched bool) bool {
	if r.Method == http.MethodGet && r.URL.RawQuery != "" && matched && isPublicQueryOperation(routeName) {
		// The generated query decoder uses URL.Query, which discards malformed pairs.
		// Admin list query validation runs after security in catalogOperationErrors.
		if _, err := url.ParseQuery(r.URL.RawQuery); err != nil {
			_ = writeJSON(w, http.StatusBadRequest, oas.Error{Error: "invalid query string"})
			return false
		}
	}
	if isBodyLimitOperation(r.Method, routeName) && r.Body != nil && r.Body != http.NoBody {
		if r.Header.Get("Content-Type") == "" && (routeName != oas.StartAdminOfferFarmCheckOperation || r.ContentLength != 0) {
			// Give a body without a media type the default octet-stream type so ogen returns 415.
			r.Header = r.Header.Clone()
			r.Header.Set("Content-Type", "application/octet-stream")
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxCatalogPatchBytes)
	}
	return true
}

func (h *handler) health(w http.ResponseWriter, _ *http.Request) {
	_ = writeJSON(w, http.StatusOK, statusResponse{Status: "ok"})
}

func (h *handler) ready(w http.ResponseWriter, r *http.Request) {
	if h.checkReady == nil {
		h.logger.ErrorContext(r.Context(), "readiness check not configured", "route", r.Pattern)
		_ = writeJSON(w, http.StatusServiceUnavailable, statusResponse{Status: "unavailable"})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), time.Second)
	defer cancel()

	err := h.checkReady(ctx)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		h.logFailure(ctx, r.Pattern, "readiness check failed", err)
		_ = writeJSON(w, http.StatusServiceUnavailable, statusResponse{Status: "unavailable"})
		return
	}

	_ = writeJSON(w, http.StatusOK, statusResponse{Status: "ready"})
}

func (h *handler) logFailure(ctx context.Context, route, message string, err error) {
	cause := err
	for wrapped := errors.Unwrap(cause); wrapped != nil; wrapped = errors.Unwrap(cause) {
		cause = wrapped
	}

	attrs := []slog.Attr{slog.String("route", route), slog.String("error_type", fmt.Sprintf("%T", cause))}
	ctxErr := ctx.Err()
	switch {
	case ctxErr == context.DeadlineExceeded, errors.Is(err, context.DeadlineExceeded):
		attrs = append(attrs, slog.String("context_error", "deadline_exceeded"))
	case ctxErr == context.Canceled, errors.Is(err, context.Canceled):
		attrs = append(attrs, slog.String("context_error", "canceled"))
	}

	var sqlErr interface{ SQLState() string }
	if errors.As(err, &sqlErr) {
		if code := sqlErr.SQLState(); sqlStatePattern.MatchString(code) {
			attrs = append(attrs, slog.String("sqlstate", code))
		}
	}
	//nolint:sloglint // helper only called with static message literals
	h.logger.LogAttrs(ctx, slog.LevelError, message, attrs...)
}

const errInternalServerMessage = "internal server error"

func writeJSON(w http.ResponseWriter, status int, value any) error {
	body, err := json.Marshal(value)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
	return nil
}
