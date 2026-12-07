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
)

var sqlStatePattern = regexp.MustCompile(`^[0-9A-Z]{5}$`)

type handler struct {
	checkReady func(context.Context) error
	logger     *slog.Logger
}

type statusResponse struct {
	Status string `json:"status"`
}

func New(ready func(context.Context) error, logger *slog.Logger) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}

	h := &handler{checkReady: ready, logger: logger}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", h.health)
	mux.HandleFunc("GET /ready", h.ready)
	return mux
}

func (h *handler) health(w http.ResponseWriter, _ *http.Request) {
	writeStatus(w, http.StatusOK, "ok")
}

func (h *handler) ready(w http.ResponseWriter, r *http.Request) {
	if h.checkReady == nil {
		h.logger.ErrorContext(r.Context(), "readiness check not configured", "route", r.Pattern)
		writeStatus(w, http.StatusServiceUnavailable, "unavailable")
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
		writeStatus(w, http.StatusServiceUnavailable, "unavailable")
		return
	}

	writeStatus(w, http.StatusOK, "ready")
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

func writeStatus(w http.ResponseWriter, code int, status string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(statusResponse{Status: status})
}
