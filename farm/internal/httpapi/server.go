package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	farmcrypto "github.com/lDizil/promocode-checker/farm/internal/crypto"
	"github.com/lDizil/promocode-checker/farm/internal/domain"
	"github.com/lDizil/promocode-checker/farm/internal/storage/postgres"
)

const (
	defaultBodyLimitBytes int64 = 64 * 1024
	sessionBodyLimitBytes int64 = 3 * 1024 * 1024
)

type Store interface {
	GetCapabilities(ctx context.Context) (domain.Capabilities, error)
	CreateCheck(ctx context.Context, input domain.CreateCheckInput) (domain.FarmJob, error)
	GetCheck(ctx context.Context, id uuid.UUID) (domain.FarmJob, error)
	CancelCheck(ctx context.Context, id uuid.UUID) (domain.FarmJob, error)

	ListNodes(ctx context.Context) ([]domain.Node, error)
	UpdateNodeStatus(ctx context.Context, id uuid.UUID, status string) (domain.Node, error)
	ListDevices(ctx context.Context, filter domain.DeviceFilter) ([]domain.Device, error)
	UpdateDeviceRotation(ctx context.Context, id uuid.UUID, rotationStatus string) (domain.Device, error)

	ListSessions(ctx context.Context, filter domain.SessionFilter) ([]domain.Session, error)
	CreateSession(ctx context.Context, input domain.CreateSessionInput) (domain.Session, error)
	UpdateSession(ctx context.Context, id uuid.UUID, input domain.UpdateSessionInput) (domain.Session, error)
	DeleteSession(ctx context.Context, id uuid.UUID) error

	ListProxies(ctx context.Context) ([]domain.Proxy, error)
	CreateProxy(ctx context.Context, input domain.CreateProxyInput) (domain.Proxy, error)
	UpdateProxy(ctx context.Context, id uuid.UUID, input domain.UpdateProxyInput) (domain.Proxy, error)
	DeleteProxy(ctx context.Context, id uuid.UUID) error

	ListAdapters(ctx context.Context) ([]domain.Adapter, error)
	UpsertAdapter(ctx context.Context, input domain.UpsertAdapterInput) (domain.Adapter, error)
	ResetAdapterCircuit(ctx context.Context, merchantSlug string) (domain.Adapter, error)

	ListJobs(ctx context.Context, filter domain.JobFilter) (domain.JobPage, error)
	GetJobDebug(ctx context.Context, id uuid.UUID) (domain.JobDebug, error)
	GetJobArtifact(ctx context.Context, jobID, artifactID uuid.UUID) (domain.Artifact, error)
}

var _ Store = (*postgres.Store)(nil)

type Dependencies struct {
	Store         Store
	Cipher        *farmcrypto.Cipher
	ConsumerToken string
	AdminToken    string
	CheckReady    func(context.Context) error
	Logger        *slog.Logger
}

type Server struct {
	store         Store
	cipher        *farmcrypto.Cipher
	consumerToken string
	adminToken    string
	checkReady    func(context.Context) error
	logger        *slog.Logger
	mux           *http.ServeMux
}

