package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/lDizil/promocode-checker/backend/internal/auth"
	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/httpapi/oas"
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
	ListMerchantsFiltered(ctx context.Context, filter catalog.MerchantFilter) (catalog.PageResult[catalog.Merchant], error)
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

type Dependencies struct {
	Catalog        Catalog
	Offers         Offers
	Writer         catalog.WriteRepository
	OfferWriter    catalog.OfferWriteRepository
	AdminMerchants AdminMerchants
	Auth           *auth.Authenticator
	CheckReady     func(context.Context) error
	Logger         *slog.Logger
}

type handler struct {
	catalog        Catalog
	offers         Offers
	writer         catalog.WriteRepository
	offerWriter    catalog.OfferWriteRepository
	adminMerchants AdminMerchants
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

	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}

	h := &handler{
		catalog:        deps.Catalog,
		offers:         deps.Offers,
		writer:         deps.Writer,
		offerWriter:    deps.OfferWriter,
		adminMerchants: deps.AdminMerchants,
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
	mux.Handle("/api/v1/", catalogRoutes(api))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r.WithContext(ctx))
	}), nil
}

func catalogRoutes(server *oas.Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.EscapedPath(), "/") {
			http.NotFound(w, r)
			return
		}

		if r.Method == http.MethodGet && r.URL.RawQuery != "" {
			// The generated query decoder uses URL.Query, which discards malformed pairs.
			// Admin list query validation runs after security in catalogOperationErrors.
			if _, err := url.ParseQuery(r.URL.RawQuery); err != nil {
				route, ok := server.FindPath(r.Method, r.URL)
				if ok && isPublicQueryOperation(route.Name()) {
					_ = writeJSON(w, http.StatusBadRequest, oas.Error{Error: "invalid query string"})
					return
				}
			}
		}
		if (r.Method == http.MethodPatch || r.Method == http.MethodPut) && r.Body != nil && r.Body != http.NoBody {
			if r.Header.Get("Content-Type") == "" {
				// Give a body without a media type the default octet-stream type so ogen returns 415.
				r.Header = r.Header.Clone()
				r.Header.Set("Content-Type", "application/octet-stream")
			}
			r.Body = http.MaxBytesReader(w, r.Body, maxCatalogPatchBytes)
		}

		server.ServeHTTP(w, r)
	}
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
