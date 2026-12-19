package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/lDizil/promocode-checker/farm/internal/domain"
)

const maxAuthStateBytes = 2 * 1024 * 1024

type listEnvelope[T any] struct {
	Items []T `json:"items"`
}

func (s *Server) handleListNodes(w http.ResponseWriter, r *http.Request) {
	nodes, err := s.store.ListNodes(r.Context())
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listEnvelope[domain.Node]{Items: nodes})
}

type patchNodeRequest struct {
	Status string `json:"status"`
}

func (s *Server) handlePatchNode(w http.ResponseWriter, r *http.Request) {
	handlePatchByUUID(s, w, r, defaultBodyLimitBytes, validatePatchNode, s.store.UpdateNodeStatus)
}

func validatePatchNode(req patchNodeRequest) (string, error) {
	st := strings.TrimSpace(req.Status)
	if st == "active" {
		st = domain.NodeStatusOnline
	}
	switch st {
	case domain.NodeStatusOnline, domain.NodeStatusDraining, domain.NodeStatusOffline:
		return st, nil
	default:
		return "", domain.InvalidInput("status must be online (or active), draining, or offline")
	}
}

func (s *Server) handleListDevices(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var filter domain.DeviceFilter
	if rawNode := strings.TrimSpace(q.Get("node_id")); rawNode != "" {
		id, err := parseUUIDParam(rawNode, "node_id")
		if err != nil {
			s.writeDomainError(w, r, err)
			return
		}
		filter.NodeID = &id
	}
	if p := strings.TrimSpace(q.Get("platform")); p != "" {
		if !domain.IsValidPlatform(p) {
			s.writeDomainError(w, r, domain.InvalidInput("invalid platform filter"))
			return
		}
		filter.Platform = p
	}
	if rot := strings.TrimSpace(q.Get("rotation_status")); rot != "" {
		if !domain.IsValidRotationStatus(rot) {
			s.writeDomainError(w, r, domain.InvalidInput("invalid rotation_status filter"))
			return
		}
		filter.RotationStatus = rot
	}
	if slot := strings.TrimSpace(q.Get("slot_status")); slot != "" {
		if !domain.IsValidSlotStatus(slot) {
			s.writeDomainError(w, r, domain.InvalidInput("invalid slot_status filter"))
			return
		}
		filter.SlotStatus = slot
	}

	devices, err := s.store.ListDevices(r.Context(), filter)
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listEnvelope[domain.Device]{Items: devices})
}

type patchDeviceRequest struct {
	RotationStatus string `json:"rotation_status"`
}

func (s *Server) handlePatchDevice(w http.ResponseWriter, r *http.Request) {
	handlePatchByUUID(s, w, r, defaultBodyLimitBytes, validatePatchDevice, s.store.UpdateDeviceRotation)
}

func validatePatchDevice(req patchDeviceRequest) (string, error) {
	rot := strings.TrimSpace(req.RotationStatus)
	if !domain.IsValidRotationStatus(rot) {
		return "", domain.InvalidInput("rotation_status must be active, draining, or disabled")
	}
	return rot, nil
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := domain.SessionFilter{
		MerchantSlug: strings.TrimSpace(q.Get("merchant_slug")),
		Platform:     strings.TrimSpace(q.Get("platform")),
		Status:       strings.TrimSpace(q.Get("status")),
	}
	if filter.Platform != "" && !domain.IsValidPlatform(filter.Platform) {
		s.writeDomainError(w, r, domain.InvalidInput("invalid platform filter"))
		return
	}
	if filter.Status != "" && !domain.IsValidSessionStatus(filter.Status) {
		s.writeDomainError(w, r, domain.InvalidInput("invalid status filter"))
		return
	}

	sessions, err := s.store.ListSessions(r.Context(), filter)
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listEnvelope[domain.Session]{Items: sessions})
}

type createSessionRequest struct {
	MerchantSlug string          `json:"merchant_slug"`
	Platform     string          `json:"platform"`
	CustomerType string          `json:"customer_type"`
	Region       string          `json:"region"`
	AccountLabel string          `json:"account_label"`
	AuthState    json.RawMessage `json:"auth_state"`
	ProxyID      *uuid.UUID      `json:"proxy_id"`
	Status       string          `json:"status"`
	Notes        string          `json:"notes"`
}