func New(deps Dependencies) (http.Handler, error) {
	if deps.Store == nil {
		return nil, errors.New("httpapi requires a store")
	}
	if deps.Cipher == nil {
		return nil, errors.New("httpapi requires a session cipher")
	}
	if deps.ConsumerToken == "" {
		return nil, errors.New("httpapi requires a consumer token")
	}
	if deps.AdminToken == "" {
		return nil, errors.New("httpapi requires an admin token")
	}
	if deps.Logger == nil {
		deps.Logger = slog.Default()
	}

	s := &Server{
		store:         deps.Store,
		cipher:        deps.Cipher,
		consumerToken: deps.ConsumerToken,
		adminToken:    deps.AdminToken,
		checkReady:    deps.CheckReady,
		logger:        deps.Logger,
		mux:           http.NewServeMux(),
	}
	s.registerRoutes()
	return s.mux, nil
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /health", s.handleHealth)
	s.mux.HandleFunc("GET /ready", s.handleReady)

	consumer := func(fn http.HandlerFunc) http.HandlerFunc {
		return requireBearerToken(s.consumerToken, fn)
	}
	admin := func(fn http.HandlerFunc) http.HandlerFunc {
		return requireBearerToken(s.adminToken, fn)
	}

	// Consumer Internal REST API (for Core Service)
	s.mux.HandleFunc("GET /internal/v1/capabilities", consumer(s.handleCapabilities))
	s.mux.HandleFunc("POST /internal/v1/checks", consumer(s.handleCreateCheck))
	s.mux.HandleFunc("GET /internal/v1/checks/{job_id}", consumer(s.handleGetCheck))
	s.mux.HandleFunc("POST /internal/v1/checks/{job_id}/cancel", consumer(s.handleCancelCheck))

	// Farm Admin REST API (for operators)
	s.mux.HandleFunc("GET /admin/v1/nodes", admin(s.handleListNodes))
	s.mux.HandleFunc("PATCH /admin/v1/nodes/{id}", admin(s.handlePatchNode))
	s.mux.HandleFunc("GET /admin/v1/devices", admin(s.handleListDevices))
	s.mux.HandleFunc("PATCH /admin/v1/devices/{id}", admin(s.handlePatchDevice))

	s.mux.HandleFunc("GET /admin/v1/sessions", admin(s.handleListSessions))
	s.mux.HandleFunc("POST /admin/v1/sessions", admin(s.handleCreateSession))
	s.mux.HandleFunc("PATCH /admin/v1/sessions/{id}", admin(s.handlePatchSession))
	s.mux.HandleFunc("DELETE /admin/v1/sessions/{id}", admin(s.handleDeleteSession))

	s.mux.HandleFunc("GET /admin/v1/proxies", admin(s.handleListProxies))
	s.mux.HandleFunc("POST /admin/v1/proxies", admin(s.handleCreateProxy))
	s.mux.HandleFunc("PATCH /admin/v1/proxies/{id}", admin(s.handlePatchProxy))
	s.mux.HandleFunc("DELETE /admin/v1/proxies/{id}", admin(s.handleDeleteProxy))

	s.mux.HandleFunc("GET /admin/v1/adapters", admin(s.handleListAdapters))
	s.mux.HandleFunc("PUT /admin/v1/adapters/{merchant_slug}", admin(s.handlePutAdapter))
	s.mux.HandleFunc("POST /admin/v1/adapters/{merchant_slug}/reset-circuit", admin(s.handleResetAdapterCircuit))

	s.mux.HandleFunc("GET /admin/v1/jobs", admin(s.handleListJobs))
	s.mux.HandleFunc("GET /admin/v1/jobs/{job_id}/debug", admin(s.handleGetJobDebug))
	s.mux.HandleFunc("GET /admin/v1/jobs/{job_id}/artifacts/{artifact_id}", admin(s.handleGetJobArtifact))
}

type statusPayload struct {
	Status string `json:"status"`
}

type errorPayload struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, statusPayload{Status: "ok"})
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	if s.checkReady != nil {
		if err := s.checkReady(r.Context()); err != nil {
			s.logger.WarnContext(r.Context(), "readiness check failed", "error", err)
			writeJSON(w, http.StatusServiceUnavailable, statusPayload{Status: "not_ready"})
			return
		}
	}
	writeJSON(w, http.StatusOK, statusPayload{Status: "ready"})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	data, err := json.Marshal(payload)
	if err != nil {
		http.Error(w, `{"code":"internal_error","message":"failed to encode response"}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, errorPayload{Code: code, Message: message})
}

func (s *Server) writeDomainError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, domain.ErrInvalidInput):
		writeError(w, http.StatusBadRequest, "invalid_input", err.Error())
	case errors.Is(err, domain.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "resource not found")
	case errors.Is(err, domain.ErrIdempotencyConflict):
		writeError(w, http.StatusConflict, "idempotency_conflict", err.Error())
	case errors.Is(err, domain.ErrConflict):
		writeError(w, http.StatusConflict, "conflict", "resource already exists")
	case errors.Is(err, domain.ErrInvalidState):
		writeError(w, http.StatusConflict, "invalid_state", "operation not allowed in current state")
	case errors.Is(err, domain.ErrAdapterUnavailable):
		writeError(w, http.StatusUnprocessableEntity, "adapter_unavailable", "merchant adapter is unavailable or does not support requested platform")
	default:
		s.logger.ErrorContext(r.Context(), "http request failed", "method", r.Method, "path", r.URL.Path, "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "internal server error")
	}
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, maxBytes int64, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return domain.InvalidInput("invalid JSON request body")
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return domain.InvalidInput("request body must contain a single JSON object")
	}
	return nil
}

func parseUUIDParam(raw, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, domain.InvalidInput("invalid %s UUID", name)
	}
	return id, nil
}
