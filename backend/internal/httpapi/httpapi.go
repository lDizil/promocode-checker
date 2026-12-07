package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"time"

	"github.com/lDizil/promocode-checker/backend/internal/catalog"
	"github.com/lDizil/promocode-checker/backend/internal/httpapi/oas"
)

var sqlStatePattern = regexp.MustCompile(`^[0-9A-Z]{5}$`)

type Catalog interface {
	ListMerchants(ctx context.Context, page catalog.Page) (catalog.PageResult[catalog.Merchant], error)
	GetMerchant(ctx context.Context, id string) (catalog.Merchant, error)
	ListPromoCodes(ctx context.Context, filter catalog.PromoFilter) (catalog.PageResult[catalog.PromoCode], error)
	GetPromoCode(ctx context.Context, id string) (catalog.PromoCode, error)
}

var _ Catalog = (*catalog.Service)(nil)

type handler struct {
	catalog    Catalog
	writer     catalog.WriteRepository
	checkReady func(context.Context) error
	logger     *slog.Logger
}

type statusResponse struct {
	Status string `json:"status"`
}

func New(service Catalog, writer catalog.WriteRepository, adminToken string, ready func(context.Context) error, logger *slog.Logger) (http.Handler, error) {
	if adminToken != "" && writer == nil {
		return nil, errors.New("catalog writer is required when admin auth is configured")
	}

	if logger == nil {
		logger = slog.Default()
	}

	h := &handler{catalog: service, writer: writer, checkReady: ready, logger: logger}
	api, err := oas.NewServer(h, newAdminBearer(adminToken),
		oas.WithMethodNotAllowed(catalogMethodNotAllowed),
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
		mux.ServeHTTP(w, r.WithContext(ctx))
	}), nil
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
	h.logger.LogAttrs(ctx, slog.LevelError, message, attrs...)
}

func writeJSON(w http.ResponseWriter, status int, value any) error {
	body, err := json.Marshal(value)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(body)
	return nil
}