func (s *Server) handleCreateSession(w http.ResponseWriter, r *http.Request) {
	var req createSessionRequest
	if err := decodeJSONBody(w, r, sessionBodyLimitBytes, &req); err != nil {
		s.writeDomainError(w, r, err)
		return
	}

	input, err := s.buildCreateSessionInput(req)
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	sess, err := s.store.CreateSession(r.Context(), input)
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, sess)
}

func (s *Server) buildCreateSessionInput(req createSessionRequest) (domain.CreateSessionInput, error) {
	slug := strings.TrimSpace(req.MerchantSlug)
	if slug == "" {
		return domain.CreateSessionInput{}, domain.InvalidInput("merchant_slug is required")
	}
	platform := strings.TrimSpace(req.Platform)
	if platform == "" {
		platform = domain.PlatformWeb
	}
	if !domain.IsValidPlatform(platform) {
		return domain.CreateSessionInput{}, domain.InvalidInput("invalid platform")
	}
	customerType := strings.TrimSpace(req.CustomerType)
	if customerType == "" {
		customerType = domain.CustomerTypeExisting
	}
	if !domain.IsValidCustomerType(customerType) {
		return domain.CreateSessionInput{}, domain.InvalidInput("invalid customer_type")
	}
	region := strings.TrimSpace(req.Region)
	if region == "" {
		region = domain.DefaultRegion
	}
	label := strings.TrimSpace(req.AccountLabel)
	if label == "" || len(label) > 128 {
		return domain.CreateSessionInput{}, domain.InvalidInput("account_label is required and must be at most 128 characters")
	}
	status := strings.TrimSpace(req.Status)
	if status == "" {
		status = domain.SessionStatusReady
	}
	if !domain.IsValidAdminSessionStatus(status) {
		return domain.CreateSessionInput{}, domain.InvalidInput("status must be ready, cooldown, needs_reauth, banned, or disabled")
	}

	plain, err := parseAuthStateBytes(req.AuthState)
	if err != nil {
		return domain.CreateSessionInput{}, err
	}
	encrypted, err := s.cipher.Encrypt(plain)
	if err != nil {
		return domain.CreateSessionInput{}, err
	}

	return domain.CreateSessionInput{
		MerchantSlug:       slug,
		Platform:           platform,
		CustomerType:       customerType,
		Region:             region,
		AccountLabel:       label,
		AuthStateEncrypted: encrypted,
		ProxyID:            req.ProxyID,
		Status:             status,
		Notes:              strings.TrimSpace(req.Notes),
	}, nil
}

type patchSessionRequest struct {
	Status        *string         `json:"status"`
	ResetCooldown bool            `json:"reset_cooldown"`
	CooldownUntil nullableTime    `json:"cooldown_until"`
	ProxyID       nullableUUID    `json:"proxy_id"`
	Notes         *string         `json:"notes"`
	AuthState     json.RawMessage `json:"auth_state"`
}

func (s *Server) handlePatchSession(w http.ResponseWriter, r *http.Request) {
	handlePatchByUUID(s, w, r, sessionBodyLimitBytes, s.buildPatchSessionInput, s.store.UpdateSession)
}

func handlePatchByUUID[Req, In, Out any](
	s *Server,
	w http.ResponseWriter,
	r *http.Request,
	bodyLimit int64,
	build func(Req) (In, error),
	update func(ctx context.Context, id uuid.UUID, input In) (Out, error),
) {
	id, err := parseUUIDParam(r.PathValue("id"), "id")
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	var req Req
	if decErr := decodeJSONBody(w, r, bodyLimit, &req); decErr != nil {
		s.writeDomainError(w, r, decErr)
		return
	}
	input, err := build(req)
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	out, err := update(r.Context(), id, input)
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) buildPatchSessionInput(req patchSessionRequest) (domain.UpdateSessionInput, error) {
	var input domain.UpdateSessionInput
	if req.Status != nil {
		st := strings.TrimSpace(*req.Status)
		if !domain.IsValidAdminSessionStatus(st) {
			return domain.UpdateSessionInput{}, domain.InvalidInput("status must be ready, cooldown, needs_reauth, banned, or disabled")
		}
		input.Status = &st
	}
	input.ResetCooldown = req.ResetCooldown
	if req.CooldownUntil.Set {
		input.CooldownUntilSet = true
		input.CooldownUntil = req.CooldownUntil.Value
	}
	if req.ProxyID.Set {
		input.ProxyIDSet = true
		input.ProxyID = req.ProxyID.Value
	}
	if req.Notes != nil {
		notes := strings.TrimSpace(*req.Notes)
		input.Notes = &notes
	}
	if len(bytes.TrimSpace(req.AuthState)) > 0 {
		plain, err := parseAuthStateBytes(req.AuthState)
		if err != nil {
			return domain.UpdateSessionInput{}, err
		}
		encrypted, err := s.cipher.Encrypt(plain)
		if err != nil {
			return domain.UpdateSessionInput{}, err
		}
		input.AuthStateEncrypted = encrypted
	}
	return input, nil
}

func (s *Server) handleDeleteSession(w http.ResponseWriter, r *http.Request) {
	id, err := parseUUIDParam(r.PathValue("id"), "id")
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	if err := s.store.DeleteSession(r.Context(), id); err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListProxies(w http.ResponseWriter, r *http.Request) {
	proxies, err := s.store.ListProxies(r.Context())
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listEnvelope[domain.Proxy]{Items: proxies})
}

type createProxyRequest struct {
	Label        string `json:"label"`
	Scheme       string `json:"scheme"`
	Endpoint     string `json:"endpoint"`
	Username     string `json:"username"`
	Password     string `json:"password"`
	Region       string `json:"region"`
	HealthStatus string `json:"health_status"`
}

func (s *Server) handleCreateProxy(w http.ResponseWriter, r *http.Request) {
	var req createProxyRequest
	if err := decodeJSONBody(w, r, defaultBodyLimitBytes, &req); err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	input, err := s.buildCreateProxyInput(req)
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	proxy, err := s.store.CreateProxy(r.Context(), input)
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, proxy)
}

func (s *Server) buildCreateProxyInput(req createProxyRequest) (domain.CreateProxyInput, error) {
	label := strings.TrimSpace(req.Label)
	if label == "" || len(label) > 128 {
		return domain.CreateProxyInput{}, domain.InvalidInput("label is required")
	}
	scheme := strings.TrimSpace(req.Scheme)
	if !domain.IsValidProxyScheme(scheme) {
		return domain.CreateProxyInput{}, domain.InvalidInput("scheme must be http, https, or socks5")
	}
	endpoint, err := validateProxyEndpoint(req.Endpoint)
	if err != nil {
		return domain.CreateProxyInput{}, err
	}
	region := strings.TrimSpace(req.Region)
	if region == "" {
		region = domain.DefaultRegion
	}
	health := strings.TrimSpace(req.HealthStatus)
	if health == "" {
		health = domain.ProxyHealthHealthy
	}
	if !domain.IsValidProxyHealth(health) {
		return domain.CreateProxyInput{}, domain.InvalidInput("health_status must be healthy, degraded, or disabled")
	}

	var authEnc []byte
	if req.Username != "" || req.Password != "" {
		authEnc, err = s.encryptProxyAuth(req.Username, req.Password)
		if err != nil {
			return domain.CreateProxyInput{}, err
		}
	}

	return domain.CreateProxyInput{
		Label:         label,
		Scheme:        scheme,
		Endpoint:      endpoint,
		AuthEncrypted: authEnc,
		Region:        region,
		HealthStatus:  health,
	}, nil
}

type patchProxyRequest struct {
	Scheme        *string      `json:"scheme"`
	Endpoint      *string      `json:"endpoint"`
	Username      *string      `json:"username"`
	Password      *string      `json:"password"`
	ClearAuth     bool         `json:"clear_auth"`
	Region        *string      `json:"region"`
	HealthStatus  *string      `json:"health_status"`
	ResetCooldown bool         `json:"reset_cooldown"`
	CooldownUntil nullableTime `json:"cooldown_until"`
}

func (s *Server) handlePatchProxy(w http.ResponseWriter, r *http.Request) {
	handlePatchByUUID(s, w, r, defaultBodyLimitBytes, s.buildPatchProxyInput, s.store.UpdateProxy)
}

func (s *Server) buildPatchProxyInput(req patchProxyRequest) (domain.UpdateProxyInput, error) {
	var input domain.UpdateProxyInput
	if err := applyProxyNetworkPatch(&input, req); err != nil {
		return domain.UpdateProxyInput{}, err
	}
	if err := s.applyProxyAuthPatch(&input, req); err != nil {
		return domain.UpdateProxyInput{}, err
	}
	if err := applyProxyHealthPatch(&input, req); err != nil {
		return domain.UpdateProxyInput{}, err
	}
	return input, nil
}

func applyProxyNetworkPatch(input *domain.UpdateProxyInput, req patchProxyRequest) error {
	if req.Scheme != nil {
		sc := strings.TrimSpace(*req.Scheme)
		if !domain.IsValidProxyScheme(sc) {
			return domain.InvalidInput("scheme must be http, https, or socks5")
		}
		input.Scheme = &sc
	}
	if req.Endpoint != nil {
		ep, err := validateProxyEndpoint(*req.Endpoint)
		if err != nil {
			return err
		}
		input.Endpoint = &ep
	}
	if req.Region != nil {
		reg := strings.TrimSpace(*req.Region)
		if reg == "" {
			return domain.InvalidInput("region must not be empty")
		}
		input.Region = &reg
	}
	return nil
}

func (s *Server) applyProxyAuthPatch(input *domain.UpdateProxyInput, req patchProxyRequest) error {
	if req.ClearAuth {
		input.ClearAuth = true
		return nil
	}
	if req.Username == nil && req.Password == nil {
		return nil
	}
	enc, err := s.encryptProxyAuth(derefString(req.Username), derefString(req.Password))
	if err != nil {
		return err
	}
	input.AuthEncrypted = enc
	return nil
}

func applyProxyHealthPatch(input *domain.UpdateProxyInput, req patchProxyRequest) error {
	if req.HealthStatus != nil {
		h := strings.TrimSpace(*req.HealthStatus)
		if !domain.IsValidProxyHealth(h) {
			return domain.InvalidInput("invalid health_status")
		}
		input.HealthStatus = &h
	}
	input.ResetCooldown = req.ResetCooldown
	if req.CooldownUntil.Set {
		input.CooldownUntilSet = true
		input.CooldownUntil = req.CooldownUntil.Value
	}
	return nil
}

func (s *Server) encryptProxyAuth(username, secret string) ([]byte, error) {
	raw, err := domain.EncodeProxyAuth(username, secret)
	if err != nil {
		return nil, err
	}
	return s.cipher.Encrypt(raw)
}

func derefString(ptr *string) string {
	if ptr == nil {
		return ""
	}
	return *ptr
}

func (s *Server) handleDeleteProxy(w http.ResponseWriter, r *http.Request) {
	id, err := parseUUIDParam(r.PathValue("id"), "id")
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	if err := s.store.DeleteProxy(r.Context(), id); err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListAdapters(w http.ResponseWriter, r *http.Request) {
	adapters, err := s.store.ListAdapters(r.Context())
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listEnvelope[domain.Adapter]{Items: adapters})
}

type putAdapterRequest struct {
	DisplayName             *string         `json:"display_name"`
	Platforms               []string        `json:"platforms"`
	Enabled                 *bool           `json:"enabled"`
	MaxRPS                  *float64        `json:"max_rps"`
	CooldownSec             *int            `json:"cooldown_sec"`
	CircuitFailureThreshold *int            `json:"circuit_failure_threshold"`
	ConfigJSON              json.RawMessage `json:"config_json"`
}

func (s *Server) handlePutAdapter(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSpace(r.PathValue("merchant_slug"))
	if slug == "" || len(slug) > 100 {
		s.writeDomainError(w, r, domain.InvalidInput("merchant_slug is required"))
		return
	}
	var req putAdapterRequest
	if err := decodeJSONBody(w, r, defaultBodyLimitBytes, &req); err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	input, err := validatePutAdapter(slug, req)
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	adapter, err := s.store.UpsertAdapter(r.Context(), input)
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, adapter)
}

func validatePutAdapter(slug string, req putAdapterRequest) (domain.UpsertAdapterInput, error) {
	input := domain.UpsertAdapterInput{
		MerchantSlug:            slug,
		Enabled:                 req.Enabled,
		MaxRPS:                  req.MaxRPS,
		CooldownSec:             req.CooldownSec,
		CircuitFailureThreshold: req.CircuitFailureThreshold,
	}
	if req.DisplayName != nil {
		name := strings.TrimSpace(*req.DisplayName)
		if name == "" {
			return domain.UpsertAdapterInput{}, domain.InvalidInput("display_name must not be empty")
		}
		input.DisplayName = &name
	}
	if req.Platforms != nil {
		platforms, err := validateAdapterPlatforms(req.Platforms)
		if err != nil {
			return domain.UpsertAdapterInput{}, err
		}
		input.Platforms = platforms
	}
	if err := validateAdapterThresholds(req); err != nil {
		return domain.UpsertAdapterInput{}, err
	}
	if trimmed := bytes.TrimSpace(req.ConfigJSON); len(trimmed) > 0 {
		if trimmed[0] != '{' || !json.Valid(trimmed) {
			return domain.UpsertAdapterInput{}, domain.InvalidInput("config_json must be a JSON object")
		}
		input.ConfigJSON = trimmed
	}
	return input, nil
}

func validateAdapterPlatforms(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, domain.InvalidInput("platforms must not be empty")
	}
	dedup := make([]string, 0, len(raw))
	for _, p := range raw {
		trimmed := strings.TrimSpace(p)
		if !domain.IsValidPlatform(trimmed) {
			return nil, domain.InvalidInput("invalid platform %q", trimmed)
		}
		if !slices.Contains(dedup, trimmed) {
			dedup = append(dedup, trimmed)
		}
	}
	return dedup, nil
}

func validateAdapterThresholds(req putAdapterRequest) error {
	if req.MaxRPS != nil && (*req.MaxRPS <= 0 || *req.MaxRPS > 100) {
		return domain.InvalidInput("max_rps must be > 0 and <= 100")
	}
	if req.CooldownSec != nil && *req.CooldownSec < 0 {
		return domain.InvalidInput("cooldown_sec must be >= 0")
	}
	if req.CircuitFailureThreshold != nil && *req.CircuitFailureThreshold < 1 {
		return domain.InvalidInput("circuit_failure_threshold must be >= 1")
	}
	return nil
}

func (s *Server) handleResetAdapterCircuit(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSpace(r.PathValue("merchant_slug"))
	if slug == "" {
		s.writeDomainError(w, r, domain.InvalidInput("merchant_slug is required"))
		return
	}
	adapter, err := s.store.ResetAdapterCircuit(r.Context(), slug)
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, adapter)
}

func parseAuthStateBytes(raw json.RawMessage) ([]byte, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, domain.InvalidInput("auth_state is required")
	}
	var plain []byte
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return nil, domain.InvalidInput("auth_state string is invalid")
		}
		plain = []byte(strings.TrimSpace(s))
	} else {
		if !json.Valid(trimmed) {
			return nil, domain.InvalidInput("auth_state must be valid JSON")
		}
		plain = trimmed
	}
	if len(plain) == 0 {
		return nil, domain.InvalidInput("auth_state must not be empty")
	}
	if len(plain) > maxAuthStateBytes {
		return nil, domain.InvalidInput("auth_state exceeds maximum size")
	}
	if !utf8.Valid(plain) {
		return nil, domain.InvalidInput("auth_state must be valid UTF-8")
	}
	return plain, nil
}

func validateProxyEndpoint(raw string) (string, error) {
	ep := strings.TrimSpace(raw)
	if ep == "" || strings.ContainsAny(ep, "@ /\\") {
		return "", domain.InvalidInput("endpoint must be host:port without credentials or paths")
	}
	host, portStr, err := net.SplitHostPort(ep)
	if err != nil || strings.TrimSpace(host) == "" {
		return "", domain.InvalidInput("endpoint must be host:port")
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return "", domain.InvalidInput("endpoint port must be between 1 and 65535")
	}
	return ep, nil
}

type nullableUUID struct {
	Set   bool
	Value *uuid.UUID
}

func (n *nullableUUID) UnmarshalJSON(data []byte) error {
	n.Set = true
	trimmed := bytes.TrimSpace(data)
	if bytes.Equal(trimmed, []byte("null")) {
		n.Value = nil
		return nil
	}
	var id uuid.UUID
	if err := json.Unmarshal(trimmed, &id); err != nil {
		return err
	}
	n.Value = &id
	return nil
}

type nullableTime struct {
	Set   bool
	Value *time.Time
}

func (n *nullableTime) UnmarshalJSON(data []byte) error {
	n.Set = true
	trimmed := bytes.TrimSpace(data)
	if bytes.Equal(trimmed, []byte("null")) {
		n.Value = nil
		return nil
	}
	var t time.Time
	if err := json.Unmarshal(trimmed, &t); err != nil {
		return err
	}
	u := t.UTC()
	n.Value = &u
	return nil
}
